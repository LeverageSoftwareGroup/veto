# Veto

Veto checks text for prohibited words and patterns. `veto <file>` scans one file. `veto -r <dir>` scans a directory tree.

For ready-to-use rules, such as no em dashes or no local paths, see [docs/examples.md](docs/examples.md).

## Install

| Item | Version |
| --- | --- |
| Supported platform | macOS (tested on macOS 26.5.2, Apple silicon). The npm package supports macOS, Linux, and Windows, each on arm64 and x64. |
| Build dependency | Go 1.27 (tested with go1.27.3). No third-party Go modules. |
| Runtime dependencies | None. The program is a static Go binary. The npm package needs Node 22 or later. `--gitignore` needs `git` on `PATH`. |

With npx, and no installation:

```bash
npx --yes @leveragesoftware/veto@latest <path>
```

This command asks the npm registry for the newest version on each run. It asks you no question. In a terminal, you can use the short form `npx @leveragesoftware/veto <path>`. It asks for confirmation on the first run and can use an older version from the npm cache.

- **Do not use `npx veto`.** The npm package `veto` is a different program from another author.
- The arguments, the output, and the exit codes are the same as for the `veto` command.
- The package contains the programs for all platforms. The download is about 8 MB. It runs no install script.
- On Windows, only the npm package is tested. The complete acceptance suite runs on macOS and Linux only.

With Homebrew:

```bash
brew install --cask LeverageSoftwareGroup/tap/veto
```

With Go:

```bash
go install github.com/LeverageSoftwareGroup/veto/cmd/veto@latest
```

Each [release](https://github.com/LeverageSoftwareGroup/veto/releases) also has archives for macOS and Linux, a `checksums.txt` file, and its Sigstore signature.

From a clone:

```bash
make install
```

The default prefix is `~/.local`, so the program goes to `~/.local/bin/veto`. Use `make install PREFIX=/some/path` for another folder. Make sure that folder is on `PATH`.

```bash
veto --version
```

To remove the program:

```bash
make uninstall
```

Installation activates no rules.

## Scan a file

```text
veto <path> [-r|--recurse] [--gitignore] [--format text|json] [--stdin]
             [-c|--config <file>]
veto --help
veto --version
```

| Option | Meaning |
| --- | --- |
| `<path>` | The target file or directory. A relative path resolves against the current folder. |
| `-r`, `--recurse` | With a directory target, also check every subdirectory. No effect on a file. |
| `--gitignore` | With a directory target, skip what git ignores. Needs `git`. No effect on a file. |
| `--format text\|json` | Output format. Default `text`. `--format=json` also works. |
| `-c`, `--config <file>` | Use only the rules in `<file>`, and skip `.veto` discovery. See [Check text with one rule file](#check-text-with-one-rule-file). `--config=<file>` also works. |
| `--stdin` | Check the text on standard input. `<path>` then supplies only the path for rule discovery and `files` globs. It does not have to exist. With `--config`, `<path>` is optional. |
| `--` | End of options. Use it before a filename that starts with a dash. |

Options can come before or after `<path>`.

| Exit code | Meaning |
| --- | --- |
| `0` | No findings, or no active rules. |
| `1` | At least one finding. |
| `2` | A usage, input, or configuration error. A file target reports no findings. A directory scan still reports the findings of the files that completed. |

Text output goes to stdout. Errors go to stderr. Findings are grouped by rule:

```text
no-em-dashes: No double hyphens
  config: /work/docs/.veto
  resolution: Use a hyphen.
  /work/docs/guide.md:2:2-2:4  "--"

Found 1 finding for 1 rule in /work/docs/guide.md. Active rules: 2.
```

A position is `line:column`. Lines and columns start at 1. Columns count Unicode code points, and a tab counts as one. The start is inclusive and the end is exclusive. LF and CRLF each end a line. A lone CR is a text character. A match that ends after a line break ends at column 1 of the next line.

### JSON output

`--format json` writes one JSON object to stdout, also for errors.

| Field | Type | Meaning |
| --- | --- | --- |
| `schema_version` | integer | Always `1`. |
| `file` | string or null | The physical absolute target path, or `null` when it cannot be resolved. |
| `status` | string | `clean`, `violations`, `no_rules`, or `error`. |
| `findings` | array | The findings. Empty on error. |
| `diagnostics` | array | The errors. Empty for a completed check. |
| `summary.active_rules` | integer or null | Active rules for the target. `null` on error. |
| `summary.finding_count` | integer | Number of findings. |
| `summary.violated_rules` | integer | Number of distinct rule IDs with findings. |

A finding has `file`, `rule_id`, `title`, `description` (string or null), `resolution` (string or null), `config_file`, `start` and `end` (each `{"line", "column"}`), and `matched_text`. Findings sort by start, end, then rule ID.

A diagnostic has `code`, `message`, `file`, `line`, `column`, and `rule_id`. Unknown source fields are `null`. The message includes a correction.

| Code | Meaning |
| --- | --- |
| `usage` | Bad arguments, such as `--config` with no value or two `--config` options. |
| `target_access` | The target is missing, a broken link, or unreadable. Also a directory with `--stdin` and no `--config`. |
| `target_encoding` | The text is not UTF-8 or contains a NUL character. |
| `config_access` | A `.veto` path is a directory, a broken link, or unreadable, or a `--config` file is missing, a directory, a broken link, or unreadable. |
| `config_syntax` | Invalid JSON, comment, or duplicate key. |
| `config_schema` | A missing, unknown, or wrongly typed field. |
| `regex` | A pattern or a flag that does not compile. |

A malformed `--format` value is a text usage error on stderr, because no output format is known.

## Check text with one rule file

`veto -c <file> <path>` checks the target against the rules in `<file>` only. Veto reads no `.veto` file for the target. Use it for text that has no folder, such as a pull request description:

```bash
gh pr view --json body -q .body | veto -c examples/prose.veto --stdin
```

- The file can have any name. A relative `<file>` resolves against the current folder. `config_file` shows its physical absolute path.
- Give the option one time. A missing value or a second `--config` is a usage error with exit code `2`.
- A missing, folder, broken-link, or unreadable file is a `config_access` error. Syntax, schema, and regex errors work as in a `.veto` file. The exit code is `2`, and veto reports no findings.
- Veto accepts `"root"` in the file and ignores it.
- With a file or directory target, `files` globs match the target path relative to the current folder, not the folder of `<file>`. A pattern `docs/**` means `./docs/**`.
- A directory scan skips `<file>` when it is inside the scanned tree. If `<file>` has an error, the scan reports it one time in the top-level `diagnostics` and checks no files.
- With `--stdin`, `<path>` is optional. Veto ignores all `files` globs, so every enabled rule applies. Without a path, the label is `<stdin>`, and JSON output uses `"<stdin>"` for `file`. A given path is only a label. It can be missing or a folder, and veto reads no `.veto` file near it.

## Scan a directory

`veto <dir>` checks each regular file directly in the folder. `veto -r <dir>` also checks every subfolder. Each file uses the rules of its own `.veto` ancestry, exactly as `veto <file>` does.

- Veto skips `.git` folders and files named `.veto`. Other dot-files are checked. A target that you name is never skipped.
- Veto does not enter linked folders. A linked file is checked at its physical path. Each physical file is checked one time. A link whose physical file is a `.veto` file or lies in a `.git` folder is skipped. A link that does not resolve because of permissions is an error. A dangling link is skipped.
- Files that are not UTF-8 text, or that contain NUL, are skipped and listed. They do not change the exit code.
- `--gitignore` asks `git check-ignore` which files to skip. Git applies `.gitignore`, `.git/info/exclude`, and `core.excludesFile`. Ignored folders are not entered. A link is skipped when git ignores the link or its physical file. Tracked files are always checked. Files outside a repository are not filtered. Veto removes git's repository variables, such as `GIT_DIR` and `GIT_INDEX_FILE`, so the flag also works in git hooks. Without `git` on `PATH`, the command returns `2`.
- An error in one file does not stop the others. The exit code is `2` if any error occurred, else `1` if any finding, else `0`.
- Results sort by physical path. Text output shows only files with findings, then a summary such as `Found 3 findings for 2 rules in 2 files. Files checked: 12.` Stderr shows each distinct error one time.

`--format json` with a directory writes one `schema_version: 2` object:

| Field | Meaning |
| --- | --- |
| `directory` | The physical absolute folder. |
| `recursive` | `true` with `-r`. |
| `status` | `error`, `violations`, `clean`, or `no_rules`, in that priority. |
| `files` | One schema 1 result per checked file, without `schema_version`. |
| `skipped` | `{"file", "reason": "not_text"}` per skipped file. |
| `diagnostics` | Errors that belong to no single file, such as an unreadable folder. |
| `summary` | `files_checked`, `files_with_findings`, `files_with_errors`, `files_skipped`, `finding_count`, `violated_rules`. |

## Configure rules

A `.veto` file defines rules for its folder and every folder below it. A `.veto` file in your home folder applies to every project below it.

### Discovery and inheritance

1. Veto resolves the target to its physical path (symbolic links resolved).
2. It reads `.veto` in the target's folder, then in every parent folder up to `/`. Repository boundaries do not stop it.
3. It stops after the first file with `"root": true`. It does not read or validate any file above that one.
4. Rules with different IDs accumulate. The nearest definition of an ID replaces the complete inherited rule, including `files`. Omitted fields are not inherited.
5. `{"id": "...", "enabled": false}` disables an inherited ID. A nearer enabled definition restores it.
6. A rule is active when it is enabled and its `files` globs match the target. The top-level `files` globs of its `.veto` file must also match.

Every discovered `.veto` file must be valid, including rules that are overridden or whose globs do not match. **An invalid `.veto` file stops the check for every target below it.**

### Syntax

A `.veto` file is JSON with comments, in UTF-8. A leading BOM is accepted.

- A line that starts with `#`, `--`, or `//`, after optional whitespace, is a comment.
- `/* ... */` comments can appear anywhere outside strings and can span lines. They do not nest.
- Comment markers inside strings are text.
- A line comment after a token, a trailing comma, and a single-quoted string are errors.
- Objects and arrays can nest to 100 levels. Deeper nesting is an error.

### Fields

| Field | Requirement |
| --- | --- |
| `version` | Required. The integer `1`. |
| `root` | Optional Boolean. Default `false`. `true` ignores every `.veto` file above this one. |
| `rules` | Required array. It can be empty. |
| `files` (top level) | Optional array of nonempty glob strings, with at least one entry. Every rule in this file applies only to matching targets. |
| `id` | Required nonempty string. Unique within one file. |
| `enabled` | Optional Boolean. Default `true`. |
| `title` | Nonempty string. Required for an enabled rule. |
| `description` | Optional string. |
| `resolution` | Optional string. Tell the writer how to correct the text. |
| `files` (rule) | Optional array of nonempty glob strings, with at least one entry. |
| `literals` | Optional array of nonempty strings. |
| `regexes` | Optional array of `{"pattern": "...", "flags": "..."}` objects. |
| `pattern` | Nonempty RE2 regex. |
| `flags` | Optional string of distinct characters from `i`, `m`, and `s`. |

An enabled rule needs at least one literal or regex. A disabled rule needs only `id` and `enabled`, but other present fields are still validated. Unknown fields and duplicate keys are errors.

### Literals

A literal matches exactly. It is case-sensitive, has no word boundaries, and has no Unicode normalization. The literal `tone` matches inside `stone`. Regex characters in a literal are ordinary characters. A literal can contain `\n` and then matches across lines. Use a regex for word boundaries or case-insensitive matches.

### Regexes

Veto uses the Go `regexp` package, which implements RE2 syntax ([syntax reference](https://github.com/google/re2/wiki/Syntax)). Matching time is linear in the text size. Match selection is leftmost-first.

| Flag | Meaning |
| --- | --- |
| `i` | Ignore case. |
| `m` | `^` and `$` match at line starts and ends. |
| `s` | `.` also matches a newline. |

Lookaround and backreferences are not supported and are configuration errors. Notes on the dialect:

- `\b`, `\w`, `\d`, and `\s` are ASCII-only. Use `\pL` or `[[:alpha:]]`-style classes for other letters.
- With `m`, `$` matches before LF only. For CRLF text, use `\r?$`.
- Repetition counts above 1000 are errors.

Each pattern reports its non-overlapping, nonempty matches. Empty matches are ignored. Two patterns of one rule that match the same span give one finding. Two rules that match the same span give two findings.

### Globs

A `files` pattern matches the target path relative to the folder of the `.veto` file that defines the rule.

| Pattern | Meaning |
| --- | --- |
| `*` | Any characters within one path segment. |
| `**` | Any number of path segments, including none. |
| `?` | One character within a segment. |
| no `/` | Matches the filename at any depth. `*.md` matches every Markdown file below the configuration. |
| leading `/` | Anchors the pattern to the folder of the `.veto` file. `/notes.md` matches only `notes.md` in that folder. |

Matching ignores letter case, so `*.md` matches `README.MD`. Negation patterns are not supported. Other characters, such as `[`, are literal.

A top-level `files` array limits every rule in its `.veto` file. It uses the same patterns and the same base folder as rule-level `files`. The two lists must both match the target.

- The top-level `files` limits only the rules in its own file. It does not limit inherited rules.
- A child `.veto` file does not inherit the top-level `files`.
- Veto selects the nearest rule for each ID first, then checks the globs. If the target does not match the nearer file's globs, that ID is inactive. The inherited rule does not apply again.
- `{"id": "...", "enabled": false}` disables the ID for every target. The top-level `files` does not limit it.
- `"root": true` stops discovery also when the target does not match the top-level `files`.

### Examples

A parent configuration with a literal rule, a rule with several regexes, and file globs:

```jsonc
{
  "version": 1,
  "rules": [
    # Prohibit semicolons in Markdown.
    {
      "id": "no-semicolons",
      "title": "No semicolons",
      "description": "Semicolons violate the writing rules.",
      "resolution": "Use a period or rewrite the sentence.",
      "files": ["*.md"],
      "literals": [";"]
    },
    -- Prohibit em dashes in every file.
    {
      "id": "no-em-dashes",
      "title": "No em dashes",
      "resolution": "Use punctuation permitted by the writing rules.",
      "literals": ["—"]
    },
    // Several patterns under one rule. Either one triggers it.
    {
      "id": "no-placeholders",
      "title": "No placeholder text",
      "files": ["src/**/*.cs", "*.md"],
      /* src/**/*.cs matches only below src next to this file. */
      "regexes": [
        {"pattern": "\\bTODO\\b", "flags": "i"},
        {"pattern": "\\bFIXME\\b"}
      ]
    }
  ]
}
```

A child configuration below it. Rules it does not name are inherited unchanged:

```jsonc
{
  "version": 1,
  "rules": [
    // Local disabling: semicolons are allowed below this folder.
    {"id": "no-semicolons", "enabled": false},
    // Complete replacement: a new title and pattern, and no "files",
    // so this version applies to every file below this folder.
    {"id": "no-em-dashes", "title": "No double hyphens", "literals": ["--"]}
  ]
}
```

A content folder configuration. Its rules apply only to Markdown, MDX, and Astro files below this folder:

```jsonc
{
  "version": 1,
  "files": ["*.md", "*.mdx", "*.astro"],
  "rules": [
    {"id": "no-semicolons", "title": "No semicolons", "literals": [";"]},
    // Both globs must match, so this rule applies only to these types below docs.
    {"id": "no-todo", "title": "No TODO", "files": ["docs/**"], "literals": ["TODO"]}
  ]
}
```

A root marker. Below this folder, only this file's rules apply. With an empty array, nothing is checked:

```jsonc
{
  "version": 1,
  "root": true,
  "rules": []
}
```

[examples/prose.veto](examples/prose.veto) is a complete example policy for Markdown prose.

## Verify

The complete acceptance suite is one command:

```bash
make test
```

It runs:

- `acceptance/`: black-box tests of the built command. Each test builds an isolated tree with a root marker, so your own `.veto` files never apply.
- `regression/`: the example policy against a fixed corpus and its expected findings.
- `scripts/verify-install.sh`: install, `--help`, `--version`, and uninstall, in temp folders.
- `npm/package.test.mjs`: the npm package. The test builds and installs the package in a temp folder, then runs it through `npx`. It needs Node 22 or later.
- `internal/tools/commentlint`: the lint that bans comments in Go files. Decisions go in [docs/adr](docs/adr).

## Operation

- Checks run locally. They make no network requests, no model calls, and no telemetry.
- Veto writes no logs and never changes a target or a configuration.
- The same input and configurations always give the same output bytes.
- The command never prompts and prints nothing until the result is complete.
- Veto gives no snapshot guarantee when files change during a check.

## Decisions on open points

| Point | Decision |
| --- | --- |
| Discovery after an unparsable `.veto` | Stops there, because its root marker is unknown. A file with only schema errors still stops discovery when it validly sets `"root": true`. |
| Duplicate JSON key | `config_syntax`. |
| Invalid flag characters | `regex`. |
| `file` in JSON for a missing target | `null`. The diagnostic `file` field holds the attempted path. |
| `--stdin` text for an existing non-regular file | Allowed. Without `--config`, only a directory or a broken link is an error. |
| `-` as an argument | A filename. |
| Position between the CR and LF of one CRLF | The position of the line break. |

## License

[MIT](LICENSE). Report security problems as [SECURITY.md](SECURITY.md) describes. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to contribute.
