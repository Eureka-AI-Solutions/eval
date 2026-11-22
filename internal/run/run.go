package run

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Record struct {
	RunID        string          `json:"run_id"`
	System       string          `json:"system"`
	Corpus       string          `json:"corpus"`
	QuestionID   string          `json:"question_id"`
	Repeat       int             `json:"repeat"`
	Question     string          `json:"question"`
	StartedAt    time.Time       `json:"started_at"`
	Answer       string          `json:"answer"`
	Error        string          `json:"error,omitempty"`
	FirstTokenMS int64           `json:"first_token_ms,omitempty"`
	TotalMS      int64           `json:"total_ms"`
	Detail       json.RawMessage `json:"detail,omitempty"`
}

func Key(corpus, questionID string, repeat int) string {
	return corpus + "/" + questionID + "/" + strconv.Itoa(repeat)
}

func (r Record) Key() string { return Key(r.Corpus, r.QuestionID, r.Repeat) }

type Input struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type Meta struct {
	RunID         string          `json:"run_id"`
	System        string          `json:"system"`
	Target        string          `json:"target"`
	StartedAt     time.Time       `json:"started_at"`
	HarnessCommit string          `json:"harness_commit"`
	HarnessDirty  bool            `json:"harness_dirty"`
	Questions     Input           `json:"questions"`
	Corpora       []Input         `json:"corpora"`
	Repeats       int             `json:"repeats"`
	Settings      json.RawMessage `json:"settings,omitempty"`
	Note          string          `json:"note,omitempty"`
}

func (m *Meta) sameInputs(o *Meta) error {
	a, _ := json.Marshal([]any{m.System, m.Target, m.Questions, m.Corpora, m.Settings})
	b, _ := json.Marshal([]any{o.System, o.Target, o.Questions, o.Corpora, o.Settings})
	if string(a) != string(b) {
		return errors.New("this run was started with a different system, target, questions, corpora or settings; use a new run directory")
	}
	return nil
}

type Log struct {
	dir  string
	Meta *Meta
	done map[string]bool
}

// Open starts a run in dir or resumes it; records already answered without error are skipped later
func Open(dir string, m *Meta) (*Log, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	metaPath := filepath.Join(dir, "meta.json")
	if b, err := os.ReadFile(metaPath); err == nil {
		old := &Meta{}
		if err := json.Unmarshal(b, old); err != nil {
			return nil, fmt.Errorf("%s: %w", metaPath, err)
		}
		if err := old.sameInputs(m); err != nil {
			return nil, err
		}
		// asking for more repeats extends the run
		if m.Repeats > old.Repeats {
			old.Repeats = m.Repeats
			if err := writeMeta(metaPath, old); err != nil {
				return nil, err
			}
		}
		m = old
	} else if errors.Is(err, os.ErrNotExist) {
		if err := writeMeta(metaPath, m); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	l := &Log{dir: dir, Meta: m, done: map[string]bool{}}
	f, err := os.Open(filepath.Join(dir, "records.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("records.jsonl line %d: %w", n, err)
		}
		if r.Error == "" {
			l.done[r.Key()] = true
		}
	}
	return l, sc.Err()
}

func writeMeta(path string, m *Meta) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func (l *Log) Done(key string) bool { return l.done[key] }

func ReadMeta(dir string) (*Meta, error) {
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, err
	}
	m := &Meta{}
	return m, json.Unmarshal(b, m)
}

func Latest(dir string) ([]Record, error) {
	f, err := os.Open(filepath.Join(dir, "records.jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var order []string
	byKey := map[string]Record{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("records.jsonl line %d: %w", n, err)
		}
		k := r.Key()
		prev, seen := byKey[k]
		if !seen {
			order = append(order, k)
		}
		if !seen || r.Error == "" || prev.Error != "" {
			byKey[k] = r
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	return out, nil
}

func (l *Log) Append(r Record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(l.dir, "records.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if r.Error == "" {
		l.done[r.Key()] = true
	}
	return nil
}

func HarnessCommit() (string, bool) {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown", true
	}
	status, err := exec.Command("git", "status", "--porcelain").Output()
	return strings.TrimSpace(string(out)), err != nil || len(strings.TrimSpace(string(status))) > 0
}
