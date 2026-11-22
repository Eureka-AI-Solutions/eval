# eval

The evaluation harness for the Eureka app. 

## Layout

```
cmd/corpusgen/            build and verify the fictional corpora
internal/corpus/          corpus generator: filler kinds, leak check, placement, manifest
internal/tokens/          token counting (o200k_base, embedded)
data/meridian/core/       the 11 answer documents
data/meridian/protected.txt  names and topics filler must never contain
corpora/                  built corpora; manifests are committed, docs/ are regenerated
```

## Quick start

```sh
go test ./...
go run ./cmd/corpusgen build
go run ./cmd/corpusgen verify corpora/meridian-10k corpora/meridian-200k corpora/meridian-500k corpora/meridian-2m
```