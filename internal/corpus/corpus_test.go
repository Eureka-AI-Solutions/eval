package corpus

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	coreDir   = "../../data/meridian/core"
	protected = "../../data/meridian/protected.txt"
)

func build(t *testing.T, sizes ...int) (string, []*Manifest) {
	t.Helper()
	out := t.TempDir()
	ms, err := Build(Config{Name: "meridian", CoreDir: coreDir, Protected: protected, Seed: 7, Sizes: sizes, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	return out, ms
}

func TestSameSeedSameCorpus(t *testing.T) {
	_, a := build(t, 20000, 60000)
	_, b := build(t, 20000, 60000)
	for i := range a {
		if a[i].SHA256 != b[i].SHA256 {
			t.Fatalf("%s: two builds with one seed differ", a[i].Corpus)
		}
	}
}

func TestDifferentSeedDifferentFiller(t *testing.T) {
	_, a := build(t, 30000)
	out := t.TempDir()
	b, err := Build(Config{Name: "meridian", CoreDir: coreDir, Protected: protected, Seed: 8, Sizes: []int{30000}, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if a[0].SHA256 == b[0].SHA256 {
		t.Fatal("seeds 7 and 8 gave the same corpus")
	}
}

func TestLargerCorpusContainsSmaller(t *testing.T) {
	_, ms := build(t, 20000, 60000, 120000)
	for i := 0; i+1 < len(ms); i++ {
		big := map[string]string{}
		for _, f := range ms[i+1].Files {
			big[f.Name] = f.SHA256
		}
		for _, f := range ms[i].Files {
			if big[f.Name] != f.SHA256 {
				t.Fatalf("%s from %s is missing or different in %s", f.Name, ms[i].Corpus, ms[i+1].Corpus)
			}
		}
	}
}

func TestAnswerDocumentsCopiedUnchanged(t *testing.T) {
	_, ms := build(t, 40000)
	src, _ := filepath.Glob(filepath.Join(coreDir, "*.md"))
	want := map[string]string{}
	for _, p := range src {
		b, _ := os.ReadFile(p)
		want[filepath.Base(p)] = sha(string(b))
	}
	got := 0
	for _, f := range ms[0].Files {
		if f.Role != "core" {
			continue
		}
		got++
		if want[f.Name] != f.SHA256 {
			t.Fatalf("%s changed on the way into the corpus", f.Name)
		}
	}
	if got != len(want) {
		t.Fatalf("%d answer documents in the corpus, %d in %s", got, len(want), coreDir)
	}
}

func TestSizeReachedWithNoSpareFiller(t *testing.T) {
	_, ms := build(t, 25000, 80000)
	for _, m := range ms {
		if m.TotalTokens < m.TargetTokens {
			t.Fatalf("%s: %d tokens, below the %d target", m.Corpus, m.TotalTokens, m.TargetTokens)
		}
		// dropping the last filler document added must take it below the target
		last := 0
		for _, f := range m.Files {
			if f.Role == "filler" {
				last = f.Tokens
			}
		}
		if last > 0 && m.TotalTokens-maxFiller(m) >= m.TargetTokens {
			t.Fatalf("%s overshoots the target by more than one document", m.Corpus)
		}
	}
}

func maxFiller(m *Manifest) int {
	max := 0
	for _, f := range m.Files {
		if f.Role == "filler" && f.Tokens > max {
			max = f.Tokens
		}
	}
	return max
}

func TestNoFillerContainsProtectedTerm(t *testing.T) {
	dir, ms := build(t, 150000)
	p, err := LoadProtected(protected)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range ms[0].Files {
		if f.Role != "filler" {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, ms[0].Corpus, "docs", f.Name))
		if hits := p.Find(f.Name + "\n" + string(b)); len(hits) > 0 {
			t.Fatalf("%s contains %v", f.Name, hits)
		}
	}
}

func TestFillerNamesNeverInAnswerDocuments(t *testing.T) {
	core, err := loadCore(coreDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vocabularyNames() {
		for _, f := range core {
			if newTerm(v).In(f.Body) {
				t.Errorf("filler name %q occurs in %s", v, f.Name)
			}
		}
	}
}

func TestVerifyCatchesTampering(t *testing.T) {
	dir, ms := build(t, 20000)
	cdir := filepath.Join(dir, ms[0].Corpus)
	if probs, err := Verify(cdir); err != nil || len(probs) > 0 {
		t.Fatalf("fresh corpus failed verification: %v %v", probs, err)
	}
	victim := filepath.Join(cdir, "docs", ms[0].Files[0].Name)
	b, _ := os.ReadFile(victim)
	os.WriteFile(victim, append(b, []byte("\nedited\n")...), 0o644)
	probs, err := Verify(cdir)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) == 0 {
		t.Fatal("an edited file passed verification")
	}
}
