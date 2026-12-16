package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/LeverageSoftwareGroup/veto/internal/engine"
)

var version = "1.0.0"

const usage = `Usage: veto <path> [-r|--recurse] [--gitignore] [--format text|json] [--stdin]
             [-c|--config <file>]
       veto --help
       veto --version`

const help = usage + `

Check text files against the rules in every .veto file from each
file's folder up to the filesystem root, or up to a "root": true marker.
With --config, check against the rules of one named file instead.

Arguments:
  <path>              The target file or directory. Relative paths resolve
                      against the current working directory. A directory
                      target checks every regular file in it. Veto skips
                      .git directories, .veto files, and non-text files.

Options:
  -r, --recurse       Also check every subdirectory of a directory target.
  --gitignore         Skip the files that git ignores. Needs git.
  --format text|json  Output format. The default is text. --format=json
                      also works.
  -c, --config <file> Use only the rules in <file>, with any file name, and
                      skip .veto discovery. --config=<file> also works. A
                      relative <file> resolves against the current working
                      directory. "files" globs match the target path
                      relative to the current working directory. Veto
                      ignores "root" in <file>, and a directory scan does
                      not check <file>. Give the option one time.
  --stdin             Check text from standard input instead of the file
                      content. <path> then supplies only the path for rule
                      discovery and "files" globs, and it does not have to
                      exist. With --config, <path> is optional and only
                      labels the text (the default label is <stdin>), and
                      every enabled rule applies, whatever its "files" globs.
  --                  End of options. Use it before a filename that starts
                      with a dash.
  --help              Show this help.
  --version           Show the version.

Exit codes:
  0  The check completed with no findings, or no rules apply.
  1  The check completed with at least one finding.
  2  A usage, input, or configuration error prevented the check of at
     least one file. A directory scan still reports the findings of the
     files that completed.

Regexes use the RE2 syntax (Go regexp). Documentation: README.md.`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type options struct {
	files     []string
	format    string
	formatBad string
	config    string
	configBad string
	stdin     bool
	recurse   bool
	gitignore bool
	help      bool
	version   bool
	unknown   []string
}

func parseArgs(args []string) options {
	o := options{format: "text"}
	endOfOptions := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case endOfOptions || a == "-" || !strings.HasPrefix(a, "-"):
			o.files = append(o.files, a)
		case a == "--":
			endOfOptions = true
		case a == "--help" || a == "-h":
			o.help = true
		case a == "--version":
			o.version = true
		case a == "--stdin":
			o.stdin = true
		case a == "-r" || a == "--recurse":
			o.recurse = true
		case a == "--gitignore":
			o.gitignore = true
		case a == "--format":
			if i+1 >= len(args) {
				o.formatBad = "--format needs a value: text or json."
				continue
			}
			i++
			o.format = args[i]
		case strings.HasPrefix(a, "--format="):
			o.format = strings.TrimPrefix(a, "--format=")
		case a == "-c" || a == "--config" || strings.HasPrefix(a, "--config="):
			value, ok := strings.CutPrefix(a, "--config=")
			if !ok {
				if i+1 < len(args) {
					i++
					value, ok = args[i], true
				}
			}
			switch {
			case o.config != "" || o.configBad != "":
				if o.configBad == "" {
					o.configBad = "--config was given more than one time. Name one rule file."
				}
			case !ok || value == "":
				o.configBad = "--config needs a value: the path of one rule file."
			default:
				o.config = value
			}
		default:
			o.unknown = append(o.unknown, a)
		}
	}
	if o.formatBad == "" && o.format != "text" && o.format != "json" {
		o.formatBad = fmt.Sprintf("unknown format %q. Use text or json.", o.format)
	}
	return o
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o := parseArgs(args)
	if o.help {
		fmt.Fprintln(stdout, help)
		return 0
	}
	if o.version {
		fmt.Fprintln(stdout, "veto "+version)
		return 0
	}
	if o.formatBad != "" {
		fmt.Fprintf(stderr, "veto: usage error: %s\n\n%s\n", o.formatBad, usage)
		return 2
	}

	var problem string
	switch {
	case o.configBad != "":
		problem = o.configBad
	case len(o.unknown) > 0:
		problem = fmt.Sprintf("unknown option %q. Use -- before a filename that starts with a dash.", o.unknown[0])
	case len(o.files) == 0 && !(o.stdin && o.config != ""):
		problem = "missing the <path> argument. Name one file or directory to check."
	case len(o.files) > 1:
		problem = fmt.Sprintf("expected one path, got %d. Veto checks one file or directory per command.", len(o.files))
	}
	if problem != "" {
		res := engine.Result{Status: engine.StatusError, Diagnostics: []engine.Diagnostic{{
			Code: engine.CodeUsage, Message: problem + "\n" + usage}}}
		if o.format == "json" {
			stdout.Write(renderJSON(res))
		} else {
			fmt.Fprintf(stderr, "veto: usage error: %s\n\n%s\n", problem, usage)
		}
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		cwd = "/"
	}
	path := ""
	if len(o.files) > 0 {
		path = o.files[0]
	}
	if dir, ok := engine.Directory(path, cwd); ok && !o.stdin {
		return scan(o, dir, cwd, stdout, stderr)
	}
	in := engine.Input{Path: path, Stdin: o.stdin, Cwd: cwd, Config: o.config}
	if o.stdin {
		data, err := io.ReadAll(stdin)
		if err != nil {
			res := engine.Result{Status: engine.StatusError, Diagnostics: []engine.Diagnostic{{
				Code: engine.CodeTargetAccess, Message: "could not read standard input: " + err.Error() + "."}}}
			return emit(o.format, res, stdout, stderr)
		}
		in.Text = data
	}
	return emit(o.format, engine.Check(in), stdout, stderr)
}

func emit(format string, res engine.Result, stdout, stderr io.Writer) int {
	if format == "json" {
		stdout.Write(renderJSON(res))
	} else if res.Status == engine.StatusError {
		stderr.Write(renderTextErrors(res))
	} else {
		stdout.Write(renderText(res))
	}
	return exitCode(res.Status)
}

func exitCode(status string) int {
	switch status {
	case engine.StatusViolations:
		return 1
	case engine.StatusError:
		return 2
	}
	return 0
}

type jsonPos struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type jsonFinding struct {
	File        string  `json:"file"`
	RuleID      string  `json:"rule_id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Resolution  *string `json:"resolution"`
	ConfigFile  string  `json:"config_file"`
	Start       jsonPos `json:"start"`
	End         jsonPos `json:"end"`
	MatchedText string  `json:"matched_text"`
}

type jsonSummary struct {
	ActiveRules   *int `json:"active_rules"`
	FindingCount  int  `json:"finding_count"`
	ViolatedRules int  `json:"violated_rules"`
}

type jsonResult struct {
	SchemaVersion int `json:"schema_version"`
	jsonFile
}

type jsonFile struct {
	File        *string             `json:"file"`
	Status      string              `json:"status"`
	Findings    []jsonFinding       `json:"findings"`
	Diagnostics []engine.Diagnostic `json:"diagnostics"`
	Summary     jsonSummary         `json:"summary"`
}

func renderJSON(res engine.Result) []byte {
	return encodeJSON(jsonResult{SchemaVersion: 1, jsonFile: fileJSON(res)})
}

func encodeJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
	return buf.Bytes()
}

func fileJSON(res engine.Result) jsonFile {
	out := jsonFile{File: res.File, Status: res.Status,
		Findings: []jsonFinding{}, Diagnostics: []engine.Diagnostic{}}
	if res.Diagnostics != nil {
		out.Diagnostics = res.Diagnostics
	}
	for _, f := range res.Findings {
		out.Findings = append(out.Findings, jsonFinding{
			File: *res.File, RuleID: f.Rule.ID, Title: f.Rule.Title,
			Description: f.Rule.Description, Resolution: f.Rule.Resolution,
			ConfigFile:  f.Rule.Config,
			Start:       jsonPos{f.Start.Line, f.Start.Column},
			End:         jsonPos{f.End.Line, f.End.Column},
			MatchedText: f.Matched,
		})
	}
	out.Summary = jsonSummary{ActiveRules: res.ActiveRules, FindingCount: len(res.Findings), ViolatedRules: violatedRules(res.Findings)}
	return out
}

func violatedRules(fs []engine.Finding) int {
	ids := map[string]bool{}
	for _, f := range fs {
		ids[f.Rule.ID] = true
	}
	return len(ids)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func renderText(res engine.Result) []byte {
	var b strings.Builder
	file := *res.File
	switch res.Status {
	case engine.StatusNoRules:
		fmt.Fprintf(&b, "No active rules.\nFile: %s\n", file)
		return []byte(b.String())
	case engine.StatusClean:
		fmt.Fprintf(&b, "No violations found.\nFile: %s\nActive rules: %d\n", file, *res.ActiveRules)
		return []byte(b.String())
	}

	n := writeGroups(&b, file, res.Findings)
	fmt.Fprintf(&b, "Found %s for %s in %s. Active rules: %d.\n",
		plural(len(res.Findings), "finding", "findings"),
		plural(n, "rule", "rules"), file, *res.ActiveRules)
	return []byte(b.String())
}

func writeGroups(b *strings.Builder, file string, findings []engine.Finding) int {
	var order []string
	groups := map[string][]engine.Finding{}
	for _, f := range findings {
		if _, ok := groups[f.Rule.ID]; !ok {
			order = append(order, f.Rule.ID)
		}
		groups[f.Rule.ID] = append(groups[f.Rule.ID], f)
	}
	for _, id := range order {
		fs := groups[id]
		r := fs[0].Rule
		fmt.Fprintf(b, "%s: %s\n", r.ID, r.Title)
		fmt.Fprintf(b, "  config: %s\n", r.Config)
		if r.Description != nil {
			fmt.Fprintf(b, "  description: %s\n", indent(*r.Description))
		}
		if r.Resolution != nil {
			fmt.Fprintf(b, "  resolution: %s\n", indent(*r.Resolution))
		}
		for _, f := range fs {
			fmt.Fprintf(b, "  %s:%s  %s\n", file, Span(f.Start, f.End), strconv.Quote(f.Matched))
		}
		b.WriteString("\n")
	}
	return len(order)
}

func Span(s, e engine.Position) string {
	return fmt.Sprintf("%d:%d-%d:%d", s.Line, s.Column, e.Line, e.Column)
}

func indent(s string) string {
	return strings.ReplaceAll(s, "\n", "\n    ")
}

func renderTextErrors(res engine.Result) []byte {
	var b strings.Builder
	for _, d := range res.Diagnostics {
		writeDiagnostic(&b, d)
	}
	fmt.Fprintf(&b, "veto: the check did not complete. No findings were reported.\n")
	return []byte(b.String())
}

func writeDiagnostic(b *strings.Builder, d engine.Diagnostic) {
	fmt.Fprintf(b, "veto: %s error", strings.ReplaceAll(d.Code, "_", " "))
	if d.File != nil {
		fmt.Fprintf(b, " in %s", *d.File)
		if d.Line != nil {
			fmt.Fprintf(b, ":%d:%d", *d.Line, *d.Column)
		}
	}
	if d.RuleID != nil {
		fmt.Fprintf(b, " (rule %q)", *d.RuleID)
	}
	fmt.Fprintf(b, ": %s\n", d.Message)
}
