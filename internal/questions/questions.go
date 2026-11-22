package questions

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Suite struct {
	Document  map[string]any `yaml:"document"`
	Questions []Question     `yaml:"questions"`
	SHA256    string         `yaml:"-"`
}

type Question struct {
	ID            string   `yaml:"id"`
	Text          string   `yaml:"question"`
	EvidenceTerms []string `yaml:"evidence_terms"`
	ExpectsRoute  string   `yaml:"expects_route"`
	MustInclude   []string `yaml:"must_include"`
	MustNotClaim  []string `yaml:"must_not_claim"`
	Ordered       bool     `yaml:"ordered"`
	Notes         string   `yaml:"notes"`
}

func (q Question) Stratum() string { return q.ID[:1] }

var (
	idPattern = regexp.MustCompile(`^[a-g][0-9]+_[a-z0-9_]+$`)
	routes    = map[string]bool{"factual": true, "multi_hop": true, "summarization": true}
)

func Load(path string) (*Suite, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	s := &Suite{}
	if err := dec.Decode(s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	h := sha256.Sum256(b)
	s.SHA256 = hex.EncodeToString(h[:])
	return s, nil
}

func CorpusText(dir string) (string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("no .md files in %s", dir)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func normalize(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func (s *Suite) Check(corpus string) []string {
	text := normalize(corpus)
	var probs []string
	seen := map[string]bool{}
	for i, q := range s.Questions {
		where := q.ID
		if where == "" {
			where = fmt.Sprintf("question %d", i+1)
		}
		add := func(format string, args ...any) { probs = append(probs, where+": "+fmt.Sprintf(format, args...)) }
		if !idPattern.MatchString(q.ID) {
			add("id must look like a1_short_name, with a stratum letter a to g")
			continue
		}
		if seen[q.ID] {
			add("duplicate id")
		}
		seen[q.ID] = true
		if strings.TrimSpace(q.Text) == "" {
			add("empty question")
		}
		if len(q.MustInclude) == 0 {
			add("no must_include")
		}
		if len(q.EvidenceTerms) == 0 {
			add("no evidence_terms")
		}
		if q.ExpectsRoute != "" && !routes[q.ExpectsRoute] {
			add("unknown expects_route %q", q.ExpectsRoute)
		}
		if q.Stratum() == "e" {
			continue
		}
		for _, t := range q.EvidenceTerms {
			if !strings.Contains(text, normalize(t)) {
				add("evidence term %q is not in the answer documents", t)
			}
		}
	}
	return probs
}

func (s *Suite) Select(ids []string) ([]Question, error) {
	if len(ids) == 0 {
		return s.Questions, nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []Question
	for _, q := range s.Questions {
		if want[q.ID] {
			out = append(out, q)
			delete(want, q.ID)
		}
	}
	if len(want) > 0 {
		var missing []string
		for id := range want {
			missing = append(missing, id)
		}
		sort.Strings(missing)
		return nil, fmt.Errorf("unknown question ids: %s", strings.Join(missing, ", "))
	}
	return out, nil
}
