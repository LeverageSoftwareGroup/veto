# Contributing

## Before you start

Open an issue before a large change. Small fixes can go straight to a pull request.

## Build and test

You need Go 1.27, `git`, and Node 22 or later with `npm`.

```bash
make test
```

`make test` runs the comment lint, `go vet`, all tests, the install checks, and the npm package tests. A pull request must pass it.

## Rules for code

- **No comments in Go files.** `internal/tools/commentlint` fails the build on any comment, except `//go:` directives. Put the reason for a decision in a new ADR in [docs/adr](docs/adr).
- **No comments in the JavaScript files in `npm/`.** No lint checks this rule. Use an ADR here too.
- **No third-party Go modules and no npm dependencies.** Use the standard library of Go and of Node only.
- **Test the built command.** The tests in `acceptance/` run the `veto` binary as a separate process. Take expected values from the documented behavior, not from the program output. [ADR 7](docs/adr/0007-test-the-built-command-from-the-specification.md) explains why.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/), for example `fix: report the column of a CRLF break`. Mark a breaking change with `!`.

## Release

Push a tag such as `v1.2.3`. The release workflow runs `make test`, creates the GitHub release, and then publishes `@leveragesoftware/veto` to npm. A tag with a suffix, such as `v1.2.3-rc.1`, publishes under the npm tag `next`.

If only the `npm` job fails, run only that job again. If npm already has the version, the job publishes nothing and passes.

### First npm publish

npm accepts the release workflow only for a package that exists. A maintainer publishes version `1.0.0` by hand, one time, on macOS or Linux. npm never lets you replace a published version.

1. Check out the commit that gets the tag `v1.0.0`, with no local changes.
2. Run `make test`.
3. Build the package:

   ```bash
   node npm/build.mjs 1.0.0 npm-package
   ```

4. Examine the file list:

   ```bash
   npm pack --dry-run ./npm-package
   ```

5. Publish with an npm account that has write access to the `leveragesoftware` organization:

   ```bash
   npm login
   npm publish ./npm-package
   ```

6. On npmjs.com, open the package settings and add a trusted publisher. Use GitHub Actions, organization `LeverageSoftwareGroup`, repository `veto`, workflow `release.yml`, and no environment. Allow `npm publish`.
7. Push the tag `v1.0.0`. The `npm` job finds the version on npm and publishes nothing.

A new trusted publisher expires if its first publish does not occur within 2 days. The tag `v1.0.0` publishes nothing, so it does not prevent this. If the next version comes later, delete the expired trusted publisher and add a new one. Then push the tag within 2 days.

## License

You agree that your contribution uses the [MIT License](LICENSE) of this project.
