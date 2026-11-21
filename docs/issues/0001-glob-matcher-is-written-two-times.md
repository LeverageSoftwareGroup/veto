# Glob matcher is written two times

## Problem

`segmentsMatch` and `wildMatch` in `internal/engine/glob.go` hold the same loop. One matches path segments against `**`. The other matches characters against `*` and `?`. A fix in one function can miss the other.

## Deleted comment

`internal/engine/glob.go`, on `segmentsMatch`:

> It uses the same method as wildMatch: only the last "**" can change its length.

## Fix

Write one generic function and call it from the two places:

```go
func starMatch[P, T any](pat []P, text []T, isStar func(P) bool, same func(P, T) bool) bool
```

- `segmentsMatch`: `isStar` is `p == "**"`, and `same` is `wildMatch`.
- `wildMatch`: `isStar` is `p == '*'`, and `same` is `p == '?' || p == t`.

## Done when

- `glob.go` holds one matching loop.
- `make test` passes with no change to a test.

ADR 3 in `docs/adr/` records the matching method.
