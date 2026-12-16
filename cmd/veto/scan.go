package main

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/LeverageSoftwareGroup/veto/internal/engine"
	"github.com/LeverageSoftwareGroup/veto/internal/gitignore"
)

func scan(o options, dir, cwd string, stdout, stderr io.Writer) int {
	in := engine.ScanInput{Dir: dir, Recursive: o.recurse, Config: o.config, Cwd: cwd}
	if o.gitignore {
		git, err := gitignore.Find()
		if err != nil {
			problem := "--gitignore needs git. Install git or remove --gitignore."
			if o.format == "json" {
				res := engine.ScanResult{Directory: &dir, Recursive: o.recurse, Status: engine.StatusError,
					Diagnostics: []engine.Diagnostic{{Code: engine.CodeUsage, Message: problem + "\n" + usage}}}
				stdout.Write(renderScanJSON(res))
			} else {
				fmt.Fprintf(stderr, "veto: usage error: %s\n\n%s\n", problem, usage)
			}
			return 2
		}
		in.Ignorer = git
	}
	res := engine.Scan(in)
	if o.format == "json" {
		stdout.Write(renderScanJSON(res))
	} else {
		out, errs := renderScanText(res)
		stdout.Write(out)
		stderr.Write(errs)
	}
	return exitCode(res.Status)
}

type jsonSkipped struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

type jsonScanSummary struct {
	FilesChecked      int `json:"files_checked"`
	FilesWithFindings int `json:"files_with_findings"`
	FilesWithErrors   int `json:"files_with_errors"`
	FilesSkipped      int `json:"files_skipped"`
	FindingCount      int `json:"finding_count"`
	ViolatedRules     int `json:"violated_rules"`
}

type jsonScan struct {
	SchemaVersion int                 `json:"schema_version"`
	Directory     *string             `json:"directory"`
	Recursive     bool                `json:"recursive"`
	Status        string              `json:"status"`
	Files         []jsonFile          `json:"files"`
	Skipped       []jsonSkipped       `json:"skipped"`
	Diagnostics   []engine.Diagnostic `json:"diagnostics"`
	Summary       jsonScanSummary     `json:"summary"`
}

type scanCounts struct {
	withFindings, withErrors, findings, rules int
}

func countScan(res engine.ScanResult) scanCounts {
	var c scanCounts
	var all []engine.Finding
	for _, f := range res.Files {
		switch f.Status {
		case engine.StatusViolations:
			c.withFindings++
		case engine.StatusError:
			c.withErrors++
		}
		all = append(all, f.Findings...)
	}
	c.findings, c.rules = len(all), violatedRules(all)
	return c
}

func renderScanJSON(res engine.ScanResult) []byte {
	c := countScan(res)
	out := jsonScan{SchemaVersion: 2, Directory: res.Directory, Recursive: res.Recursive, Status: res.Status,
		Files: []jsonFile{}, Skipped: []jsonSkipped{}, Diagnostics: []engine.Diagnostic{},
		Summary: jsonScanSummary{FilesChecked: len(res.Files), FilesWithFindings: c.withFindings,
			FilesWithErrors: c.withErrors, FilesSkipped: len(res.Skipped), FindingCount: c.findings, ViolatedRules: c.rules}}
	for _, f := range res.Files {
		out.Files = append(out.Files, fileJSON(f))
	}
	for _, s := range res.Skipped {
		out.Skipped = append(out.Skipped, jsonSkipped{s, "not_text"})
	}
	if res.Diagnostics != nil {
		out.Diagnostics = res.Diagnostics
	}
	return encodeJSON(out)
}

func renderScanText(res engine.ScanResult) ([]byte, []byte) {
	c := countScan(res)
	var b strings.Builder
	for _, f := range res.Files {
		if f.Status == engine.StatusViolations {
			writeGroups(&b, *f.File, f.Findings)
		}
	}
	for _, s := range res.Skipped {
		fmt.Fprintf(&b, "Skipped (not UTF-8 text): %s\n", s)
	}
	anyActive := false
	for _, f := range res.Files {
		if f.Status == engine.StatusClean || f.Status == engine.StatusViolations {
			anyActive = true
		}
	}
	switch {
	case c.findings > 0:
		fmt.Fprintf(&b, "Found %s for %s in %s. Files checked: %d.\n",
			plural(c.findings, "finding", "findings"), plural(c.rules, "rule", "rules"),
			plural(c.withFindings, "file", "files"), len(res.Files))
	case len(res.Files) > 0 && c.withErrors == len(res.Files):
		fmt.Fprintf(&b, "No files completed.\nDirectory: %s\nFiles checked: %d\n", *res.Directory, len(res.Files))
	case res.ConfigFailed:
		fmt.Fprintf(&b, "Check did not complete.\nDirectory: %s\n", *res.Directory)
	case len(res.Files) == 0:
		fmt.Fprintf(&b, "No files to check.\nDirectory: %s\n", *res.Directory)
	case anyActive:
		fmt.Fprintf(&b, "No violations found.\nDirectory: %s\nFiles checked: %d\n", *res.Directory, len(res.Files))
	default:
		fmt.Fprintf(&b, "No active rules.\nDirectory: %s\nFiles checked: %d\n", *res.Directory, len(res.Files))
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(&b, "Skipped: %d\n", len(res.Skipped))
	}
	return []byte(b.String()), renderScanErrors(res, c)
}

func renderScanErrors(res engine.ScanResult, c scanCounts) []byte {
	failed := c.withErrors
	if len(res.Diagnostics) > 0 {
		failed++
	}
	if failed == 0 {
		return nil
	}
	diags := append([]engine.Diagnostic{}, res.Diagnostics...)
	for _, f := range res.Files {
		diags = append(diags, f.Diagnostics...)
	}
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if fa, fb := deref(a.File), deref(b.File); fa != fb {
			return fa < fb
		}
		if la, lb := derefInt(a.Line), derefInt(b.Line); la != lb {
			return la < lb
		}
		return derefInt(a.Column) < derefInt(b.Column)
	})
	var b strings.Builder
	seen := map[string]bool{}
	for _, d := range diags {
		var line strings.Builder
		writeDiagnostic(&line, d)
		if !seen[line.String()] {
			seen[line.String()] = true
			b.WriteString(line.String())
		}
	}
	if res.ConfigFailed {
		b.WriteString("veto: the check did not complete. No findings were reported.\n")
	} else {
		fmt.Fprintf(&b, "veto: %s did not complete. Their findings are not reported.\n", plural(failed, "file", "files"))
	}
	return []byte(b.String())
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
