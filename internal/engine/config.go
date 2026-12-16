package engine

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/LeverageSoftwareGroup/veto/internal/jsonc"
)

type Rule struct {
	ID          string
	Enabled     bool
	Title       string
	Description *string
	Resolution  *string
	Files       []string
	Literals    []string
	Regexes     []*regexp.Regexp
	Config      string
	GlobBase    string
	Scope       []string
}

type Config struct {
	Path  string
	Root  bool
	Rules []*Rule
}

func parseConfig(path string, data []byte) (*Config, []Diagnostic) {
	diag := func(code string, pos jsonc.Pos, ruleID *string, format string, args ...any) Diagnostic {
		return Diagnostic{Code: code, Message: fmt.Sprintf(format, args...), File: &path, Line: &pos.Line, Column: &pos.Column, RuleID: ruleID}
	}
	if !utf8.Valid(data) {
		return nil, []Diagnostic{{Code: CodeConfigSyntax, Message: "configuration is not valid UTF-8. Save the file as UTF-8.", File: &path}}
	}
	src := strings.TrimPrefix(string(data), "\xEF\xBB\xBF")
	root, err := jsonc.Parse(src)
	if err != nil {
		e := err.(*jsonc.Error)
		return nil, []Diagnostic{diag(CodeConfigSyntax, e.Pos, nil, "%s.", e.Msg)}
	}

	var diags []Diagnostic
	schema := func(v *jsonc.Value, id *string, format string, args ...any) {
		diags = append(diags, diag(CodeConfigSchema, v.Pos, id, format, args...))
	}
	cfg := &Config{Path: path}
	if root.Kind != jsonc.Object {
		schema(root, nil, "the configuration must be a JSON object, not a %s. Use {\"version\": 1, \"rules\": []}.", root.Kind)
		return nil, diags
	}
	for _, m := range root.Members {
		switch m.Key {
		case "version", "root", "rules", "files":
		default:
			diags = append(diags, diag(CodeConfigSchema, m.KeyPos, nil, "unknown field %q. Allowed top-level fields are version, root, rules, and files.", m.Key))
		}
	}
	if v := root.Get("version"); v == nil {
		schema(root, nil, "missing required field \"version\". Add \"version\": 1.")
	} else if v.Kind != jsonc.Number || v.Number != "1" {
		schema(v, nil, "unsupported version. Set \"version\" to the integer 1.")
	}
	if v := root.Get("root"); v != nil {
		if v.Kind != jsonc.Bool {
			schema(v, nil, "\"root\" must be a Boolean, not a %s. Use true or false.", v.Kind)
		} else {
			cfg.Root = v.Bool
		}
	}
	rules := root.Get("rules")
	if rules == nil {
		schema(root, nil, "missing required field \"rules\". Add \"rules\": [].")
	} else if rules.Kind != jsonc.Array {
		schema(rules, nil, "\"rules\" must be an array, not a %s.", rules.Kind)
	} else {
		ids := map[string]bool{}
		for _, item := range rules.Items {
			r, ds := parseRule(item, path, diag)
			diags = append(diags, ds...)
			if r == nil {
				continue
			}
			if ids[r.ID] {
				id := r.ID
				schema(item, &id, "duplicate rule id %q in this configuration. Give each rule a unique id, or remove one definition.", r.ID)
				continue
			}
			ids[r.ID] = true
			cfg.Rules = append(cfg.Rules, r)
		}
	}
	if v := root.Get("files"); v != nil {
		if globs, msg := ruleGlobs(v); msg != "" {
			schema(v, nil, "%s", msg)
		} else {
			for _, r := range cfg.Rules {
				r.Scope = globs
			}
		}
	}
	if len(diags) > 0 {
		return &Config{Path: path, Root: cfg.Root}, diags
	}
	return cfg, nil
}

type diagFunc func(code string, pos jsonc.Pos, ruleID *string, format string, args ...any) Diagnostic

func parseRule(item *jsonc.Value, path string, diag diagFunc) (*Rule, []Diagnostic) {
	var diags []Diagnostic
	if item.Kind != jsonc.Object {
		return nil, []Diagnostic{diag(CodeConfigSchema, item.Pos, nil, "each rule must be a JSON object, not a %s.", item.Kind)}
	}
	r := &Rule{Enabled: true, Config: path, GlobBase: dirOf(path)}
	var idp *string
	if v := item.Get("id"); v == nil {
		diags = append(diags, diag(CodeConfigSchema, item.Pos, nil, "rule is missing required field \"id\". Add a nonempty string id."))
	} else if v.Kind != jsonc.String || v.Str == "" {
		diags = append(diags, diag(CodeConfigSchema, v.Pos, nil, "rule \"id\" must be a nonempty string."))
	} else {
		r.ID = v.Str
		idp = &r.ID
	}
	bad := func(v *jsonc.Value, format string, args ...any) {
		diags = append(diags, diag(CodeConfigSchema, v.Pos, idp, format, args...))
	}
	for _, m := range item.Members {
		v := m.Value
		switch m.Key {
		case "id":
		case "enabled":
			if v.Kind != jsonc.Bool {
				bad(v, "\"enabled\" must be a Boolean, not a %s. Use true or false.", v.Kind)
			} else {
				r.Enabled = v.Bool
			}
		case "title":
			if v.Kind != jsonc.String || v.Str == "" {
				bad(v, "\"title\" must be a nonempty string.")
			} else {
				r.Title = v.Str
			}
		case "description", "resolution":
			if v.Kind != jsonc.String {
				bad(v, "%q must be a string, not a %s.", m.Key, v.Kind)
				continue
			}
			s := v.Str
			if m.Key == "description" {
				r.Description = &s
			} else {
				r.Resolution = &s
			}
		case "files":
			list, msg := ruleGlobs(v)
			if msg != "" {
				bad(v, "%s", msg)
				continue
			}
			r.Files = list
		case "literals":
			list, ok := stringList(v)
			if !ok {
				bad(v, "%q must be an array of nonempty strings.", m.Key)
				continue
			}
			r.Literals = list
		case "regexes":
			if v.Kind != jsonc.Array {
				bad(v, "\"regexes\" must be an array of objects with \"pattern\" and optional \"flags\".")
				continue
			}
			for _, rx := range v.Items {
				re, ds := parseRegex(rx, idp, diag)
				diags = append(diags, ds...)
				if re != nil {
					r.Regexes = append(r.Regexes, re)
				}
			}
		default:
			diags = append(diags, diag(CodeConfigSchema, m.KeyPos, idp, "unknown rule field %q. Allowed fields are id, enabled, title, description, resolution, files, literals, and regexes.", m.Key))
		}
	}
	if r.Enabled && len(diags) == 0 {
		if item.Get("title") == nil {
			bad(item, "enabled rule is missing required field \"title\". Add a nonempty title, or set \"enabled\": false.")
		}
		if len(r.Literals)+len(r.Regexes) == 0 {
			bad(item, "enabled rule needs at least one literal or regex pattern.")
		}
	}
	if len(diags) > 0 {
		if idp != nil {
			return r, diags
		}
		return nil, diags
	}
	return r, nil
}

func parseRegex(v *jsonc.Value, idp *string, diag diagFunc) (*regexp.Regexp, []Diagnostic) {
	if v.Kind != jsonc.Object {
		return nil, []Diagnostic{diag(CodeConfigSchema, v.Pos, idp, "each regex must be an object with \"pattern\" and optional \"flags\", not a %s.", v.Kind)}
	}
	var diags []Diagnostic
	for _, m := range v.Members {
		if m.Key != "pattern" && m.Key != "flags" {
			diags = append(diags, diag(CodeConfigSchema, m.KeyPos, idp, "unknown regex field %q. Allowed fields are pattern and flags.", m.Key))
		}
	}
	pat := v.Get("pattern")
	if pat == nil {
		diags = append(diags, diag(CodeConfigSchema, v.Pos, idp, "regex is missing required field \"pattern\"."))
	} else if pat.Kind != jsonc.String || pat.Str == "" {
		diags = append(diags, diag(CodeConfigSchema, pat.Pos, idp, "\"pattern\" must be a nonempty string."))
		pat = nil
	}
	flags := ""
	if f := v.Get("flags"); f != nil {
		if f.Kind != jsonc.String {
			diags = append(diags, diag(CodeConfigSchema, f.Pos, idp, "\"flags\" must be a string, not a %s.", f.Kind))
		} else {
			seen := map[rune]bool{}
			for _, c := range f.Str {
				if !strings.ContainsRune("ims", c) || seen[c] {
					diags = append(diags, diag(CodeRegex, f.Pos, idp, "invalid regex flags %q. Use distinct characters from i, m, and s.", f.Str))
					break
				}
				seen[c] = true
			}
			flags = sortedFlags(f.Str)
		}
	}
	if pat == nil || len(diags) > 0 {
		return nil, diags
	}
	expr := pat.Str
	if flags != "" {
		expr = "(?" + flags + ")" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, []Diagnostic{diag(CodeRegex, pat.Pos, idp, "invalid regex %q: %s. The regex dialect is RE2: lookaround and backreferences are not supported.", pat.Str, regexReason(err))}
	}
	return re, nil
}

func regexReason(err error) string {
	s := err.Error()
	return strings.TrimPrefix(s, "error parsing regexp: ")
}

func sortedFlags(f string) string {
	r := []rune(f)
	sort.Slice(r, func(i, j int) bool { return r[i] < r[j] })
	return string(r)
}

func ruleGlobs(v *jsonc.Value) ([]string, string) {
	list, ok := stringList(v)
	if !ok {
		return nil, "\"files\" must be an array of nonempty strings."
	}
	if len(list) == 0 {
		return nil, "\"files\" must contain at least one glob pattern. Remove the field to apply the rule to every file."
	}
	return list, ""
}

func stringList(v *jsonc.Value) ([]string, bool) {
	if v.Kind != jsonc.Array {
		return nil, false
	}
	out := []string{}
	for _, it := range v.Items {
		if it.Kind != jsonc.String || it.Str == "" {
			return nil, false
		}
		out = append(out, it.Str)
	}
	return out, true
}
