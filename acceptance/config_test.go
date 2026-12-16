package acceptance

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type scanReport struct {
	SchemaVersion int     `json:"schema_version"`
	Directory     *string `json:"directory"`
	Status        string  `json:"status"`
	Files         []struct {
		File        *string    `json:"file"`
		Status      string     `json:"status"`
		Findings    []jfinding `json:"findings"`
		Diagnostics []jdiag    `json:"diagnostics"`
	} `json:"files"`
	Diagnostics []jdiag `json:"diagnostics"`
}

func parseScan(t *testing.T, r result, status string, code int) scanReport {
	t.Helper()
	wantCode(t, r, code)
	var s scanReport
	if err := json.Unmarshal([]byte(r.out), &s); err != nil {
		t.Fatalf("stdout is not a scan report: %v\n%s", err, r.out)
	}
	if s.SchemaVersion != 2 || s.Status != status {
		t.Fatalf("schema_version = %d, status = %q, want 2 and %q\n%s", s.SchemaVersion, s.Status, status, r.out)
	}
	return s
}

func stdinReport(t *testing.T, r result, status string, code int) jreport {
	t.Helper()
	wantCode(t, r, code)
	rep := parseReport(t, r.out)
	if rep.Status != status {
		t.Fatalf("status = %q, want %q\n%s", rep.Status, status, r.out)
	}
	return rep
}

func TestC01_ConfigReplacesDiscoveryForFile(t *testing.T) {
	tr := newTree(t)
	tr.write("d/.veto", cfg(rule("a", "foo")))
	tr.write("d/t.md", "foo bar\n")
	rules := tr.write("cfg/rules.json", cfg(rule("b", "bar")))

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "cfg/rules.json", "d/t.md"), "violations", 1)
	expectSpans(t, rep, sp("b", 1, 5, 1, 8, "bar"))
	if rep.Findings[0].ConfigFile != rules {
		t.Errorf("config_file = %q, want %q", rep.Findings[0].ConfigFile, rules)
	}
	if rep.File == nil || *rep.File != tr.p("d/t.md") {
		t.Errorf("file = %v, want %q", rep.File, tr.p("d/t.md"))
	}

	r := tr.run(tr.root, "--config", rules, "d/t.md")
	wantCode(t, r, 1)
	mustContain(t, "stdout", r.out, "b: Title b", "config: "+rules)
	mustNotContain(t, "stdout", r.out, "a: Title a")

	r = tr.run(tr.root, "--config="+rules, "d/t.md")
	wantCode(t, r, 1)
	mustContain(t, "stdout", r.out, "b: Title b")
}

func TestC02_BrokenDiscoveredConfigIsNotRead(t *testing.T) {
	tr := newTree(t)
	tr.write("d/.veto", `{ not json`)
	tr.write("d/t.md", "foo bar\n")
	tr.write("rules.json", cfg(rule("b", "bar")))

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "rules.json", "d/t.md"), "violations", 1)
	expectSpans(t, rep, sp("b", 1, 5, 1, 8, "bar"))
}

func TestC03_ConfigFileShownAsPhysicalPath(t *testing.T) {
	tr := newTree(t)
	real := tr.write("real/rules.json", cfg(rule("b", "bar")))
	tr.symlink(real, "link.json")
	tr.write("t.md", "bar\n")

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "link.json", "t.md"), "violations", 1)
	if rep.Findings[0].ConfigFile != real {
		t.Errorf("config_file = %q, want %q", rep.Findings[0].ConfigFile, real)
	}
}

func TestC04_ConfigReplacesDiscoveryForDirectory(t *testing.T) {
	tr := newTree(t)
	tr.write("d/.veto", cfg(rule("a", "foo")))
	tr.write("d/sub/.veto", cfg(rule("a", "bar")))
	x := tr.write("d/sub/x.md", "foo bar\n")
	tr.write("rules.json", cfg(rule("b", "bar")))

	s := parseScan(t, tr.runJSON(tr.root, "-c", "rules.json", "-r", "d"), "violations", 1)
	if len(s.Files) != 1 || *s.Files[0].File != x {
		t.Fatalf("files = %+v, want only %s", s.Files, x)
	}
	f := s.Files[0].Findings
	if len(f) != 1 || f[0].RuleID != "b" || f[0].MatchedText != "bar" {
		t.Errorf("findings = %+v, want one finding of rule b", f)
	}
}

func TestC05_GlobsMatchRelativeToWorkingDirectory(t *testing.T) {
	tr := newTree(t)
	tr.write("w/docs/t.md", "bar\n")
	tr.write("w/notes/t.md", "bar\n")
	tr.write("x/t.md", "bar\n")
	rules := tr.write("other/rules.json", cfg(ruleF("b", []string{"docs/**"}, "bar")))
	byName := tr.write("other/names.json", cfg(ruleF("c", []string{"*.md"}, "bar")))
	cwd := tr.p("w")

	wantJSON(t, tr.runJSON(cwd, "-c", rules, "docs/t.md"), "violations", 1)
	r := tr.run(cwd, "-c", rules, "notes/t.md")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
	wantJSON(t, tr.runJSON(cwd, "-c", "../other/rules.json", "docs/t.md"), "violations", 1)
	wantJSON(t, tr.runJSON(cwd, "-c", byName, "../x/t.md"), "violations", 1)

	top := tr.write("other/top.json", scoped(`["docs/**"]`, rule("b", "bar")))
	rep := wantJSON(t, tr.runJSON(cwd, "-c", top, "docs/t.md"), "violations", 1)
	expectSpans(t, rep, sp("b", 1, 1, 1, 4, "bar"))
	r = tr.run(cwd, "-c", top, "notes/t.md")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
}

func TestC05_GlobsMatchRelativeToWorkingDirectoryInScan(t *testing.T) {
	tr := newTree(t)
	a := tr.write("w/d/docs/a.md", "bar\n")
	tr.write("w/d/notes/b.md", "bar\n")
	tr.write("other/rules.json", cfg(ruleF("b", []string{"d/docs/**"}, "bar")))

	s := parseScan(t, tr.runJSON(tr.p("w"), "-c", "../other/rules.json", "-r", "d"), "violations", 1)
	var hits []string
	for _, f := range s.Files {
		if len(f.Findings) > 0 {
			hits = append(hits, *f.File)
		}
	}
	if len(hits) != 1 || hits[0] != a {
		t.Fatalf("files with findings = %v, want only %s", hits, a)
	}
	for _, f := range s.Files {
		for _, x := range f.Findings {
			if x.RuleID != "b" {
				t.Errorf("finding rule = %q, want b", x.RuleID)
			}
		}
	}
}

func TestC05_AnchoredGlobSkipsTargetOutsideWorkingDirectory(t *testing.T) {
	tr := newTree(t)
	tr.write("t.md", "bar\n")
	tr.mkdir("w")
	rules := tr.write("rules.json", cfg(ruleF("b", []string{"*/t.md"}, "bar")))

	r := tr.run(tr.p("w"), "-c", rules, "../t.md")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
}

func TestC06_StdinIgnoresGlobs(t *testing.T) {
	tr := newTree(t)
	byRule := tr.write("rule.json", cfg(ruleF("b", []string{"*.go"}, "bar")))
	byFile := tr.write("file.json", scoped(`["*.go"]`, rule("b", "bar")))

	for _, c := range []string{byRule, byFile} {
		rep := stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", c, "--stdin"), "violations", 1)
		expectSpans(t, rep, sp("b", 1, 1, 1, 4, "bar"))
	}

	off := tr.write("off.json", cfg(rule("b", "bar"), `{"id":"d","enabled":false,"title":"T","literals":["bar"]}`))
	rep := stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", off, "--stdin"), "violations", 1)
	expectSpans(t, rep, sp("b", 1, 1, 1, 4, "bar"))
	if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules != 1 {
		t.Errorf("active_rules = %v, want 1", rep.Summary.ActiveRules)
	}
}

func TestC19_GlobsMatchFromASymlinkedWorkingDirectory(t *testing.T) {
	tr := newTree(t)
	tr.write("real/docs/t.md", "bar\n")
	link := tr.symlink(tr.p("real"), "link")
	rules := tr.write("rules.json", cfg(ruleF("b", []string{"docs/**"}, "bar")))

	env := append(baseEnv(), "PWD="+link)
	r := tr.do(vetoBin, link, nil, env, "--format", "json", "-c", rules, "docs/t.md")
	wantJSON(t, r, "violations", 1)
}

func TestC07_StdinWithoutPathIsLabeled(t *testing.T) {
	tr := newTree(t)
	rules := tr.write("rules.json", cfg(rule("b", "bar")))

	rep := stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", rules, "--stdin"), "violations", 1)
	if rep.File == nil || *rep.File != "<stdin>" {
		t.Errorf("file = %v, want <stdin>", rep.File)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].File != "<stdin>" {
		t.Errorf("findings = %+v, want one finding with file <stdin>", rep.Findings)
	}
	if rep.Findings[0].ConfigFile != rules {
		t.Errorf("config_file = %q, want %q", rep.Findings[0].ConfigFile, rules)
	}

	r := tr.runStdin(tr.root, "bar", "-c", rules, "--stdin")
	wantCode(t, r, 1)
	mustContain(t, "stdout", r.out, "<stdin>:1:1-1:4", "in <stdin>.")

	r = tr.runStdin(tr.root, "ok", "-c", rules, "--stdin")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No violations found.", "File: <stdin>")
}

func TestC08_StdinWithoutConfigNeedsPath(t *testing.T) {
	tr := newTree(t)
	r := tr.runStdin(tr.root, "bar", "--stdin")
	wantTextError(t, r, "veto: usage error:", "<path>")

	rules := tr.write("rules.json", cfg(rule("b", "bar")))
	tr.write("scanned.md", "bar\n")
	r = tr.run(tr.root, "-c", rules)
	wantTextError(t, r, "veto: usage error:", "<path>")
}

func TestC09_StdinPathIsOnlyALabel(t *testing.T) {
	tr := newTree(t)
	rules := tr.write("rules.json", cfg(rule("b", "bar")))
	tr.mkdir("folder")
	tr.symlink(tr.p("folder"), "folderlink")
	tr.write("broken/.veto", `{ not json`)

	cases := []struct{ arg, want string }{
		{"folderlink", tr.p("folder")},
		{"nowhere/pr.md", tr.p("nowhere/pr.md")},
		{"folder", tr.p("folder")},
		{"broken/new.md", tr.p("broken/new.md")},
		{"../" + tr.root[strings.LastIndex(tr.root, "/")+1:] + "/a/../pr.md", tr.p("pr.md")},
	}
	for _, c := range cases {
		rep := stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", rules, "--stdin", c.arg), "violations", 1)
		if rep.File == nil || *rep.File != c.want {
			t.Errorf("%s: file = %v, want %q", c.arg, rep.File, c.want)
		}
		if len(rep.Findings) != 1 || rep.Findings[0].File != c.want {
			t.Errorf("%s: findings = %+v, want one finding in %q", c.arg, rep.Findings, c.want)
		}
	}

	r := tr.runStdin(tr.root, "bar", "-c", rules, "--stdin", "nowhere/pr.md")
	wantCode(t, r, 1)
	mustContain(t, "stdout", r.out, tr.p("nowhere/pr.md")+":1:1-1:4")
}

func TestC10_StdinLabelResolvesLinks(t *testing.T) {
	tr := newTree(t)
	rules := tr.write("rules.json", cfg(rule("b", "bar")))
	real := tr.mkdir("real")
	tr.symlink(real, "link")

	rep := stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", rules, "--stdin", "link/new.md"), "violations", 1)
	if rep.File == nil || *rep.File != tr.p("real/new.md") {
		t.Errorf("file = %v, want %q", rep.File, tr.p("real/new.md"))
	}
}

func TestC11_BadConfigArgumentsAreUsageErrors(t *testing.T) {
	tr := newTree(t)
	tr.write("t.md", "bar\n")
	tr.write("r.json", cfg(rule("b", "bar")))

	cases := [][]string{
		{"t.md", "-c"},
		{"t.md", "--config"},
		{"--config=", "t.md"},
		{"-c", "", "t.md"},
		{"-c", "r.json", "--config", "r.json", "t.md"},
		{"-c", "r.json", "--config=r.json", "t.md"},
		{"-c", "r.json", "-c", "r.json", "t.md"},
	}
	for _, args := range cases {
		r := tr.run(tr.root, args...)
		wantTextError(t, r, "veto: usage error:", "--config", "Usage:")
		if !strings.HasPrefix(r.err, "veto: usage error:") {
			t.Errorf("%v: stderr starts with %q", args, r.err)
		}

		rep := wantJSON(t, tr.runJSON(tr.root, args...), "error", 2)
		if !hasCode(rep, "usage") || !strings.Contains(rep.Diagnostics[0].Message, "--config") {
			t.Errorf("%v: diagnostics = %+v, want a usage error that names --config", args, rep.Diagnostics)
		}
	}
}

func TestC12_NextArgumentIsAlwaysTheConfigValue(t *testing.T) {
	tr := newTree(t)
	tr.write("t.md", "bar\n")

	r := tr.runStdin(tr.root, "bar", "-c", "--stdin", "t.md")
	wantTextError(t, r, "config access error", "--stdin")
}

func TestC13_BadConfigFileIsAnError(t *testing.T) {
	tr := newTree(t)
	tr.write("t.md", "bar\n")
	tr.write("syntax.json", `{ not json`)
	tr.write("schema.json", `{"version":1,"rules":[{"id":"b","title":"B"}]}`)
	tr.write("regex.json", cfg(ruleRe("b", "(", "")))
	tr.mkdir("folder")
	tr.symlink(tr.p("gone.json"), "broken.json")

	cases := []struct{ cfg, code string }{
		{"missing.json", "config_access"},
		{"folder", "config_access"},
		{"broken.json", "config_access"},
		{"syntax.json", "config_syntax"},
		{"schema.json", "config_schema"},
		{"regex.json", "regex"},
	}
	for _, c := range cases {
		rep := wantJSON(t, tr.runJSON(tr.root, "-c", c.cfg, "t.md"), "error", 2)
		if len(rep.Diagnostics) != 1 || rep.Diagnostics[0].Code != c.code {
			t.Errorf("%s: codes = %v, want [%s]", c.cfg, codes(rep), c.code)
		}
		if d := rep.Diagnostics[0]; d.File == nil || *d.File != tr.p(c.cfg) {
			t.Errorf("%s: diagnostic file = %v, want %q", c.cfg, d.File, tr.p(c.cfg))
		}

		rep = stdinReport(t, tr.runJSONStdin(tr.root, "bar", "-c", c.cfg, "--stdin"), "error", 2)
		if len(rep.Diagnostics) != 1 || rep.Diagnostics[0].Code != c.code {
			t.Errorf("%s stdin: codes = %v, want [%s]", c.cfg, codes(rep), c.code)
		}
	}

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "missing.json", "gone.md"), "error", 2)
	if !hasCode(rep, "config_access") || !hasCode(rep, "target_access") {
		t.Errorf("config plus target error: codes = %v, want config_access and target_access", codes(rep))
	}

	r := tr.run(tr.root, "-c", "missing.json", "t.md")
	wantTextError(t, r, "config access error", "missing.json")
	r = tr.run(tr.root, "-c", "syntax.json", "t.md")
	wantTextError(t, r, "config syntax error", "syntax.json")
}

func TestC14_BadConfigWithPartlyValidRulesGivesNoFindings(t *testing.T) {
	tr := newTree(t)
	tr.write("t.md", "bar\n")
	tr.write("mixed.json", cfg(rule("b", "bar"), `{"id":"c","title":"C"}`))

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "mixed.json", "t.md"), "error", 2)
	if !hasCode(rep, "config_schema") {
		t.Errorf("codes = %v, want config_schema", codes(rep))
	}
}

func TestC15_BadConfigInDirectoryScanIsOneTopLevelError(t *testing.T) {
	tr := newTree(t)
	tr.write("d/a.md", "bar\n")
	tr.write("d/b.md", "bar\n")
	tr.write("d/c.md", "bar\n")

	s := parseScan(t, tr.runJSON(tr.root, "-c", "missing.json", "-r", "d"), "error", 2)
	if len(s.Files) != 0 {
		t.Errorf("files = %+v, want none", s.Files)
	}
	if len(s.Diagnostics) != 1 || s.Diagnostics[0].Code != "config_access" {
		t.Errorf("diagnostics = %+v, want one config_access", s.Diagnostics)
	}

	r := tr.run(tr.root, "-c", "missing.json", "-r", "d")
	wantCode(t, r, 2)
	mustContain(t, "stderr", r.err, "config access error", "missing.json")
	if strings.Count(r.err, "config access error") != 1 {
		t.Errorf("stderr reports the error more than one time:\n%s", r.err)
	}
	if !strings.HasSuffix(r.err, "veto: the check did not complete. No findings were reported.\n") {
		t.Errorf("stderr must end with the check-level closing line:\n%s", r.err)
	}
	if strings.Contains(r.out, "No files to check") {
		t.Errorf("stdout claims no files to check on a config failure:\n%s", r.out)
	}
	mustContain(t, "stdout", r.out, "Check did not complete.", "Directory:")
}

func TestC15_BadRegexInDirectoryScanEndsTheCheck(t *testing.T) {
	tr := newTree(t)
	tr.write("d/a.md", "bar\n")
	tr.write("regex.json", cfg(ruleRe("b", "(", "")))

	r := tr.run(tr.root, "-c", "regex.json", "d")
	wantCode(t, r, 2)
	if !strings.HasSuffix(r.err, "veto: the check did not complete. No findings were reported.\n") {
		t.Errorf("stderr must end with the check-level closing line:\n%s", r.err)
	}
	mustContain(t, "stdout", r.out, "Check did not complete.")
}

func TestC16_RootInConfigHasNoEffect(t *testing.T) {
	tr := newTree(t)
	tr.write("d/.veto", cfg(rule("a", "foo")))
	tr.write("d/t.md", "foo bar\n")
	rules := tr.write("rules.json", cfgRoot(rule("b", "bar")))

	rep := wantJSON(t, tr.runJSON(tr.root, "-c", "rules.json", "d/t.md"), "violations", 1)
	expectSpans(t, rep, sp("b", 1, 5, 1, 8, "bar"))
	if rep.Findings[0].ConfigFile != rules {
		t.Errorf("config_file = %q, want %q", rep.Findings[0].ConfigFile, rules)
	}
}

func TestC17_DirectoryScanSkipsTheConfigFile(t *testing.T) {
	tr := newTree(t)
	x := tr.write("d/x.md", "foo\n")
	rules := tr.write("d/rules.json", cfg(rule("b", "bar")))
	tr.symlink(rules, "d/link.json")

	s := parseScan(t, tr.runJSON(tr.root, "-c", "d/rules.json", "d"), "clean", 0)
	if len(s.Files) != 1 || *s.Files[0].File != x {
		t.Errorf("files = %+v, want only %s", s.Files, x)
	}
}

func TestC17_DirectoryScanSkipsAHardLinkToTheConfigFile(t *testing.T) {
	tr := newTree(t)
	x := tr.write("d/x.md", "foo\n")
	rules := tr.write("other/rules.json", cfg(rule("b", "bar")))
	if err := os.Link(rules, tr.p("d/hard.json")); err != nil {
		t.Fatal(err)
	}

	s := parseScan(t, tr.runJSON(tr.root, "-c", rules, "d"), "clean", 0)
	if len(s.Files) != 1 || *s.Files[0].File != x {
		t.Errorf("files = %+v, want only %s", s.Files, x)
	}
}

func TestC18_ConfigWorksWithRecurse(t *testing.T) {
	tr := newTree(t)
	tr.write("d/top.md", "bar\n")
	tr.write("d/sub/deep.md", "bar\n")
	tr.write("rules.json", cfg(rule("b", "bar")))

	s := parseScan(t, tr.runJSON(tr.root, "-c", "rules.json", "d"), "violations", 1)
	if len(s.Files) != 1 || *s.Files[0].File != tr.p("d/top.md") {
		t.Errorf("files = %+v, want only d/top.md", s.Files)
	}
	s = parseScan(t, tr.runJSON(tr.root, "-c", "rules.json", "-r", "d"), "violations", 1)
	if len(s.Files) != 2 {
		t.Errorf("files = %+v, want 2 with -r", s.Files)
	}
}

func TestC20_ConfigScanDoesNotReadDiscoveredConfigOfUnreadableFile(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	rules := tr.write("rules.json", cfg(rule("b", "bar")))
	tr.write("d/.veto", `{ not json`)
	x := tr.write("d/x.md", "bar\n")
	if err := os.Chmod(x, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(x, 0o644) })

	s := parseScan(t, tr.runJSON(tr.root, "-c", rules, "d"), "error", 2)
	if len(s.Files) != 1 {
		t.Fatalf("files = %+v, want one", s.Files)
	}
	var got []string
	for _, d := range s.Files[0].Diagnostics {
		got = append(got, d.Code)
	}
	if len(got) != 1 || got[0] != "target_access" {
		t.Errorf("file diagnostic codes = %v, want [target_access]", got)
	}
}

func TestC21_BrokenDiscoveredConfigLinkIsAnError(t *testing.T) {
	tr := newTree(t)
	tr.write("w/t.md", "bar\n")
	tr.symlink(tr.p("w/gone"), "w/.veto")

	rep := wantJSON(t, tr.runJSON(tr.root, "w/t.md"), "error", 2)
	if len(rep.Diagnostics) != 1 || rep.Diagnostics[0].Code != "config_access" {
		t.Errorf("codes = %v, want [config_access]", codes(rep))
	}
}

func TestC22_DiscoveredConfigDirectoryKeepsItsOwnAdvice(t *testing.T) {
	tr := newTree(t)
	tr.write("w/t.md", "bar\n")
	tr.mkdir("w/.veto")

	rep := wantJSON(t, tr.runJSON(tr.root, "w/t.md"), "error", 2)
	if len(rep.Diagnostics) != 1 || rep.Diagnostics[0].Code != "config_access" {
		t.Fatalf("codes = %v, want [config_access]", codes(rep))
	}
	mustContain(t, "message", rep.Diagnostics[0].Message, "Replace it with a .veto file or rename the directory.")
	mustNotContain(t, "message", rep.Diagnostics[0].Message, "Name a rule file")
}
