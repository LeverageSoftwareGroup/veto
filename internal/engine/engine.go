package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	CodeUsage          = "usage"
	CodeTargetAccess   = "target_access"
	CodeTargetEncoding = "target_encoding"
	CodeConfigAccess   = "config_access"
	CodeConfigSyntax   = "config_syntax"
	CodeConfigSchema   = "config_schema"
	CodeRegex          = "regex"
)

const (
	StatusClean      = "clean"
	StatusViolations = "violations"
	StatusNoRules    = "no_rules"
	StatusError      = "error"
)

type Diagnostic struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	File    *string `json:"file"`
	Line    *int    `json:"line"`
	Column  *int    `json:"column"`
	RuleID  *string `json:"rule_id"`
}

type Position struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type Finding struct {
	Rule        *Rule
	Start, End  Position
	StartOffset int
	EndOffset   int
	Matched     string
}

type Result struct {
	File        *string
	Status      string
	Findings    []Finding
	Diagnostics []Diagnostic
	ActiveRules *int
}

type Input struct {
	Path   string
	Cwd    string
	Stdin  bool
	Text   []byte
	Config string
}

const stdinLabel = "<stdin>"

type globMode int

const (
	matchGlobs globMode = iota
	ignoreGlobs
)

type ruleSource interface {
	discover(dir string) ([]*Config, []Diagnostic)
}

type fixedSource struct{ configs []*Config }

func (f fixedSource) discover(string) ([]*Config, []Diagnostic) { return f.configs, nil }

func loadFixed(path, cwd string) (fixedSource, []Diagnostic) {
	abs := absPath(path, cwd)
	if phys, err := filepath.EvalSymlinks(abs); err == nil {
		abs = phys
	}
	cfg, diags, found := loadConfig(abs, "Name a rule file, not a directory.")
	if !found {
		return fixedSource{}, []Diagnostic{{Code: CodeConfigAccess, File: &abs,
			Message: "the configuration file does not exist. Check the --config path."}}
	}
	if cfg == nil || len(diags) > 0 {
		return fixedSource{}, diags
	}
	base := cwd
	if phys, err := filepath.EvalSymlinks(cwd); err == nil {
		base = phys
	}
	for _, r := range cfg.Rules {
		r.GlobBase = base
	}
	return fixedSource{[]*Config{cfg}}, nil
}

func stdinTarget(path, cwd string) string {
	if path == "" {
		return stdinLabel
	}
	abs := absPath(path, cwd)
	if phys, d := resolveTarget(abs, true); d == nil {
		return phys
	}
	if phys, err := filepath.EvalSymlinks(abs); err == nil {
		return phys
	}
	return abs
}

func absPath(path, cwd string) string {
	if filepath.IsAbs(path) {
		return resolveDots(path)
	}
	volume := filepath.VolumeName(path)
	rest := path[len(volume):]
	if rest != "" && os.IsPathSeparator(rest[0]) {
		return resolveDots(filepath.VolumeName(cwd) + path)
	}
	base := cwd
	if volume != "" {
		if abs, err := filepath.Abs(volume); err == nil {
			base = abs
		}
	}
	return resolveDots(base + string(filepath.Separator) + rest)
}

func Check(in Input) Result {
	var src ruleSource = newDiscoverer()
	var diags []Diagnostic
	mode := matchGlobs
	if in.Config != "" {
		src, diags = loadFixed(in.Config, in.Cwd)
		if in.Stdin {
			mode = ignoreGlobs
		}
	}

	var phys string
	if mode == ignoreGlobs {
		phys = stdinTarget(in.Path, in.Cwd)
	} else {
		var d *Diagnostic
		phys, d = resolveTarget(absPath(in.Path, in.Cwd), in.Stdin)
		if d != nil {
			return errorResult(nil, append(diags, *d))
		}
	}

	configs, cdiags := src.discover(filepath.Dir(phys))
	diags = append(diags, cdiags...)

	data := in.Text
	if !in.Stdin {
		var err error
		data, err = os.ReadFile(phys)
		if err != nil {
			diags = append(diags, targetDiag(CodeTargetAccess, phys, "could not read the target: %s. Check that the file exists and is readable.", reason(err)))
			return errorResult(&phys, diags)
		}
	}
	text, d := decodeText(phys, data)
	if d != nil {
		diags = append(diags, *d)
	}
	if len(diags) > 0 {
		return errorResult(&phys, diags)
	}

	return completed(phys, text, configs, mode)
}

func completed(phys, text string, configs []*Config, mode globMode) Result {
	active := activeRules(configs, phys, mode)
	n := len(active)
	res := Result{File: &phys, ActiveRules: &n}
	res.Findings = match(text, active)
	switch {
	case n == 0:
		res.Status = StatusNoRules
	case len(res.Findings) == 0:
		res.Status = StatusClean
	default:
		res.Status = StatusViolations
	}
	return res
}

func errorResult(file *string, diags []Diagnostic) Result {
	return Result{File: file, Status: StatusError, Diagnostics: diags}
}

func targetDiag(code, path, format string, args ...any) Diagnostic {
	p := path
	return Diagnostic{Code: code, Message: fmt.Sprintf(format, args...), File: &p}
}

func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

func resolveDots(abs string) string {
	sep := string(filepath.Separator)
	abs = filepath.FromSlash(abs)
	volume := filepath.VolumeName(abs)
	out := volume + sep
	for _, part := range strings.Split(abs[len(volume):], sep) {
		switch part {
		case "", ".":
		case "..":
			if phys, err := filepath.EvalSymlinks(out); err == nil {
				out = phys
			}
			out = filepath.Dir(out)
		default:
			out = filepath.Join(out, part)
		}
	}
	return out
}

func resolveTarget(abs string, stdin bool) (string, *Diagnostic) {
	fail := func(format string, args ...any) (string, *Diagnostic) {
		d := targetDiag(CodeTargetAccess, abs, format, args...)
		return "", &d
	}
	lfi, err := os.Lstat(abs)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fail("could not access the target: %s. Check the permissions of the file and its folders.", reason(err))
		}
		if !stdin {
			return fail("the target does not exist. Check the path.")
		}
		return resolveMissing(abs)
	}
	phys, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if lfi.Mode()&fs.ModeSymlink != 0 {
			return fail("the target is a broken symbolic link. Fix the link or scan the file it should reference.")
		}
		return fail("could not resolve the target: %s.", reason(err))
	}
	fi, err := os.Stat(phys)
	if err != nil {
		return fail("could not access the target: %s.", reason(err))
	}
	if fi.IsDir() {
		return fail("the target is a directory. --stdin needs a file path. Remove --stdin to scan the directory.")
	}
	if !stdin && !fi.Mode().IsRegular() {
		return fail("the target is not a regular file. Veto scans regular text files.")
	}
	return phys, nil
}

func resolveMissing(abs string) (string, *Diagnostic) {
	rest := []string{filepath.Base(abs)}
	dir := filepath.Dir(abs)
	for {
		fi, err := os.Stat(dir)
		if err == nil {
			if !fi.IsDir() {
				d := targetDiag(CodeTargetAccess, abs, "the target path passes through %s, which is not a directory. Check the path.", dir)
				return "", &d
			}
			phys, err := filepath.EvalSymlinks(dir)
			if err != nil {
				d := targetDiag(CodeTargetAccess, abs, "could not resolve %s: %s.", dir, reason(err))
				return "", &d
			}
			for i := len(rest) - 1; i >= 0; i-- {
				phys = filepath.Join(phys, rest[i])
			}
			return phys, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			d := targetDiag(CodeTargetAccess, abs, "could not access %s: %s. Check the folder permissions.", dir, reason(err))
			return "", &d
		}
		if lfi, lerr := os.Lstat(dir); lerr == nil && lfi.Mode()&fs.ModeSymlink != 0 {
			d := targetDiag(CodeTargetAccess, abs, "the target path passes through the broken symbolic link %s. Fix the link.", dir)
			return "", &d
		}
		rest = append(rest, filepath.Base(dir))
		parent := filepath.Dir(dir)
		if parent == dir {
			d := targetDiag(CodeTargetAccess, abs, "no ancestor of the target exists.")
			return "", &d
		}
		dir = parent
	}
}

func decodeText(path string, data []byte) (string, *Diagnostic) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	at := func(off int, format string) *Diagnostic {
		pos := positionAt(string(data[:off]), off)
		d := targetDiag(CodeTargetEncoding, path, "%s", format)
		d.Line, d.Column = &pos.Line, &pos.Column
		return &d
	}
	if !utf8.Valid(data) {
		off := 0
		for off < len(data) {
			r, size := utf8.DecodeRune(data[off:])
			if r == utf8.RuneError && size <= 1 {
				break
			}
			off += size
		}
		return "", at(off, "the text is not valid UTF-8. Veto checks UTF-8 text files only.")
	}
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return "", at(i, "the text contains a NUL character. Veto checks text files only.")
	}
	return string(data), nil
}

func positionAt(text string, off int) Position {
	return newPositioner(text).at(off)
}

type positioner struct {
	text                       string
	starts                     []int
	lastLine, lastOff, lastCol int
}

func newPositioner(text string) *positioner {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return &positioner{text: text, starts: starts}
}

func (p *positioner) at(off int) Position {
	text := p.text
	idx := sort.Search(len(p.starts), func(i int) bool { return p.starts[i] > off }) - 1
	lineStart := p.starts[idx]
	line := idx + 1
	from, col := lineStart, 1
	if p.lastCol > 0 && idx == p.lastLine && off >= p.lastOff {
		from, col = p.lastOff, p.lastCol
	}
	col += utf8.RuneCountInString(text[from:off])
	p.lastLine, p.lastOff, p.lastCol = idx, off, col
	if off < len(text) && text[off] == '\n' && off > lineStart && text[off-1] == '\r' {
		col--
	}
	return Position{line, col}
}

type discovery struct {
	configs []*Config
	diags   []Diagnostic
}

type discoverer map[string]discovery

func newDiscoverer() discoverer { return discoverer{} }

func (c discoverer) discover(dir string) ([]*Config, []Diagnostic) {
	if d, ok := c[dir]; ok {
		return d.configs, d.diags
	}
	configs, diags, stop := readConfig(dir)
	if parent := filepath.Dir(dir); !stop && parent != dir {
		pc, pd := c.discover(parent)
		configs = append(configs, pc...)
		diags = append(diags, pd...)
	}
	configs, diags = slices.Clip(configs), slices.Clip(diags)
	c[dir] = discovery{configs, diags}
	return configs, diags
}

func readConfig(dir string) ([]*Config, []Diagnostic, bool) {
	cfg, diags, found := loadConfig(filepath.Join(dir, ".veto"), "Replace it with a .veto file or rename the directory.")
	switch {
	case !found:
		return nil, nil, false
	case cfg == nil:
		return nil, diags, true
	}
	return []*Config{cfg}, diags, cfg.Root
}

func loadConfig(path, dirHint string) (*Config, []Diagnostic, bool) {
	access := func(format string, args ...any) (*Config, []Diagnostic, bool) {
		return nil, []Diagnostic{{Code: CodeConfigAccess, Message: fmt.Sprintf(format, args...), File: &path}}, true
	}
	fi, err := os.Stat(path)
	switch {
	case err == nil && fi.IsDir():
		return access("the configuration path is a directory. %s", dirHint)
	case err == nil:
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return access("could not read the configuration: %s. Check its permissions.", reason(rerr))
		}
		cfg, ds := parseConfig(path, data)
		return cfg, ds, true
	case errors.Is(err, fs.ErrNotExist):
		if lfi, lerr := os.Lstat(path); lerr == nil && lfi.Mode()&fs.ModeSymlink != 0 {
			return access("the configuration is a broken symbolic link. Fix or remove the link.")
		}
		return nil, nil, false
	default:
		return access("could not access the configuration: %s. Check the permissions of %s.", reason(err), filepath.Dir(path))
	}
}

func activeRules(configs []*Config, target string, mode globMode) []*Rule {
	effective := map[string]*Rule{}
	for i := len(configs) - 1; i >= 0; i-- {
		for _, r := range configs[i].Rules {
			effective[r.ID] = r
		}
	}
	var active []*Rule
	for _, r := range effective {
		if r.Enabled && (mode == ignoreGlobs || globsMatch(r.Scope, r.GlobBase, target) && globsMatch(r.Files, r.GlobBase, target)) {
			active = append(active, r)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].ID < active[j].ID })
	return active
}

func globsMatch(globs []string, dir, target string) bool {
	if len(globs) == 0 {
		return true
	}
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		rel = "../" + filepath.Base(target)
	}
	rel = filepath.ToSlash(rel)
	outside := rel == ".." || strings.HasPrefix(rel, "../")
	for _, g := range globs {
		if outside && strings.Contains(g, "/") {
			continue
		}
		if globMatch(g, rel) {
			return true
		}
	}
	return false
}

func dirOf(path string) string { return filepath.Dir(path) }

func match(text string, rules []*Rule) []Finding {
	var out []Finding
	pos := newPositioner(text)
	for _, r := range rules {
		seen := map[[2]int]bool{}
		add := func(s, e int) {
			if s == e || seen[[2]int{s, e}] {
				return
			}
			seen[[2]int{s, e}] = true
			out = append(out, Finding{Rule: r, StartOffset: s, EndOffset: e, Matched: text[s:e],
				Start: pos.at(s), End: pos.at(e)})
		}
		for _, lit := range r.Literals {
			for from := 0; ; {
				i := strings.Index(text[from:], lit)
				if i < 0 {
					break
				}
				add(from+i, from+i+len(lit))
				from += i + len(lit)
			}
		}
		for _, re := range r.Regexes {
			for _, m := range re.FindAllStringIndex(text, -1) {
				add(m[0], m[1])
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.StartOffset != b.StartOffset {
			return a.StartOffset < b.StartOffset
		}
		if a.EndOffset != b.EndOffset {
			return a.EndOffset < b.EndOffset
		}
		return a.Rule.ID < b.Rule.ID
	})
	return out
}
