# Contributing

## Before you start

Open an issue before a large change. Small fixes can go straight to a pull request.

## Build and test

You need Go 1.27 and `git`.

```bash
make test
```

`make test` runs the comment lint, `go vet`, all tests, and the install checks. A pull request must pass it.

## Rules for code

- **No comments in Go files.** `internal/tools/commentlint` fails the build on any comment, except `//go:` directives. Put the reason for a decision in a new ADR in [docs/adr](docs/adr).
- **No third-party Go modules.** Use the standard library only.
- **Test the built command.** The tests in `acceptance/` run the `veto` binary as a separate process. Take expected values from the documented behavior, not from the program output. [ADR 7](docs/adr/0007-test-the-built-command-from-the-specification.md) explains why.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/), for example `fix: report the column of a CRLF break`. Mark a breaking change with `!`.

## License

You agree that your contribution uses the [MIT License](LICENSE) of this project.
