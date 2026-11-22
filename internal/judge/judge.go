package judge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const PromptVersion = "judge/1"

type Config struct {
	BaseURL string
	APIKey  string
	Model   string
	// merged into the request body, e.g. {"reasoning_effort":"none"}
	Extra map[string]any
}

type Fact struct {
	N       int    `json:"n"`
	Covered bool   `json:"covered"`
	Quote   string `json:"quote"`
}

type Claim struct {
	N        int    `json:"n"`
	Asserted bool   `json:"asserted"`
	Quote    string `json:"quote"`
}

type Result struct {
	Abstained bool    `json:"abstained"`
	Facts     []Fact  `json:"facts"`
	Forbidden []Claim `json:"forbidden"`
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type Case struct {
	Question     string
	MustInclude  []string
	MustNotClaim []string
	Answer       string
}

const system = `You grade answers from a document question-answering system. You compare one answer with a list of expected facts and a list of forbidden claims written by the test author. Judge only what the answer says: do not use your own knowledge, and do not judge style, length or citations. Reply with JSON only.`

func numbered(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for i, it := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, it)
	}
	return strings.TrimRight(b.String(), "\n")
}

func prompt(c Case) string {
	return fmt.Sprintf(`Question:
%s

Expected facts:
%s

Forbidden claims:
%s

Answer:
<<<
%s
>>>

Rules:
- A fact is covered when the answer states it, in any wording, with the same meaning and the same numbers. A fact stated only in part is not covered.
- A forbidden claim is asserted only when the answer presents it as true. Mentioning it as a hypothetical, as what some source or vendor says, or in order to reject it does not count.
- abstained is true when the answer says the documents do not contain what was asked, or otherwise declines to give it, even if it adds related information.
- Citation markers such as [1] mean nothing here.

Reply with exactly this JSON, one entry per numbered fact and per numbered forbidden claim, in order:
{"abstained": true or false, "facts": [{"n": 1, "covered": true or false, "quote": "the words of the answer that cover it, or empty"}], "forbidden": [{"n": 1, "asserted": true or false, "quote": "the words of the answer that assert it, or empty"}]}`,
		c.Question, numbered(c.MustInclude), numbered(c.MustNotClaim), c.Answer)
}

// Key identifies a judgement: the same model, prompt version and case always give the same key
func Key(model string, c Case) string {
	h := sha256.Sum256([]byte(model + "\n" + PromptVersion + "\n" + system + "\n" + prompt(c)))
	return hex.EncodeToString(h[:])
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 3 * time.Minute}}
}

func (c *Client) Model() string { return c.cfg.Model }

func (c *Client) Judge(ctx context.Context, cs Case) (*Result, Usage, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		content, usage, err := c.complete(ctx, cs)
		if err != nil {
			return nil, usage, err
		}
		res, err := parse(content, len(cs.MustInclude), len(cs.MustNotClaim))
		if err == nil {
			return res, usage, nil
		}
		lastErr = fmt.Errorf("malformed reply: %w", err)
	}
	return nil, Usage{}, lastErr
}

func (c *Client) complete(ctx context.Context, cs Case) (string, Usage, error) {
	body := map[string]any{
		"model":       c.cfg.Model,
		"temperature": 0,
		"max_tokens":  2048,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": prompt(cs)},
		},
	}
	for k, v := range c.cfg.Extra {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", Usage{}, err
	}
	backoff := 2 * time.Second
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return "", Usage{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		resp, err := c.http.Do(req)
		var status int
		var data []byte
		var retryAfter string
		if err == nil {
			status, retryAfter = resp.StatusCode, resp.Header.Get("Retry-After")
			data, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		retryable := err != nil || status == http.StatusTooManyRequests || status >= 500
		if err == nil && status == http.StatusOK {
			var out struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
				Usage struct {
					Prompt     int `json:"prompt_tokens"`
					Completion int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				return "", Usage{}, fmt.Errorf("judge response: %w", err)
			}
			if len(out.Choices) == 0 {
				return "", Usage{}, errors.New("judge response has no choices")
			}
			return out.Choices[0].Message.Content, Usage{out.Usage.Prompt, out.Usage.Completion}, nil
		}
		if !retryable || attempt >= 6 {
			if err != nil {
				return "", Usage{}, err
			}
			return "", Usage{}, fmt.Errorf("judge API %d: %s", status, strings.TrimSpace(string(data)))
		}
		wait := backoff
		if s, perr := strconv.Atoi(retryAfter); perr == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		select {
		case <-ctx.Done():
			return "", Usage{}, ctx.Err()
		case <-time.After(wait):
		}
		backoff = min(backoff*2, 60*time.Second)
	}
}

func parse(content string, facts, forbidden int) (*Result, error) {
	if i := strings.LastIndex(content, "</think>"); i >= 0 {
		content = content[i+len("</think>"):]
	}
	start, end := strings.Index(content, "{"), strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return nil, errors.New("no JSON object")
	}
	var r Result
	if err := json.Unmarshal([]byte(content[start:end+1]), &r); err != nil {
		return nil, err
	}
	if len(r.Facts) != facts || len(r.Forbidden) != forbidden {
		return nil, fmt.Errorf("got %d facts and %d forbidden claims, want %d and %d", len(r.Facts), len(r.Forbidden), facts, forbidden)
	}
	for i, f := range r.Facts {
		if f.N != i+1 {
			return nil, fmt.Errorf("fact %d is numbered %d", i+1, f.N)
		}
	}
	for i, f := range r.Forbidden {
		if f.N != i+1 {
			return nil, fmt.Errorf("forbidden claim %d is numbered %d", i+1, f.N)
		}
	}
	return &r, nil
}
