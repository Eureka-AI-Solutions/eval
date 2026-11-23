package longctx

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PromptVersion changes whenever the system prompt or the context layout changes
const PromptVersion = "longctx/1"

const System = `You answer questions using only the documents provided. Do not use outside knowledge. If the documents do not contain the answer, say so plainly instead of guessing. Cite the documents you used by file name in square brackets, for example [runbook-oncall.md].`

type Doc struct {
	Name, Text string
}

func Context(docs []Doc) string {
	var b strings.Builder
	b.WriteString("<documents>\n")
	for i, d := range docs {
		fmt.Fprintf(&b, "<document index=\"%d\" name=\"%s\">\n%s\n</document>\n", i+1, d.Name, strings.TrimSpace(d.Text))
	}
	b.WriteString("</documents>")
	return b.String()
}

type Config struct {
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	MaxTokens   int
	// preferred upstream providers; keeping one provider keeps the prompt cache warm
	Providers []string
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client { return &Client{cfg: cfg, http: &http.Client{}} }

type Answer struct {
	Text         string          `json:"-"`
	Provider     string          `json:"provider,omitempty"`
	GenerationID string          `json:"generation_id,omitempty"`
	FinishReason string          `json:"finish_reason,omitempty"`
	Usage        json.RawMessage `json:"usage,omitempty"`
	Attempts     int             `json:"attempts"`
	FirstTokenMS int64           `json:"-"`
	TotalMS      int64           `json:"-"`
}

type statusError struct {
	status     int
	retryAfter time.Duration
	body       string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("openrouter %d: %s", e.status, strings.TrimSpace(e.body))
}

func retryable(err error) (bool, time.Duration) {
	var se *statusError
	if errors.As(err, &se) {
		return se.status == http.StatusTooManyRequests || se.status >= 500, se.retryAfter
	}
	var me *midStreamError
	if errors.As(err, &me) {
		return true, 0
	}
	// network errors
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded), 0
}

type midStreamError struct{ msg string }

func (e *midStreamError) Error() string { return "stream error: " + e.msg }

// Ask sends the cached context and one question
func (c *Client) Ask(ctx context.Context, corpus, question string) (*Answer, error) {
	backoff := 2 * time.Second
	for attempt := 1; ; attempt++ {
		a, err := c.once(ctx, corpus, question)
		if err == nil {
			a.Attempts = attempt
			return a, nil
		}
		ok, wait := retryable(err)
		if !ok || attempt >= 6 {
			if a == nil {
				a = &Answer{}
			}
			a.Attempts = attempt
			return a, err
		}
		if wait < backoff {
			wait = backoff
		}
		select {
		case <-ctx.Done():
			return &Answer{Attempts: attempt}, ctx.Err()
		case <-time.After(wait):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (c *Client) body(corpus, question string) ([]byte, error) {
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	cached := text(corpus)
	cached["cache_control"] = map[string]string{"type": "ephemeral"}
	req := map[string]any{
		"model":       c.cfg.Model,
		"stream":      true,
		"temperature": c.cfg.Temperature,
		"max_tokens":  c.cfg.MaxTokens,
		"usage":       map[string]bool{"include": true},
		"messages": []map[string]any{
			{"role": "system", "content": []any{text(System)}},
			{"role": "user", "content": []any{cached, text("Question: " + question)}},
		},
	}
	if len(c.cfg.Providers) > 0 {
		req["provider"] = map[string]any{"order": c.cfg.Providers, "allow_fallbacks": true}
	}
	return json.Marshal(req)
}

func (c *Client) once(ctx context.Context, corpus, question string) (*Answer, error) {
	payload, err := c.body(corpus, question)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		se := &statusError{status: resp.StatusCode, body: string(b)}
		if s, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil {
			se.retryAfter = time.Duration(s) * time.Second
		}
		return nil, se
	}

	a := &Answer{}
	var text strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	done := false
	for sc.Scan() {
		line := sc.Text()
		// comment lines keep the connection alive while the model reads the context
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			ID       string `json:"id"`
			Provider string `json:"provider"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return a, fmt.Errorf("bad stream chunk: %w", err)
		}
		if chunk.Error != nil {
			return a, &midStreamError{chunk.Error.Message}
		}
		if chunk.ID != "" {
			a.GenerationID = chunk.ID
		}
		if chunk.Provider != "" {
			a.Provider = chunk.Provider
		}
		if len(chunk.Usage) > 0 && string(chunk.Usage) != "null" {
			a.Usage = chunk.Usage
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				if a.FirstTokenMS == 0 {
					a.FirstTokenMS = time.Since(start).Milliseconds()
				}
				text.WriteString(ch.Delta.Content)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				a.FinishReason = *ch.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		return a, &midStreamError{err.Error()}
	}
	if !done {
		return a, &midStreamError{"stream closed before [DONE]"}
	}
	a.Text, a.TotalMS = text.String(), time.Since(start).Milliseconds()
	return a, nil
}
