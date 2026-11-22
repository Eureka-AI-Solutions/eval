package corpus

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

type Protected struct {
	Names  []Term
	Topics []Term
}

type Term struct {
	Text string
	re   *regexp.Regexp
}

// a term matches as a whole word, any case; a trailing "-" makes it a prefix ("ADR-" matches "ADR-007")
func newTerm(t string) Term {
	pat := `(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(t)
	if !strings.HasSuffix(t, "-") {
		pat += `($|[^\p{L}\p{N}])`
	}
	return Term{Text: t, re: regexp.MustCompile(pat)}
}

func (t Term) In(s string) bool { return t.re.MatchString(s) }

func LoadProtected(path string) (*Protected, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	p := &Protected{}
	var section *[]Term
	sc := bufio.NewScanner(f)
	for ln := 1; sc.Scan(); ln++ {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "":
		case line == "[names]":
			section = &p.Names
		case line == "[topics]":
			section = &p.Topics
		case section == nil:
			return nil, fmt.Errorf("%s:%d: term outside [names] or [topics]", path, ln)
		default:
			*section = append(*section, newTerm(line))
		}
	}
	return p, sc.Err()
}

func (p *Protected) Find(s string) []string {
	var hits []string
	for _, t := range append(append([]Term{}, p.Names...), p.Topics...) {
		if t.In(s) {
			hits = append(hits, t.Text)
		}
	}
	return hits
}

func (p *Protected) MissingNames(core string) []string {
	var miss []string
	for _, t := range p.Names {
		if !t.In(core) {
			miss = append(miss, t.Text)
		}
	}
	return miss
}

func vocabularyNames() []string {
	var out []string
	out = append(out, people...)
	out = append(out, teams...)
	out = append(out, services...)
	out = append(out, vendors...)
	out = append(out, customers...)
	out = append(out, sites...)
	out = append(out, projectNames...)
	return out
}
