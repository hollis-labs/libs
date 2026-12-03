package directives

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A small YAML reader for registry files: block mappings and sequences,
// flow sequences of scalars, the empty flow mapping, plain, single- and
// double-quoted scalars, and comments. It produces the same values
// encoding/json would (map[string]any, []any, string, float64, bool, nil),
// so a registry goes through one strict JSON decode whatever its format.

type yline struct {
	num    int // 1-based
	indent int
	text   string // without indentation and comment
}

type yparser struct {
	lines []yline
	i     int
}

func parseYAML(src []byte) (any, error) {
	var lines []yline
	for n, raw := range strings.Split(string(src), "\n") {
		raw = strings.TrimSuffix(raw, "\r")
		body := strings.TrimLeft(raw, " ")
		if strings.HasPrefix(body, "\t") {
			return nil, fmt.Errorf("line %d: tab in indentation", n+1)
		}
		text, err := stripComment(body)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n+1, err)
		}
		text = strings.TrimRight(text, " \t")
		if text == "" {
			continue
		}
		if len(lines) == 0 && text == "---" {
			continue
		}
		if text == "---" || text == "..." {
			return nil, fmt.Errorf("line %d: only one document is supported", n+1)
		}
		lines = append(lines, yline{num: n + 1, indent: len(raw) - len(body), text: text})
	}
	if len(lines) == 0 {
		return nil, errors.New("empty document")
	}
	p := &yparser{lines: lines}
	v, err := p.block(lines[0].indent)
	if err != nil {
		return nil, err
	}
	if p.i < len(p.lines) {
		return nil, fmt.Errorf("line %d: unexpected indentation", p.lines[p.i].num)
	}
	return v, nil
}

// stripComment removes a comment: "#" at the start or after whitespace,
// outside quotes.
func stripComment(s string) (string, error) {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0 && c == quote:
			if quote == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			quote = 0
		case quote != 0:
		case (c == '"' || c == '\'') && (i == 0 || strings.ContainsRune(" \t[,:-", rune(s[i-1]))):
			quote = c
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i], nil
		}
	}
	return s, nil
}

func isSeqItem(t string) bool { return t == "-" || strings.HasPrefix(t, "- ") }

func (p *yparser) errf(format string, a ...any) error {
	n := 0
	if p.i < len(p.lines) {
		n = p.lines[p.i].num
	} else if len(p.lines) > 0 {
		n = p.lines[len(p.lines)-1].num
	}
	return fmt.Errorf("line %d: %s", n, fmt.Sprintf(format, a...))
}

// block parses the block node whose lines start at indent.
func (p *yparser) block(indent int) (any, error) {
	if isSeqItem(p.lines[p.i].text) {
		return p.seq(indent)
	}
	return p.mapping(indent)
}

func (p *yparser) seq(indent int) (any, error) {
	out := []any{}
	for p.i < len(p.lines) {
		l := p.lines[p.i]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, p.errf("unexpected indentation")
		}
		if !isSeqItem(l.text) {
			break
		}
		rest := strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")
		switch {
		case rest == "":
			p.i++
			if p.i < len(p.lines) && p.lines[p.i].indent > indent {
				v, err := p.block(p.lines[p.i].indent)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			} else {
				out = append(out, nil)
			}
		case mappingKey(rest):
			// "- key: value": a mapping whose first line shares the dash's
			// line; its other keys sit at the column of that first key.
			col := indent + len(l.text) - len(rest)
			p.lines[p.i] = yline{num: l.num, indent: col, text: rest}
			v, err := p.mapping(col)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		default:
			v, err := scalar(rest)
			if err != nil {
				return nil, p.errf("%v", err)
			}
			out = append(out, v)
			p.i++
		}
	}
	return out, nil
}

func (p *yparser) mapping(indent int) (any, error) {
	out := map[string]any{}
	for p.i < len(p.lines) {
		l := p.lines[p.i]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, p.errf("unexpected indentation")
		}
		if isSeqItem(l.text) {
			return nil, p.errf("sequence item where a mapping key was expected")
		}
		key, rest, err := splitKey(l.text)
		if err != nil {
			return nil, p.errf("%v", err)
		}
		if _, dup := out[key]; dup {
			return nil, p.errf("duplicate key %q", key)
		}
		p.i++
		if rest != "" {
			v, err := scalar(rest)
			if err != nil {
				p.i--
				return nil, p.errf("%v", err)
			}
			out[key] = v
			continue
		}
		switch {
		case p.i < len(p.lines) && p.lines[p.i].indent > indent:
			v, err := p.block(p.lines[p.i].indent)
			if err != nil {
				return nil, err
			}
			out[key] = v
		case p.i < len(p.lines) && p.lines[p.i].indent == indent && isSeqItem(p.lines[p.i].text):
			v, err := p.seq(indent) // a sequence may sit at its key's indentation
			if err != nil {
				return nil, err
			}
			out[key] = v
		default:
			out[key] = nil
		}
	}
	return out, nil
}

var plainKeyRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_ .-]*:( |$)`)

// mappingKey reports whether s starts with "key:" followed by a space or
// the end of the line.
func mappingKey(s string) bool {
	if plainKeyRE.MatchString(s) {
		return true
	}
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		_, _, err := splitKey(s)
		return err == nil
	}
	return false
}

func splitKey(s string) (string, string, error) {
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		end := closingQuote(s)
		if end < 0 || end+1 >= len(s) || s[end+1] != ':' || (end+2 < len(s) && s[end+2] != ' ') {
			return "", "", errors.New("expected a quoted key followed by ':'")
		}
		k, err := scalar(s[:end+1])
		if err != nil {
			return "", "", err
		}
		return k.(string), strings.TrimSpace(s[end+2:]), nil
	}
	loc := plainKeyRE.FindStringIndex(s)
	if loc == nil {
		return "", "", errors.New("expected 'key: value'")
	}
	colon := strings.Index(s, ":")
	for colon >= 0 && colon+1 < len(s) && s[colon+1] != ' ' {
		next := strings.Index(s[colon+1:], ":")
		if next < 0 {
			return "", "", errors.New("expected 'key: value'")
		}
		colon += 1 + next
	}
	return strings.TrimSpace(s[:colon]), strings.TrimSpace(s[colon+1:]), nil
}

// closingQuote returns the index of the quote that closes the quoted
// scalar at the start of s, or -1.
func closingQuote(s string) int {
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q:
			if q == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			return i
		}
	}
	return -1
}

var (
	intRE   = regexp.MustCompile(`^[-+]?[0-9]+$`)
	floatRE = regexp.MustCompile(`^[-+]?([0-9]+\.[0-9]*|\.[0-9]+|[0-9]+)([eE][-+]?[0-9]+)?$`)
)

func scalar(s string) (any, error) {
	switch s[0] {
	case '"':
		if closingQuote(s) != len(s)-1 {
			return nil, errors.New("bad double-quoted scalar")
		}
		var v string
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return nil, fmt.Errorf("double-quoted scalar: %w", err)
		}
		return v, nil
	case '\'':
		if closingQuote(s) != len(s)-1 {
			return nil, errors.New("bad single-quoted scalar")
		}
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	case '[':
		return flowSeq(s)
	case '{':
		if strings.TrimSpace(s[1:]) == "}" {
			return map[string]any{}, nil
		}
		return nil, errors.New("flow mappings are not supported; use a block mapping")
	case '&', '*', '!', '|', '>', '%', '@', '`':
		return nil, fmt.Errorf("unsupported YAML syntax %q", s[0])
	}
	switch s {
	case "true", "True", "TRUE":
		return true, nil
	case "false", "False", "FALSE":
		return false, nil
	case "null", "Null", "NULL", "~":
		return nil, nil
	}
	if intRE.MatchString(s) || floatRE.MatchString(s) {
		f, err := strconv.ParseFloat(s, 64)
		if err == nil {
			return f, nil
		}
	}
	if strings.Contains(s, ": ") || strings.HasSuffix(s, ":") {
		return nil, errors.New("nested mapping on one line; use a block mapping")
	}
	return s, nil
}

func flowSeq(s string) (any, error) {
	if !strings.HasSuffix(s, "]") {
		return nil, errors.New("unterminated flow sequence")
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	out := []any{}
	if inner == "" {
		return out, nil
	}
	for inner != "" {
		var item string
		if inner[0] == '"' || inner[0] == '\'' {
			end := closingQuote(inner)
			if end < 0 {
				return nil, errors.New("unterminated quote in flow sequence")
			}
			item, inner = inner[:end+1], strings.TrimSpace(inner[end+1:])
			if inner != "" && inner[0] != ',' {
				return nil, errors.New("expected ',' in flow sequence")
			}
		} else {
			c := strings.IndexByte(inner, ',')
			if c < 0 {
				c = len(inner)
			}
			item, inner = strings.TrimSpace(inner[:c]), inner[c:]
		}
		if item == "" || strings.ContainsAny(item[:1], "[{") {
			return nil, errors.New("empty or nested item in flow sequence")
		}
		v, err := scalar(item)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		inner = strings.TrimSpace(strings.TrimPrefix(inner, ","))
	}
	return out, nil
}
