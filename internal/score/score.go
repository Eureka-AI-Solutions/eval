package score

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/Eureka-AI-Solutions/eval/internal/judge"
)

// Version changes whenever the labelling rules change
const Version = "score/1"

const (
	Correct    = "correct"
	Partial    = "partial"
	Incorrect  = "incorrect"
	Abstained  = "abstained"
	Failed     = "failed"
	JudgeError = "judge_error"
)

type Verdict struct {
	Key            string        `json:"key"`
	RunID          string        `json:"run_id"`
	System         string        `json:"system"`
	Corpus         string        `json:"corpus"`
	QuestionID     string        `json:"question_id"`
	Repeat         int           `json:"repeat"`
	Stratum        string        `json:"stratum"`
	Label          string        `json:"label"`
	Abstained      bool          `json:"abstained"`
	FactsCovered   int           `json:"facts_covered"`
	FactsTotal     int           `json:"facts_total"`
	Violations     int           `json:"violations"`
	TraceAbstained *bool         `json:"trace_abstained,omitempty"`
	Judge          *judge.Result `json:"judge,omitempty"`
	JudgeModel     string        `json:"judge_model,omitempty"`
	Scorer         string        `json:"scorer"`
	Questions      string        `json:"questions_sha256"`
	Error          string        `json:"error,omitempty"`
}

func Label(stratum string, r *judge.Result) (label string, covered, violations int) {
	for _, f := range r.Facts {
		if f.Covered {
			covered++
		}
	}
	for _, c := range r.Forbidden {
		if c.Asserted {
			violations++
		}
	}
	all := covered == len(r.Facts)
	switch {
	case violations > 0:
		return Incorrect, covered, violations
	case stratum == "e":
		if r.Abstained || all {
			return Correct, covered, violations
		}
		return Incorrect, covered, violations
	case all:
		return Correct, covered, violations
	case r.Abstained:
		return Abstained, covered, violations
	case covered > 0:
		return Partial, covered, violations
	default:
		return Incorrect, covered, violations
	}
}

func TraceAbstained(detail json.RawMessage) *bool {
	var d struct {
		Trace struct {
			Abstained *bool `json:"abstained"`
		} `json:"trace"`
	}
	if json.Unmarshal(detail, &d) != nil {
		return nil
	}
	return d.Trace.Abstained
}

type Tally struct {
	N, Correct, Partial, Incorrect, Abstained, Failed, JudgeErrors int
	// every answer the judge saw decline, including the correct refusals in stratum e
	Declined                 int
	FactsCovered, FactsTotal int
}

func (t *Tally) Add(v Verdict) {
	t.N++
	switch v.Label {
	case Correct:
		t.Correct++
	case Partial:
		t.Partial++
	case Incorrect:
		t.Incorrect++
	case Abstained:
		t.Abstained++
	case Failed:
		t.Failed++
	case JudgeError:
		t.JudgeErrors++
	}
	if v.Judge != nil && v.Abstained {
		t.Declined++
	}
	if v.Stratum != "e" && v.Judge != nil {
		t.FactsCovered += v.FactsCovered
		t.FactsTotal += v.FactsTotal
	}
}

func (t Tally) Scored() int { return t.N - t.Failed - t.JudgeErrors }

func pct(a, b int) string {
	if b == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(a)/float64(b))
}

func Report(w io.Writer, vs []Verdict) {
	type group struct{ corpus, stratum string }
	tallies := map[group]*Tally{}
	var corpora []string
	for _, v := range vs {
		for _, g := range []group{{v.Corpus, "all"}, {v.Corpus, v.Stratum}} {
			t, ok := tallies[g]
			if !ok {
				t = &Tally{}
				tallies[g] = t
				if g.stratum == "all" {
					corpora = append(corpora, g.corpus)
				}
			}
			t.Add(v)
		}
	}
	fmt.Fprintf(w, "%-16s %-7s %4s %8s %8s %10s %10s %7s %9s %9s %12s\n",
		"corpus", "stratum", "n", "correct", "partial", "incorrect", "abstained", "failed", "accuracy", "answered", "fact recall")
	for _, c := range corpora {
		strata := []string{"all"}
		for g := range tallies {
			if g.corpus == c && g.stratum != "all" {
				strata = append(strata, g.stratum)
			}
		}
		sort.Strings(strata[1:])
		for _, s := range strata {
			t := tallies[group{c, s}]
			answered := t.Scored() - t.Declined
			fmt.Fprintf(w, "%-16s %-7s %4d %8d %8d %10d %10d %7d %9s %9s %12s\n",
				c, s, t.N, t.Correct, t.Partial, t.Incorrect, t.Abstained, t.Failed+t.JudgeErrors,
				pct(t.Correct, t.Scored()), pct(answered, t.Scored()), pct(t.FactsCovered, t.FactsTotal))
		}
	}
}
