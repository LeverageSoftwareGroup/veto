package acceptance

import (
	"strings"
	"testing"
)

func scoped(files string, rules ...string) string {
	return `{"version":1,"rules":[` + strings.Join(rules, ",") + `],"files":` + files + `}`
}

func TestA67_FileScopeExcludesTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", scoped(`["*.md"]`, rule("r", "bad")))
	tr.write("p/a.cs", "bad\n")

	r := tr.run(tr.p("p"), "a.cs")
	wantCode(t, r, 0)
	mustContain(t, "stdout", r.out, "No active rules.")
}

func TestA68_FileScopeIgnoresCase(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", scoped(`["*.md"]`, rule("r", "bad")))
	tr.write("p/README.MD", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p"), "README.MD"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 1, 1, 4, "bad"))
}

func TestA69_FileScopeAndRuleFilesCombineAsAnd(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", scoped(`["*.md"]`, ruleF("r", []string{"docs/**"}, "bad")))
	tr.write("p/docs/a.md", "bad\n")
	tr.write("p/a.md", "bad\n")
	tr.write("p/docs/a.cs", "bad\n")

	wantJSON(t, tr.runJSON(tr.p("p/docs"), "a.md"), "violations", 1)
	wantJSON(t, tr.runJSON(tr.p("p"), "a.md"), "no_rules", 0)
	wantJSON(t, tr.runJSON(tr.p("p/docs"), "a.cs"), "no_rules", 0)
}

func TestA70_FileScopeDoesNotLimitInheritedRules(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("parent", "bad")))
	tr.write("p/c/.veto", scoped(`["*.md"]`, rule("child", "bad")))
	tr.write("p/c/a.cs", "bad\n")
	tr.write("p/c/a.md", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "a.cs"), "violations", 1)
	expectSpans(t, rep, sp("parent", 1, 1, 1, 4, "bad"))
	if *rep.Summary.ActiveRules != 1 {
		t.Errorf("active_rules = %d, want 1", *rep.Summary.ActiveRules)
	}
	rep = wantJSON(t, tr.runJSON(tr.p("p/c"), "a.md"), "violations", 1)
	if *rep.Summary.ActiveRules != 2 {
		t.Errorf("active_rules = %d, want 2", *rep.Summary.ActiveRules)
	}
}

func TestA71_ScopedChildReplacementDoesNotRestoreParent(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "PARENT")))
	tr.write("p/c/.veto", scoped(`["*.md"]`, rule("r", "CHILD")))
	tr.write("p/c/a.cs", "PARENT CHILD\n")
	tr.write("p/c/a.md", "PARENT CHILD\n")

	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.cs"), "no_rules", 0)
	rep := wantJSON(t, tr.runJSON(tr.p("p/c"), "a.md"), "violations", 1)
	expectSpans(t, rep, sp("r", 1, 8, 1, 13, "CHILD"))
}

func TestA72_DisableEntryIsNotScoped(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "bad")))
	tr.write("p/c/.veto", scoped(`["*.md"]`, `{"id":"r","enabled":false}`))
	tr.write("p/c/a.md", "bad\n")
	tr.write("p/c/a.cs", "bad\n")

	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.md"), "no_rules", 0)
	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.cs"), "no_rules", 0)
}

func TestA73_RootMarkerStopsDiscoveryOutsideScope(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", "{ this is not valid")
	tr.write("p/c/.veto", `{"version":1,"root":true,"files":["*.md"],"rules":[`+rule("r", "bad")+`]}`)
	tr.write("p/c/a.cs", "bad\n")

	wantJSON(t, tr.runJSON(tr.p("p/c"), "a.cs"), "no_rules", 0)
	wantCode(t, tr.run(tr.p("p/c"), "a.cs"), 0)
}

func TestA74_ConfigOutsideScopeIsStillValidated(t *testing.T) {
	tr := newTree(t)
	cfgPath := tr.write("p/.veto", scoped(`["*.md"]`, `{"id":"broken","literals":["bad"]}`))
	tr.write("p/a.cs", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p"), "a.cs"), "error", 2)
	if !hasCode(rep, "config_schema") {
		t.Errorf("codes = %v, want config_schema", codes(rep))
	}
	for _, d := range rep.Diagnostics {
		if d.File == nil || *d.File != cfgPath || d.RuleID == nil || *d.RuleID != "broken" {
			t.Errorf("diagnostic = %+v, want rule_id broken in %q", d, cfgPath)
		}
	}
	wantTextError(t, tr.run(tr.p("p"), "a.cs"), cfgPath)

	tr.write("q/.veto", scoped(`["*.md"]`, rule("valid", "bad")))
	tr.write("q/a.cs", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("q"), "a.cs"), "no_rules", 0)
}

func TestA75_InvalidFileScope(t *testing.T) {
	cases := map[string]string{
		"empty-array": "[]",
		"string":      `"*.md"`,
		"empty-item":  `[""]`,
		"number-item": "[1]",
		"object":      "{}",
		"null":        "null",
		"mixed-items": `["*.md", 2]`,
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			tr := newTree(t)
			cfgPath := tr.write("p/.veto", "{\"version\":1,\"rules\":["+rule("r", "bad")+"],\n\"files\":\n"+value+"}")
			tr.write("p/a.md", "bad\n")

			rep := wantJSON(t, tr.runJSON(tr.p("p"), "a.md"), "error", 2)
			if !hasCode(rep, "config_schema") {
				t.Errorf("codes = %v, want config_schema", codes(rep))
			}
			d := rep.Diagnostics[0]
			if d.File == nil || *d.File != cfgPath {
				t.Errorf("diagnostic file = %v, want %q", d.File, cfgPath)
			}
			if d.Line == nil || *d.Line != 3 {
				t.Errorf("diagnostic line = %v, want 3", d.Line)
			}
			wantTextError(t, tr.run(tr.p("p"), "a.md"), cfgPath)
		})
	}

	tr := newTree(t)
	tr.write("p/.veto", scoped(`["*.md"]`, rule("r", "bad")))
	tr.write("p/a.md", "bad\n")
	wantJSON(t, tr.runJSON(tr.p("p"), "a.md"), "violations", 1)
}

func TestA76_FileScopeJSONNoRules(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", scoped(`["*.md"]`, rule("r", "bad")))
	tr.write("p/a.cs", "bad\n")

	rep := wantJSON(t, tr.runJSON(tr.p("p"), "a.cs"), "no_rules", 0)
	if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules != 0 {
		t.Errorf("active_rules = %v, want 0", rep.Summary.ActiveRules)
	}
}
