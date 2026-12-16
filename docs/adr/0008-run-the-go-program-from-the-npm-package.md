# 8. Run the Go program from the npm package

Status: Accepted

## Context

`npx @leveragesoftware/veto` must behave the same as the `veto` command on macOS, Linux, and Windows. The JavaScript files in `npm/` have no comments, so this record holds the reasons.

## Decision

The npm package contains one Go program for each platform and a small Node launcher.

- `npm/platforms.mjs` is the only list of platforms. The launcher and `npm/build.mjs` both read it, so the file names always agree. It is a separate file because an import of `npm/veto.mjs` starts the program.
- The launcher uses `spawn`, not `spawnSync`. A blocking start cannot forward a signal.
- The launcher adds its signal handlers before it starts the program. A signal between the two steps would stop only the launcher.
- The launcher handles two types of failed start. Node reports a missing file through the `error` event. It throws an exception for a file that the system cannot execute. Without the `catch`, Node exits with code 1, and that code means that veto found prohibited text.
- On Linux, the launcher checks that the program file is an ELF file. Without the check, the C library gives a file that the kernel refuses to `sh`. An empty file then gives exit code 0, the same as a clean check.
- The launcher forwards no signal on Windows. Windows has no signals, and Ctrl+C reaches each program of the console.
- `npm/build.mjs` compiles with `CGO_ENABLED=0`, so the Linux programs also run on musl systems such as Alpine.
- `npm/build.mjs` writes `package.json` last. npm refuses the folder of a build that failed.
- `npm/build.mjs` deletes the output folder first. It refuses a folder that contains the repository or is in the repository. The only exception is the ignored folder `npm-package`. The check compares real paths, because a symbolic link or a different letter case can give the same folder another name.
- `npm/build.mjs` accepts only a version that npm does not change. npm removes a `v` prefix, build metadata, and leading zeros, and then the two versions differ.
- `resolveDots` in `internal/engine/engine.go` keeps the volume name of a path, such as `C:`. Without it, veto finds no file on Windows.
- `absPath` in the same file completes the two Windows paths that are not absolute but name a drive or a root. `\temp\a.txt` gets the drive of the working directory. `C:a.txt` starts from the current folder of drive `C:`. `absPath` calls `filepath.Abs` only on the drive name, because `filepath.Abs` removes `..` as text (see [ADR 1](0001-resolve-dot-dot-through-the-physical-folder.md)).
- `globsMatch` in the same file treats a target on another Windows drive as outside the folder of the globs. `filepath.Rel` gives an error there. A glob with no `/` still matches the filename, so `--config` rules stay active.

## Consequences

- `make test` needs Node.
- Each download contains the programs of all platforms.
- On Linux, each run reads the program file (about 3 MB) one more time. A file that is damaged after its first 4 bytes still goes to `sh`.
- The tests in `npm/package.test.mjs` are the only tests that run on Windows.
