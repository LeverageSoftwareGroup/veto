package engine

import "strings"

func globMatch(pattern, rel string) bool {
	pattern, rel = strings.ToLower(pattern), strings.ToLower(rel)
	if !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	pattern = strings.TrimPrefix(pattern, "/")
	return segmentsMatch(strings.Split(pattern, "/"), strings.Split(rel, "/"))
}

func segmentsMatch(pat, path []string) bool {
	pi, ti := 0, 0
	star, mark := -1, 0
	for ti < len(path) {
		switch {
		case pi < len(pat) && pat[pi] == "**":
			star, mark = pi, ti
			pi++
		case pi < len(pat) && wildMatch(pat[pi], path[ti]):
			pi++
			ti++
		case star >= 0:
			mark++
			pi, ti = star+1, mark
		default:
			return false
		}
	}
	for pi < len(pat) && pat[pi] == "**" {
		pi++
	}
	return pi == len(pat)
}

func wildMatch(pat, s string) bool {
	p, t := []rune(pat), []rune(s)
	pi, ti := 0, 0
	star, mark := -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case star >= 0:
			mark++
			pi, ti = star+1, mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
