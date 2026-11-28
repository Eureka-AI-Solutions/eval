package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Eureka-AI-Solutions/eval/internal/longctx"
	"github.com/Eureka-AI-Solutions/eval/internal/run"
)

type corpusCost struct {
	Corpus            string  `json:"corpus"`
	Answers           int     `json:"answers"`
	Failed            int     `json:"failed"`
	PromptTokens      int     `json:"prompt_tokens_per_answer,omitempty"`
	CachedAnswers     int     `json:"answers_served_from_cache,omitempty"`
	Paid              float64 `json:"paid_usd"`
	PaidPerQ          float64 `json:"paid_usd_per_answer"`
	Uncached          float64 `json:"uncached_usd,omitempty"`
	UncachedPerQ      float64 `json:"uncached_usd_per_answer,omitempty"`
	WriteNeverRead    float64 `json:"write_never_read_usd,omitempty"`
	WriteNeverReadPer float64 `json:"write_never_read_usd_per_answer,omitempty"`
	Note              string  `json:"note,omitempty"`
}

type report struct {
	Run        string          `json:"run"`
	System     string          `json:"system"`
	Model      string          `json:"model,omitempty"`
	ComputedAt time.Time       `json:"computed_at"`
	Prices     []longctx.Price `json:"prices_usd_per_token,omitempty"`
	Corpora    []corpusCost    `json:"corpora"`
}

type usage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Cost             *float64 `json:"cost"`
	Details          struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func readAll(dir string) ([]run.Record, error) {
	f, err := os.Open(filepath.Join(dir, "records.jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []run.Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r run.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

func round(v float64, places int) float64 {
	p := 1.0
	for range places {
		p *= 10
	}
	return float64(int64(v*p+0.5)) / p
}

func analyse(ctx context.Context, dir string) (*report, error) {
	meta, err := run.ReadMeta(dir)
	if err != nil {
		return nil, err
	}
	recs, err := readAll(dir)
	if err != nil {
		return nil, err
	}
	rep := &report{Run: meta.RunID, System: meta.System, ComputedAt: time.Now().UTC()}
	var model *longctx.Model
	if meta.System == "longctx" {
		rep.Model = meta.Target
		if model, err = longctx.LookupModel(ctx, "https://openrouter.ai/api/v1", meta.Target); err != nil {
			return nil, err
		}
		rep.Prices = model.Tiers
	}
	by := map[string]*corpusCost{}
	var order []string
	for _, r := range recs {
		c, ok := by[r.Corpus]
		if !ok {
			c = &corpusCost{Corpus: r.Corpus}
			by[r.Corpus] = c
			order = append(order, r.Corpus)
		}
		if r.Error != "" {
			c.Failed++
		} else {
			c.Answers++
		}
		switch meta.System {
		case "eureka":
			var d struct {
				Trace struct {
					Meter struct {
						Cost *float64 `json:"cost_usd"`
					} `json:"meter"`
				} `json:"trace"`
			}
			_ = json.Unmarshal(r.Detail, &d)
			if d.Trace.Meter.Cost != nil {
				c.Paid += *d.Trace.Meter.Cost
			}
			c.Note = "worker meter per answer; leaves out indexing and query embeddings"
		case "longctx":
			var d struct {
				Usage *usage `json:"usage"`
			}
			_ = json.Unmarshal(r.Detail, &d)
			if d.Usage == nil {
				continue
			}
			u := d.Usage
			if u.Cost != nil {
				c.Paid += *u.Cost
			}
			if u.Details.Cached > 0 {
				c.CachedAnswers++
			}
			if u.PromptTokens > c.PromptTokens {
				c.PromptTokens = u.PromptTokens
			}
			p := model.Tier(u.PromptTokens)
			write := p.CacheWrite
			if write == 0 {
				write = p.Prompt
			}
			c.Uncached += float64(u.PromptTokens)*p.Prompt + float64(u.CompletionTokens)*p.Completion
			c.WriteNeverRead += float64(u.PromptTokens)*write + float64(u.CompletionTokens)*p.Completion
		}
	}
	for _, name := range order {
		c := by[name]
		if n := float64(c.Answers + c.Failed); n > 0 {
			c.PaidPerQ = round(c.Paid/n, 5)
			c.UncachedPerQ = round(c.Uncached/n, 5)
			c.WriteNeverReadPer = round(c.WriteNeverRead/n, 5)
		}
		c.Paid, c.Uncached, c.WriteNeverRead = round(c.Paid, 4), round(c.Uncached, 4), round(c.WriteNeverRead, 4)
		rep.Corpora = append(rep.Corpora, *c)
	}
	sort.Slice(rep.Corpora, func(i, j int) bool { return rep.Corpora[i].Corpus < rep.Corpora[j].Corpus })
	return rep, nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: costs <run dir> [...]")
		os.Exit(2)
	}
	ctx := context.Background()
	fmt.Printf("%-34s %-14s %7s %10s %10s %12s %12s %14s\n", "run", "corpus", "answers", "paid", "per answer", "uncached", "per answer", "cache hits")
	for _, dir := range os.Args[1:] {
		rep, err := analyse(ctx, dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "costs: %s: %v\n", dir, err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, "costs.json"), append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "costs:", err)
			os.Exit(1)
		}
		for _, c := range rep.Corpora {
			uncached, perU, hits := "-", "-", "-"
			if rep.System == "longctx" {
				uncached, perU = fmt.Sprintf("$%.2f", c.Uncached), fmt.Sprintf("$%.4f", c.UncachedPerQ)
				hits = fmt.Sprintf("%d/%d", c.CachedAnswers, c.Answers+c.Failed)
			}
			fmt.Printf("%-34s %-14s %7d %10s %10s %12s %12s %14s\n", rep.Run, c.Corpus, c.Answers,
				fmt.Sprintf("$%.3f", c.Paid), fmt.Sprintf("$%.4f", c.PaidPerQ), uncached, perU, hits)
		}
	}
}
