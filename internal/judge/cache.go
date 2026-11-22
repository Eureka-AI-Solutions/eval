package judge

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

type entry struct {
	Key           string    `json:"key"`
	Model         string    `json:"model"`
	PromptVersion string    `json:"prompt_version"`
	Result        *Result   `json:"result"`
	Usage         Usage     `json:"usage"`
	At            time.Time `json:"at"`
}

// Cache keeps every judgement of a run on disk, so re-scoring is free and gives the same verdicts
type Cache struct {
	path string
	mu   sync.Mutex
	m    map[string]*Result
}

func OpenCache(path string) (*Cache, error) {
	c := &Cache{path: path, m: map[string]*Result{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for n := 1; sc.Scan(); n++ {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", path, n, err)
		}
		c.m[e.Key] = e.Result
	}
	return c, sc.Err()
}

func (c *Cache) Get(key string) (*Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.m[key]
	return r, ok
}

func (c *Cache) Put(key, model string, r *Result, u Usage) error {
	b, err := json.Marshal(entry{Key: key, Model: model, PromptVersion: PromptVersion, Result: r, Usage: u, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	f, err := os.OpenFile(c.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	c.m[key] = r
	return f.Close()
}
