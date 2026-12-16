package acceptance

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

type jscan struct {
	SchemaVersion int                `json:"schema_version"`
	Directory     *string            `json:"directory"`
	Recursive     bool               `json:"recursive"`
	Status        string             `json:"status"`
	Files         []jreport          `json:"files"`
	Skipped       []map[string]any   `json:"skipped"`
	Diagnostics   []jdiag            `json:"diagnostics"`
	Summary       map[string]float64 `json:"summary"`
}

func wantScan(t *testing.T, r result, status string, code int) jscan {
	t.Helper()
	wantCode(t, r, code)
	var raw map[string]any
	if err := json.Unmarshal([]byte(r.out), &raw); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, r.out)
	}
	keysAre(t, "top-level", raw, "schema_version", "directory", "recursive", "status", "files", "skipped", "diagnostics", "summary")
	keysAre(t, "summary", raw["summary"].(map[string]any), "files_checked", "files_with_findings", "files_with_errors", "files_skipped", "finding_count", "violated_rules")
	for _, f := range raw["files"].([]any) {
		keysAre(t, "file", f.(map[string]any), "file", "status", "findings", "diagnostics", "summary")
	}
	var s jscan
	if err := json.Unmarshal([]byte(r.out), &s); err != nil {
		t.Fatal(err)
	}
	if s.SchemaVersion != 2 {
		t.Errorf("schema_version = %d, want 2", s.SchemaVersion)
	}
	if s.Status != status {
		t.Fatalf("status = %q, want %q\n%s", s.Status, status, r.out)
	}
	return s
}

func scanFiles(s jscan) []string {
	var out []string
	for _, f := range s.Files {
		out = append(out, *f.File)
	}
	return out
}

func TestR27_DirectoryTargetIsScanned(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	a := tr.write("p/d/a.txt", "x BAD\n")
	r := tr.run(tr.p("p"), "d")
	wantCode(t, r, 1)
	if !hasOccurrence(r.out, a, posStr(1, 3, 1, 6), "BAD") {
		t.Errorf("missing finding for a.txt:\n%s", r.out)
	}
	if !strings.HasSuffix(r.out, "Found 1 finding for 1 rule in 1 file. Files checked: 1.\n") {
		t.Errorf("summary:\n%s", r.out)
	}
}

func TestR27_StdinWithDirectoryIsStillAnError(t *testing.T) {
	tr := newTree(t)
	tr.mkdir("p/d")
	rep := wantJSON(t, tr.runJSONStdin(tr.p("p"), "x", "--stdin", "d"), "error", 2)
	if !hasCode(rep, "target_access") {
		t.Errorf("codes = %v", codes(rep))
	}
}

func TestR27_FlagsHaveNoEffectOnAFileTarget(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/a.txt", "BAD\n")
	plain := tr.run(tr.p("p"), "a.txt")
	for _, flag := range []string{"-r", "--recurse", "--gitignore"} {
		if got := tr.run(tr.p("p"), flag, "a.txt"); got != plain {
			t.Errorf("%s changed the result:\n%+v\nwant %+v", flag, got, plain)
		}
	}
}

func TestR28_R29_DirectFilesAndRecursion(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	a := tr.write("p/d/a.txt", "BAD\n")
	b := tr.write("p/d/sub/b.txt", "BAD\n")
	tr.symlink(tr.p("p/d/sub"), "p/d/linkdir")

	s := wantScan(t, tr.runJSON(tr.p("p"), "d"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{a}) {
		t.Errorf("non-recursive files = %v, want only %s", got, a)
	}
	if s.Recursive {
		t.Errorf("recursive = true without -r")
	}
	for _, flag := range []string{"-r", "--recurse"} {
		s := wantScan(t, tr.runJSON(tr.p("p"), flag, "d"), "violations", 1)
		if got := scanFiles(s); !reflect.DeepEqual(got, []string{a, b}) {
			t.Errorf("%s files = %v, want [%s %s]", flag, got, a, b)
		}
		if !s.Recursive || s.Summary["files_checked"] != 2 || s.Summary["finding_count"] != 2 {
			t.Errorf("%s: recursive=%v summary=%v", flag, s.Recursive, s.Summary)
		}
	}
}

func TestR30_EachFileUsesItsOwnRules(t *testing.T) {
	tr := newTree(t)
	text := "BAD X Y\n"
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/sub/.veto", cfg(R{ID: "r", Off: true}.J(), rule("s", "X")))
	tr.write("p/sub/deep/.veto", cfgRoot(rule("t", "Y")))
	tr.write("p/sub/md/.veto", `{"version":1,"files":["*.md"],"rules":[`+rule("u", "Y")+`]}`)
	paths := []string{
		tr.write("p/a.txt", text),
		tr.write("p/sub/b.txt", text),
		tr.write("p/sub/deep/c.txt", text),
		tr.write("p/sub/md/d.md", text),
		tr.write("p/sub/md/e.cs", text),
	}
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "."), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, paths) {
		t.Fatalf("files = %v, want %v", got, paths)
	}
	var raw struct{ Files []map[string]any }
	json.Unmarshal([]byte(tr.runJSON(tr.p("p"), "-r", ".").out), &raw)
	for i, p := range paths {
		var single map[string]any
		json.Unmarshal([]byte(tr.runJSON(tr.p("p"), p).out), &single)
		delete(single, "schema_version")
		if !reflect.DeepEqual(raw.Files[i], single) {
			t.Errorf("%s: scan result differs from single-file result\nscan: %v\nfile: %v", p, raw.Files[i], single)
		}
	}
	want := map[string][]string{paths[0]: {"r"}, paths[1]: {"s"}, paths[2]: {"t"}, paths[3]: {"s", "u"}, paths[4]: {"s"}}
	for _, f := range s.Files {
		var ids []string
		for _, x := range f.Findings {
			ids = append(ids, x.RuleID)
		}
		if !reflect.DeepEqual(ids, want[*f.File]) {
			t.Errorf("%s rules = %v, want %v", *f.File, ids, want[*f.File])
		}
	}
}

func TestR31_SkipsGitDirectoriesAndVetoFiles(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/.git/x.txt", "BAD\n")
	tr.write("p/sub/.git/y.txt", "BAD\n")
	notes := tr.write("p/.notes.md", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "."), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{notes}) {
		t.Errorf("files = %v, want only %s", got, notes)
	}
	s = wantScan(t, tr.runJSON(tr.p("p"), "-r", ".git"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{tr.p("p/.git/x.txt")}) {
		t.Errorf("named .git target files = %v", got)
	}
}

func TestR32_NonTextFilesAreSkippedAndListed(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/d/ok.txt", "fine\n")
	png := tr.write("p/d/img.png", "\x89PNG\r\n\x1a\n\x00\x00BAD")
	bad := tr.write("p/d/latin1.txt", "caf\xe9 BAD\n")
	r := tr.run(tr.p("p"), "d")
	wantCode(t, r, 0)
	want := "Skipped (not UTF-8 text): " + png + "\nSkipped (not UTF-8 text): " + bad + "\n" +
		"No violations found.\nDirectory: " + tr.p("p/d") + "\nFiles checked: 1\nSkipped: 2\n"
	if r.out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", r.out, want)
	}
	s := wantScan(t, tr.runJSON(tr.p("p"), "d"), "clean", 0)
	wantSkipped := []map[string]any{{"file": png, "reason": "not_text"}, {"file": bad, "reason": "not_text"}}
	if !reflect.DeepEqual(s.Skipped, wantSkipped) || s.Summary["files_skipped"] != 2 {
		t.Errorf("skipped = %v, summary = %v", s.Skipped, s.Summary)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = baseEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestR33_GitignoreSkipsIgnoredFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("this test needs git on PATH")
	}
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	repo := tr.mkdir("p/repo")
	git(t, repo, "init", "-q")
	src := tr.write("p/repo/src/a.txt", "BAD\n")
	build := tr.write("p/repo/build/out.txt", "BAD\n")
	tracked := tr.write("p/repo/tracked.log", "BAD\n")
	git(t, repo, "add", "tracked.log")
	tr.write("p/repo/.git/info/exclude", "src/excluded.txt\n")
	tr.write("p/repo/src/excluded.txt", "BAD\n")
	gi := tr.write("p/repo/.gitignore", "build/\n*.log\n")
	outside := tr.write("p/plain/c.txt", "BAD\n")

	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "--gitignore", "."), "violations", 1)
	want := []string{outside, gi, src, tracked}
	if got := scanFiles(s); !reflect.DeepEqual(got, want) {
		t.Errorf("--gitignore files = %v\nwant %v", got, want)
	}
	s = wantScan(t, tr.runJSON(tr.p("p"), "-r", "."), "violations", 1)
	if got := scanFiles(s); len(got) != 6 || got[2] != build {
		t.Errorf("without --gitignore files = %v, want 6 with %s", got, build)
	}
}

func TestR33_GitignoreWithoutGitIsAnError(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/d/a.txt", "BAD\n")
	env := []string{"PATH=" + tr.p("nogit"), "HOME=" + binDir}
	r := tr.do(vetoBin, tr.p("p"), nil, env, "-r", "--gitignore", "d")
	wantTextError(t, r, "--gitignore needs git. Install git or remove --gitignore.")
	r = tr.do(vetoBin, tr.p("p"), nil, env, "--format", "json", "--gitignore", "d")
	s := wantScan(t, r, "error", 2)
	if len(s.Files) != 0 || len(s.Diagnostics) != 1 || s.Diagnostics[0].Code != "usage" || r.err != "" {
		t.Errorf("files = %v, diagnostics = %+v, stderr = %q", s.Files, s.Diagnostics, r.err)
	}
}

func TestR34_OnePhysicalFileOnceInFixedOrder(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	b := tr.write("p/d/b.txt", "BAD\n")
	a := tr.write("p/d/a.txt", "BAD\n")
	tr.symlink(a, "p/d/z.txt")
	tr.symlink(tr.p("p/d/missing"), "p/d/broken.txt")
	r1 := tr.runJSON(tr.p("p"), "d")
	s := wantScan(t, r1, "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{a, b}) {
		t.Errorf("files = %v, want [%s %s]", got, a, b)
	}
	if r2 := tr.runJSON(tr.p("p"), "d"); r2.out != r1.out {
		t.Errorf("two runs differ")
	}
}

func TestR35_R36_R37_ErrorsAreIsolated(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	badCfg := tr.write("p/d/bad/.veto", `{"version":1,"rules":[}`)
	for _, n := range []string{"1", "2", "3"} {
		tr.write("p/d/bad/"+n+".txt", "BAD\n")
	}
	x := tr.write("p/d/good/x.md", "BAD\n")

	r := tr.run(tr.p("p"), "-r", "d")
	wantCode(t, r, 2)
	if !hasOccurrence(r.out, x, posStr(1, 1, 1, 4), "BAD") {
		t.Errorf("missing finding for x.md:\n%s", r.out)
	}
	mustNotContain(t, "stdout", r.out, "/bad/1.txt")
	if !strings.HasSuffix(r.out, "Found 1 finding for 1 rule in 1 file. Files checked: 4.\n") {
		t.Errorf("summary:\n%s", r.out)
	}
	if n := strings.Count(r.err, "config syntax error in "+badCfg); n != 1 {
		t.Errorf("config error printed %d times:\n%s", n, r.err)
	}
	if !strings.HasSuffix(r.err, "veto: 3 files did not complete. Their findings are not reported.\n") {
		t.Errorf("stderr:\n%s", r.err)
	}

	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "d"), "error", 2)
	if s.Summary["files_with_errors"] != 3 || s.Summary["files_with_findings"] != 1 || s.Summary["finding_count"] != 1 {
		t.Errorf("summary = %v", s.Summary)
	}
	for _, f := range s.Files {
		if strings.Contains(*f.File, "/bad/") && (f.Status != "error" || len(f.Findings) != 0 || f.Diagnostics[0].Code != "config_syntax") {
			t.Errorf("%s: %+v", *f.File, f)
		}
	}

	os.Remove(badCfg)
	wantCode(t, tr.run(tr.p("p"), "-r", "d"), 1)
	tr.write("p/.veto", cfg(rule("r", "NOPE")))
	r = tr.run(tr.p("p"), "-r", "d")
	wantCode(t, r, 0)
	if want := "No violations found.\nDirectory: " + tr.p("p/d") + "\nFiles checked: 4\n"; r.out != want {
		t.Errorf("stdout = %q, want %q", r.out, want)
	}
}

func TestR37_EmptyAndNoRuleDirectories(t *testing.T) {
	tr := newTree(t)
	empty := tr.mkdir("p/empty")
	tr.write("p/norules/a.txt", "BAD\n")
	r := tr.run(tr.p("p"), "empty")
	wantCode(t, r, 0)
	if want := "No files to check.\nDirectory: " + empty + "\n"; r.out != want {
		t.Errorf("stdout = %q, want %q", r.out, want)
	}
	wantScan(t, tr.runJSON(tr.p("p"), "empty"), "no_rules", 0)
	r = tr.run(tr.p("p"), "norules")
	wantCode(t, r, 0)
	if want := "No active rules.\nDirectory: " + tr.p("p/norules") + "\nFiles checked: 1\n"; r.out != want {
		t.Errorf("stdout = %q, want %q", r.out, want)
	}
}

func TestR37_PluralSummary(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD"), rule("s", "UGLY")))
	tr.write("p/d/a.txt", "BAD UGLY\n")
	tr.write("p/d/b.txt", "BAD\n")
	tr.write("p/d/c.txt", "fine\n")
	r := tr.run(tr.p("p"), "d")
	if !strings.HasSuffix(r.out, "Found 3 findings for 2 rules in 2 files. Files checked: 3.\n") {
		t.Errorf("summary:\n%s", r.out)
	}
}

func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
}

func lock(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o755) })
}

func TestR28_FIFOIsNotCheckedOrListed(t *testing.T) {
	d, err := os.MkdirTemp(binDir, "fifo-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	os.WriteFile(d+"/.veto", []byte(cfgRoot(rule("r", "BAD"))), 0o644)
	os.WriteFile(d+"/a.txt", []byte("ok\n"), 0o644)
	if err := syscall.Mkfifo(d+"/pipe", 0o644); err != nil {
		t.Fatal(err)
	}
	s := wantScan(t, runBin(t, vetoBin, d, nil, nil, "--format", "json", "."), "clean", 0)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{d + "/a.txt"}) || len(s.Skipped) != 0 {
		t.Errorf("files = %v, skipped = %v", got, s.Skipped)
	}
}

func TestR31_LinksToVetoAndGitAreSkipped(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/.git/HEAD", "BAD\n")
	tr.symlink(tr.p("p/.veto"), "p/d/cfg")
	tr.symlink(tr.p("p/.git/HEAD"), "p/d/head")
	upper := tr.write("p/d/.GIT/x.txt", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "d"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{upper}) {
		t.Errorf("files = %v, want only %s", got, upper)
	}
}

func TestR31_NamedVetoFileIsChecked(t *testing.T) {
	tr := newTree(t)
	v := tr.write("p/.veto", cfg(rule("r", "BAD")))
	rep := wantJSON(t, tr.runJSON(tr.p("p"), ".veto"), "violations", 1)
	if *rep.File != v {
		t.Errorf("file = %q, want %q", *rep.File, v)
	}
}

func TestR32_NonTextFileIsSkippedBeforeConfigErrors(t *testing.T) {
	tr := newTree(t)
	tr.write("p/d/.veto", `{"version":1,"rules":[}`)
	png := tr.write("p/d/img.png", "\x89PNG\x00")
	tr.write("p/d/a.txt", "ok\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "d"), "error", 2)
	if !reflect.DeepEqual(s.Skipped, []map[string]any{{"file": png, "reason": "not_text"}}) || s.Summary["files_with_errors"] != 1 {
		t.Errorf("skipped = %v, summary = %v", s.Skipped, s.Summary)
	}
}

func TestR33_GitignoreWithNothingIgnored(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	git(t, tr.mkdir("p/repo"), "init", "-q")
	a := tr.write("p/repo/a.txt", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "--gitignore", "repo"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{a}) || len(s.Diagnostics) != 0 {
		t.Errorf("files = %v, diagnostics = %+v", got, s.Diagnostics)
	}
}

func TestR33_IgnoredFoldersAreNotEntered(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	repo := tr.mkdir("p/repo")
	git(t, repo, "init", "-q")
	tr.write("p/repo/.gitignore", "pgdata/\ndeps/\n")
	tr.write("p/repo/deps/lib/x.txt", "BAD\n")
	git(t, tr.p("p/repo/deps/lib"), "init", "-q")
	lock(t, tr.mkdir("p/repo/pgdata/base"))
	a := tr.write("p/repo/a.txt", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "--gitignore", "repo"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{tr.p("p/repo/.gitignore"), a}) {
		t.Errorf("files = %v", got)
	}
}

func TestR33_LinkToIgnoredFileIsSkipped(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	git(t, tr.mkdir("p/repo"), "init", "-q")
	gi := tr.write("p/repo/.gitignore", "*.log\n")
	tr.write("p/repo/b.log", "BAD\n")
	tr.symlink(tr.p("p/repo/b.log"), "p/repo/visible.txt")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "--gitignore", "repo"), "clean", 0)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{gi}) {
		t.Errorf("files = %v, want only %s", got, gi)
	}
}

func TestR33_HookEnvironmentDoesNotRedirectGit(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	repo := tr.mkdir("p/repo")
	git(t, repo, "init", "-q")
	tr.write("p/repo/.gitignore", "gen/\n")
	tr.write("p/repo/gen/g.txt", "BAD\n")
	sub := tr.mkdir("p/repo/sub")
	git(t, sub, "init", "-q")
	tr.write("p/repo/sub/.git/info/exclude", "skip.txt\n")
	tr.write("p/repo/sub/skip.txt", "BAD\n")
	keep := tr.write("p/repo/sub/keep.txt", "BAD\n")
	env := append(baseEnv(), "GIT_INDEX_FILE=.git/index", "GIT_DIR="+repo+"/.git", "GIT_WORK_TREE="+repo)
	r := tr.do(vetoBin, repo, nil, env, "--format", "json", "-r", "--gitignore", ".")
	s := wantScan(t, r, "violations", 1)
	want := []string{tr.p("p/repo/.gitignore"), keep}
	if got := scanFiles(s); !reflect.DeepEqual(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestR33_GlobalExcludesFileApplies(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	git(t, tr.mkdir("p/repo"), "init", "-q")
	tr.write("home/.config/git/ignore", "*.tmp\n")
	tr.write("p/repo/x.tmp", "BAD\n")
	a := tr.write("p/repo/a.txt", "BAD\n")
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + tr.p("home"), "TERM=dumb"}
	s := wantScan(t, tr.do(vetoBin, tr.p("p"), nil, env, "--format", "json", "-r", "--gitignore", "repo"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{a}) {
		t.Errorf("files = %v, want only %s", got, a)
	}
}

func TestR34_ByteOrderNotTraversalOrder(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	x := tr.write("p/d/sub/x.txt", "BAD\n")
	st := tr.write("p/d/sub.txt", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "d"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{st, x}) {
		t.Errorf("files = %v, want [%s %s]", got, st, x)
	}
}

func TestR35_UnreadableFolderFileAndLink(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	good := tr.write("p/d/good.txt", "BAD\n")
	locked := tr.mkdir("p/d/locked")
	tr.write("p/d/locked/secret.txt", "BAD\n")
	secret := tr.write("p/d/secret.txt", "BAD\n")
	link := tr.symlink(tr.p("p/d/locked/secret.txt"), "p/d/link.txt")
	lock(t, locked)
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(secret, 0o644) })

	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "d"), "error", 2)
	if len(s.Diagnostics) != 1 || s.Diagnostics[0].Code != "target_access" || *s.Diagnostics[0].File != locked {
		t.Errorf("scan diagnostics = %+v", s.Diagnostics)
	}
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{good, link, secret}) {
		t.Errorf("files = %v", got)
	}
	for _, f := range s.Files[1:] {
		if f.Status != "error" || *f.Diagnostics[len(f.Diagnostics)-1].File != *f.File {
			t.Errorf("%s: %+v", *f.File, f)
		}
	}
	r := tr.run(tr.p("p"), "-r", "d")
	wantCode(t, r, 2)
	if !strings.HasSuffix(r.err, "veto: 3 files did not complete. Their findings are not reported.\n") {
		t.Errorf("stderr:\n%s", r.err)
	}
}

func TestR30_UnreadableFilesKeepTheirOwnDiagnostics(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	tr.write("p/d/.veto", `{"version":1,"rules":[],"a":1,"b":2,"c":3}`)
	var paths []string
	for _, n := range []string{"one.txt", "two.txt", "three.txt"} {
		f := tr.write("p/d/"+n, "x\n")
		if err := os.Chmod(f, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(f, 0o644) })
		paths = append(paths, f)
	}
	var raw struct{ Files []map[string]any }
	json.Unmarshal([]byte(tr.runJSON(tr.p("p"), "d").out), &raw)
	if len(raw.Files) != 3 {
		t.Fatalf("files = %v", raw.Files)
	}
	for _, f := range raw.Files {
		var single map[string]any
		json.Unmarshal([]byte(tr.runJSON(tr.p("p"), f["file"].(string)).out), &single)
		delete(single, "schema_version")
		if !reflect.DeepEqual(f, single) {
			t.Errorf("scan result differs from single-file result\nscan: %v\nfile: %v", f, single)
		}
	}
}

func TestR37_StderrSortsDistinctDiagnostics(t *testing.T) {
	tr := newTree(t)
	b := tr.write("p/d/b/.veto", `{"version":1,"rules":[}`)
	a := tr.write("p/d/a/.veto", `{"version":1,"rules":[}`)
	tr.write("p/d/b/x.txt", "x\n")
	tr.write("p/d/a/x.txt", "x\n")
	r := tr.run(tr.p("p"), "-r", "d")
	wantCode(t, r, 2)
	ia, ib := strings.Index(r.err, a+":"), strings.Index(r.err, b+":")
	if ia < 0 || ib < 0 || ia > ib {
		t.Errorf("stderr order:\n%s", r.err)
	}
	if want := "No files completed.\nDirectory: " + tr.p("p/d") + "\nFiles checked: 2\n"; r.out != want {
		t.Errorf("stdout = %q, want %q", r.out, want)
	}
}

func TestR38_StatusPriority(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/d/a.txt", "BAD\n")
	tr.write("p/d/z.txt", "ok\n")
	wantScan(t, tr.runJSON(tr.p("p"), "d"), "violations", 1)
	tr.write("p/n/a.txt", "BAD\n")
	tr.write("p/n/.veto", cfgRoot())
	s := wantScan(t, tr.runJSON(tr.p("p"), "n"), "no_rules", 0)
	if s.Summary["files_checked"] != 1 {
		t.Errorf("summary = %v", s.Summary)
	}
}

func TestFixedFixtureAsDirectory(t *testing.T) {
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
	s := wantScan(t, tr.runJSON(tr.p("parent"), "-r", "child"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{target}) {
		t.Fatalf("files = %v", got)
	}
	expectSpans(t, s.Files[0], sp("root-only", 1, 1, 1, 5, "ROOT"), sp("no-em-dashes", 2, 2, 2, 4, "--"))
}

func TestR29_UnreadableFolderAloneIsAnError(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	tr.write("p/d/ok.txt", "ok\n")
	locked := tr.mkdir("p/d/locked")
	lock(t, locked)
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "d"), "error", 2)
	if s.Summary["files_with_errors"] != 0 || len(s.Diagnostics) != 1 || *s.Diagnostics[0].File != locked {
		t.Errorf("summary = %v, diagnostics = %+v", s.Summary, s.Diagnostics)
	}
	r := tr.run(tr.p("p"), "-r", "d")
	if !strings.HasSuffix(r.err, "veto: 1 file did not complete. Their findings are not reported.\n") {
		t.Errorf("stderr:\n%s", r.err)
	}
}

func TestR29_UnreadableTargetDirectoryHasNoFilesToCheck(t *testing.T) {
	skipIfRoot(t)
	tr := newTree(t)
	locked := tr.mkdir("d")
	lock(t, locked)
	r := tr.run(tr.root, "d")
	wantCode(t, r, 2)
	mustContain(t, "stdout", r.out, "No files to check.")
	mustNotContain(t, "stdout", r.out, "Check did not complete.")
}

func TestR33_StrayGitFileIsNotARepository(t *testing.T) {
	tr := newTree(t)
	tr.write("p/.veto", cfg(rule("r", "BAD")))
	g := tr.write("p/d/.git", "not a gitfile\n")
	a := tr.write("p/d/a.txt", "BAD\n")
	s := wantScan(t, tr.runJSON(tr.p("p"), "-r", "--gitignore", "d"), "violations", 1)
	if got := scanFiles(s); !reflect.DeepEqual(got, []string{g, a}) || len(s.Diagnostics) != 0 {
		t.Errorf("files = %v, diagnostics = %+v", got, s.Diagnostics)
	}
}
