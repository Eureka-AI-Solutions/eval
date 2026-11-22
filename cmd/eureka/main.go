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
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Eureka-AI-Solutions/eval/internal/corpus"
	"github.com/Eureka-AI-Solutions/eval/internal/eureka"
	"github.com/Eureka-AI-Solutions/eval/internal/questions"
	"github.com/Eureka-AI-Solutions/eval/internal/run"
)

// loadDotEnv reads KEY=VALUE lines from a gitignored .env; real environment variables win
func loadDotEnv(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s: line %q is not KEY=VALUE", path, line)
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return nil
}

func target() string {
	if u := os.Getenv("EUREKA_URL"); u != "" {
		return u
	}
	return "http://localhost:8080"
}

func client() (*eureka.Client, error) {
	email, pass := os.Getenv("EUREKA_EMAIL"), os.Getenv("EUREKA_PASSWORD")
	if email == "" || pass == "" {
		return nil, errors.New("set EUREKA_EMAIL and EUREKA_PASSWORD for the eval account")
	}
	return eureka.New(target(), email, pass), nil
}

func loadCorpus(dir string) (*corpus.Manifest, error) {
	probs, err := corpus.Verify(dir)
	if err != nil {
		return nil, err
	}
	if len(probs) > 0 {
		return nil, fmt.Errorf("%s does not match its manifest (%s); rebuild it with corpusgen", dir, probs[0])
	}
	return corpus.ReadManifest(filepath.Join(dir, "manifest.json"))
}

func byName(docs []eureka.Document) map[string][]eureka.Document {
	out := map[string][]eureka.Document{}
	for _, d := range docs {
		out[d.Name] = append(out[d.Name], d)
	}
	return out
}

// tally counts the corpus files by their status in the account; "missing" means not uploaded
func tally(ctx context.Context, c *eureka.Client, m *corpus.Manifest) (map[string][]string, error) {
	docs, err := c.Documents(ctx)
	if err != nil {
		return nil, err
	}
	names := byName(docs)
	out := map[string][]string{}
	for _, f := range m.Files {
		switch ds := names[f.Name]; len(ds) {
		case 0:
			out["missing"] = append(out["missing"], f.Name)
		case 1:
			out[ds[0].Status] = append(out[ds[0].Status], f.Name)
		default:
			return nil, fmt.Errorf("%s is uploaded %d times; delete the copies so names stay unique", f.Name, len(ds))
		}
	}
	return out, nil
}

func printTally(t map[string][]string) {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, len(t[k])))
	}
	fmt.Printf("  %s  %s\n", time.Now().Format("15:04:05"), strings.Join(parts, ", "))
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func upload(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("upload", flag.ExitOnError)
	dir := fs.String("corpus", "", "corpus directory to upload, normally the largest")
	waitFor := fs.Duration("wait", 6*time.Hour, "how long to wait for indexing")
	poll := fs.Duration("poll", 30*time.Second, "status poll interval")
	retry := fs.Bool("retry", false, "re-send files stuck in pending or failed for processing")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-corpus is required")
	}
	m, err := loadCorpus(*dir)
	if err != nil {
		return err
	}
	c, err := client()
	if err != nil {
		return err
	}
	t, err := tally(ctx, c, m)
	if err != nil {
		return err
	}
	todo := t["missing"]
	fmt.Printf("%s on %s: %d files, %d to upload\n", m.Corpus, target(), len(m.Files), len(todo))
	for i, name := range todo {
		body, err := os.ReadFile(filepath.Join(*dir, "docs", name))
		if err != nil {
			return err
		}
		if err := c.Upload(ctx, name, body); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if (i+1)%50 == 0 || i+1 == len(todo) {
			fmt.Printf("  uploaded %d/%d\n", i+1, len(todo))
		}
	}
	if stuck := append(append([]string{}, t["pending"]...), t["failed"]...); *retry && len(stuck) > 0 {
		docs, err := c.Documents(ctx)
		if err != nil {
			return err
		}
		names := byName(docs)
		fmt.Printf("  re-sending %d pending or failed files for processing\n", len(stuck))
		for _, name := range stuck {
			if err := c.Retry(ctx, names[name][0].ID); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	deadline := time.Now().Add(*waitFor)
	for {
		t, err := tally(ctx, c, m)
		if err != nil {
			return err
		}
		printTally(t)
		if len(t["ready"])+len(t["failed"]) == len(m.Files) {
			if n := len(t["failed"]); n > 0 {
				return fmt.Errorf("%d documents failed to process, e.g. %s", n, t["failed"][0])
			}
			fmt.Println("all documents ready")
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for indexing; run status to check later")
		}
		if err := sleep(ctx, *poll); err != nil {
			return err
		}
	}
}

func status(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dir := fs.String("corpus", "", "corpus directory")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-corpus is required")
	}
	m, err := corpus.ReadManifest(filepath.Join(*dir, "manifest.json"))
	if err != nil {
		return err
	}
	c, err := client()
	if err != nil {
		return err
	}
	t, err := tally(ctx, c, m)
	if err != nil {
		return err
	}
	fmt.Printf("%s on %s: %d files\n", m.Corpus, target(), len(m.Files))
	printTally(t)
	return nil
}

// documentIDs maps the corpus files to their ids in manifest order; every file must be ready
func documentIDs(ctx context.Context, c *eureka.Client, m *corpus.Manifest) ([]string, error) {
	docs, err := c.Documents(ctx)
	if err != nil {
		return nil, err
	}
	names := byName(docs)
	ids := make([]string, 0, len(m.Files))
	var notReady []string
	for _, f := range m.Files {
		ds := names[f.Name]
		if len(ds) != 1 || ds[0].Status != "ready" {
			notReady = append(notReady, f.Name)
			continue
		}
		ids = append(ids, ds[0].ID)
	}
	if len(notReady) > 0 {
		return nil, fmt.Errorf("%s: %d files are missing, duplicated or not ready (e.g. %s); run upload first",
			m.Corpus, len(notReady), notReady[0])
	}
	return ids, nil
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
	focus := fs.String("focus", "", "retrievalFocus; empty keeps the default")
	style := fs.String("style", "", "answerStyle; empty keeps the default")
	settings := fs.String("settings", "", `retrievalSettings JSON, e.g. {"topN":6}`)
	timeout := fs.Duration("timeout", 10*time.Minute, "limit per question")
	maxFail := fs.Int("max-failures", 5, "stop after this many failures in a row")
	note := fs.String("note", "", "free text stored in meta.json")
	dry := fs.Bool("dry-run", false, "print the plan without calling Eureka")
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
	s := eureka.Settings{RetrievalFocus: *focus, AnswerStyle: *style}
	if *settings != "" {
		if !json.Valid([]byte(*settings)) {
			return errors.New("-settings is not valid JSON")
		}
		s.RetrievalSettings = json.RawMessage(*settings)
	}
	var ms []*corpus.Manifest
	for _, d := range splitList(*corpora) {
		m, err := loadCorpus(d)
		if err != nil {
			return err
		}
		ms = append(ms, m)
	}

	total := len(ms) * len(qs) * *repeats
	fmt.Printf("run %s on %s: %d corpora x %d questions x %d repeats = %d answers\n",
		*dir, target(), len(ms), len(qs), *repeats, total)
	if *dry {
		for _, m := range ms {
			fmt.Printf("  %s: %d files, %d tokens\n", m.Corpus, len(m.Files), m.TotalTokens)
		}
		return nil
	}

	c, err := client()
	if err != nil {
		return err
	}
	ids := map[string][]string{}
	for _, m := range ms {
		if ids[m.Corpus], err = documentIDs(ctx, c, m); err != nil {
			return err
		}
	}
	commit, dirty := run.HarnessCommit()
	if dirty {
		fmt.Println("note: the harness has uncommitted changes; meta.json records that")
	}
	settingsJSON, _ := json.Marshal(s)
	meta := &run.Meta{
		RunID: filepath.Base(*dir), System: "eureka", Target: target(), StartedAt: time.Now().UTC(),
		HarnessCommit: commit, HarnessDirty: dirty,
		Questions: run.Input{Name: *qfile, SHA256: suite.SHA256},
		Repeats:   *repeats, Settings: settingsJSON, Note: *note,
	}
	for _, m := range ms {
		meta.Corpora = append(meta.Corpora, run.Input{Name: m.Corpus, SHA256: m.SHA256})
	}
	log, err := run.Open(*dir, meta)
	if err != nil {
		return err
	}

	n, answered, failed, skipped, streak := 0, 0, 0, 0, 0
	for _, m := range ms {
		for rep := 1; rep <= *repeats; rep++ {
			for _, q := range qs {
				n++
				if log.Done(run.Key(m.Corpus, q.ID, rep)) {
					skipped++
					continue
				}
				rec, err := askOne(ctx, c, *timeout, q, m.Corpus, rep, ids[m.Corpus], s)
				if ctx.Err() != nil {
					return fmt.Errorf("interrupted after %d answers; rerun the same command to resume", answered)
				}
				rec.RunID = log.Meta.RunID
				if err := log.Append(rec); err != nil {
					return err
				}
				state := "ok"
				if err != nil {
					state = "FAILED: " + err.Error()
					failed++
					streak++
				} else {
					answered++
					streak = 0
				}
				fmt.Printf("[%d/%d] %s %s r%d %.1fs %s\n", n, total, m.Corpus, q.ID, rep, float64(rec.TotalMS)/1000, state)
				if streak >= *maxFail {
					return fmt.Errorf("%d failures in a row; stopping", streak)
				}
			}
		}
	}
	fmt.Printf("done: %d answered, %d failed, %d already in the run\n", answered, failed, skipped)
	return nil
}

func askOne(ctx context.Context, c *eureka.Client, timeout time.Duration, q questions.Question,
	corpusName string, rep int, ids []string, s eureka.Settings) (run.Record, error) {
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	rec := run.Record{
		System: "eureka", Corpus: corpusName, QuestionID: q.ID, Repeat: rep,
		Question: q.Text, StartedAt: started.UTC(),
	}
	a, err := c.Ask(qctx, q.Text, ids, s)
	if a != nil {
		rec.Answer, rec.FirstTokenMS, rec.TotalMS = a.Text, a.FirstTokenMS, a.TotalMS
		if a.Streamed == a.Text {
			a.Streamed = ""
		}
		rec.Detail, _ = json.Marshal(struct {
			*eureka.Answer
			Documents int             `json:"documents"`
			Settings  eureka.Settings `json:"settings"`
		}{a, len(ids), s})
	}
	if rec.TotalMS == 0 {
		rec.TotalMS = time.Since(started).Milliseconds()
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec, err
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: eureka upload|status|ask [flags]")
		os.Exit(2)
	}
	if err := loadDotEnv(".env"); err != nil {
		fmt.Fprintln(os.Stderr, "eureka:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "upload":
		err = upload(ctx, os.Args[2:])
	case "status":
		err = status(ctx, os.Args[2:])
	case "ask":
		err = ask(ctx, os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "eureka:", err)
		os.Exit(1)
	}
}
