# 3. Match globs with one backtrack point

Status: Accepted

## Context

The `files` globs come from configuration files. A recursive matcher tries every length for every `*`. Its cost grows exponentially with the number of stars in a pattern.

## Decision

`wildMatch` in `internal/engine/glob.go` remembers only the last `*` it passed. When a later character fails, that `*` takes one more character. An earlier `*` never changes its length.

`segmentsMatch` uses the same method for `**` across whole path segments. A `**` inside one segment acts as `*`.

## Consequences

- The cost of `wildMatch` is at most `len(pat) * len(s)`, for any number of stars.
- `wildMatch` and `segmentsMatch` hold the same loop two times. Issue 0001 in `docs/issues/` tracks that.
