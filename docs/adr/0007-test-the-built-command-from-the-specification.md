# 7. Test the built command from the specification

Status: Accepted

## Context

The acceptance tests must show that the `veto` command agrees with the requirements. A test that takes its expected values from the program output proves nothing.

## Decision

The tests in `acceptance/` build the `veto` binary and run it as a separate process. They are written from the requirements only.

- Expected values are written by hand from the specification. Expected columns are counted by hand.
- Each test builds a temporary tree. The top-level `.veto` of the tree has `"root": true`, so no configuration from the real filesystem applies.
- Each run through `tree.do` compares the tree before and after the command. This checks A37 (no file changes) in every test.
- Each JSON assertion through `wantJSON` also checks the R15 consistency rules.
- `TestA38_NoTerminalNoInput` opens a stdin pipe and never writes to it. A command that reads stdin without `--stdin` stops there and fails the test.

## Consequences

- A change of the internal packages needs no change of the acceptance tests.
- The tests need the `go` command to build the binary.
