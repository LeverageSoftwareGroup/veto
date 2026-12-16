package engine

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type Ignorer interface {
	Ignored(files []string) (map[string]bool, []Diagnostic)
}

type ScanInput struct {
	Dir       string
	Recursive bool
	Ignorer   Ignorer
	Config    string
	Cwd       string
}

type ScanResult struct {
	Directory    *string
	Recursive    bool
	Status       string
	Files        []Result
	Skipped      []string
	Diagnostics  []Diagnostic
	ConfigFailed bool
}

func Directory(path, cwd string) (string, bool) {
	phys, err := filepath.EvalSymlinks(absPath(path, cwd))
	if err != nil {
		return "", false
	}
	fi, err := os.Stat(phys)
	return phys, err == nil && fi.IsDir()
}

type candidate struct {
	path, phys string
	dir        bool
}

func Scan(in ScanInput) ScanResult {
	dir := in.Dir
	res := ScanResult{Directory: &dir, Recursive: in.Recursive}
	var src ruleSource = newDiscoverer()
	var cfgInfo fs.FileInfo
	if in.Config != "" {
		fixed, diags := loadFixed(in.Config, in.Cwd)
		if len(diags) > 0 {
			res.Diagnostics = diags
			res.Status = StatusError
			res.ConfigFailed = true
			return res
		}
		src = fixed
		cfgInfo, _ = os.Stat(fixed.configs[0].Path)
	}
	var found []candidate
	for level := []string{dir}; len(level) > 0; {
		var next []candidate
		for _, d := range level {
			next = append(next, readLevel(d, in.Recursive, &res)...)
		}
		next = dropIgnored(next, in.Ignorer, &res)
		level = nil
		for _, c := range next {
			if c.dir {
				level = append(level, c.path)
			} else {
				found = append(found, c)
			}
		}
	}

	seen := map[string]bool{}
	for _, c := range found {
		if seen[c.phys] || sameFile(cfgInfo, c.phys) {
			continue
		}
		seen[c.phys] = true
		r, binary := checkFile(src, c.phys)
		if binary {
			res.Skipped = append(res.Skipped, c.phys)
		} else {
			res.Files = append(res.Files, r)
		}
	}
	sort.Strings(res.Skipped)
	sort.SliceStable(res.Files, func(i, j int) bool { return *res.Files[i].File < *res.Files[j].File })
	res.Status = scanStatus(res)
	return res
}

func sameFile(want fs.FileInfo, path string) bool {
	if want == nil {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && os.SameFile(want, fi)
}

func readLevel(d string, recursive bool, res *ScanResult) []candidate {
	entries, err := os.ReadDir(d)
	if err != nil {
		res.Diagnostics = append(res.Diagnostics, targetDiag(CodeTargetAccess, d, "could not read the directory: %s. Check its permissions.", reason(err)))
		return nil
	}
	var out []candidate
	for _, e := range entries {
		full := filepath.Join(d, e.Name())
		switch {
		case e.Name() == ".veto":
		case e.Type()&fs.ModeSymlink != 0:
			if c, ok := linkCandidate(full, res); ok {
				out = append(out, c)
			}
		case e.IsDir():
			if e.Name() != ".git" && recursive {
				out = append(out, candidate{full, full, true})
			}
		case e.Type().IsRegular():
			out = append(out, candidate{full, full, false})
		}
	}
	return out
}

func linkCandidate(link string, res *ScanResult) (candidate, bool) {
	fail := func(err error) (candidate, bool) {
		p := link
		res.Files = append(res.Files, errorResult(&p, []Diagnostic{targetDiag(CodeTargetAccess, link,
			"could not resolve the symbolic link: %s. Check the permissions of the folders it passes through.", reason(err))}))
		return candidate{}, false
	}
	phys, err := filepath.EvalSymlinks(link)
	if errors.Is(err, fs.ErrNotExist) {
		return candidate{}, false
	}
	if err != nil {
		return fail(err)
	}
	fi, err := os.Stat(phys)
	if err != nil {
		return fail(err)
	}
	if !fi.Mode().IsRegular() || filepath.Base(phys) == ".veto" || slices.Contains(strings.Split(phys, string(filepath.Separator)), ".git") {
		return candidate{}, false
	}
	return candidate{link, phys, false}, true
}

func dropIgnored(cs []candidate, ig Ignorer, res *ScanResult) []candidate {
	if ig == nil || len(cs) == 0 {
		return cs
	}
	var paths []string
	for _, c := range cs {
		paths = append(paths, c.path)
		if c.phys != c.path {
			paths = append(paths, c.phys)
		}
	}
	ignored, diags := ig.Ignored(paths)
	res.Diagnostics = append(res.Diagnostics, diags...)
	kept := cs[:0]
	for _, c := range cs {
		if !ignored[c.path] && !ignored[c.phys] {
			kept = append(kept, c)
		}
	}
	return kept
}

func checkFile(src ruleSource, phys string) (Result, bool) {
	data, binary, err := readCandidate(phys)
	if binary {
		return Result{}, true
	}
	if err != nil {
		_, diags := src.discover(filepath.Dir(phys))
		diags = append(diags, targetDiag(CodeTargetAccess, phys, "could not read the target: %s. Check that the file exists and is readable.", reason(err)))
		return errorResult(&phys, diags), false
	}
	text, d := decodeText(phys, data)
	if d != nil {
		return Result{}, true
	}
	configs, diags := src.discover(filepath.Dir(phys))
	if len(diags) > 0 {
		return errorResult(&phys, diags), false
	}
	return completed(phys, text, configs, matchGlobs), false
}

func readCandidate(path string) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	head := make([]byte, 8192)
	n, err := io.ReadFull(f, head)
	head = head[:n]
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, true, nil
	}
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, err
	}
	rest, err := io.ReadAll(f)
	return append(head, rest...), false, err
}

func scanStatus(res ScanResult) string {
	status := StatusNoRules
	if len(res.Diagnostics) > 0 {
		return StatusError
	}
	for _, f := range res.Files {
		switch f.Status {
		case StatusError:
			return StatusError
		case StatusViolations:
			status = StatusViolations
		case StatusClean:
			if status == StatusNoRules {
				status = StatusClean
			}
		}
	}
	return status
}
