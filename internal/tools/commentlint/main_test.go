package main

import (
	"reflect"
	"testing"
)

func TestFindComments(t *testing.T) {
	src := "package p\n" +
		"\n" +
		"//go:generate stringer\n" +
		"// doc\n" +
		"var a = \"// text\" // trailing\n" +
		"var b = `/* text */`\n" +
		"/* block\n" +
		"   two */\n"
	got := findComments([]byte(src))
	want := []comment{{4, "// doc"}, {5, "// trailing"}, {7, "/* block"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findComments = %v, want %v", got, want)
	}
}

func TestParseBaseline(t *testing.T) {
	got, err := parseBaseline("a/b.go 2\nc.go 1\n")
	want := map[string]int{"a/b.go": 2, "c.go": 1}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("parseBaseline = %v, %v, want %v", got, err, want)
	}
	if _, err := parseBaseline("a.go two\n"); err == nil {
		t.Error("parseBaseline accepted a count that is not a number")
	}
}

func TestRatchet(t *testing.T) {
	baseline := map[string]int{"same.go": 2, "more.go": 1, "less.go": 3, "gone.go": 1}
	counts := map[string]int{"same.go": 2, "more.go": 2, "less.go": 1, "new.go": 1}
	got := ratchet(baseline, counts)
	want := []string{
		"gone.go: 0 comments, baseline 1. Lower the baseline: go run ./internal/tools/commentlint -update",
		"less.go: 1 comments, baseline 3. Lower the baseline: go run ./internal/tools/commentlint -update",
		"more.go: 2 comments, baseline 1. Delete the new comments.",
		"new.go: 1 comments, baseline 0. Delete the new comments.",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ratchet = %q, want %q", got, want)
	}
}
