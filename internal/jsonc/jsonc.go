package jsonc

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type Kind int

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

func (k Kind) String() string {
	return [...]string{"null", "Boolean", "number", "string", "array", "object"}[k]
}

type Pos struct {
	Line, Column int
}

type Member struct {
	Key    string
	KeyPos Pos
	Value  *Value
}

type Value struct {
	Kind    Kind
	Pos     Pos
	Bool    bool
	Number  string
	Str     string
	Items   []*Value
	Members []Member
}

func (v *Value) Get(key string) *Value {
	for _, m := range v.Members {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

type Error struct {
	Pos Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%d:%d: %s", e.Pos.Line, e.Pos.Column, e.Msg) }

func Parse(src string) (*Value, error) {
	clean, err := stripComments(src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: clean, orig: src, lines: lineStarts(clean)}
	p.skipSpace()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.i < len(p.src) {
		return nil, p.errAt(p.i, "unexpected %s after the top-level value", p.describe(p.i))
	}
	return v, nil
}

func stripComments(src string) (string, error) {
	b := []byte(src)
	lines := lineStarts(src)
	inString := false
	lineStart := true
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inString {
			switch c {
			case '\\':
				i++
			case '"':
				inString = false
			case '\n':
				inString = false
				lineStart = true
			}
			continue
		}
		if c == '\n' {
			lineStart = true
			continue
		}
		if lineStart && (c == ' ' || c == '\t' || c == '\r') {
			continue
		}
		if lineStart && (c == '#' || hasPrefix(b, i, "--") || hasPrefix(b, i, "//")) {
			for i < len(b) && b[i] != '\n' {
				b[i] = ' '
				i++
			}
			i--
			continue
		}
		lineStart = false
		if hasPrefix(b, i, "/*") {
			start := i
			b[i], b[i+1] = ' ', ' '
			i += 2
			for {
				if i >= len(b) {
					return "", &Error{posOf(src, lines, start), "unterminated block comment: add */ to close it"}
				}
				if hasPrefix(b, i, "*/") {
					b[i], b[i+1] = ' ', ' '
					i++
					break
				}
				if b[i] != '\n' && b[i] != '\r' {
					b[i] = ' '
				}
				i++
			}
			continue
		}
		if c == '"' {
			inString = true
		}
	}
	return string(b), nil
}

func hasPrefix(b []byte, i int, s string) bool {
	return i+len(s) <= len(b) && string(b[i:i+len(s)]) == s
}

func lineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func posOf(s string, starts []int, off int) Pos {
	lo, hi := 0, len(starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if starts[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return Pos{lo + 1, utf8.RuneCountInString(s[starts[lo]:off]) + 1}
}

const maxDepth = 100

type parser struct {
	src                        string
	orig                       string
	lines                      []int
	i                          int
	depth                      int
	lastLine, lastOff, lastCol int
}

func (p *parser) pos() Pos {
	if p.lastCol > 0 && p.i >= p.lastOff && !strings.Contains(p.orig[p.lastOff:p.i], "\n") {
		p.lastCol += utf8.RuneCountInString(p.orig[p.lastOff:p.i])
		p.lastOff = p.i
		return Pos{p.lastLine, p.lastCol}
	}
	pos := posOf(p.orig, p.lines, p.i)
	p.lastLine, p.lastOff, p.lastCol = pos.Line, p.i, pos.Column
	return pos
}

func (p *parser) errAt(off int, format string, args ...any) error {
	return &Error{posOf(p.orig, p.lines, off), fmt.Sprintf(format, args...)}
}

func (p *parser) describe(off int) string {
	if off >= len(p.src) {
		return "end of file"
	}
	r, _ := utf8.DecodeRuneInString(p.src[off:])
	return strconv.QuoteRune(r)
}

func (p *parser) skipSpace() {
	for p.i < len(p.src) {
		switch p.src[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() (*Value, error) {
	if p.i >= len(p.src) {
		return nil, p.errAt(p.i, "unexpected end of file: expected a value")
	}
	pos := p.pos()
	switch c := p.src[p.i]; {
	case c == '{' || c == '[':
		if p.depth == maxDepth {
			return nil, p.errAt(p.i, "objects and arrays nest deeper than %d levels: reduce the nesting", maxDepth)
		}
		p.depth++
		defer func() { p.depth-- }()
		if c == '{' {
			return p.object(pos)
		}
		return p.array(pos)
	case c == '"':
		s, err := p.str()
		if err != nil {
			return nil, err
		}
		return &Value{Kind: String, Pos: pos, Str: s}, nil
	case c == '\'':
		return nil, p.errAt(p.i, "single-quoted strings are not valid: use double quotes")
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number(pos)
	default:
		for _, lit := range []struct {
			word string
			v    Value
		}{{"true", Value{Kind: Bool, Bool: true}}, {"false", Value{Kind: Bool}}, {"null", Value{Kind: Null}}} {
			if strings.HasPrefix(p.src[p.i:], lit.word) {
				p.i += len(lit.word)
				v := lit.v
				v.Pos = pos
				return &v, nil
			}
		}
		return nil, p.errAt(p.i, "unexpected %s: expected a value", p.describe(p.i))
	}
}

func (p *parser) object(pos Pos) (*Value, error) {
	v := &Value{Kind: Object, Pos: pos}
	p.i++
	p.skipSpace()
	if p.i < len(p.src) && p.src[p.i] == '}' {
		p.i++
		return v, nil
	}
	seen := map[string]bool{}
	for {
		p.skipSpace()
		if p.i >= len(p.src) {
			return nil, p.errAt(p.i, "unexpected end of file: expected a key and a closing }")
		}
		if p.src[p.i] == '}' {
			return nil, p.errAt(p.i, "trailing comma before }: remove the comma")
		}
		if p.src[p.i] != '"' {
			if p.src[p.i] == '\'' {
				return nil, p.errAt(p.i, "single-quoted strings are not valid: use double quotes")
			}
			return nil, p.errAt(p.i, "unexpected %s: expected a double-quoted key", p.describe(p.i))
		}
		keyOff := p.i
		keyPos := p.pos()
		key, err := p.str()
		if err != nil {
			return nil, err
		}
		if seen[key] {
			return nil, p.errAt(keyOff, "duplicate key %q: remove one of the definitions", key)
		}
		seen[key] = true
		p.skipSpace()
		if p.i >= len(p.src) || p.src[p.i] != ':' {
			return nil, p.errAt(p.i, "unexpected %s: expected : after key %q", p.describe(p.i), key)
		}
		p.i++
		p.skipSpace()
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		v.Members = append(v.Members, Member{key, keyPos, val})
		p.skipSpace()
		if p.i >= len(p.src) {
			return nil, p.errAt(p.i, "unexpected end of file: expected , or }")
		}
		switch p.src[p.i] {
		case ',':
			p.i++
		case '}':
			p.i++
			return v, nil
		default:
			return nil, p.errAt(p.i, "unexpected %s: expected , or }", p.describe(p.i))
		}
	}
}

func (p *parser) array(pos Pos) (*Value, error) {
	v := &Value{Kind: Array, Pos: pos}
	p.i++
	p.skipSpace()
	if p.i < len(p.src) && p.src[p.i] == ']' {
		p.i++
		return v, nil
	}
	for {
		p.skipSpace()
		if p.i < len(p.src) && p.src[p.i] == ']' {
			return nil, p.errAt(p.i, "trailing comma before ]: remove the comma")
		}
		item, err := p.value()
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, item)
		p.skipSpace()
		if p.i >= len(p.src) {
			return nil, p.errAt(p.i, "unexpected end of file: expected , or ]")
		}
		switch p.src[p.i] {
		case ',':
			p.i++
		case ']':
			p.i++
			return v, nil
		default:
			return nil, p.errAt(p.i, "unexpected %s: expected , or ]", p.describe(p.i))
		}
	}
}

func (p *parser) number(pos Pos) (*Value, error) {
	start := p.i
	s := p.src
	i := p.i
	if s[i] == '-' {
		i++
	}
	digits := func() int {
		n := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			n++
		}
		return n
	}
	if i < len(s) && s[i] == '0' {
		i++
	} else if digits() == 0 {
		return nil, p.errAt(start, "invalid number")
	}
	if i < len(s) && s[i] == '.' {
		i++
		if digits() == 0 {
			return nil, p.errAt(start, "invalid number")
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if digits() == 0 {
			return nil, p.errAt(start, "invalid number")
		}
	}
	p.i = i
	return &Value{Kind: Number, Pos: pos, Number: s[start:i]}, nil
}

func (p *parser) str() (string, error) {
	start := p.i
	p.i++
	var sb strings.Builder
	for {
		if p.i >= len(p.src) || p.src[p.i] == '\n' {
			return "", p.errAt(start, "unterminated string: add the closing double quote on the same line")
		}
		c := p.src[p.i]
		switch {
		case c == '"':
			p.i++
			return sb.String(), nil
		case c < 0x20:
			return "", p.errAt(p.i, "control character in string: use an escape such as \\n or \\t")
		case c == '\\':
			if p.i+1 >= len(p.src) {
				return "", p.errAt(start, "unterminated string: add the closing double quote on the same line")
			}
			esc := p.src[p.i+1]
			p.i += 2
			switch esc {
			case '"', '\\', '/':
				sb.WriteByte(esc)
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'u':
				r, err := p.hex4(p.i - 2)
				if err != nil {
					return "", err
				}
				if utf16.IsSurrogate(r) {
					lo := rune(-1)
					if strings.HasPrefix(p.src[p.i:], "\\u") {
						p.i += 2
						if lo, err = p.hex4(p.i - 2); err != nil {
							return "", err
						}
					}
					r = utf16.DecodeRune(r, lo)
					if r == utf8.RuneError {
						return "", p.errAt(p.i-6, "invalid surrogate pair in \\u escape")
					}
				}
				sb.WriteRune(r)
			default:
				return "", p.errAt(p.i-2, "invalid escape \\%c in string", esc)
			}
		default:
			sb.WriteByte(c)
			p.i++
		}
	}
}

func (p *parser) hex4(escOff int) (rune, error) {
	if p.i+4 > len(p.src) {
		return 0, p.errAt(escOff, "invalid \\u escape: expected four hex digits")
	}
	n, err := strconv.ParseUint(p.src[p.i:p.i+4], 16, 32)
	if err != nil {
		return 0, p.errAt(escOff, "invalid \\u escape: expected four hex digits")
	}
	p.i += 4
	return rune(n), nil
}
