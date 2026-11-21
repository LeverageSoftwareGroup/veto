package acceptance

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestA01_SpaceInFileName(t *testing.T) {
	tr := newTree(t)
	tr.write("proj/.veto", cfg(rule("no-semi", ";")))
	target := tr.write("proj/example file.txt", "a;b\n")

	r := tr.run(tr.p("proj"), "example file.txt")
	wantCode(t, r, 1)
	if !hasOccurrence(r.out, target, "1:2-1:3", ";") {
		t.Errorf("no occurrence line with absolute path, position, quoted text:\n%s", r.out)
	}

	r = tr.run(tr.root, target)
	wantCode(t, r, 1)

	rep := wantJSON(t, tr.runJSON(tr.p("proj"), "example file.txt"), "violations", 1)
	if rep.File == nil || *rep.File != target {
		t.Errorf("file = %v, want %q", rep.File, target)
	}
}

func TestA02_DashFileNameAfterDoubleDash(t *testing.T) {
	tr := newTree(t)
	tr.write("proj/.veto", cfg(rule("no-semi", ";")))
	target := tr.write("proj/-example.txt", "a;\n")

	r := tr.run(tr.p("proj"), "--", "-example.txt")
	wantCode(t, r, 1)
	mustContain(t, "stdout", r.out, target)

	rep := wantJSON(t, tr.run(tr.p("proj"), "--format", "json", "--", "-example.txt"), "violations", 1)
	if rep.File == nil || *rep.File != target {
		t.Errorf("file = %v, want %q", rep.File, target)
	}
	rep = wantJSON(t, tr.run(tr.p("proj"), "--format=json", "--", "-example.txt"), "violations", 1)
	_ = rep
}

func TestA03_UsageErrors(t *testing.T) {
	tr := newTree(t)
	tr.write("proj/a.txt", "x\n")
	tr.write("proj/b.txt", "x\n")
	cases := map[string][]string{
		"missing-argument": {},
		"extra-file":       {"a.txt", "b.txt"},
		"unknown-option":   {"--bogus", "a.txt"},
		"unknown-short":    {"-z", "a.txt"},
		"option-after":     {"a.txt", "--bogus"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := tr.run(tr.p("proj"), args...)
			wantTextError(t, r, "Usage:")
		})
	}
}

func TestA04_SameResultFromTwoWorkingDirectories(t *testing.T) {
	tr := newTree(t)
	tr.write("proj/.veto", cfg(rule("no-semi", ";")))
	tr.write("other/.veto", cfg(rule("cwd-rule", "x")))
	target := tr.write("proj/a.txt", "x;\n")

	r1 := tr.run(tr.p("proj"), "a.txt")
	r2 := tr.run(tr.p("other"), "../proj/a.txt")
	r3 := tr.run(tr.root, target)
	wantCode(t, r1, 1)
	if r1 != r2 || r1 != r3 {
		t.Errorf("results differ by working directory:\n%+v\n%+v\n%+v", r1, r2, r3)
	}
	mustNotContain(t, "stdout", r1.out, "cwd-rule")

	j1 := tr.runJSON(tr.p("proj"), "a.txt")
	j2 := tr.runJSON(tr.p("other"), "../proj/a.txt")
	if j1 != j2 {
		t.Errorf("JSON results differ by working directory")
	}
	expectSpans(t, wantJSON(t, j1, "violations", 1), sp("no-semi", 1, 2, 1, 3, ";"))
}

func TestA05_SymlinkedTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("real/.veto", cfg(rule("real-rule", ";")))
	real := tr.write("real/f.txt", "bad; LINK\n")
	tr.write("links/.veto", cfg(rule("link-rule", "LINK")))
	tr.symlink(real, "links/link.txt")

	rep := wantJSON(t, tr.runJSON(tr.p("links"), "link.txt"), "violations", 1)
	expectSpans(t, rep, sp("real-rule", 1, 4, 1, 5, ";"))
	if rep.File == nil || *rep.File != real {
		t.Errorf("file = %v, want physical path %q", rep.File, real)
	}
	if rep.Findings[0].ConfigFile != tr.p("real/.veto") {
		t.Errorf("config_file = %q", rep.Findings[0].ConfigFile)
	}
}

func TestA06_ChildReplacesParentRule(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "r", Title: "Parent title", Desc: "parent desc", Res: "parent res", Lits: []string{"PARENT"}}.J()))
	tr.write("p/c/.veto", cfg(R{ID: "r", Title: "Child title", Lits: []string{"CHILD"}}.J()))
	tr.write("p/c/f.txt", "PARENT CHILD\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 8, 1, 13, "CHILD"))
	f := rep.Findings[0]
	if f.Title != "Child title" || f.ConfigFile != tr.p("p/c/.veto") {
		t.Errorf("metadata not from child: %+v", f)
	}
	if f.Description != nil || f.Resolution != nil {
		t.Errorf("omitted child fields must not inherit parent values: %+v", f)
	}
	if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules != 1 {
		t.Errorf("active_rules = %v, want 1", rep.Summary.ActiveRules)
	}
}

func TestA07_ParentOnlyRuleRemainsActive(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("from-parent", "PARENT")))
	tr.write("p/c/.veto", cfg(rule("from-child", "CHILD")))
	tr.write("p/c/f.txt", "PARENT\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("from-parent", 1, 1, 1, 7, "PARENT"))
	if rep.Findings[0].ConfigFile != tr.p("p/.veto") {
		t.Errorf("config_file = %q", rep.Findings[0].ConfigFile)
	}
	if *rep.Summary.ActiveRules != 2 {
		t.Errorf("active_rules = %d, want 2", *rep.Summary.ActiveRules)
	}
}

func TestA08_ChildDisablesInheritedRule(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", ";")))
	tr.write("p/c/.veto", cfg(`{"id":"r","enabled":false}`))
	tr.write("p/c/f.txt", "a;\n")
	tr.write("p/f.txt", "a;\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "no_rules", 0)
	if *rep.Summary.ActiveRules != 0 {
		t.Errorf("active_rules = %d", *rep.Summary.ActiveRules)
	}
	r := tr.run(tr.p("p/c"), "f.txt")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
	wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
}

func TestA09_DeeperConfigRestoresDisabledRule(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", ";")))
	tr.write("p/c/.veto", cfg(`{"id":"r","enabled":false}`))
	tr.write("p/c/d/.veto", cfg(R{ID: "r", Title: "Restored", Lits: []string{"!"}}.J()))
	tr.write("p/c/d/f.txt", "a;b!\n")
	tr.write("p/c/f.txt", "a;b!\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c/d"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 4, 1, 5, "!"))
	if rep.Findings[0].Title != "Restored" || rep.Findings[0].ConfigFile != tr.p("p/c/d/.veto") {
		t.Errorf("metadata not from the restoring config: %+v", rep.Findings[0])
	}
	wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "no_rules", 0)
}

func TestA10_DuplicateIDInOneConfig(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("dup", "x"), rule("other", "y"), rule("dup", "z")))
	tr.write("p/c/.veto", cfg(rule("dup", "x")))
	tr.write("p/c/f.txt", "x\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_schema") {
		t.Errorf("want config_schema diagnostic, got %v", codes(rep))
	}
	d := rep.Diagnostics[0]
	if d.RuleID == nil || *d.RuleID != "dup" {
		t.Errorf("diagnostic rule_id = %v, want dup", d.RuleID)
	}
	if d.File == nil || *d.File != tr.p("p/.veto") {
		t.Errorf("diagnostic file = %v, want %q", d.File, tr.p("p/.veto"))
	}
	if d.Line == nil || *d.Line < 1 {
		t.Errorf("diagnostic must carry a line, got %v", d.Line)
	}
	r := tr.run(tr.p("p/c"), "f.txt")
	wantTextError(t, r, "dup", tr.p("p/.veto"))
}

func TestA11_FilesGlobExcludesTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleF("md-only", []string{"*.md"}, "bad")))
	tr.write("p/a.cs", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p"), "a.cs"), "no_rules", 0)
	if *rep.Summary.ActiveRules != 0 {
		t.Errorf("rule must not be active")
	}
	r := tr.run(tr.p("p"), "a.cs")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
}

func TestA12_FilesGlobIgnoresCase(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleF("md-only", []string{"*.md"}, "bad")))
	tr.write("p/README.MD", "bad\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "README.MD"), "violations", 1)
	expectSpans(t, rep, sp("md-only", 1, 1, 1, 4, "bad"))
}

func TestA13_DoubleStarGlobRelativeToConfig(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleF("cs", []string{"src/**/*.cs"}, "bad")))
	cases := []struct {
		rel     string
		applies bool
	}{
		{"p/src/a.cs", true},
		{"p/src/x/y/b.cs", true},
		{"p/other/src/c.cs", false},
		{"p/c.cs", false},
		{"p/src/a.txt", false},
	}
	for _, c := range cases {
		t.Run(c.rel, func(t *testing.T) {
			tr.write(c.rel, "bad\n")
			r := tr.runJSON(filepath.Dir(tr.p(c.rel)), filepath.Base(c.rel))
			if c.applies {
				wantJSON(t, r, "violations", 1)
			} else {
				wantJSON(t, r, "no_rules", 0)
			}
		})
	}
	tr.write("p/sub/.veto", cfg(ruleF("cs2", []string{"src/**/*.cs"}, "bad")))
	tr.write("p/sub/src/d.cs", "bad\n")
	tr.write("p/sub/lib/e.cs", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("p/sub/src"), "d.cs"), "violations", 1)
	wantJSON(t, tr.runJSON(tr.p("p/sub/lib"), "e.cs"), "no_rules", 0)
}

func TestA14_ChildNarrowsFilesOfInheritedRule(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.write("p/c/.veto", cfg(ruleF("r", []string{"*.md"}, "bad")))
	tr.write("p/c/a.txt", "bad\n")
	tr.write("p/c/a.md", "bad\n")
	tr.write("p/a.txt", "bad\n")

	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.txt"), "no_rules", 0)
	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.md"), "violations", 1)
	wantJSON(t, tr.runJSON(tr.p("p"), "a.txt"), "violations", 1)
}

func TestA15_RootMarkerIgnoresParents(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("parent-rule", "PARENT")))
	tr.write("p/c/.veto", cfgRoot(rule("child-rule", "CHILD")))
	tr.write("p/c/f.txt", "PARENT CHILD\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("child-rule", 1, 8, 1, 13, "CHILD"))
	if *rep.Summary.ActiveRules != 1 {
		t.Errorf("active_rules = %d, want 1", *rep.Summary.ActiveRules)
	}
}

func TestA16_InvalidConfigAboveRootMarkerIsNotRead(t *testing.T) {
	tr := newTree(t)
	tr.write("a/.veto", "{ this is not valid")
	tr.write("a/b/.veto", cfgRoot(rule("r", "bad")))
	tr.write("a/b/f.txt", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("a/b"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 1, 1, 4, "bad"))
	wantCode(t, tr.run(tr.p("a/b"), "f.txt"), 1)
}

func TestA17_RootMarkerWithEmptyRules(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.write("p/c/.veto", cfgRoot())
	tr.write("p/c/d/f.txt", "bad\n")

	r := tr.run(tr.p("p/c/d"), "f.txt")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
	wantJSON(t, tr.runJSON(tr.p("p/c/d"), "f.txt"), "no_rules", 0)
}

func TestA18_CommentsAndMarkersInStrings(t *testing.T) {
	commented := `# hash comment
// slash comment
-- dash comment
   # indented hash
	-- indented dash
/* block
   spanning lines */
{
  "version": 1, /* inline */
  "rules": [
    # comment between array items
    {
      "id": "r1", "title": "T1",
      /* multi
         line */
      "literals": ["http://x", "# not", "-- not", "/* not */", "a/*b*/c" /* after item */ ],
      "regexes": [{"pattern": "//+\\d", "flags": "i"}]
    }
  ]
}
/* trailing */
// trailing line
`
	plain := `{"version":1,"rules":[{"id":"r1","title":"T1","literals":["http://x","# not","-- not","/* not */","a/*b*/c"],"regexes":[{"pattern":"//+\\d","flags":"i"}]}]}`
	text := "http://x # not -- not /* not */ a/*b*/c //1\n"

	tr1 := newTree(t)
	tr1.write("p/.veto", commented)
	tr1.write("p/f.txt", text)
	rep1 := wantJSON(t, tr1.runJSON(tr1.p("p"), "f.txt"), "violations", 1)

	tr2 := newTree(t)
	tr2.write("p/.veto", plain)
	tr2.write("p/f.txt", text)
	rep2 := wantJSON(t, tr2.runJSON(tr2.p("p"), "f.txt"), "violations", 1)

	if !reflect.DeepEqual(spansOf(rep1), spansOf(rep2)) {
		t.Errorf("commented config differs from plain config:\n%+v\n%+v", spansOf(rep1), spansOf(rep2))
	}
	want := []string{"http://x", "# not", "-- not", "/* not */", "a/*b*/c", "//1"}
	var got []string
	for _, s := range spansOf(rep1) {
		got = append(got, s.text)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matched texts = %q, want %q", got, want)
	}
}

func TestA19_InvalidConfigurations(t *testing.T) {
	const R1 = `{"id":"r","title":"T","literals":["bad"]}`
	schema := []string{"config_schema"}
	either := []string{"config_schema", "config_syntax"}
	cases := []struct {
		name, cfg, rid string
		codes          []string
	}{
		{"version-missing", `{"rules":[` + R1 + `]}`, "", schema},
		{"version-string", `{"version":"1","rules":[` + R1 + `]}`, "", schema},
		{"version-2", `{"version":2,"rules":[` + R1 + `]}`, "", schema},
		{"version-fraction", `{"version":1.5,"rules":[` + R1 + `]}`, "", schema},
		{"version-bool", `{"version":true,"rules":[` + R1 + `]}`, "", schema},
		{"version-null", `{"version":null,"rules":[` + R1 + `]}`, "", schema},
		{"root-string", `{"version":1,"root":"yes","rules":[` + R1 + `]}`, "", schema},
		{"rules-missing", `{"version":1}`, "", schema},
		{"rules-object", `{"version":1,"rules":{}}`, "", schema},
		{"rules-null", `{"version":1,"rules":null}`, "", schema},
		{"rule-not-object", `{"version":1,"rules":["x"]}`, "", schema},
		{"id-missing", `{"version":1,"rules":[{"title":"T","literals":["bad"]}]}`, "", schema},
		{"id-empty", `{"version":1,"rules":[{"id":"","title":"T","literals":["bad"]}]}`, "", schema},
		{"id-number", `{"version":1,"rules":[{"id":5,"title":"T","literals":["bad"]}]}`, "", schema},
		{"enabled-string", `{"version":1,"rules":[{"id":"r","title":"T","literals":["bad"],"enabled":"yes"}]}`, "r", schema},
		{"title-missing", `{"version":1,"rules":[{"id":"r","literals":["bad"]}]}`, "r", schema},
		{"title-empty", `{"version":1,"rules":[{"id":"r","title":"","literals":["bad"]}]}`, "r", schema},
		{"title-number", `{"version":1,"rules":[{"id":"r","title":3,"literals":["bad"]}]}`, "r", schema},
		{"description-number", `{"version":1,"rules":[{"id":"r","title":"T","description":3,"literals":["bad"]}]}`, "r", schema},
		{"resolution-number", `{"version":1,"rules":[{"id":"r","title":"T","resolution":3,"literals":["bad"]}]}`, "r", schema},
		{"files-string", `{"version":1,"rules":[{"id":"r","title":"T","files":"*.md","literals":["bad"]}]}`, "r", schema},
		{"files-empty-array", `{"version":1,"rules":[{"id":"r","title":"T","files":[],"literals":["bad"]}]}`, "r", schema},
		{"files-empty-item", `{"version":1,"rules":[{"id":"r","title":"T","files":[""],"literals":["bad"]}]}`, "r", schema},
		{"files-number-item", `{"version":1,"rules":[{"id":"r","title":"T","files":[1],"literals":["bad"]}]}`, "r", schema},
		{"literals-string", `{"version":1,"rules":[{"id":"r","title":"T","literals":"bad"}]}`, "r", schema},
		{"literals-empty-item", `{"version":1,"rules":[{"id":"r","title":"T","literals":[""]}]}`, "r", schema},
		{"literals-number-item", `{"version":1,"rules":[{"id":"r","title":"T","literals":[1]}]}`, "r", schema},
		{"regexes-string", `{"version":1,"rules":[{"id":"r","title":"T","regexes":"x"}]}`, "r", schema},
		{"regexes-string-item", `{"version":1,"rules":[{"id":"r","title":"T","regexes":["x"]}]}`, "r", schema},
		{"regex-missing-pattern", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"flags":"i"}]}]}`, "r", schema},
		{"regex-empty-pattern", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":""}]}]}`, "r", schema},
		{"regex-pattern-number", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":5}]}]}`, "r", schema},
		{"flags-number", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":"a","flags":1}]}]}`, "r", schema},
		{"flags-unknown", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":"a","flags":"x"}]}]}`, "r", append([]string{"regex"}, schema...)},
		{"flags-duplicate", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":"a","flags":"ii"}]}]}`, "r", append([]string{"regex"}, schema...)},
		{"no-patterns", `{"version":1,"rules":[{"id":"r","title":"T"}]}`, "r", schema},
		{"empty-literals-only", `{"version":1,"rules":[{"id":"r","title":"T","literals":[]}]}`, "r", schema},
		{"unknown-top-field", `{"version":1,"bogus":1,"rules":[` + R1 + `]}`, "", schema},
		{"unknown-rule-field", `{"version":1,"rules":[{"id":"r","title":"T","literals":["bad"],"bogus":1}]}`, "r", schema},
		{"unknown-regex-field", `{"version":1,"rules":[{"id":"r","title":"T","regexes":[{"pattern":"a","bogus":1}]}]}`, "r", schema},
		{"duplicate-top-key", `{"version":1,"version":1,"rules":[` + R1 + `]}`, "", either},
		{"duplicate-rule-key", `{"version":1,"rules":[{"id":"r","id":"r","title":"T","literals":["bad"]}]}`, "", either},
		{"disabled-bad-type", `{"version":1,"rules":[{"id":"r","enabled":false,"files":"x"}]}`, "r", schema},
		{"disabled-no-id", `{"version":1,"rules":[{"enabled":false}]}`, "", schema},
		{"disabled-unknown-field", `{"version":1,"rules":[{"id":"r","enabled":false,"bogus":1}]}`, "r", schema},
		{"disabled-bad-regex", `{"version":1,"rules":[{"id":"r","enabled":false,"regexes":[{"pattern":"("}]}]}`, "r", []string{"regex"}},
		{"top-level-array", `[]`, "", either},
		{"empty-file", ``, "", either},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newTree(t)
			cfgPath := tr.write("p/.veto", c.cfg)
			tr.write("p/f.txt", "bad\n")

			rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
			if !hasCode(rep, c.codes...) {
				t.Errorf("codes = %v, want one of %v", codes(rep), c.codes)
			}
			d := rep.Diagnostics[0]
			if d.File == nil || *d.File != cfgPath {
				t.Errorf("diagnostic file = %v, want %q", d.File, cfgPath)
			}
			if c.rid != "" && (d.RuleID == nil || *d.RuleID != c.rid) {
				t.Errorf("diagnostic rule_id = %v, want %q", d.RuleID, c.rid)
			}

			r := tr.run(tr.p("p"), "f.txt")
			wantTextError(t, r, cfgPath)
			if c.rid != "" {
				mustContain(t, "stderr", r.err, c.rid)
			}
		})
	}
}

func TestA20_InvalidAncestorAboveViolatingTarget(t *testing.T) {
	tr := newTree(t)
	cfgPath := tr.write("a/.veto", `{"version":1,"rules":[{"id":"x"}]}`)
	tr.write("a/b/.veto", cfg(rule("r", "bad")))
	tr.write("a/b/f.txt", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("a/b"), "f.txt"), "error", 2)
	if !hasCode(rep, "config_schema") || *rep.Diagnostics[0].File != cfgPath {
		t.Errorf("diagnostics = %+v", rep.Diagnostics)
	}
	r := tr.run(tr.p("a/b"), "f.txt")
	wantTextError(t, r, cfgPath)
	mustNotContain(t, "stderr", r.err, "No violations found.")
}

func TestA21_LiteralDotIsLiteral(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "a.b")))
	tr.write("p/f.txt", "a.b axb\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 1, 1, 4, "a.b"))
	tr.write("p/g.txt", "axb\n")
	wantJSON(t, tr.runJSON(tr.p("p"), "g.txt"), "clean", 0)
}

func TestA22_LiteralIsCaseSensitive(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "TODO")))
	tr.write("p/f.txt", "todo\n")
	r := tr.run(tr.p("p"), "f.txt")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No violations found.")
}

func TestA23_LiteralHasNoWordBoundaries(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "tone")))
	tr.write("p/f.txt", "stone\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 2, 1, 6, "tone"))
}

func TestA24_RegexFlags(t *testing.T) {
	cases := []struct {
		name, pattern, flags, text string
		want                       []span
	}{
		{"no-flags-case", "abc", "", "ABC", nil},
		{"i-matches-case", "abc", "i", "ABC", []span{sp("r", 1, 1, 1, 4, "ABC")}},
		{"i-keeps-anchors-text-wide", `^x$`, "i", "x\nx", nil},
		{"i-does-not-affect-dot-newline", "a.b", "i", "a\nb", nil},
		{"no-flags-anchors", `^x$`, "", "x\nx", nil},
		{"m-line-anchors", `^x$`, "m", "x\nx", []span{sp("r", 1, 1, 1, 2, "x"), sp("r", 2, 1, 2, 2, "x")}},
		{"m-does-not-affect-dot-newline", "a.b", "m", "a\nb", nil},
		{"m-does-not-affect-case", "abc", "m", "ABC", nil},
		{"no-flags-dot", "a.b", "", "a\nb", nil},
		{"s-dot-newline", "a.b", "s", "a\nb", []span{sp("r", 1, 1, 2, 2, "a\nb")}},
		{"s-does-not-affect-case", "abc", "s", "ABC", nil},
		{"s-does-not-affect-anchors", `^x$`, "s", "x\nx", nil},
		{"ims-combined", `^abc.d$`, "ims", "zz\nABC\nD\n", []span{sp("r", 2, 1, 3, 2, "ABC\nD")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newTree(t)
			tr.write("p/.veto", cfg(ruleRe("r", c.pattern, c.flags)))
			tr.write("p/f.txt", c.text)
			if c.want == nil {
				wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "clean", 0)
				return
			}
			expectSpans(t, wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1), c.want...)
		})
	}
}

func TestA25_UnsupportedRegexesReturnTwo(t *testing.T) {
	cases := map[string]string{
		"backreference":      `(a)\1`,
		"lookahead":          `a(?=b)`,
		"negative-lookahead": `a(?!b)`,
		"lookbehind":         `(?<=a)b`,
		"neg-lookbehind":     `(?<!a)b`,
		"unclosed-group":     `(`,
		"unclosed-class":     `[a`,
		"leading-star":       `*a`,
		"bad-repeat-range":   `a{2,1}`,
	}
	for name, pat := range cases {
		t.Run(name, func(t *testing.T) {
			tr := newTree(t)
			cfgPath := tr.write("p/.veto", cfg(ruleRe("bad-re", pat, "")))
			tr.write("p/f.txt", "aab\n")
			rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "error", 2)
			if !hasCode(rep, "regex") {
				t.Errorf("codes = %v, want regex", codes(rep))
			}
			d := rep.Diagnostics[0]
			if d.RuleID == nil || *d.RuleID != "bad-re" || d.File == nil || *d.File != cfgPath {
				t.Errorf("diagnostic must name rule and config: %+v", d)
			}
			wantTextError(t, tr.run(tr.p("p"), "f.txt"), "bad-re", cfgPath)
		})
	}
	t.Run("bounded-complexity", func(t *testing.T) {
		tr := newTree(t)
		tr.write("p/.veto", cfg(ruleRe("slow", `(a+)+$`, "")))
		tr.write("p/f.txt", strings.Repeat("a", 5000)+"!\n")
		start := time.Now()
		wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "clean", 0)
		if time.Since(start) > 20*time.Second {
			t.Errorf("scan too slow")
		}
	})
}

func TestA26_LiteralAndRegexSameSpanOneFinding(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "r", Lits: []string{";"}, Re: []Re{{";", ""}}}.J()))
	tr.write("p/f.txt", "a;\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 2, 1, 3, ";"))
}

func TestA27_TwoRulesSameSpanTwoFindings(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("b-rule", ";"), rule("a-rule", ";")))
	tr.write("p/f.txt", "a;\n")
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("a-rule", 1, 2, 1, 3, ";"), sp("b-rule", 1, 2, 1, 3, ";"))
	if rep.Summary.FindingCount != 2 || rep.Summary.ViolatedRules != 2 {
		t.Errorf("summary = %+v", rep.Summary)
	}
}

func TestA28_EmptyFileEmptyRegexMatches(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "r", Re: []Re{{"^", ""}, {"a*", ""}}}.J()))
	tr.write("p/empty.txt", "")
	r := tr.run(tr.p("p"), "empty.txt")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No violations found.")
	wantJSON(t, tr.runJSON(tr.p("p"), "empty.txt"), "clean", 0)
}

const a29Text = "\u00e9;\r\nx\u2014\n"

func TestA29_ColumnsCountCodePoints(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("semi", ";"), rule("dash", "\u2014")))
	target := tr.write("p/f.txt", a29Text)
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep,
		sp("semi", 1, 2, 1, 3, ";"),
		sp("dash", 2, 2, 2, 3, "\u2014"))
	r := tr.run(tr.p("p"), "f.txt")
	wantCode(t, r, 1)
	if !hasOccurrence(r.out, target, "1:2-1:3", ";") || !hasOccurrence(r.out, target, "2:2-2:3", "\u2014") {
		t.Errorf("text output lacks expected occurrences:\n%s", r.out)
	}
}

func TestA30_MultilineMatchEndsOnNextLine(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("multi", ";\r\nx")))
	target := tr.write("p/f.txt", a29Text)
	rep := wantJSON(t, tr.runJSON(tr.p("p"), "f.txt"), "violations", 1)
	expectSpans(t, rep, sp("multi", 1, 2, 2, 2, ";\r\nx"))
	r := tr.run(tr.p("p"), "f.txt")
	if !hasOccurrence(r.out, target, "1:2-2:2", ";\r\nx") {
		t.Errorf("text output must show the escaped multiline match:\n%s", r.out)
	}
	mustContain(t, "stdout", r.out, `\r\n`)
}

func TestA31_RepeatedRunsAreByteIdentical(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(R{ID: "a", Desc: "d", Res: "r", Lits: []string{";"}}.J(), rule("b", "x"), ruleRe("c", `\d+`, "")))
	tr.write("p/f.txt", "x;1 x;22\nx;\n")
	for _, args := range [][]string{{"f.txt"}, {"--format", "json", "f.txt"}} {
		r1 := tr.run(tr.p("p"), args...)
		r2 := tr.run(tr.p("p"), args...)
		if r1.out != r2.out || r1.code != r2.code {
			t.Errorf("runs differ for %v", args)
		}
	}
}

func TestA32_ExplanationOnceOccurrencesEach(t *testing.T) {
	tr := newTree(t)
	cfgPath := tr.write("p/.veto", cfg(R{ID: "no-semi", Title: "Semicolon rule", Desc: "Description-ZQ", Res: "Resolution-ZQ", Lits: []string{";"}}.J()))
	target := tr.write("p/f.txt", "a; b; c;\n")
	r := tr.run(tr.p("p"), "f.txt")
	wantCode(t, r, 1)
	for _, s := range []string{"Semicolon rule", "Description-ZQ", "Resolution-ZQ", cfgPath} {
		if n := strings.Count(r.out, s); n != 1 {
			t.Errorf("%q appears %d times, want once:\n%s", s, n, r.out)
		}
	}
	for _, pos := range []string{"1:2-1:3", "1:5-1:6", "1:8-1:9"} {
		if !hasOccurrence(r.out, target, pos, ";") {
			t.Errorf("missing occurrence %s:\n%s", pos, r.out)
		}
	}
}

func TestA33_JSONSchemaForAllStatuses(t *testing.T) {
	tr := newTree(t)
	tr.write("clean/.veto", cfg(rule("r", "bad")))
	tr.write("clean/f.txt", "fine\n")
	tr.write("viol/.veto", cfg(R{ID: "r", Desc: "d", Res: "x", Lits: []string{"bad"}}.J()))
	tr.write("viol/f.txt", "bad\n")
	tr.write("none/f.txt", "bad\n")
	tr.write("err/.veto", "{")
	tr.write("err/f.txt", "bad\n")

	wantJSON(t, tr.runJSON(tr.p("clean"), "f.txt"), "clean", 0)
	rep := wantJSON(t, tr.runJSON(tr.p("viol"), "f.txt"), "violations", 1)
	f := rep.Findings[0]
	if f.Description == nil || *f.Description != "d" || f.Resolution == nil || *f.Resolution != "x" {
		t.Errorf("description/resolution not reported: %+v", f)
	}
	wantJSON(t, tr.runJSON(tr.p("none"), "f.txt"), "no_rules", 0)
	rep = wantJSON(t, tr.runJSON(tr.p("err"), "f.txt"), "error", 2)
	if rep.File == nil || *rep.File != tr.p("err/f.txt") {
		t.Errorf("file = %v", rep.File)
	}
	if !hasCode(rep, "config_syntax") {
		t.Errorf("codes = %v, want config_syntax", codes(rep))
	}
}

func TestA34_JSONAgreesWithText(t *testing.T) {
	tr := newTree(t)
	cfgP := tr.write("p/.veto", cfg(R{ID: "semi", Desc: "D-semi", Res: "R-semi", Lits: []string{";"}}.J(), rule("dash", "\u2014")))
	cfgC := tr.write("p/c/.veto", cfg(rule("xx", "xx")))
	target := tr.write("p/c/f.txt", "a;b \u2014 xx;\nxx\u2014\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "f.txt"), "violations", 1)
	expectSpans(t, rep,
		sp("semi", 1, 2, 1, 3, ";"),
		sp("dash", 1, 5, 1, 6, "\u2014"),
		sp("xx", 1, 7, 1, 9, "xx"),
		sp("semi", 1, 9, 1, 10, ";"),
		sp("xx", 2, 1, 2, 3, "xx"),
		sp("dash", 2, 3, 2, 4, "\u2014"))
	if rep.Summary.FindingCount != 6 || rep.Summary.ViolatedRules != 3 {
		t.Errorf("summary = %+v", rep.Summary)
	}
	text := tr.run(tr.p("p/c"), "f.txt")
	wantCode(t, text, 1)
	var want []string
	for _, f := range rep.Findings {
		pos := posStr(f.Start.Line, f.Start.Column, f.End.Line, f.End.Column)
		want = append(want, pos)
		if !hasOccurrence(text.out, target, pos, f.MatchedText) {
			t.Errorf("text lacks occurrence %s %q", pos, f.MatchedText)
		}
	}
	got := posRe.FindAllString(text.out, -1)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("text spans %v differ from JSON spans %v", got, want)
	}
	mustContain(t, "text", text.out, "semi", "dash", "xx", cfgP, cfgC)
}

func TestA35_ExitCodesIndependentOfFormat(t *testing.T) {
	tr := newTree(t)
	tr.write("clean/.veto", cfg(rule("r", "bad")))
	tr.write("clean/f.txt", "ok\n")
	tr.write("viol/.veto", cfg(rule("r", "bad")))
	tr.write("viol/f.txt", "bad\n")
	tr.write("inv/.veto", "{")
	tr.write("inv/f.txt", "bad\n")
	for _, c := range []struct {
		dir  string
		code int
	}{{"clean", 0}, {"viol", 1}, {"inv", 2}} {
		for _, format := range []string{"text", "json"} {
			r := tr.run(tr.p(c.dir), "--format", format, "f.txt")
			if r.code != c.code {
				t.Errorf("%s/%s: exit %d, want %d", c.dir, format, r.code, c.code)
			}
		}
		r := tr.run(tr.p(c.dir), "f.txt")
		if r.code != c.code {
			t.Errorf("%s/default: exit %d, want %d", c.dir, r.code, c.code)
		}
	}
}

func TestA36_UnsupportedTargets(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.symlink(tr.p("p/nowhere"), "p/broken")
	tr.write("p/badutf8.txt", "ok \xff\xfe bad\n")
	tr.write("p/badutf8b.txt", "caf\xc3(\n")
	tr.write("p/nul.txt", "ok\x00bad\n")
	cases := []struct {
		name, arg string
		codes     []string
	}{
		{"missing", "missing.txt", []string{"target_access"}},
		{"broken-link", "broken", []string{"target_access"}},
		{"invalid-utf8", "badutf8.txt", []string{"target_encoding"}},
		{"invalid-utf8-sequence", "badutf8b.txt", []string{"target_encoding"}},
		{"nul", "nul.txt", []string{"target_encoding"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rep := wantJSON(t, tr.runJSON(tr.p("p"), c.arg), "error", 2)
			if !hasCode(rep, c.codes...) {
				t.Errorf("codes = %v, want %v", codes(rep), c.codes)
			}
			if rep.File != nil && !strings.HasSuffix(*rep.File, c.arg) {
				t.Errorf("file = %q does not end with %q", *rep.File, c.arg)
			}
			wantTextError(t, tr.run(tr.p("p"), c.arg), c.arg)
		})
	}
}

func TestA37_InputsUnchanged(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.write("p/ok.txt", "fine\n")
	tr.write("p/bad.txt", "bad\n")
	tr.write("p/inv/.veto", "{")
	tr.write("p/inv/f.txt", "bad\n")
	tr.write("p/nul.txt", "a\x00b")
	before := snapshot(tr.root)
	cases := [][]string{
		{"ok.txt"}, {"bad.txt"}, {"inv/f.txt"}, {"nul.txt"}, {"missing.txt"}, {"."},
		{"--format", "json", "bad.txt"}, {"--format", "json", "inv/f.txt"}, {"--bogus"},
	}
	for _, args := range cases {
		tr.run(tr.p("p"), args...)
	}
	tr.runStdin(tr.p("p"), "bad", "new-file-that-does-not-exist.txt", "--stdin")
	tr.runStdin(tr.p("p"), "bad", "bad.txt", "--stdin", "--format", "json")
	after := snapshot(tr.root)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("files changed: %v", diffKeys(before, after))
	}
}

func TestA38_NoTerminalNoInput(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.write("p/f.txt", "bad\n")
	for _, args := range [][]string{{"f.txt"}, {"--format", "json", "f.txt"}} {
		cmd := exec.Command(vetoBin, args...)
		cmd.Dir = tr.p("p")
		cmd.Env = append(baseEnv(), "TERM=xterm-256color", "CLICOLOR_FORCE=1", "FORCE_COLOR=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		var so, se strings.Builder
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("command waits for input: %v", args)
		}
		_ = in.Close()
		if cmd.ProcessState.ExitCode() != 1 {
			t.Errorf("%v: exit %d\n%s", args, cmd.ProcessState.ExitCode(), se.String())
		}
		if strings.ContainsRune(so.String()+se.String(), 0x1b) {
			t.Errorf("%v: output has terminal escape sequences", args)
		}
	}
}

func TestA39_StdinNonexistentTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(ruleF("md", []string{"*.md"}, ";"), ruleF("cs", []string{"*.cs"}, "x")))
	want := tr.p("p/no/such/dir/new.md")

	rep := wantJSON(t, tr.runJSONStdin(tr.p("p"), "a;x\n", "no/such/dir/new.md", "--stdin"), "violations", 1)
	expectSpans(t, rep, sp("md", 1, 2, 1, 3, ";"))
	if rep.File == nil || *rep.File != want {
		t.Errorf("file = %v, want %q", rep.File, want)
	}
	r := tr.runStdin(tr.p("p"), "a;x\n", "--stdin", "no/such/dir/new.md")
	wantCode(t, r, 1)
	if !hasOccurrence(r.out, want, "1:2-1:3", ";") {
		t.Errorf("text output:\n%s", r.out)
	}
	if _, err := os.Stat(want); err == nil {
		t.Errorf("target must not be created")
	}
}

func TestA40_StdinFindingsComeFromSuppliedText(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/withbad.txt", "BAD BAD\n")
	tr.write("p/clean.txt", "fine\n")

	wantJSON(t, tr.runJSONStdin(tr.p("p"), "all fine\n", "withbad.txt", "--stdin"), "clean", 0)
	rep := wantJSON(t, tr.runJSONStdin(tr.p("p"), "x BAD\n", "clean.txt", "--stdin"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 3, 1, 6, "BAD"))
}

func TestA41_HelpAndVersion(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + dir, "HOME=" + dir}
	for _, flag := range []string{"--help", "--version"} {
		r := runBin(t, vetoBin, dir, nil, env, flag)
		wantCode(t, r, 0)
		if strings.TrimSpace(r.out) == "" {
			t.Errorf("%s: stdout empty", flag)
		}
		if r.err != "" {
			t.Errorf("%s: stderr must be empty, got %q", flag, r.err)
		}
	}
	help := runBin(t, vetoBin, dir, nil, env, "--help").out
	mustContain(t, "help", help, "--format", "--stdin")
	mustContain(t, "help", strings.ToLower(help), "usage", "exit")
	r := runBin(t, vetoBin, dir, nil, env, "--help", "does-not-exist.txt")
	wantCode(t, r, 0)
	r = runBin(t, vetoBin, dir, nil, env, "--version", "does-not-exist.txt")
	wantCode(t, r, 0)
}

var _ = fmt.Sprintf
var _ = io.EOF
var _ = strconv.Itoa
