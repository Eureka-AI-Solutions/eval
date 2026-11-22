package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Eureka-AI-Solutions/eval/internal/corpus"
)

func parseSizes(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		mult := 1
		switch {
		case strings.HasSuffix(p, "k"):
			mult, p = 1000, strings.TrimSuffix(p, "k")
		case strings.HasSuffix(p, "m"):
			mult, p = 1_000_000, strings.TrimSuffix(p, "m")
		}
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("bad size %q", p)
		}
		out = append(out, n*mult)
	}
	return out, nil
}

func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	name := fs.String("name", "meridian", "corpus family name")
	core := fs.String("core", "data/meridian/core", "directory of answer documents")
	prot := fs.String("protected", "data/meridian/protected.txt", "terms filler must never contain")
	seed := fs.Uint64("seed", 20261122, "seed for the filler stream and the document order")
	sizes := fs.String("sizes", "10k,200k,500k,2m", "target sizes in tokens")
	out := fs.String("out", "corpora", "output directory")
	fs.Parse(args)
	sz, err := parseSizes(*sizes)
	if err != nil {
		return err
	}
	ms, err := corpus.Build(corpus.Config{Name: *name, CoreDir: *core, Protected: *prot, Seed: *seed, Sizes: sz, OutDir: *out})
	if err != nil {
		return err
	}
	fmt.Printf("%-16s %10s %10s %8s %8s %9s  %s\n", "corpus", "target", "tokens", "answer", "filler", "rejected", "checksum")
	for _, m := range ms {
		fmt.Printf("%-16s %10d %10d %8d %8d %9d  %s\n", m.Corpus, m.TargetTokens, m.TotalTokens, m.CoreDocs, m.FillerDocs, m.RejectedDrafts, m.SHA256[:12])
	}
	return nil
}

func verify(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: corpusgen verify <corpus dir> [...]")
	}
	bad := false
	for _, dir := range args {
		probs, err := corpus.Verify(dir)
		if err != nil {
			return err
		}
		if len(probs) == 0 {
			fmt.Printf("%s: ok\n", dir)
			continue
		}
		bad = true
		for _, p := range probs {
			fmt.Printf("%s: %s\n", dir, p)
		}
	}
	if bad {
		return fmt.Errorf("verification failed")
	}
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: corpusgen build|verify [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "build":
		err = build(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusgen:", err)
		os.Exit(1)
	}
}
