package acceptance

import "testing"

func TestFixedFixture(t *testing.T) {
	tr := newTreeCfg(t, cfgRoot(R{ID: "root-only", Title: "Root only", Lits: []string{"ROOT"}}.J()))
	tr.write("parent/.veto", cfg(
		R{ID: "no-semicolons", Title: "No semicolons", Lits: []string{";"}}.J(),
		R{ID: "no-em-dashes", Title: "No em dashes", Lits: []string{"—"}}.J(),
	))
	tr.write("parent/child/.veto", cfg(
		`{"id":"no-semicolons","enabled":false}`,
		R{ID: "no-em-dashes", Title: "No double hyphens", Lits: []string{"--"}}.J(),
	))
	target := tr.write("parent/child/target.txt", "ROOT; —\nx--y\n")
	cwd := tr.p("parent/child")

	rep := wantJSON(t, tr.runJSON(cwd, "target.txt"), "violations", 1)
	expectSpans(t, rep,
		sp("root-only", 1, 1, 1, 5, "ROOT"),
		sp("no-em-dashes", 2, 2, 2, 4, "--"))
	if rep.Findings[0].ConfigFile != tr.p(".veto") {
		t.Errorf("root-only config_file = %q, want %q", rep.Findings[0].ConfigFile, tr.p(".veto"))
	}
	if rep.Findings[1].ConfigFile != tr.p("parent/child/.veto") {
		t.Errorf("no-em-dashes config_file = %q", rep.Findings[1].ConfigFile)
	}
	if rep.Findings[1].Title != "No double hyphens" {
		t.Errorf("title = %q", rep.Findings[1].Title)
	}
	if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules != 2 || rep.Summary.FindingCount != 2 || rep.Summary.ViolatedRules != 2 {
		t.Errorf("summary = %+v (active_rules %v), want 2/2/2", rep.Summary, rep.Summary.ActiveRules)
	}
	if rep.File == nil || *rep.File != target {
		t.Errorf("file = %v, want %q", rep.File, target)
	}

	r := tr.run(cwd, "target.txt")
	wantCode(t, r, 1)
	if !hasOccurrence(r.out, target, "1:1-1:5", "ROOT") || !hasOccurrence(r.out, target, "2:2-2:4", "--") {
		t.Errorf("text output lacks expected occurrences:\n%s", r.out)
	}
	mustContain(t, "text", r.out, "Root only", "No double hyphens", tr.p(".veto"), tr.p("parent/child/.veto"))
	mustNotContain(t, "text", r.out, "No semicolons", "No em dashes", tr.p("parent/.veto"))
}
