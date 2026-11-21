# 6. Sort findings once in the engine

Status: Accepted

## Context

The requirements sort JSON findings by start position, end position, then rule ID. For text output they say: "Groups sort by their earliest finding, then by rule ID."

## Decision

`match` in `internal/engine/engine.go` sorts the findings by start, end, and rule ID. The renderers in `cmd/veto/main.go` do not sort.

`renderText` makes one group for each rule in the order of first appearance. Veto reads "earliest finding" as the first finding in the engine order. Two groups with the same earliest start therefore sort by the end of that finding, then by rule ID.

## Consequences

- JSON output and text output use one order.
- `renderText` is correct only for findings in the engine order.
