package acceptance

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestR01_FormatSpellingsAndOptionOrder(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", ";")))
	tr.write("p/f.txt", "a;\n")
	orders := [][]string{
		{"--format", "json", "f.txt"},
		{"--format=json", "f.txt"},
		{"f.txt", "--format", "json"},
		{"f.txt", "--format=json"},
	}
	for _, args := range orders {
		rep := wantJSON(t, tr.run(tr.p("p"), args...), "violations", 1)
		expectSpans(t, rep, sp("r", 1, 2, 1, 3, ";"))
	}
	for _, args := range [][]string{{"--format", "text", "f.txt"}, {"--format=text", "f.txt"}, {"f.txt", "--format", "text"}} {
		r := tr.run(tr.p("p"), args...)
		wantCode(t, r, 1)
		if json.Valid([]byte(r.out)) {
			t.Errorf("%v: text format produced JSON", args)
		}
	}
	for _, args := range [][]string{{"--stdin", "f.txt"}, {"f.txt", "--stdin"}} {
		r := tr.runStdin(tr.p("p"), "no semicolon here\n", args...)
		wantCode(t, r, 0)
	}
}

func TestR01_MalformedFormatIsTextUsageError(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", ";")))
	tr.write("p/f.txt", "a;\n")
	for _, args := range [][]string{
		{"--format", "xml", "f.txt"},
		{"--format=xml", "f.txt"},
		{"f.txt", "--format"},
		{"--format=", "f.txt"},
		{"--format", "json", "--format", "xml", "f.txt"},
	} {
		wantTextError(t, tr.run(tr.p("p"), args...), "Usage:")
	}
}

func TestR01_JSONUsageErrorsUseEnvelope(t *testing.T) {
	tr := newTree(t)
	tr.write("p/a.txt", "x\n")
	tr.write("p/b.txt", "x\n")
	for _, args := range [][]string{
		{"--format", "json"},
		{"--format=json"},
		{"--format", "json", "a.txt", "b.txt"},
		{"--format", "json", "--bogus", "a.txt"},
		{"a.txt", "--bogus", "--format=json"},
	} {
		r := tr.run(tr.p("p"), args...)
		rep := wantJSON(t, r, "error", 2)
		if !hasCode(rep, "usage") {
			t.Errorf("%v: codes = %v, want usage", args, codes(rep))
		}
	}
}

func TestR01_HelpAndVersionStayPlainText(t *testing.T) {
	tr := newTree(t)
	for _, args := range [][]string{{"--format", "json", "--help"}, {"--help", "--format=json"}, {"--format", "json", "--version"}} {
		r := tr.run(tr.root, args...)
		wantCode(t, r, 0)
		if json.Valid([]byte(r.out)) || strings.TrimSpace(r.out) == "" {
			t.Errorf("%v: want plain text, got %q", args, r.out)
		}
	}
}

func TestR02_StdinTargetValidation(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.mkdir("p/adir")

	rep := wantJSON(t, tr.runJSONStdin(tr.p("p"), "bad", "adir", "--stdin"), "error", 2)
	if !hasCode(rep, "target_access") {
		t.Errorf("directory target: codes = %v", codes(rep))
	}
	rep = wantJSON(t, tr.runJSONStdin(tr.p("p"), "ok \xff\xfe", "x.txt", "--stdin"), "error", 2)
	if !hasCode(rep, "target_encoding") {
		t.Errorf("invalid UTF-8 on stdin: codes = %v", codes(rep))
	}
	wantTextError(t, tr.runStdin(tr.p("p"), "ok \xff", "x.txt", "--stdin"), "x.txt")
}

func TestR02_StdinNearestExistingAncestorIsResolved(t *testing.T) {
	tr := newTree(t)
	tr.write("real/.veto", cfg(rule("r", "bad")))
	tr.symlink(tr.p("real"), "link")
	rep := wantJSON(t, tr.runJSONStdin(tr.root, "bad", "link/new/dir/x.txt", "--stdin"), "violations", 1)
	if rep.File == nil || *rep.File != tr.p("real/new/dir/x.txt") {
		t.Errorf("file = %v, want %q", rep.File, tr.p("real/new/dir/x.txt"))
	}
	if rep.Findings[0].ConfigFile != tr.p("real/.veto") {
		t.Errorf("config_file = %q", rep.Findings[0].ConfigFile)
	}
}

func TestR03_DotDotAfterSymlinkResolvesPhysically(t *testing.T) {
	tr := newTree(t)
	tr.write("real/proj/.veto", cfg(rule("r", "bad")))
	real := tr.write("real/proj/file.txt", "bad\n")
	tr.mkdir("real/proj/sub")
	tr.symlink(tr.p("real/proj/sub"), "home/link")

	check := func(name string, r result, want string) {
		t.Helper()
		rep := wantJSON(t, r, "violations", 1)
		if rep.File == nil || *rep.File != want {
			t.Errorf("%s: file = %v, want %q", name, rep.File, want)
		}
	}
	check("existing target", tr.runJSON(tr.p("home"), "link/../file.txt"), real)
	check("cwd through the link", tr.runJSON(tr.p("home/link"), "../file.txt"), real)
	check("missing target with --stdin", tr.runJSONStdin(tr.p("home"), "bad", "link/../new.txt", "--stdin"), tr.p("real/proj/new.txt"))
	check("absolute missing target with --stdin", tr.runJSONStdin(tr.root, "bad", tr.p("home/link")+"/../new.txt", "--stdin"), tr.p("real/proj/new.txt"))
}

func TestR03_ConfigSymlinkSuppliesContentButKeepsPath(t *testing.T) {
	tr := newTree(t)
	tr.write("store/rules.json", cfg(rule("r", "bad")))
	link := tr.symlink(tr.p("store/rules.json"), "p/.veto")
	tr.write("p/f.txt", "bad\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	if rep.Findings[0].ConfigFile != link {
		t.Errorf("config_file = %q, want the .veto path %q", rep.Findings[0].ConfigFile, link)
	}
}

func TestR03_ConfigDirectoryIsAccessError(t *testing.T) {
	tr := newTree(t)
	tr.mkdir("p/.veto")
	tr.write("p/f.txt", "x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_access") {
		t.Errorf("codes = %v, want config_access", codes(rep))
	}
	wantTextError(t, tr.run(tr.p("p"), "f.txt"), tr.p("p/.veto"))
}

func TestR03_UnreadableConfigAndTarget(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	tr := newTree(t)
	cfgPath := tr.write("p/.veto", cfg(rule("r", "bad")))
	target := tr.write("p/f.txt", "bad\n")
	tr.write("q/f.txt", "bad\n")
	secret := tr.write("q/secret.txt", "bad\n")
	t.Cleanup(func() { _ = os.Chmod(cfgPath, 0o644); _ = os.Chmod(secret, 0o644) })
	if err := os.Chmod(cfgPath, 0); err != nil {
		t.Fatal(err)
	}
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_access") {
		t.Errorf("codes = %v, want config_access", codes(rep))
	}
	_ = target
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	rep = wantJSON(t, tr.runJSON(tr.p("q"), "secret.txt"), "error", 2)
	if !hasCode(rep, "target_access") {
		t.Errorf("codes = %v, want target_access", codes(rep))
	}
}

func TestR05_DistinctIDsWithSameTitleStayDistinct(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "one", Title: "Same", Lits: []string{"x"}}.J(), R{ID: "two", Title: "Same", Lits: []string{"x"}}.J()))
	tr.write("p/f.txt", "x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("one", 1, 1, 1, 2, "x"), sp("two", 1, 1, 1, 2, "x"))
}

func TestR05_RulesAccumulateAcrossLevels(t *testing.T) {
	tr := newTreeCfg(t, cfgRoot(rule("lvl0", "a")))
	tr.write("p/.veto", cfg(rule("lvl1", "b")))
	tr.write("p/q/.veto", cfg(rule("lvl2", "c")))
	tr.write("p/q/f.txt", "abc\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p/q"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("lvl0", 1, 1, 1, 2, "a"), sp("lvl1", 1, 2, 1, 3, "b"), sp("lvl2", 1, 3, 1, 4, "c"))
	if *rep.Summary.ActiveRules != 3 {
		t.Errorf("active_rules = %d", *rep.Summary.ActiveRules)
	}
}

func TestR06_DisableUnknownIDIsValid(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(`{"id":"never-defined","enabled":false}`, rule("r", "bad")))
	tr.write("p/f.txt", "bad\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	if *rep.Summary.ActiveRules != 1 {
		t.Errorf("active_rules = %d", *rep.Summary.ActiveRules)
	}
}

func TestR06_DisabledRuleAcceptsFullFields(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "r", Off: true, Title: "T", Desc: "d", Files: []string{"*.md"}, Lits: []string{"bad"}, Re: []Re{{"b+", "i"}}}.J()))
	tr.write("p/f.md", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("p"), "f.md"), "no_rules", 0)
}

func TestR07_GlobRules(t *testing.T) {
	cases := []struct {
		glob, path string
		match      bool
	}{
		{"*.md", "a.md", true},
		{"*.md", "docs/deep/a.md", true},
		{"*.md", "A.MD", true},
		{"*.md", "a.mdx", false},
		{"*.md", "md", false},
		{"README", "a/b/README", true},
		{"README", "README.md", false},
		{"docs/*.md", "docs/a.md", true},
		{"docs/*.md", "docs/x/a.md", false},
		{"docs/*.md", "other/docs/a.md", false},
		{"docs/**/*.md", "docs/a.md", true},
		{"docs/**/*.md", "docs/x/y/a.md", true},
		{"docs/**", "docs/x/y/a.md", true},
		{"**/*.md", "a.md", true},
		{"**/*.md", "x/y/a.md", true},
		{"?.md", "a.md", true},
		{"?.md", "ab.md", false},
		{"x?y/z.md", "xay/z.md", true},
		{"x?y/z.md", "x/y/z.md", false},
		{"src/*", "src/a.cs", true},
		{"src/*", "src/d/a.cs", false},
		{"SRC/**/*.CS", "src/a/b.cs", true},
		{"s*c/a.cs", "src/a.cs", true},
		{"s*c/a.cs", "s/x/c/a.cs", false},
		{"/a.md", "a.md", true},
		{"/a.md", "deep/a.md", false},
		{"/docs/*.md", "docs/a.md", true},
	}
	for i, c := range cases {
		t.Run(c.glob+"__"+c.path, func(t *testing.T) {
			tr := newTree(t)
			dir := "g" + string(rune('a'+i%26)) + string(rune('a'+i/26))
			tr.write(dir+"/.veto", cfg(ruleF("r", []string{c.glob}, "bad")))
			tr.write(dir+"/"+c.path, "bad\n")
			full := tr.p(dir + "/" + c.path)
			r := tr.runJSON(tr.p(dir), c.path)
			if c.match {
				wantJSON(t, r, "violations", 1)
			} else {
				wantJSON(t, r, "no_rules", 0)
			}
			_ = full
		})
	}
}

func TestR07_GlobIsRelativeToDefiningConfigNotNearest(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleF("r", []string{"docs/*.md"}, "bad")))
	tr.write("p/sub/.veto", cfg(ruleF("other", []string{"x"}, "never")))
	tr.write("p/docs/a.md", "bad\n")
	tr.write("p/sub/docs/a.md", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("p/docs"), "a.md"), "violations", 1)
	wantJSON(t, tr.runJSON(tr.p("p/sub/docs"), "a.md"), "no_rules", 0)
}

func configError(t *testing.T, content string) jdiag {
	t.Helper()
	tr := newTree(t)
	cfgPath := tr.write("p/.veto", content)
	tr.write("p/f.txt", "bad\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_syntax") {
		t.Errorf("codes = %v, want config_syntax\nconfig: %q", codes(rep), content)
	}
	d := rep.Diagnostics[0]
	if d.File == nil || *d.File != cfgPath {
		t.Errorf("diagnostic file = %v, want %q", d.File, cfgPath)
	}
	return d
}

func TestR08_InvalidSyntaxForms(t *testing.T) {
	cases := map[string]string{
		"hash-after-token":        "{\"version\":1, # c\n\"rules\":[]}",
		"slash-after-token":       "{\"version\":1, // c\n\"rules\":[]}",
		"dash-after-token":        "{\"version\":1, -- c\n\"rules\":[]}",
		"trailing-comma-array":    `{"version":1,"rules":[],}`,
		"trailing-comma-in-rules": `{"version":1,"rules":[{"id":"r","title":"T","literals":["a",]}]}`,
		"single-quotes":           `{'version':1,'rules':[]}`,
		"unterminated-block":      "{\"version\":1,\"rules\":[]}\n/* never closed",
		"unterminated-string":     "{\"version\":1,\n\"rules\":[\"abc]}",
		"block-comments-nest-not": `{"version":1,"rules":[ /* a /* b */ x */ ]}`,
		"block-comment-joins-not": `{"version":1,"root":tr/**/ue,"rules":[]}`,
		"junk-after-document":     `{"version":1,"rules":[]} x`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) { configError(t, content) })
	}
}

func TestR08_NestingDepthLimit(t *testing.T) {
	nested := func(brackets int) string {
		return `{"version":1,"rules":` + strings.Repeat("[", brackets) + strings.Repeat("]", brackets) + `}`
	}
	tr := newTree(t)
	tr.write("ok/.veto", nested(99))
	tr.write("ok/f.txt", "x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("ok"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_schema") || hasCode(rep, "config_syntax") {
		t.Errorf("level 100: codes = %v, want config_schema only", codes(rep))
	}
	tr.write("deep/.veto", nested(100))
	tr.write("deep/f.txt", "x\n")
	rep = wantJSON(t, tr.runJSON(tr.p("deep"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_syntax") {
		t.Fatalf("level 101: codes = %v, want config_syntax", codes(rep))
	}
	mustContain(t, "message", rep.Diagnostics[0].Message, "100 levels")
}

func TestR08_ErrorColumnAfterNonASCIIBlockComment(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", `{"version":1, /* éé */ "bogus":1,"rules":[]}`)
	tr.write("p/f.txt", "x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
	d := rep.Diagnostics[0]
	if d.Line == nil || d.Column == nil {
		t.Fatalf("diagnostic has no position: %+v", d)
	}
	if *d.Line != 1 || *d.Column != 24 {
		t.Errorf("position = %d:%d, want 1:24", *d.Line, *d.Column)
	}
}

func TestR08_ErrorLocationsRefToOriginalFile(t *testing.T) {
	d := configError(t, "{\n/* a\nb */ \"version\": 1 // c\n,\"rules\": []}")
	if d.Line == nil || *d.Line != 3 {
		t.Errorf("line = %v, want 3", d.Line)
	}
	d = configError(t, "{\"version\":1,\n\"rules\":[]}\n/* never closed")
	if d.Line == nil || *d.Line != 3 {
		t.Errorf("unterminated block comment line = %v, want 3", d.Line)
	}
	d = configError(t, "# a\n// b\n-- c\n{\"version\":1,\n\"rules\":[\"abc]}")
	if d.Line == nil || *d.Line != 5 {
		t.Errorf("unterminated string line = %v, want 5", d.Line)
	}
	tr := newTree(t)
	tr.write("p/.veto", "# c\n/* x\ny */\n{\n  \"version\": 1,\n  \"bogus\": true,\n  \"rules\": []\n}\n")
	tr.write("p/f.txt", "x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_schema") {
		t.Fatalf("codes = %v", codes(rep))
	}
	if l := rep.Diagnostics[0].Line; l == nil || *l != 6 {
		t.Errorf("unknown-field line = %v, want 6", l)
	}
}

func TestR08_JSONEscapesAndBlockCommentSpacing(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", `{"version":1,"rules":[{"id":"r","title":"T!","literals":["A\n","q"/**/,/**/"z"]}]}`)
	tr.write("p/f.txt", "xA\ny z q\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 2, 2, 1, "A\n"), sp("r", 2, 3, 2, 4, "z"), sp("r", 2, 5, 2, 6, "q"))
	if rep.Findings[0].Title != "T!" {
		t.Errorf("title = %q, want T!", rep.Findings[0].Title)
	}
}

func TestR09_ConfigBOMAcceptedAndBadUTF8Rejected(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", "\xef\xbb\xbf"+cfg(rule("r", "bad")))
	tr.write("p/f.txt", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)

	tr.write("q/.veto", "{\"version\":1,\"rules\":[{\"id\":\"r\",\"title\":\"\xff\",\"literals\":[\"a\"]}]}")
	tr.write("q/f.txt", "a\n")
	rep := wantJSON(t, tr.runJSON(tr.p("q"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_syntax", "config_schema", "config_access") {
		t.Errorf("codes = %v", codes(rep))
	}
}

func TestR09_OverriddenAndNonMatchingRulesAreStillValidated(t *testing.T) {
	tr := newTree(t)
	parentCfg := tr.write("p/.veto", cfg(ruleRe("r", "(", "")))
	tr.write("p/c/.veto", cfg(rule("r", "bad")))
	tr.write("p/c/f.txt", "bad\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "error", 2)
	if !hasCode(rep, "regex") || *rep.Diagnostics[0].File != parentCfg {
		t.Errorf("diagnostics = %+v", rep.Diagnostics)
	}
	tr.write("q/.veto", cfg(R{ID: "r", Files: []string{"*.md"}, Re: []Re{{"(", ""}}}.J()))
	tr.write("q/f.txt", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("q"), "f.txt"), "error", 2)
	tr.write("q/empty.txt", "")
	wantJSON(t, tr.runJSON(tr.p("q"), "empty.txt"), "error", 2)
}

func TestR10_LiteralsAreExactAndUnnormalized(t *testing.T) {
	cases := []struct {
		name, lit, text string
		want            []span
	}{
		{"dot-star", ".*", "x.*y xay", []span{sp("r", 1, 2, 1, 4, ".*")}},
		{"plus", "a+b", "a+b aab", []span{sp("r", 1, 1, 1, 4, "a+b")}},
		{"paren", "(", "f(x)", []span{sp("r", 1, 2, 1, 3, "(")}},
		{"class", "[a-z]", "[a-z] b", []span{sp("r", 1, 1, 1, 6, "[a-z]")}},
		{"backslash", `\`, `a\b`, []span{sp("r", 1, 2, 1, 3, `\`)}},
		{"anchors", "^$", "x^$y ab", []span{sp("r", 1, 2, 1, 4, "^$")}},
		{"precomposed-vs-decomposed", "é", "é é", []span{sp("r", 1, 4, 1, 5, "é")}},
		{"decomposed-vs-precomposed", "é", "é é", []span{sp("r", 1, 3, 1, 5, "é")}},
		{"non-overlapping-pairs", "aa", "aaaa", []span{sp("r", 1, 1, 1, 3, "aa"), sp("r", 1, 3, 1, 5, "aa")}},
		{"non-overlapping-odd", "aa", "aaa", []span{sp("r", 1, 1, 1, 3, "aa")}},
		{"across-lines", "a\nb", "xa\nb", []span{sp("r", 1, 2, 2, 2, "a\nb")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newTree(t)
			tr.write("p/.veto", cfg(rule("r", c.lit)))
			tr.write("p/f.txt", c.text)
			expectSpans(t, wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1), c.want...)
		})
	}
}

func TestR11_LeftmostFirstAndUnicode(t *testing.T) {
	cases := []struct {
		name, pattern, text string
		want                []span
	}{
		{"first-alternative-wins", `a|ab`, "ab", []span{sp("r", 1, 1, 1, 2, "a")}},
		{"longer-alternative-first", `ab|a`, "ab", []span{sp("r", 1, 1, 1, 3, "ab")}},
		{"dot-is-one-code-point", `.`, "é", []span{sp("r", 1, 1, 1, 2, "é")}},
		{"unicode-class", `\p{Greek}+`, "αβγ x", []span{sp("r", 1, 1, 1, 4, "αβγ")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newTree(t)
			tr.write("p/.veto", cfg(ruleRe("r", c.pattern, "")))
			tr.write("p/f.txt", c.text)
			expectSpans(t, wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1), c.want...)
		})
	}
}

func TestR12_EmptyMatchesContributeNothing(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleRe("r", "a*", "")))
	tr.write("p/f.txt", "baab\n")
	tr.write("p/g.txt", "bcd\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 2, 1, 4, "aa"))
	wantJSON(t, tr.runJSON(tr.p("p"), "g.txt"), "clean", 0)

	tr.write("q/.veto", cfg(R{ID: "r", Re: []Re{{"^", "m"}, {`\b`, ""}, {"x*", ""}}}.J()))
	tr.write("q/f.txt", "ab\ncd\n")
	wantJSON(t, tr.runJSON(tr.p("q"), "f.txt"), "clean", 0)
}

func TestR12_DifferentSpansFromDifferentPatternsStaySeparate(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "r", Lits: []string{"ab"}, Re: []Re{{"bc", ""}}}.J()))
	tr.write("p/f.txt", "abc\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 1, 1, 3, "ab"), sp("r", 1, 2, 1, 4, "bc"))
	if rep.Summary.FindingCount != 2 || rep.Summary.ViolatedRules != 1 {
		t.Errorf("summary = %+v", rep.Summary)
	}
}

func TestR13_PositionDetails(t *testing.T) {
	cases := []struct {
		name, lit, text string
		want            span
	}{
		{"bom-has-no-column", ";", "\ufeffabc;", sp("r", 1, 4, 1, 5, ";")},
		{"bom-excluded-from-match", "abc", "\ufeffabc;", sp("r", 1, 1, 1, 4, "abc")},
		{"lone-cr-is-text", ";", "a\rb;", sp("r", 1, 4, 1, 5, ";")},
		{"lone-cr-match", "\r", "a\rb", sp("r", 1, 2, 1, 3, "\r")},
		{"crlf-is-one-break", ";", "a\r\nb;", sp("r", 2, 2, 2, 3, ";")},
		{"crlf-match-ends-next-line", "\r\n", "x\r\ny", sp("r", 1, 2, 2, 1, "\r\n")},
		{"match-ends-inside-crlf", "x\r", "ax\r\nb", sp("r", 1, 2, 1, 3, "x\r")},
		{"lf-match-ends-next-line", ";\n", "x;\ny", sp("r", 1, 2, 2, 1, ";\n")},
		{"tab-is-one-column", ";", "\t;", sp("r", 1, 2, 1, 3, ";")},
		{"combining-mark-counts", ";", "é;", sp("r", 1, 3, 1, 4, ";")},
		{"astral-is-one-column", ";", "\U0001F600;", sp("r", 1, 2, 1, 3, ";")},
		{"third-line", "abc", "x\n\nabc", sp("r", 3, 1, 3, 4, "abc")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newTree(t)
			tr.write("p/.veto", cfg(rule("r", c.lit)))
			tr.write("p/f.txt", c.text)
			expectSpans(t, wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1), c.want)
		})
	}
}

func TestR14_GroupAndFindingOrder(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("zeta", "A"), rule("mid", "A"), rule("alpha", "B"), rule("multi", "x")))
	tr.write("p/f.txt", "A B x x x\n")
	r := tr.run(tr.p("p"), "f.txt")
	wantCode(t, r, 1)
	var idx []int
	for _, title := range []string{"Title mid", "Title zeta", "Title alpha", "Title multi"} {
		i := strings.Index(r.out, title)
		if i < 0 {
			t.Fatalf("missing %q in:\n%s", title, r.out)
		}
		idx = append(idx, i)
	}
	for i := 1; i < len(idx); i++ {
		if idx[i-1] >= idx[i] {
			t.Errorf("group order wrong (mid, zeta, alpha, multi expected):\n%s", r.out)
			break
		}
	}
	a, b, c := strings.Index(r.out, "1:5-1:6"), strings.Index(r.out, "1:7-1:8"), strings.Index(r.out, "1:9-1:10")
	if !(a >= 0 && a < b && b < c) {
		t.Errorf("occurrences of one group not in source order:\n%s", r.out)
	}
}

func TestR14_JSONOrderByStartEndRule(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("b", "abc"), rule("a", "ab"), rule("c", "ab"), rule("d", "x")))
	tr.write("p/f.txt", "abc x\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep,
		sp("a", 1, 1, 1, 3, "ab"), sp("c", 1, 1, 1, 3, "ab"), sp("b", 1, 1, 1, 4, "abc"), sp("d", 1, 5, 1, 6, "x"))
}

func TestR15_DescriptionAndResolutionNullWhenAbsent(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "d", Desc: "only desc", Lits: []string{"a"}}.J(), R{ID: "r", Res: "only res", Lits: []string{"b"}}.J()))
	tr.write("p/f.txt", "ab\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	d, r := rep.Findings[0], rep.Findings[1]
	if d.RuleID != "d" || d.Description == nil || *d.Description != "only desc" || d.Resolution != nil {
		t.Errorf("finding d: %+v", d)
	}
	if r.RuleID != "r" || r.Resolution == nil || *r.Resolution != "only res" || r.Description != nil {
		t.Errorf("finding r: %+v", r)
	}
	if !strings.Contains(tr.run(tr.p("p"), "f.txt").out, "only desc") {
		t.Errorf("text output lacks the description")
	}
}

func TestR16_EmptyTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("ok/.veto", cfg(rule("r", "bad")))
	tr.write("ok/empty.txt", "")
	wantJSON(t, tr.runJSON(tr.p("ok"), "empty.txt"), "clean", 0)
	tr.write("inv/.veto", "{")
	tr.write("inv/empty.txt", "")
	wantJSON(t, tr.runJSON(tr.p("inv"), "empty.txt"), "error", 2)
	wantCode(t, tr.run(tr.p("inv"), "empty.txt"), 2)
}

func TestR17_CleanMessageNamesFileAndRuleCount(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(
		rule("a", "no1"), rule("b", "no2"), rule("c", "no3"),
		R{ID: "d", Off: true}.J(),
		ruleF("e", []string{"*.md"}, "no4"),
	))
	target := tr.write("p/f.txt", "fine\n")
	r := tr.run(tr.p("p"), "f.txt")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No violations found.", target)
	rest := strings.ReplaceAll(r.out, target, "")
	if !regexp.MustCompile(`(^|\D)3(\D|$)`).MatchString(rest) {
		t.Errorf("stdout must state the active rule count 3:\n%s", r.out)
	}
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "clean", 0)
	if *rep.Summary.ActiveRules != 3 {
		t.Errorf("active_rules = %d, want 3", *rep.Summary.ActiveRules)
	}
}

func TestR17_NoRulesStillValidatesTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("p/bad.txt", "ok \xff")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "bad.txt"), "error", 2)
	if !hasCode(rep, "target_encoding") {
		t.Errorf("codes = %v", codes(rep))
	}
}

func TestR18_TargetBOMAcceptedAndExcluded(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "\ufeff")))
	tr.write("p/f.txt", "\ufeffabc\n")
	wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "clean", 0)
}

func TestR19_NoStackTraceNoTimestamps(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", "{")
	tr.write("p/f.txt", "x\n")
	r := tr.run(tr.p("p"), "f.txt")
	wantTextError(t, r)
	mustNotContain(t, "stderr", r.err, "goroutine", ".go:")
}
