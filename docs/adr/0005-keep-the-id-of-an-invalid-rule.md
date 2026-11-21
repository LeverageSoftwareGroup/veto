# 5. Keep the ID of an invalid rule for the duplicate check

Status: Accepted

## Context

The requirements say that duplicate IDs in one configuration produce an error. Veto reports every schema error and regex error of a configuration in one run.

A rule can have a valid `id` and an error in a different field. If the parser drops that rule, a second rule with the same `id` shows no duplicate error until the first error is fixed.

## Decision

`parseRule` in `internal/engine/config.go` returns the rule together with its diagnostics when the `id` is valid. `parseConfig` includes that rule in the duplicate check. A rule without a valid `id` returns no rule.

## Consequences

- One run reports the field error and the duplicate error.
- `parseConfig` discards the rule list when the configuration has a diagnostic, so an invalid rule never becomes active.
