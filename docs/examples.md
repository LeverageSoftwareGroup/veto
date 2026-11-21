# Examples

Each example in the first sections is a complete rule. Put the rules in a `.veto` file at the top of your project:

```jsonc
{
  "version": 1,
  "rules": [
    // Paste one or more rules from this page here.
  ]
}
```

Then scan:

```bash
veto -r .
```

The sample output on this page uses `/work/project` as the project folder.

## No em dashes or en dashes

Agents often write em dashes (`—`) and en dashes (`–`) where a comma, a colon, or a hyphen is correct.

```json
{
  "id": "no-em-dash",
  "title": "No em dash",
  "resolution": "Use a comma, a colon, or a new sentence.",
  "files": ["*.md"],
  "literals": ["—"]
},
{
  "id": "no-en-dash",
  "title": "No en dash",
  "resolution": "Use a hyphen, or \"to\" for a range.",
  "files": ["*.md"],
  "literals": ["–"]
}
```

Input `notes.md`:

```text
Here is the plan — it runs 1–3 days.
```

Output:

```text
no-em-dash: No em dash
  config: /work/project/.veto
  resolution: Use a comma, a colon, or a new sentence.
  /work/project/notes.md:1:18-1:19  "—"

no-en-dash: No en dash
  config: /work/project/.veto
  resolution: Use a hyphen, or "to" for a range.
  /work/project/notes.md:1:29-1:30  "–"
```

## No unfinished-work markers

Stop `TODO`, `FIXME`, and `XXX` markers before they reach a commit. The pattern has no `i` flag, so the word "todo" in normal text does not match.

```json
{
  "id": "no-todo",
  "title": "No unfinished-work markers",
  "resolution": "Finish the work or open an issue, then remove the marker.",
  "files": ["*.go", "*.ts", "*.py"],
  "regexes": [{"pattern": "\\b(TODO|FIXME|XXX)\\b"}]
}
```

Input `main.go`:

```go
package main

func main() {
	x := 1 // TODO: remove
	_ = x
}
```

Output:

```text
no-todo: No unfinished-work markers
  config: /work/project/.veto
  resolution: Finish the work or open an issue, then remove the marker.
  /work/project/main.go:4:12-4:16  "TODO"
```

## No AI filler phrases

Keep chat filler out of documentation and commit messages that agents write.

```json
{
  "id": "no-ai-filler",
  "title": "No AI filler phrases",
  "resolution": "Delete the phrase and start with the content.",
  "files": ["*.md"],
  "regexes": [{"pattern": "\\b(certainly!|great question|i hope this helps)", "flags": "i"}]
}
```

Input `notes.md`:

```text
Certainly! The build now runs in CI.
I hope this helps.
```

Output:

```text
no-ai-filler: No AI filler phrases
  config: /work/project/.veto
  resolution: Delete the phrase and start with the content.
  /work/project/notes.md:1:1-1:11  "Certainly!"
  /work/project/notes.md:2:1-2:18  "I hope this helps"
```

## No local machine paths

Catch private home folder paths before they go public. The rule has no `files` globs, so it applies to every file.

```json
{
  "id": "no-local-paths",
  "title": "No local machine paths",
  "resolution": "Use a relative path or a placeholder such as <home>.",
  "regexes": [{"pattern": "(/Users/|/home/|C:\\\\Users\\\\)[^/\\\\\\s]+"}]
}
```

Input `notes.md`:

```text
Logs go to /Users/alex/logs.
```

Output:

```text
no-local-paths: No local machine paths
  config: /work/project/.veto
  resolution: Use a relative path or a placeholder such as <home>.
  /work/project/notes.md:1:12-1:23  "/Users/alex"
```

## Folder examples

A `.veto` file applies to its folder and to every folder below it. These examples use more than one `.veto` file.

### Let test fixtures hold banned text

The root `.veto` bans AI filler phrases. Test fixtures must contain those phrases on purpose, so the tests can check them. A `testdata/.veto` with `"root": true` and no rules stops the rules of the parent folders.

`testdata/.veto`:

```json
{
  "version": 1,
  "root": true,
  "rules": []
}
```

Input `testdata/filler.md`:

```text
Certainly! I hope this helps.
```

Output:

```text
No active rules.
File: /work/project/testdata/filler.md
```

### Add stricter rules for public docs

The root `.veto` bans em dashes everywhere. A `docs/.veto` without `root` adds one more rule. Files in `docs/` get the root rules and the extra rule. Files outside `docs/` get only the root rules.

`docs/.veto`:

```json
{
  "version": 1,
  "rules": [
    {
      "id": "no-minimizers",
      "title": "No minimizing words",
      "resolution": "Delete the word. A step that is easy for you can be hard for the reader.",
      "files": ["*.md"],
      "regexes": [{"pattern": "\\b(simply|just|obviously)\\b", "flags": "i"}]
    }
  ]
}
```

Input `docs/install.md`:

```text
Simply run the installer — it takes a minute.
```

Output:

```text
no-minimizers: No minimizing words
  config: /work/project/docs/.veto
  resolution: Delete the word. A step that is easy for you can be hard for the reader.
  /work/project/docs/install.md:1:1-1:7  "Simply"

no-em-dash: No em dash
  config: /work/project/.veto
  resolution: Use a comma, a colon, or a new sentence.
  /work/project/docs/install.md:1:26-1:27  "—"
```

The same sentence in a `README.md` at the root reports no `no-minimizers` finding.
