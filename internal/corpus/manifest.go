package corpus

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/Eureka-AI-Solutions/eval/internal/tokens"
)

// Manifest describes one built corpus
type Manifest struct {
	Corpus         string         `json:"corpus"`
	Generator      string         `json:"generator"`
	Seed           uint64         `json:"seed"`
	Tokenizer      string         `json:"tokenizer"`
	TargetTokens   int            `json:"target_tokens"`
	TotalTokens    int            `json:"total_tokens"`
	CoreTokens     int            `json:"core_tokens"`
	FillerTokens   int            `json:"filler_tokens"`
	CoreDocs       int            `json:"core_docs"`
	FillerDocs     int            `json:"filler_docs"`
	FillerByKind   map[string]int `json:"filler_by_kind"`
	RejectedDrafts int            `json:"rejected_drafts"`
	SHA256         string         `json:"corpus_sha256"`
	Files          []FileEntry    `json:"files"`
}

type FileEntry struct {
	Order      int     `json:"order"`
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	Kind       string  `json:"kind,omitempty"`
	Tokens     int     `json:"tokens"`
	StartToken int     `json:"start_token"`
	Depth      float64 `json:"depth"`
	SHA256     string  `json:"sha256"`
}

// computeSHA captures a snapshot of the corpus
func (m *Manifest) computeSHA() string {
	h := sha256.New()
	for _, f := range m.Files {
		fmt.Fprintf(h, "%d\t%s\t%s\n", f.Order, f.Name, f.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (m *Manifest) Write(path string) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func ReadManifest(path string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := &Manifest{}
	return m, json.Unmarshal(b, m)
}

// Verify re-reads a built corpus and checks it against its manifest
func Verify(dir string) ([]string, error) {
	m, err := ReadManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var probs []string
	listed := map[string]bool{}
	pos, total := 0, 0
	for _, f := range m.Files {
		total += f.Tokens
	}
	for _, f := range m.Files {
		listed[f.Name] = true
		b, err := os.ReadFile(filepath.Join(dir, "docs", f.Name))
		if err != nil {
			probs = append(probs, fmt.Sprintf("%s: missing", f.Name))
			continue
		}
		if got := sha(string(b)); got != f.SHA256 {
			probs = append(probs, fmt.Sprintf("%s: checksum differs", f.Name))
		}
		n, err := tokens.Count(string(b))
		if err != nil {
			return nil, err
		}
		if n != f.Tokens {
			probs = append(probs, fmt.Sprintf("%s: %d tokens, manifest says %d", f.Name, n, f.Tokens))
		}
		if f.StartToken != pos {
			probs = append(probs, fmt.Sprintf("%s: starts at token %d, manifest says %d", f.Name, pos, f.StartToken))
		}
		pos += f.Tokens
	}
	if total != m.TotalTokens {
		probs = append(probs, fmt.Sprintf("total tokens %d, manifest says %d", total, m.TotalTokens))
	}
	if got := m.computeSHA(); got != m.SHA256 {
		probs = append(probs, "corpus checksum differs")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "docs"))
	if err != nil {
		return nil, err
	}
	var extra []string
	for _, e := range entries {
		if !listed[e.Name()] {
			extra = append(extra, e.Name())
		}
	}
	sort.Strings(extra)
	for _, e := range extra {
		probs = append(probs, fmt.Sprintf("%s: not in the manifest", e))
	}
	return probs, nil
}
