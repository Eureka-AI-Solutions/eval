package corpus

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Eureka-AI-Solutions/eval/internal/tokens"
)

const Generator = "corpusgen/1"

type Config struct {
	Name        string // corpus family, e.g. "meridian"
	CoreDir     string // the answer documents, copied unchanged
	Protected   string // path to protected.txt
	Seed        uint64
	Sizes       []int  // target sizes in tokens
	OutDir      string // corpora are written to OutDir/<name>-<size>
	MaxAttempts int    // drafts tried per filler document before giving up
}

type file struct {
	Name, Role, Kind, Body string
	Tokens                 int
	SHA                    string
	Rejected               int
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func SizeLabel(n int) string {
	if n >= 1_000_000 && n%1_000_000 == 0 {
		return fmt.Sprintf("%dm", n/1_000_000)
	}
	if n%1000 == 0 {
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

func loadCore(dir string) ([]file, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no .md files in %s", dir)
	}
	sort.Strings(paths)
	var out []file
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		n, err := tokens.Count(string(b))
		if err != nil {
			return nil, err
		}
		out = append(out, file{Name: filepath.Base(p), Role: "core", Body: string(b), Tokens: n, SHA: sha(string(b))})
	}
	return out, nil
}

// returns document i of the endless filler stream; it depends only on (seed, i)
func filler(seed uint64, i int, prot *Protected, maxAttempts int) (file, error) {
	for a := 0; a < maxAttempts; a++ {
		r := NewRand(DocSeed(seed, i, a))
		k := kinds[r.IntN(len(kinds))]
		d := k.gen(r, i)
		if len(prot.Find(d.Name+"\n"+d.Body)) > 0 {
			continue
		}
		n, err := tokens.Count(d.Body)
		if err != nil {
			return file{}, err
		}
		return file{Name: d.Name, Role: "filler", Kind: d.Kind, Body: d.Body, Tokens: n, SHA: sha(d.Body), Rejected: a}, nil
	}
	return file{}, fmt.Errorf("filler document %d: every one of %d drafts hit a protected term", i, maxAttempts)
}

// place puts the answer documents at evenly spread depths among the filler
func place(core, fill []file) []file {
	total := 0
	for _, f := range core {
		total += f.Tokens
	}
	for _, f := range fill {
		total += f.Tokens
	}
	order := make([]file, 0, len(core)+len(fill))
	pos, j := 0, 0
	for _, f := range fill {
		for j < len(core) && float64(pos) >= (float64(j)+0.5)/float64(len(core))*float64(total)-float64(core[j].Tokens)/2 {
			order = append(order, core[j])
			pos += core[j].Tokens
			j++
		}
		order = append(order, f)
		pos += f.Tokens
	}
	return append(order, core[j:]...)
}

func Build(cfg Config) ([]*Manifest, error) {
	if cfg.MaxAttempts == 0 {
		cfg.MaxAttempts = 20
	}
	core, err := loadCore(cfg.CoreDir)
	if err != nil {
		return nil, err
	}
	prot, err := LoadProtected(cfg.Protected)
	if err != nil {
		return nil, err
	}
	var all strings.Builder
	for _, f := range core {
		all.WriteString(f.Body + "\n")
	}
	if miss := prot.MissingNames(all.String()); len(miss) > 0 {
		return nil, fmt.Errorf("[names] terms not found in the answer documents (typo?): %s", strings.Join(miss, ", "))
	}
	for _, v := range vocabularyNames() {
		if newTerm(v).In(all.String()) {
			return nil, fmt.Errorf("filler vocabulary name %q also occurs in the answer documents", v)
		}
	}
	coreTokens := 0
	names := map[string]bool{}
	for _, f := range core {
		coreTokens += f.Tokens
		names[f.Name] = true
	}

	// the answer documents get one seeded order, shared by every size
	ordered := append([]file(nil), core...)
	Shuffle(NewRand(cfg.Seed^0xA5A5A5A5A5A5A5A5), ordered)

	sizes := append([]int(nil), cfg.Sizes...)
	sort.Ints(sizes)
	var stream []file
	var out []*Manifest
	for _, target := range sizes {
		have := coreTokens
		k := 0
		for ; have < target; k++ {
			if k == len(stream) {
				f, err := filler(cfg.Seed, k+1, prot, cfg.MaxAttempts)
				if err != nil {
					return nil, err
				}
				if names[f.Name] {
					return nil, fmt.Errorf("filler name %s collides with another document", f.Name)
				}
				names[f.Name] = true
				stream = append(stream, f)
			}
			have += stream[k].Tokens
		}
		docs := place(ordered, stream[:k])
		m := newManifest(cfg, target, docs)
		if err := write(filepath.Join(cfg.OutDir, cfg.Name+"-"+SizeLabel(target)), docs, m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func newManifest(cfg Config, target int, docs []file) *Manifest {
	m := &Manifest{
		Corpus: cfg.Name + "-" + SizeLabel(target), Generator: Generator, Seed: cfg.Seed,
		Tokenizer: tokens.Encoding, TargetTokens: target, FillerByKind: map[string]int{},
	}
	for _, d := range docs {
		m.TotalTokens += d.Tokens
	}
	pos := 0
	for i, d := range docs {
		m.Files = append(m.Files, FileEntry{
			Order: i + 1, Name: d.Name, Role: d.Role, Kind: d.Kind, Tokens: d.Tokens,
			StartToken: pos, Depth: math.Round(float64(pos)/float64(m.TotalTokens)*10000) / 10000, SHA256: d.SHA,
		})
		pos += d.Tokens
		if d.Role == "core" {
			m.CoreDocs++
			m.CoreTokens += d.Tokens
		} else {
			m.FillerDocs++
			m.FillerTokens += d.Tokens
			m.FillerByKind[d.Kind]++
			m.RejectedDrafts += d.Rejected
		}
	}
	m.SHA256 = m.computeSHA()
	return m
}

func write(dir string, docs []file, m *Manifest) error {
	docsDir := filepath.Join(dir, "docs")
	if err := os.RemoveAll(docsDir); err != nil {
		return err
	}
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		return err
	}
	for _, d := range docs {
		if err := os.WriteFile(filepath.Join(docsDir, d.Name), []byte(d.Body), 0o644); err != nil {
			return err
		}
	}
	return m.Write(filepath.Join(dir, "manifest.json"))
}
