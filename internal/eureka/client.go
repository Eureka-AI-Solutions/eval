package eureka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Client struct {
	base            string
	email, password string
	http            *http.Client
	ttl             time.Duration

	mu       sync.Mutex
	token    string
	userID   string
	loggedIn time.Time
}

func New(base, email, password string) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"), email: email, password: password,
		http: &http.Client{},
		// access tokens live 15 minutes
		ttl: 10 * time.Minute,
	}
}

type HTTPError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

func (c *Client) auth(ctx context.Context) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Since(c.loggedIn) < c.ttl {
		return c.token, c.userID, nil
	}
	var resp struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	body := map[string]string{"email": c.email, "password": c.password}
	if err := c.do(ctx, http.MethodPost, "/api/v1/login", "", body, &resp); err != nil {
		return "", "", fmt.Errorf("login: %w", err)
	}
	if resp.Token == "" || resp.User.ID == "" {
		return "", "", errors.New("login: response has no token or user id")
	}
	c.token, c.userID, c.loggedIn = resp.Token, resp.User.ID, time.Now()
	return c.token, c.userID, nil
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	tok, _, err := c.auth(ctx)
	if err != nil {
		return err
	}
	return c.do(ctx, method, path, tok, in, out)
}

func (c *Client) do(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return c.send(req, out)
}

func (c *Client) send(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return &HTTPError{Method: req.Method, Path: req.URL.Path, Status: resp.StatusCode, Body: string(b)}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

type Document struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
}

func (c *Client) Documents(ctx context.Context) ([]Document, error) {
	var docs []Document
	return docs, c.call(ctx, http.MethodGet, "/api/v1/documents", nil, &docs)
}

func (c *Client) Upload(ctx context.Context, name string, content []byte) error {
	tok, _, err := c.auth(ctx)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		return err
	}
	if _, err := part.Write(content); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/documents/upload", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	return c.send(req, nil)
}

// Retry publishes the document for processing again
func (c *Client) Retry(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodPost, "/api/v1/documents/"+url.PathEscape(id)+"/retry-processing", nil, nil)
}

// Settings are the per-message answer controls; empty fields keep Eureka's defaults
type Settings struct {
	RetrievalFocus    string          `json:"retrievalFocus,omitempty"`
	AnswerStyle       string          `json:"answerStyle,omitempty"`
	RetrievalSettings json.RawMessage `json:"retrievalSettings,omitempty"`
}

type Step struct {
	Name string `json:"name"`
	AtMS int64  `json:"at_ms"`
}

type Answer struct {
	SessionID string          `json:"session_id"`
	MessageID string          `json:"message_id"`
	AnswerID  string          `json:"answer_id"`
	Text      string          `json:"-"`
	Streamed  string          `json:"streamed,omitempty"`
	Steps     []Step          `json:"steps,omitempty"`
	Sources   json.RawMessage `json:"sources,omitempty"`
	Trace     json.RawMessage `json:"trace,omitempty"`

	FirstTokenMS int64 `json:"-"`
	TotalMS      int64 `json:"-"`
}

// Ask opens a new chat for the question, reads the streamed answer to the end and then fetches the saved answer with its citations and trace
func (c *Client) Ask(ctx context.Context, question string, documentIDs []string, s Settings) (*Answer, error) {
	_, userID, err := c.auth(ctx)
	if err != nil {
		return nil, err
	}
	req := struct {
		Sender      string   `json:"sender"`
		Content     string   `json:"content"`
		UserID      string   `json:"userId"`
		DocumentIDs []string `json:"documentIds"`
		Settings
	}{"user", question, userID, documentIDs, s}
	var created struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	start := time.Now()
	if err := c.call(ctx, http.MethodPost, "/api/v1/chat/message", req, &created); err != nil {
		return nil, err
	}
	a := &Answer{SessionID: created.Session.ID, MessageID: created.Message.ID}
	if a.SessionID == "" || a.MessageID == "" {
		return a, errors.New("message created without a session or message id")
	}
	if err := c.stream(ctx, a, start); err != nil {
		return a, err
	}
	return a, c.fetchAnswer(ctx, a)
}

func (c *Client) stream(ctx context.Context, a *Answer, start time.Time) error {
	tok, _, err := c.auth(ctx)
	if err != nil {
		return err
	}
	q := url.Values{"message_id": {a.MessageID}, "session_id": {a.SessionID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/chat/stream?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return &HTTPError{Method: req.Method, Path: req.URL.Path, Status: resp.StatusCode, Body: string(b)}
	}
	var text strings.Builder
	err = readEvents(resp.Body, func(ev event) (bool, error) {
		ms := time.Since(start).Milliseconds()
		switch ev.Name {
		case "message":
			var chunk string
			if json.Unmarshal([]byte(ev.Data), &chunk) != nil {
				chunk = ev.Data
			}
			if a.FirstTokenMS == 0 && chunk != "" {
				a.FirstTokenMS = ms
			}
			text.WriteString(chunk)
		case "step":
			a.Steps = append(a.Steps, Step{Name: ev.Data, AtMS: ms})
		case "done":
			a.TotalMS = ms
			return true, nil
		case "error":
			a.TotalMS = ms
			return true, fmt.Errorf("stream error: %s", ev.Data)
		}
		return false, nil
	})
	a.Streamed = text.String()
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("stream closed before the answer was done")
	}
	return err
}

func (c *Client) fetchAnswer(ctx context.Context, a *Answer) error {
	for attempt := 0; attempt < 5; attempt++ {
		var msgs []struct {
			ID      string          `json:"id"`
			Sender  string          `json:"sender"`
			Content string          `json:"content"`
			Trace   json.RawMessage `json:"trace"`
			Sources json.RawMessage `json:"sources"`
		}
		if err := c.call(ctx, http.MethodGet, "/api/v1/chat/"+url.PathEscape(a.SessionID)+"/messages", nil, &msgs); err != nil {
			return err
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Sender == "assistant" {
				m := msgs[i]
				a.AnswerID, a.Text, a.Trace, a.Sources = m.ID, m.Content, m.Trace, m.Sources
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 500 * time.Millisecond):
		}
	}
	return errors.New("no saved answer after the stream finished")
}
