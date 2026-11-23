package longctx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type Price struct {
	Prompt, Completion, CacheRead, CacheWrite float64
	FromPromptTokens                          int
}

type Model struct {
	ID            string
	ContextLength int
	Tiers         []Price
}

// Tier picks the price that applies to a prompt of n tokens
func (m Model) Tier(n int) Price {
	best := m.Tiers[0]
	for _, t := range m.Tiers[1:] {
		if n >= t.FromPromptTokens && t.FromPromptTokens >= best.FromPromptTokens {
			best = t
		}
	}
	return best
}

// LookupModel reads the context length and prices from OpenRouter's public model list
func LookupModel(ctx context.Context, baseURL, id string) (*Model, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	type pricing struct {
		Prompt          string `json:"prompt"`
		Completion      string `json:"completion"`
		InputCacheRead  string `json:"input_cache_read"`
		InputCacheWrite string `json:"input_cache_write"`
		MinPromptTokens int    `json:"min_prompt_tokens"`
	}
	var list struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
			Pricing       struct {
				pricing
				Overrides []pricing `json:"overrides"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("model list: %w", err)
	}
	f := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
	tier := func(p pricing) Price {
		return Price{f(p.Prompt), f(p.Completion), f(p.InputCacheRead), f(p.InputCacheWrite), p.MinPromptTokens}
	}
	for _, d := range list.Data {
		if d.ID != id {
			continue
		}
		m := &Model{ID: id, ContextLength: d.ContextLength, Tiers: []Price{tier(d.Pricing.pricing)}}
		for _, o := range d.Pricing.Overrides {
			m.Tiers = append(m.Tiers, tier(o))
		}
		return m, nil
	}
	return nil, fmt.Errorf("model %s is not listed on OpenRouter", id)
}
