# 1. Resolve ".." through the physical folder

Status: Accepted

## Context

Veto makes the target path absolute and removes `.` and `..` from it. The folder of the target selects the `.veto` files that apply.

`filepath.Clean` removes `link/..` as text. When `link` is a symbolic link, that result names a different folder from the folder that the operating system uses. An earlier version removed `link/..` as text and used the rules of the wrong folder.

## Decision

`resolveDots` in `internal/engine/engine.go` applies each `..` to the physical folder of the path before it. It resolves the symbolic links of that prefix first and then takes the parent. This is the method of the operating system.

Do not use `filepath.Clean` on a target path that can contain a symbolic link before a `..`.

## Consequences

- Each `..` in a target path causes one filesystem lookup.
- When the prefix does not resolve, the `..` applies to the prefix as text.
- `TestR03_DotDotAfterSymlinkResolvesPhysically` protects this behavior.
