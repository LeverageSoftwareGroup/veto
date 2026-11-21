package main

import (
	"errors"
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const baselinePath = ".comment-baseline"

type comment struct {
	Line int
	Text string
}

func findComments(src []byte) []comment {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile("", -1, len(src)), src, nil, scanner.ScanComments)
	var out []comment
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok == token.COMMENT && !strings.HasPrefix(lit, "//go:") {
			first, _, _ := strings.Cut(lit, "\n")
			out = append(out, comment{fset.Position(pos).Line, first})
		}
	}
}

func scanTree(root string) (map[string][]comment, error) {
	found := map[string][]comment{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if cs := findComments(src); len(cs) > 0 {
			found[filepath.ToSlash(path)] = cs
		}
		return nil
	})
	return found, err
}

func parseBaseline(text string) (map[string]int, error) {
	baseline := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line == "" {
			continue
		}
		i := strings.LastIndex(line, " ")
		n, err := strconv.Atoi(line[i+1:])
		if i < 0 || err != nil {
			return nil, fmt.Errorf("%s: bad line %q. Use: <path> <count>", baselinePath, line)
		}
		baseline[line[:i]] = n
	}
	return baseline, nil
}

func ratchet(baseline, counts map[string]int) []string {
	paths := map[string]bool{}
	for path := range baseline {
		paths[path] = true
	}
	for path := range counts {
		paths[path] = true
	}
	var problems []string
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		have, allowed := counts[path], baseline[path]
		switch {
		case have > allowed:
			problems = append(problems, fmt.Sprintf("%s: %d comments, baseline %d. Delete the new comments.", path, have, allowed))
		case have < allowed:
			problems = append(problems, fmt.Sprintf("%s: %d comments, baseline %d. Lower the baseline: go run ./internal/tools/commentlint -update", path, have, allowed))
		}
	}
	return problems
}

func main() {
	list := flag.Bool("list", false, "print every comment")
	update := flag.Bool("update", false, "write the current counts to "+baselinePath)
	flag.Parse()
	if err := run(*list, *update); err != nil {
		fmt.Fprintln(os.Stderr, "commentlint:", err)
		os.Exit(1)
	}
}

func run(list, update bool) error {
	found, err := scanTree(".")
	if err != nil {
		return err
	}
	paths := slices.Sorted(maps.Keys(found))
	if list {
		for _, path := range paths {
			for _, c := range found[path] {
				fmt.Printf("%s:%d: %s\n", path, c.Line, c.Text)
			}
		}
		return nil
	}
	if update {
		var b strings.Builder
		for _, path := range paths {
			fmt.Fprintf(&b, "%s %d\n", path, len(found[path]))
		}
		return os.WriteFile(baselinePath, []byte(b.String()), 0o644)
	}
	data, err := os.ReadFile(baselinePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	baseline, err := parseBaseline(string(data))
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for path, cs := range found {
		counts[path] = len(cs)
	}
	problems := ratchet(baseline, counts)
	if len(problems) > 0 {
		return errors.New("comments are banned in Go files.\n" + strings.Join(problems, "\n"))
	}
	return nil
}
