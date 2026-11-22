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
	"sync"
	"syscall"

	"github.com/Eureka-AI-Solutions/eval/internal/dotenv"
	"github.com/Eureka-AI-Solutions/eval/internal/judge"
	"github.com/Eureka-AI-Solutions/eval/internal/questions"
	"github.com/Eureka-AI-Solutions/eval/internal/run"
	"github.com/Eureka-AI-Solutions/eval/internal/score"
)

const (
	defaultBaseURL = "https://api.groq.com/openai/v1"
	defaultModel   = "qwen/qwen3.6-27b"
	// the settings Eureka itself uses for this model as a judge: no visible reasoning
	defaultExtra = `{"reasoning_effort":"none","reasoning_format":"hidden"}`
)

func judgeConfig() (judge.Config, error) {
	cfg := judge.Config{
		BaseURL: os.Getenv("JUDGE_BASE_URL"),
		APIKey:  os.Getenv("JUDGE_API_KEY"),
		Model:   os.Getenv("JUDGE_MODEL"),
	}
	if cfg.APIKey == "" {
		return cfg, errors.New("set JUDGE_API_KEY (in .env) for the judge model")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Model == "" {
		cfg.Model = defaultModel
	}
	extra, set := os.LookupEnv("JUDGE_EXTRA")
	if !set && cfg.Model == defaultModel {
		extra = defaultExtra
	}
	if extra != "" {
		if err := json.Unmarshal([]byte(extra), &cfg.Extra); err != nil {
			return cfg, fmt.Errorf("JUDGE_EXTRA: %w", err)
		}
	}
	return cfg, nil
}

type loaded struct {
	meta    *run.Meta
	records []run.Record
	suite   *questions.Suite
	byID    map[string]questions.Question
}

func load(dir, qfile string) (*loaded, error) {
	meta, err := run.ReadMeta(dir)
	if err != nil {
		return nil, err
	}
	recs, err := run.Latest(dir)
	if err != nil {
		return nil, err
	}
	if qfile == "" {
		qfile = meta.Questions.Name
	}
	suite, err := questions.Load(qfile)
	if err != nil {
		return nil, err
	}
	if suite.SHA256 != meta.Questions.SHA256 {
		fmt.Fprintf(os.Stderr, "note: %s changed since the run; answers are scored against the current version\n", qfile)
	}
	byID := map[string]questions.Question{}
	for _, q := range suite.Questions {
		byID[q.ID] = q
	}
	for _, r := range recs {
		if _, ok := byID[r.QuestionID]; !ok {
			return nil, fmt.Errorf("question %s from the run is not in %s", r.QuestionID, qfile)
		}
	}
	return &loaded{meta, recs, suite, byID}, nil
}

func runScore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dir := fs.String("run", "", "run directory")
	qfile := fs.String("questions", "", "question suite; default the one the run used")
	workers := fs.Int("workers", 4, "parallel judge calls")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-run is required")
	}
	l, err := load(*dir, *qfile)
	if err != nil {
		return err
	}
	cfg, err := judgeConfig()
	if err != nil {
		return err
	}
	j := judge.New(cfg)
	cache, err := judge.OpenCache(filepath.Join(*dir, "judge-cache.jsonl"))
	if err != nil {
		return err
	}

	verdicts := make([]score.Verdict, len(l.records))
	type job struct {
		i  int
		cs judge.Case
	}
	var jobs []job
	cached := 0
	for i, r := range l.records {
		q := l.byID[r.QuestionID]
		v := score.Verdict{
			Key: r.Key(), RunID: l.meta.RunID, System: r.System, Corpus: r.Corpus, QuestionID: r.QuestionID,
			Repeat: r.Repeat, Stratum: q.Stratum(), FactsTotal: len(q.MustInclude),
			TraceAbstained: score.TraceAbstained(r.Detail), Scorer: score.Version, Questions: l.suite.SHA256,
		}
		if r.Error != "" || strings.TrimSpace(r.Answer) == "" {
			v.Label, v.Error = score.Failed, r.Error
			if v.Error == "" {
				v.Error = "empty answer"
			}
			verdicts[i] = v
			continue
		}
		cs := judge.Case{Question: q.Text, MustInclude: q.MustInclude, MustNotClaim: q.MustNotClaim, Answer: r.Answer}
		verdicts[i] = v
		if res, ok := cache.Get(judge.Key(cfg.Model, cs)); ok {
			apply(&verdicts[i], res, cfg.Model)
			cached++
			continue
		}
		jobs = append(jobs, job{i, cs})
	}
	fmt.Printf("%s: %d answers, %d judged before, %d to judge with %s\n", *dir, len(l.records), cached, len(jobs), cfg.Model)

	ch := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for range max(1, *workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for jb := range ch {
				res, usage, err := j.Judge(ctx, jb.cs)
				if err == nil {
					err = cache.Put(judge.Key(cfg.Model, jb.cs), cfg.Model, res, usage)
				}
				mu.Lock()
				v := &verdicts[jb.i]
				if err != nil {
					v.Label, v.Error, v.JudgeModel = score.JudgeError, err.Error(), cfg.Model
				} else {
					apply(v, res, cfg.Model)
				}
				done++
				fmt.Printf("  [%d/%d] %s %s r%d: %s\n", done, len(jobs), v.Corpus, v.QuestionID, v.Repeat, v.Label)
				mu.Unlock()
			}
		}()
	}
	for _, jb := range jobs {
		select {
		case ch <- jb:
		case <-ctx.Done():
		}
	}
	close(ch)
	wg.Wait()
	if ctx.Err() != nil {
		return errors.New("interrupted; judged answers are cached, rerun to finish")
	}

	if err := writeVerdicts(filepath.Join(*dir, "scores.jsonl"), verdicts); err != nil {
		return err
	}
	fmt.Println()
	score.Report(os.Stdout, verdicts)
	errs, disagree := 0, 0
	for _, v := range verdicts {
		if v.Label == score.JudgeError {
			errs++
		}
		if v.Judge != nil && v.TraceAbstained != nil && *v.TraceAbstained != v.Abstained {
			disagree++
		}
	}
	if disagree > 0 {
		fmt.Printf("\n%d answers where the judge and Eureka's own trace disagree on abstention; check them with show\n", disagree)
	}
	if errs > 0 {
		return fmt.Errorf("%d answers have no verdict (judge_error); they are not counted as wrong; rerun to retry", errs)
	}
	return nil
}

func apply(v *score.Verdict, res *judge.Result, model string) {
	v.Judge, v.JudgeModel, v.Abstained = res, model, res.Abstained
	v.Label, v.FactsCovered, v.Violations = score.Label(v.Stratum, res)
}

func writeVerdicts(path string, vs []score.Verdict) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, v := range vs {
		if err := enc.Encode(v); err != nil {
			f.Close()
			return err
		}
	}
	return f.Close()
}

func readVerdicts(path string) (map[string]score.Verdict, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]score.Verdict{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var v score.Verdict
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			return nil, err
		}
		out[v.Key] = v
	}
	return out, nil
}

func show(args []string) error {
	fs := flag.NewFlagSet("show", flag.ExitOnError)
	dir := fs.String("run", "", "run directory")
	qfile := fs.String("questions", "", "question suite; default the one the run used")
	only := fs.String("only", "", "comma-separated question ids")
	label := fs.String("label", "", "only answers with this label")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-run is required")
	}
	l, err := load(*dir, *qfile)
	if err != nil {
		return err
	}
	verdicts, err := readVerdicts(filepath.Join(*dir, "scores.jsonl"))
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, id := range strings.Split(*only, ",") {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	for _, r := range l.records {
		v, scored := verdicts[r.Key()]
		if len(want) > 0 && !want[r.QuestionID] || *label != "" && v.Label != *label {
			continue
		}
		q := l.byID[r.QuestionID]
		state := "not scored"
		if scored {
			state = v.Label
		}
		fmt.Printf("=== %s  %s r%d  [%s]\n", r.QuestionID, r.Corpus, r.Repeat, state)
		fmt.Printf("Q: %s\n", q.Text)
		fmt.Println("Expected:")
		for i, f := range q.MustInclude {
			mark := " "
			if scored && v.Judge != nil {
				mark = map[bool]string{true: "CORRECT", false: "INCORRECT"}[v.Judge.Facts[i].Covered]
			}
			fmt.Printf("  %s %d. %s\n", mark, i+1, f)
		}
		if len(q.MustNotClaim) > 0 {
			fmt.Println("Must not claim:")
			for i, c := range q.MustNotClaim {
				mark := " "
				if scored && v.Judge != nil && v.Judge.Forbidden[i].Asserted {
					mark = "!"
				}
				fmt.Printf("  %s %d. %s\n", mark, i+1, c)
			}
		}
		if r.Error != "" {
			fmt.Printf("Error: %s\n", r.Error)
		}
		fmt.Printf("Answer:\n%s\n", indent(r.Answer))
		if scored && v.Error != "" {
			fmt.Printf("Scoring error: %s\n", v.Error)
		}
		fmt.Println()
	}
	return nil
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ")
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: score run|show [flags]")
		os.Exit(2)
	}
	if err := dotenv.Load(".env"); err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "run":
		err = runScore(ctx, os.Args[2:])
	case "show":
		err = show(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
}
