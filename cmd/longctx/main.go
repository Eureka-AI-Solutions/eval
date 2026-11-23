package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Eureka-AI-Solutions/eval/internal/corpus"
	"github.com/Eureka-AI-Solutions/eval/internal/dotenv"
	"github.com/Eureka-AI-Solutions/eval/internal/longctx"
	"github.com/Eureka-AI-Solutions/eval/internal/questions"
	"github.com/Eureka-AI-Solutions/eval/internal/run"
)

// Claude counted 1.62 tokens per o200k token on this corpus; the margin keeps a corpus that would not fit from being sent
const tokenRatio = 1.7

type loadedCorpus struct {
	m       *corpus.Manifest
	context string
}

func loadCorpus(dir string) (*loadedCorpus, error) {
	probs, err := corpus.Verify(dir)
	if err != nil {
		return nil, err
	}
	if len(probs) > 0 {
		return nil, fmt.Errorf("%s does not match its manifest (%s); rebuild it with corpusgen", dir, probs[0])
	}
	m, err := corpus.ReadManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	docs := make([]longctx.Doc, 0, len(m.Files))
	for _, f := range m.Files {
		b, err := os.ReadFile(filepath.Join(dir, "docs", f.Name))
		if err != nil {
			return nil, err
		}
		docs = append(docs, longctx.Doc{Name: f.Name, Text: string(b)})
	}
	return &loadedCorpus{m: m, context: longctx.Context(docs)}, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func ask(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ask", flag.ExitOnError)
	dir := fs.String("run", "", "run directory; an existing one is resumed")
	corpora := fs.String("corpus", "", "comma-separated corpus directories")
	qfile := fs.String("questions", "data/questions/meridian-suite-v1.yaml", "question suite")
	core := fs.String("core", "data/meridian/core", "answer documents the suite is checked against")
	only := fs.String("only", "", "comma-separated question ids; default all")
	repeats := fs.Int("repeats", 1, "times each question is asked")
	model := fs.String("model", "anthropic/claude-haiku-5.5", "OpenRouter model id")
	temperature := fs.Float64("temperature", 0.3, "sampling temperature; 0.3 is what Eureka's generation preset sends")
	maxTokens := fs.Int("max-tokens", 8192, "output limit; 8192 is what Eureka's generation preset sends")
	providers := fs.String("providers", "auto", "preferred upstream providers, comma-separated; auto pins anthropic/* to Anthropic so the prompt cache stays warm, others are routed by OpenRouter")
	estOutput := fs.Int("est-output", 400, "output tokens per answer assumed by the cost estimate; reasoning models write far more")
	timeout := fs.Duration("timeout", 10*time.Minute, "limit per question")
	maxFail := fs.Int("max-failures", 5, "stop after this many failures in a row")
	note := fs.String("note", "", "free text stored in meta.json")
	dry := fs.Bool("dry-run", false, "print the plan and the estimated cost without asking")
	allowUncached := fs.Bool("allow-uncached", false, "keep going when the provider serves nothing from the prompt cache")
	fs.Parse(args)
	if *dir == "" || *corpora == "" {
		return errors.New("-run and -corpus are required")
	}

	suite, err := questions.Load(*qfile)
	if err != nil {
		return err
	}
	text, err := questions.CorpusText(*core)
	if err != nil {
		return err
	}
	if probs := suite.Check(text); len(probs) > 0 {
		return fmt.Errorf("question suite has %d problems, e.g. %s; run questions check", len(probs), probs[0])
	}
	qs, err := suite.Select(splitList(*only))
	if err != nil {
		return err
	}
	base := os.Getenv("OPENROUTER_BASE_URL")
	if base == "" {
		base = "https://openrouter.ai/api/v1"
	}
	info, err := longctx.LookupModel(ctx, base, *model)
	if err != nil {
		return err
	}

	var cs []*loadedCorpus
	for _, d := range splitList(*corpora) {
		c, err := loadCorpus(d)
		if err != nil {
			return err
		}
		est := int(float64(c.m.TotalTokens)*tokenRatio) + 2000
		if est > info.ContextLength {
			return fmt.Errorf("%s does not fit %s: about %d tokens against a %d-token context; leave it out of this run",
				c.m.Corpus, *model, est, info.ContextLength)
		}
		cs = append(cs, c)
	}

	total := len(cs) * len(qs) * *repeats
	fmt.Printf("run %s with %s: %d corpora x %d questions x %d repeats = %d answers\n", *dir, *model, len(cs), len(qs), *repeats, total)
	sum := 0.0
	for _, c := range cs {
		est := int(float64(c.m.TotalTokens) * tokenRatio)
		p := info.Tier(est)
		n := float64(len(qs) * *repeats)
		// one cache write, cache reads after it
		write, read := p.CacheWrite, p.CacheRead
		if write == 0 {
			write = p.Prompt
		}
		if read == 0 {
			read = p.Prompt
		}
		out := float64(*estOutput)
		cost := float64(est)*write + (n-1)*float64(est)*read + n*out*p.Completion
		sum += cost
		fmt.Printf("  %s: %d files, %d o200k tokens (about %d for %s), estimated $%.2f with caching, $%.2f without\n",
			c.m.Corpus, len(c.m.Files), c.m.TotalTokens, est, *model, cost, n*float64(est)*p.Prompt+n*out*p.Completion)
	}
	fmt.Printf("  estimated total $%.2f\n", sum)
	if *dry {
		return nil
	}

	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		return errors.New("set OPENROUTER_API_KEY (in .env)")
	}
	pinned := splitList(*providers)
	if *providers == "auto" {
		pinned = nil
		if strings.HasPrefix(*model, "anthropic/") {
			pinned = []string{"anthropic"}
		}
	}
	cfg := longctx.Config{BaseURL: base, APIKey: key, Model: *model, Temperature: *temperature, MaxTokens: *maxTokens, Providers: pinned}
	client := longctx.New(cfg)

	commit, dirty := run.HarnessCommit()
	if dirty {
		fmt.Println("note: the harness has uncommitted changes; meta.json records that")
	}
	settings, _ := json.Marshal(map[string]any{
		"model": *model, "temperature": *temperature, "max_tokens": *maxTokens,
		"providers": cfg.Providers, "prompt": longctx.PromptVersion,
	})
	meta := &run.Meta{
		RunID: filepath.Base(*dir), System: "longctx", Target: *model, StartedAt: time.Now().UTC(),
		HarnessCommit: commit, HarnessDirty: dirty,
		Questions: run.Input{Name: *qfile, SHA256: suite.SHA256},
		Repeats:   *repeats, Settings: settings, Note: *note,
	}
	for _, c := range cs {
		meta.Corpora = append(meta.Corpora, run.Input{Name: c.m.Corpus, SHA256: c.m.SHA256})
	}
	log, err := run.Open(*dir, meta)
	if err != nil {
		return err
	}

	n, answered, failed, skipped, streak := 0, 0, 0, 0, 0
	for _, c := range cs {
		// answers after the first one should read the corpus from the cache
		asked, cachedHits := 0, 0
		for rep := 1; rep <= *repeats; rep++ {
			for _, q := range qs {
				n++
				if log.Done(run.Key(c.m.Corpus, q.ID, rep)) {
					skipped++
					continue
				}
				rec, err := askOne(ctx, client, *timeout, q, c, rep, *model)
				if ctx.Err() != nil {
					return fmt.Errorf("interrupted after %d answers; rerun the same command to resume", answered)
				}
				rec.RunID = log.Meta.RunID
				if err := log.Append(rec); err != nil {
					return err
				}
				state := "ok"
				if err != nil {
					state, failed, streak = "FAILED: "+err.Error(), failed+1, streak+1
				} else {
					answered, streak = answered+1, 0
				}
				fmt.Printf("[%d/%d] %s %s r%d %.1fs %s\n", n, total, c.m.Corpus, q.ID, rep, float64(rec.TotalMS)/1000, state)
				if streak >= *maxFail {
					return fmt.Errorf("%d failures in a row; stopping", streak)
				}
				if err == nil {
					asked++
					if cachedTokens(rec.Detail) > 0 {
						cachedHits++
					}
					if !*allowUncached && asked >= 4 && cachedHits == 0 {
						return fmt.Errorf("%s: none of the first %d answers was served from the prompt cache, so each question pays the full price; "+
							"stopping (rerun with -allow-uncached to accept that)", c.m.Corpus, asked)
					}
				}
			}
		}
	}
	fmt.Printf("done: %d answered, %d failed, %d already in the run\n", answered, failed, skipped)
	return nil
}

func cachedTokens(detail json.RawMessage) int {
	var d struct {
		Usage struct {
			Details struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(detail, &d)
	return d.Usage.Details.Cached
}

func askOne(ctx context.Context, client *longctx.Client, timeout time.Duration, q questions.Question,
	c *loadedCorpus, rep int, model string) (run.Record, error) {
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	rec := run.Record{
		System: "longctx:" + model, Corpus: c.m.Corpus, QuestionID: q.ID, Repeat: rep,
		Question: q.Text, StartedAt: started.UTC(),
	}
	a, err := client.Ask(qctx, c.context, q.Text)
	if a != nil {
		rec.Answer, rec.FirstTokenMS, rec.TotalMS = a.Text, a.FirstTokenMS, a.TotalMS
		rec.Detail, _ = json.Marshal(struct {
			*longctx.Answer
			Model     string `json:"model"`
			Documents int    `json:"documents"`
			Tokens    int    `json:"corpus_tokens_o200k"`
		}{a, model, len(c.m.Files), c.m.TotalTokens})
	}
	if rec.TotalMS == 0 {
		rec.TotalMS = time.Since(started).Milliseconds()
	}
	if err == nil && strings.TrimSpace(rec.Answer) == "" {
		err = errors.New("empty answer")
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec, err
}

func main() {
	if len(os.Args) < 2 || os.Args[1] != "ask" {
		fmt.Fprintln(os.Stderr, "usage: longctx ask [flags]")
		os.Exit(2)
	}
	if err := dotenv.Load(".env"); err != nil {
		fmt.Fprintln(os.Stderr, "longctx:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := ask(ctx, os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "longctx:", err)
		os.Exit(1)
	}
}
