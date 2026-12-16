package regression

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var vetoBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "veto-regression-bin")
	if err != nil {
		panic(err)
	}
	vetoBin = filepath.Join(dir, "veto")
	out, err := exec.Command("go", "build", "-o", vetoBin, "github.com/LeverageSoftwareGroup/veto/cmd/veto").CombinedOutput()
	if err != nil {
		os.Stderr.Write(out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestA66_ExamplePolicy(t *testing.T) {
	want := [][5]any{
		{8, 14, 8, 26, "load-bearing"},
		{9, 6, 9, 18, "LOAD-BEARING"},
		{10, 10, 10, 21, "not because"},
		{11, 1, 11, 12, "NOT BECAUSE"},
		{12, 15, 12, 34, "explains everything"},
		{13, 4, 13, 23, "Explains Everything"},
		{14, 5, 14, 29, "here's the uncomfortable"},
		{15, 1, 15, 25, "Here's The Uncomfortable"},
		{16, 1, 16, 25, "This is not a bug. It is"},
		{17, 1, 17, 30, "That isn't just speed, that's"},
		{18, 1, 18, 29, "It's not merely style; it is"},
		{19, 1, 19, 25, "It’s not only fast. It’s"},
		{20, 1, 20, 23, "This not a drill. It's"},
		{21, 1, 22, 8, "This is not a sentence that ends without a pivot.\nThat is"},
		{23, 12, 23, 13, "—"},
		{23, 31, 23, 32, "—"},
		{24, 9, 24, 10, "–"},
		{26, 1, 26, 28, `This is not "quoted." It is`},
		{27, 1, 27, 31, "That isn’t (really) it. That’s"},
		{28, 1, 28, 32, "It is not just one thing, it is"},
	}

	policy, err := os.ReadFile("../examples/prose.veto")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	marked := strings.Replace(string(policy), `"version": 1,`, `"version": 1, "root": true,`, 1)
	os.WriteFile(filepath.Join(root, ".veto"), []byte(marked), 0o644)
	corpus, err := os.ReadFile("prose/corpus.md")
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(vetoBin, "--stdin", "--format", "json", filepath.Join(root, "corpus.md"))
	cmd.Stdin = bytes.NewReader(corpus)
	out, _ := cmd.Output()
	var res struct {
		Status   string
		Findings []struct {
			Start, End  struct{ Line, Column int }
			MatchedText string `json:"matched_text"`
		}
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	var got [][5]any
	for _, f := range res.Findings {
		got = append(got, [5]any{f.Start.Line, f.Start.Column, f.End.Line, f.End.Column, f.MatchedText})
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings differ from the expected rows\n got  %v\n want %v", got, want)
	}

	cmd = exec.Command(vetoBin, "--stdin", "--format", "json", filepath.Join(root, "corpus.txt"))
	cmd.Stdin = bytes.NewReader(corpus)
	out, _ = cmd.Output()
	if !bytes.Contains(out, []byte(`"status": "no_rules"`)) {
		t.Errorf("a .txt target must have no active rules:\n%s", out)
	}
}
