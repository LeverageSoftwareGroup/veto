# Acceptance setup assumes the working directory

## Problem

`TestMain` in `acceptance/main_test.go` takes the parent of the working directory as the module root and runs `go build` there. The setup breaks when the package moves one level.

The setup does not need the module root. `go build github.com/LeverageSoftwareGroup/veto/cmd/veto` works from each folder in the module. `regression/prose_test.go` runs the same build with no directory.

## Deleted comment

`acceptance/main_test.go`, in `TestMain`:

> moduleRoot := filepath.Dir(wd) // go test runs in the package dir: \<module\>/acceptance

## Fix

Remove `wd`, `moduleRoot`, and `cmd.Dir` from `TestMain` in `acceptance/main_test.go`.

## Done when

- `TestMain` does not read the working directory.
- `make test` passes.
