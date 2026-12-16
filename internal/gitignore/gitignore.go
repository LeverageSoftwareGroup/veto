package gitignore

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/LeverageSoftwareGroup/veto/internal/engine"
)

type Git struct {
	Bin string
	Env []string
}

func Find() (Git, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return Git{}, err
	}
	probe := exec.Command(bin, "rev-parse", "--local-env-vars")
	probe.Env = []string{}
	out, err := probe.Output()
	if err != nil {
		return Git{}, err
	}
	local := strings.Fields(string(out))
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(local, name) {
			env = append(env, kv)
		}
	}
	return Git{bin, env}, nil
}

func (g Git) Ignored(files []string) (map[string]bool, []engine.Diagnostic) {
	roots := map[string]string{}
	byRepo := map[string][]string{}
	for _, f := range files {
		if root := repoRoot(filepath.Dir(f), roots); root != "" {
			byRepo[root] = append(byRepo[root], f)
		}
	}
	repos := make([]string, 0, len(byRepo))
	for r := range byRepo {
		repos = append(repos, r)
	}
	sort.Strings(repos)

	ignored := map[string]bool{}
	var diags []engine.Diagnostic
	for _, root := range repos {
		var in bytes.Buffer
		for _, f := range byRepo[root] {
			rel, _ := filepath.Rel(root, f)
			in.WriteString(filepath.ToSlash(rel))
			in.WriteByte(0)
		}
		cmd := exec.Command(g.Bin, "-C", root, "check-ignore", "-z", "--stdin")
		cmd.Env = g.Env
		cmd.Stdin = &in
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		var ee *exec.ExitError
		if err != nil && !(errors.As(err, &ee) && ee.ExitCode() == 1) {
			p := root
			msg := strings.TrimSpace(errOut.String())
			if msg == "" {
				msg = err.Error()
			}
			diags = append(diags, engine.Diagnostic{Code: engine.CodeTargetAccess, File: &p,
				Message: "git could not read the ignore rules: " + msg + ". Check the repository or remove --gitignore."})
			continue
		}
		for _, rel := range strings.Split(out.String(), "\x00") {
			if rel != "" {
				ignored[filepath.Join(root, filepath.FromSlash(rel))] = true
			}
		}
	}
	return ignored, diags
}

func repoRoot(dir string, cache map[string]string) string {
	if r, ok := cache[dir]; ok {
		return r
	}
	var root string
	if isRepo(dir) {
		root = dir
	} else if parent := filepath.Dir(dir); parent != dir {
		root = repoRoot(parent, cache)
	}
	cache[dir] = root
	return root
}

func isRepo(dir string) bool {
	p := filepath.Join(dir, ".git")
	fi, err := os.Lstat(p)
	if err != nil {
		return false
	}
	if fi.IsDir() {
		return true
	}
	data, err := os.ReadFile(p)
	return err == nil && bytes.HasPrefix(data, []byte("gitdir:"))
}
