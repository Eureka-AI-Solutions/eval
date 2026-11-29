package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Eureka-AI-Solutions/eval/internal/corpus"
)

// countBy counts the points of each document in a Qdrant collection, optionally only points of one type
func countBy(ctx context.Context, qdrant, collection, key string, ids []string, pointType string) (map[string]int, error) {
	must := []any{map[string]any{"key": key, "match": map[string]any{"any": ids}}}
	if pointType != "" {
		must = append(must, map[string]any{"key": "type", "match": map[string]any{"value": pointType}})
	}
	counts := map[string]int{}
	var offset any
	for {
		body := map[string]any{"limit": 2000, "with_payload": []string{key}, "with_vector": false, "filter": map[string]any{"must": must}}
		if offset != nil {
			body["offset"] = offset
		}
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(qdrant, "/")+"/collections/"+collection+"/points/scroll", bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		var out struct {
			Result struct {
				Points []struct {
					Payload map[string]any `json:"payload"`
				} `json:"points"`
				Next any `json:"next_page_offset"`
			} `json:"result"`
			Status any `json:"status"`
		}
		err = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", collection, err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: qdrant %d %v", collection, resp.StatusCode, out.Status)
		}
		for _, p := range out.Result.Points {
			if id, ok := p.Payload[key].(string); ok {
				counts[id]++
			}
		}
		if out.Result.Next == nil {
			return counts, nil
		}
		offset = out.Result.Next
	}
}

// check reads the local stack's Qdrant directly, which the black-box runs never do: indexing can drop a
// summary without failing the document, and only the index itself shows that
func check(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	dir := fs.String("corpus", "", "corpus directory")
	qdrant := fs.String("qdrant", "http://localhost:6333", "Qdrant of the local Eureka stack")
	plan := fs.String("plan", "", "write the documents that need a rebuild to this file, for tools/rebuild_trees.py")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-corpus is required")
	}
	m, err := corpus.ReadManifest(filepath.Join(*dir, "manifest.json"))
	if err != nil {
		return err
	}
	c, err := client()
	if err != nil {
		return err
	}
	docs, err := c.Documents(ctx)
	if err != nil {
		return err
	}
	names := byName(docs)
	var ids []string
	name := map[string]string{}
	for _, f := range m.Files {
		ds := names[f.Name]
		if len(ds) != 1 {
			return fmt.Errorf("%s is uploaded %d times; upload the corpus first", f.Name, len(ds))
		}
		ids = append(ids, ds[0].ID)
		name[ds[0].ID] = f.Name
	}

	chunks, err := countBy(ctx, *qdrant, "user_docs", "id", ids, "")
	if err != nil {
		return err
	}
	sections, err := countBy(ctx, *qdrant, "doc_hierarchy", "doc_id", ids, "section")
	if err != nil {
		return err
	}
	overviews, err := countBy(ctx, *qdrant, "doc_hierarchy", "doc_id", ids, "document")
	if err != nil {
		return err
	}
	raptor, err := countBy(ctx, *qdrant, "doc_raptor", "doc_id", ids, "")
	if err != nil {
		return err
	}

	var lines []string
	noChunks, structural, rap := 0, 0, 0
	for _, id := range ids {
		if chunks[id] == 0 {
			noChunks++
			continue
		}
		var flags []string
		if sections[id] == 0 || overviews[id] == 0 {
			flags = append(flags, "--structural")
			structural++
		}
		if raptor[id] == 0 {
			flags = append(flags, "--raptor")
			rap++
		}
		if len(flags) > 0 {
			lines = append(lines, id+"\t"+strings.Join(flags, " ")+"\t"+name[id])
		}
	}
	count := func(m map[string]int) int {
		n := 0
		for _, id := range ids {
			if m[id] > 0 {
				n++
			}
		}
		return n
	}
	fmt.Printf("%s: %d documents; with chunks %d, section summaries %d, overview %d, RAPTOR nodes %d\n",
		m.Corpus, len(ids), count(chunks), count(sections), count(overviews), count(raptor))
	if *plan != "" {
		if err := os.WriteFile(*plan, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return err
		}
	}
	if noChunks > 0 {
		return fmt.Errorf("%d documents have no chunks at all; re-send them with upload -retry", noChunks)
	}
	if len(lines) > 0 {
		hint := ""
		if *plan != "" {
			hint = "; plan written to " + *plan
		}
		return fmt.Errorf("%d documents need a rebuild (%d structural, %d RAPTOR)%s", len(lines), structural, rap, hint)
	}
	fmt.Println("index complete")
	return nil
}
