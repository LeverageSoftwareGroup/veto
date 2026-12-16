package acceptance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	vetoBin string
	binDir  string
)

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	tmp, err := os.MkdirTemp("", "veto-acceptance-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot create temp dir:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	tmp, err = filepath.EvalSymlinks(tmp)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot resolve temp dir:", err)
		return 1
	}
	binDir = filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	moduleRoot := filepath.Dir(wd)
	vetoBin = filepath.Join(binDir, "veto")
	cmd := exec.Command("go", "build", "-o", vetoBin, "github.com/LeverageSoftwareGroup/veto/cmd/veto")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ACCEPTANCE SETUP FAILED: go build github.com/LeverageSoftwareGroup/veto/cmd/veto failed: %v\n%s\n", err, out)
		return 1
	}
	return m.Run()
}

type result struct {
	out, err string
	code     int
}

func baseEnv() []string {
	return []string{"PATH=/usr/bin:/bin", "HOME=" + binDir, "TERM=dumb"}
}

func runBin(t *testing.T, bin, cwd string, stdin *string, env []string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	if env == nil {
		env = baseEnv()
	}
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = strings.NewReader(*stdin)
	}
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("command timed out (possible stall): %s %q", filepath.Base(bin), args)
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			t.Fatalf("cannot run %s: %v", bin, err)
		}
	}
	r := result{out: so.String(), err: se.String(), code: code}
	if strings.Contains(r.err, "goroutine ") && strings.Contains(r.err, "panic") {
		t.Errorf("stack trace on stderr (crash):\n%s", r.err)
	}
	return r
}

type tree struct {
	t    *testing.T
	root string
}

func newTree(t *testing.T) *tree {
	return newTreeCfg(t, `{"version":1,"root":true,"rules":[]}`)
}

func newTreeCfg(t *testing.T, rootCfg string) *tree {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr := &tree{t: t, root: root}
	tr.write(".veto", rootCfg)
	return tr
}

func (tr *tree) p(rel string) string { return filepath.Join(tr.root, rel) }

func (tr *tree) write(rel, content string) string {
	tr.t.Helper()
	p := tr.p(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		tr.t.Fatal(err)
	}
	return p
}

func (tr *tree) mkdir(rel string) string {
	tr.t.Helper()
	p := tr.p(rel)
	if err := os.MkdirAll(p, 0o755); err != nil {
		tr.t.Fatal(err)
	}
	return p
}

func (tr *tree) symlink(target, rel string) string {
	tr.t.Helper()
	p := tr.p(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		tr.t.Fatal(err)
	}
	return p
}

func snapshot(root string) map[string]string {
	m := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		info, lerr := os.Lstat(p)
		if lerr != nil {
			m[p] = "ERR"
			return nil
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			m[p] = "L:" + l
		case info.IsDir():
			m[p] = fmt.Sprintf("D:%o", info.Mode().Perm())
		default:
			b, _ := os.ReadFile(p)
			sum := sha256.Sum256(b)
			m[p] = fmt.Sprintf("F:%o:%d:%d:%s", info.Mode().Perm(), info.Size(), info.ModTime().UnixNano(), hex.EncodeToString(sum[:]))
		}
		return nil
	})
	return m
}

func diffKeys(a, b map[string]string) []string {
	var d []string
	for k, v := range a {
		if b[k] != v {
			d = append(d, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			d = append(d, k)
		}
	}
	sort.Strings(d)
	return d
}

func (tr *tree) do(bin, cwd string, stdin *string, env []string, args ...string) result {
	tr.t.Helper()
	if cwd == "" {
		cwd = tr.root
	}
	before := snapshot(tr.root)
	r := runBin(tr.t, bin, cwd, stdin, env, args...)
	after := snapshot(tr.root)
	if !reflect.DeepEqual(before, after) {
		tr.t.Errorf("input files changed during the run: %v", diffKeys(before, after))
	}
	return r
}

func (tr *tree) run(cwd string, args ...string) result {
	tr.t.Helper()
	return tr.do(vetoBin, cwd, nil, nil, args...)
}

func (tr *tree) runStdin(cwd, stdin string, args ...string) result {
	tr.t.Helper()
	return tr.do(vetoBin, cwd, &stdin, nil, args...)
}

func (tr *tree) runJSON(cwd string, args ...string) result {
	tr.t.Helper()
	return tr.run(cwd, append([]string{"--format", "json"}, args...)...)
}

func (tr *tree) runJSONStdin(cwd, stdin string, args ...string) result {
	tr.t.Helper()
	return tr.runStdin(cwd, stdin, append([]string{"--format", "json"}, args...)...)
}

type Re struct{ Pattern, Flags string }

type R struct {
	ID, Title, Desc, Res string
	Files, Lits          []string
	Re                   []Re
	Off                  bool
}

func (r R) J() string {
	m := map[string]any{"id": r.ID}
	if r.Off {
		m["enabled"] = false
	} else {
		title := r.Title
		if title == "" {
			title = "Title " + r.ID
		}
		m["title"] = title
	}
	if r.Desc != "" {
		m["description"] = r.Desc
	}
	if r.Res != "" {
		m["resolution"] = r.Res
	}
	if len(r.Files) > 0 {
		m["files"] = r.Files
	}
	if len(r.Lits) > 0 {
		m["literals"] = r.Lits
	}
	if len(r.Re) > 0 {
		var rs []map[string]string
		for _, x := range r.Re {
			e := map[string]string{"pattern": x.Pattern}
			if x.Flags != "" {
				e["flags"] = x.Flags
			}
			rs = append(rs, e)
		}
		m["regexes"] = rs
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

func rule(id string, lits ...string) string { return R{ID: id, Lits: lits}.J() }

func ruleRe(id, pattern, flags string) string {
	return R{ID: id, Re: []Re{{pattern, flags}}}.J()
}

func ruleF(id string, files []string, lits ...string) string {
	return R{ID: id, Files: files, Lits: lits}.J()
}

func cfg(rules ...string) string {
	return `{"version":1,"rules":[` + strings.Join(rules, ",") + `]}`
}

func cfgRoot(rules ...string) string {
	return `{"version":1,"root":true,"rules":[` + strings.Join(rules, ",") + `]}`
}

type jpos struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type jfinding struct {
	File        string  `json:"file"`
	RuleID      string  `json:"rule_id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Resolution  *string `json:"resolution"`
	ConfigFile  string  `json:"config_file"`
	Start       jpos    `json:"start"`
	End         jpos    `json:"end"`
	MatchedText string  `json:"matched_text"`
}

type jdiag struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	File    *string `json:"file"`
	Line    *int    `json:"line"`
	Column  *int    `json:"column"`
	RuleID  *string `json:"rule_id"`
}

type jreport struct {
	SchemaVersion int        `json:"schema_version"`
	File          *string    `json:"file"`
	Status        string     `json:"status"`
	Findings      []jfinding `json:"findings"`
	Diagnostics   []jdiag    `json:"diagnostics"`
	Summary       struct {
		ActiveRules   *int `json:"active_rules"`
		FindingCount  int  `json:"finding_count"`
		ViolatedRules int  `json:"violated_rules"`
	} `json:"summary"`
}

func isInt(v any) bool {
	f, ok := v.(float64)
	return ok && f == float64(int64(f))
}

func keysAre(t *testing.T, name string, m map[string]any, want ...string) {
	t.Helper()
	var got []string
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	w := append([]string(nil), want...)
	sort.Strings(w)
	if !reflect.DeepEqual(got, w) {
		t.Errorf("%s keys = %v, want exactly %v", name, got, w)
	}
}

func checkRawSchema(t *testing.T, raw map[string]any) {
	t.Helper()
	keysAre(t, "top-level", raw, "schema_version", "file", "status", "findings", "diagnostics", "summary")
	if v, ok := raw["schema_version"]; !ok || !isInt(v) || v.(float64) != 1 {
		t.Errorf("schema_version = %v, want integer 1", raw["schema_version"])
	}
	switch f := raw["file"].(type) {
	case nil, string:
	default:
		t.Errorf("file has type %T, want string or null", f)
	}
	if _, ok := raw["status"].(string); !ok {
		t.Errorf("status must be a string")
	}
	fs, ok := raw["findings"].([]any)
	if !ok {
		t.Fatalf("findings must be an array (never null), got %T", raw["findings"])
	}
	ds, ok := raw["diagnostics"].([]any)
	if !ok {
		t.Fatalf("diagnostics must be an array (never null), got %T", raw["diagnostics"])
	}
	sm, ok := raw["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary must be an object")
	}
	keysAre(t, "summary", sm, "active_rules", "finding_count", "violated_rules")
	if v := sm["active_rules"]; v != nil && !isInt(v) {
		t.Errorf("summary.active_rules must be integer or null, got %v", v)
	}
	for _, k := range []string{"finding_count", "violated_rules"} {
		if !isInt(sm[k]) {
			t.Errorf("summary.%s must be an integer, got %v", k, sm[k])
		}
	}
	for i, f := range fs {
		fm, ok := f.(map[string]any)
		if !ok {
			t.Errorf("finding %d is not an object", i)
			continue
		}
		keysAre(t, "finding", fm, "file", "rule_id", "title", "description", "resolution", "config_file", "start", "end", "matched_text")
		for _, k := range []string{"file", "rule_id", "title", "config_file", "matched_text"} {
			if _, ok := fm[k].(string); !ok {
				t.Errorf("finding.%s must be a string, got %T", k, fm[k])
			}
		}
		for _, k := range []string{"description", "resolution"} {
			switch fm[k].(type) {
			case nil, string:
			default:
				t.Errorf("finding.%s must be string or null, got %T", k, fm[k])
			}
		}
		for _, k := range []string{"start", "end"} {
			pm, ok := fm[k].(map[string]any)
			if !ok {
				t.Errorf("finding.%s must be an object", k)
				continue
			}
			keysAre(t, "finding."+k, pm, "line", "column")
			if !isInt(pm["line"]) || !isInt(pm["column"]) {
				t.Errorf("finding.%s line/column must be integers", k)
			}
		}
	}
	for i, d := range ds {
		dm, ok := d.(map[string]any)
		if !ok {
			t.Errorf("diagnostic %d is not an object", i)
			continue
		}
		keysAre(t, "diagnostic", dm, "code", "message", "file", "line", "column", "rule_id")
		for _, k := range []string{"code", "message"} {
			if _, ok := dm[k].(string); !ok {
				t.Errorf("diagnostic.%s must be a string, got %T", k, dm[k])
			}
		}
		for _, k := range []string{"file", "rule_id"} {
			switch dm[k].(type) {
			case nil, string:
			default:
				t.Errorf("diagnostic.%s must be string or null, got %T", k, dm[k])
			}
		}
		for _, k := range []string{"line", "column"} {
			if v := dm[k]; v != nil && !isInt(v) {
				t.Errorf("diagnostic.%s must be integer or null, got %v", k, v)
			}
		}
	}
}

func parseReport(t *testing.T, out string) jreport {
	t.Helper()
	if strings.ContainsRune(out, 0x1b) {
		t.Errorf("JSON output contains a terminal escape sequence")
	}
	dec := json.NewDecoder(strings.NewReader(out))
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\nstdout: %q", err, out)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout holds more than one JSON value: %q", out)
	}
	checkRawSchema(t, raw)
	var rep jreport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("cannot decode report: %v", err)
	}
	return rep
}

func wantJSON(t *testing.T, r result, status string, code int) jreport {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit code = %d, want %d\nstdout: %s\nstderr: %s", r.code, code, r.out, r.err)
	}
	rep := parseReport(t, r.out)
	if rep.Status != status {
		t.Fatalf("status = %q, want %q\nstdout: %s", rep.Status, status, r.out)
	}
	if rep.Summary.FindingCount != len(rep.Findings) {
		t.Errorf("summary.finding_count = %d, len(findings) = %d", rep.Summary.FindingCount, len(rep.Findings))
	}
	ids := map[string]bool{}
	for _, f := range rep.Findings {
		ids[f.RuleID] = true
		if rep.File != nil && f.File != *rep.File {
			t.Errorf("finding.file = %q, report file = %q", f.File, *rep.File)
		}
		if !filepath.IsAbs(f.File) || !filepath.IsAbs(f.ConfigFile) {
			t.Errorf("finding paths must be absolute: %q %q", f.File, f.ConfigFile)
		}
	}
	if rep.Summary.ViolatedRules != len(ids) {
		t.Errorf("summary.violated_rules = %d, distinct rule ids = %d", rep.Summary.ViolatedRules, len(ids))
	}
	for i := 1; i < len(rep.Findings); i++ {
		a, b := rep.Findings[i-1], rep.Findings[i]
		ka := []int{a.Start.Line, a.Start.Column, a.End.Line, a.End.Column}
		kb := []int{b.Start.Line, b.Start.Column, b.End.Line, b.End.Column}
		for j := range ka {
			if ka[j] != kb[j] {
				if ka[j] > kb[j] {
					t.Errorf("findings not sorted by start, end: %v before %v", a, b)
				}
				goto sorted
			}
		}
		if a.RuleID > b.RuleID {
			t.Errorf("findings with equal spans not sorted by rule id: %s before %s", a.RuleID, b.RuleID)
		}
	sorted:
	}
	if rep.SchemaVersion != 1 {
		t.Errorf("schema_version = %d", rep.SchemaVersion)
	}
	switch status {
	case "clean":
		if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules < 1 {
			t.Errorf("clean needs active_rules >= 1, got %v", rep.Summary.ActiveRules)
		}
		if len(rep.Findings) != 0 || len(rep.Diagnostics) != 0 {
			t.Errorf("clean must have no findings or diagnostics")
		}
	case "no_rules":
		if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules != 0 {
			t.Errorf("no_rules needs active_rules == 0, got %v", rep.Summary.ActiveRules)
		}
		if len(rep.Findings) != 0 || len(rep.Diagnostics) != 0 {
			t.Errorf("no_rules must have no findings or diagnostics")
		}
	case "violations":
		if len(rep.Findings) == 0 {
			t.Errorf("violations needs findings")
		}
		if len(rep.Diagnostics) != 0 {
			t.Errorf("violations must have no diagnostics")
		}
		if rep.Summary.ActiveRules == nil || *rep.Summary.ActiveRules < rep.Summary.ViolatedRules {
			t.Errorf("active_rules (%v) must be >= violated_rules (%d)", rep.Summary.ActiveRules, rep.Summary.ViolatedRules)
		}
	case "error":
		if len(rep.Findings) != 0 || rep.Summary.FindingCount != 0 || rep.Summary.ViolatedRules != 0 {
			t.Errorf("error must have no findings and zero counts")
		}
		if rep.Summary.ActiveRules != nil {
			t.Errorf("error must have active_rules null")
		}
		if len(rep.Diagnostics) == 0 {
			t.Errorf("error must have at least one diagnostic")
		}
		if r.err != "" {
			t.Errorf("JSON error must not duplicate a message on stderr, got %q", r.err)
		}
		for _, d := range rep.Diagnostics {
			if d.Code == "" || d.Message == "" {
				t.Errorf("diagnostic needs code and message: %+v", d)
			}
		}
	}
	return rep
}

func codes(rep jreport) []string {
	var c []string
	for _, d := range rep.Diagnostics {
		c = append(c, d.Code)
	}
	return c
}

func hasCode(rep jreport, allowed ...string) bool {
	for _, d := range rep.Diagnostics {
		for _, a := range allowed {
			if d.Code == a {
				return true
			}
		}
	}
	return false
}

type span struct {
	rule           string
	sl, sc, el, ec int
	text           string
}

func sp(rule string, sl, sc, el, ec int, text string) span {
	return span{rule, sl, sc, el, ec, text}
}

func spansOf(rep jreport) []span {
	var s []span
	for _, f := range rep.Findings {
		s = append(s, span{f.RuleID, f.Start.Line, f.Start.Column, f.End.Line, f.End.Column, f.MatchedText})
	}
	return s
}

func expectSpans(t *testing.T, rep jreport, want ...span) {
	t.Helper()
	got := spansOf(rep)
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func posStr(sl, sc, el, ec int) string { return fmt.Sprintf("%d:%d-%d:%d", sl, sc, el, ec) }

var posRe = regexp.MustCompile(`\d+:\d+-\d+:\d+`)

func hasOccurrence(out, path, pos, matched string) bool {
	qm := strconv.Quote(matched)
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, path) && strings.Contains(ln, pos) && strings.Contains(ln, qm) {
			return true
		}
	}
	return false
}

func mustContain(t *testing.T, label, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Errorf("%s: missing %q in:\n%s", label, sub, s)
		}
	}
}

func mustNotContain(t *testing.T, label, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			t.Errorf("%s: unexpected %q in:\n%s", label, sub, s)
		}
	}
}

func wantCode(t *testing.T, r result, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit code = %d, want %d\nstdout: %s\nstderr: %s", r.code, code, r.out, r.err)
	}
}

func wantTextError(t *testing.T, r result, subs ...string) {
	t.Helper()
	wantCode(t, r, 2)
	if r.out != "" {
		t.Errorf("stdout must be empty on error, got %q", r.out)
	}
	if strings.TrimSpace(r.err) == "" {
		t.Errorf("stderr must explain the error")
	}
	mustContain(t, "stderr", r.err, subs...)
}
