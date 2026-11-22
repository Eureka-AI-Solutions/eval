package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/Eureka-AI-Solutions/eval/internal/questions"
)

func check(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	file := fs.String("file", "data/questions/meridian-suite-v1.yaml", "question suite")
	core := fs.String("core", "data/meridian/core", "directory of answer documents")
	fs.Parse(args)
	s, err := questions.Load(*file)
	if err != nil {
		return err
	}
	corpus, err := questions.CorpusText(*core)
	if err != nil {
		return err
	}
	strata := map[string]int{}
	for _, q := range s.Questions {
		if q.ID != "" {
			strata[q.Stratum()]++
		}
	}
	keys := make([]string, 0, len(strata))
	for k := range strata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("%s: %d questions, sha256 %s\n", *file, len(s.Questions), s.SHA256[:12])
	for _, k := range keys {
		fmt.Printf("  stratum %s: %d\n", k, strata[k])
	}
	probs := s.Check(corpus)
	for _, p := range probs {
		fmt.Println(p)
	}
	if len(probs) > 0 {
		return fmt.Errorf("%d problems", len(probs))
	}
	fmt.Println("ok")
	return nil
}

func main() {
	if len(os.Args) < 2 || os.Args[1] != "check" {
		fmt.Fprintln(os.Stderr, "usage: questions check [flags]")
		os.Exit(2)
	}
	if err := check(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "questions:", err)
		os.Exit(1)
	}
}
