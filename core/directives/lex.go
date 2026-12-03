package directives

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// line is one line of the input, across all turns.
type line struct {
	text  string
	pos   Position // without Col
	blank bool
}

// splitLines splits the input into lines. "\n" separates lines and a
// trailing "\r" is dropped, so CRLF input reads like LF input.
func splitLines(in Input) [][]line {
	if in.Turns == nil {
		return [][]line{unitLines(in.Text, Position{Unit: UnitLine})}
	}
	units := make([][]line, 0, len(in.Turns))
	for i, t := range in.Turns {
		id := t.ID
		if id == "" {
			id = "#" + strconv.Itoa(i+1)
		}
		units = append(units, unitLines(t.Text, Position{Unit: UnitTurn, TurnID: id}))
	}
	return units
}

func unitLines(text string, base Position) []line {
	parts := strings.Split(text, "\n")
	out := make([]line, len(parts))
	for i, p := range parts {
		p = strings.TrimSuffix(p, "\r")
		pos := base
		pos.Line = i + 1
		out[i] = line{text: p, pos: pos, blank: strings.TrimSpace(p) == ""}
	}
	return out
}

// prefixKind is what precedes "::" on a candidate line.
type prefixKind int

const (
	prefixNone prefixKind = iota
	prefixList
	prefixTable
)

// candidate is a line that looks like a directive.
type candidate struct {
	col      int // 1-based code-point column of "::"
	prefix   prefixKind
	indented bool   // indented four or more columns, continuing a paragraph
	command  string // as written
	rest     string // text after the command (args and prompt), untrimmed
	runes    int    // length of the whole line in code points
}

// scanner tracks the block context of one unit (fences, indented code).
type scanner struct {
	fenceChar   byte
	fenceLen    int
	prevCodeish bool // previous line was blank, the unit start, a fence or indented code
}

func newScanner() *scanner { return &scanner{prevCodeish: true} }

// scan classifies one line and returns a candidate when it may be a
// directive.
func (s *scanner) scan(text string) (candidate, bool) {
	indent, body := leadingIndent(text)

	if s.fenceLen > 0 {
		if closesFence(body, s.fenceChar, s.fenceLen) {
			s.fenceLen = 0
		}
		s.prevCodeish = true
		return candidate{}, false
	}
	if strings.TrimSpace(text) == "" {
		s.prevCodeish = true
		return candidate{}, false
	}
	if indent >= 4 && s.prevCodeish {
		// Indented code: it cannot interrupt a paragraph, so it needs a
		// blank line (or code) before it.
		return candidate{}, false
	}
	if c, n := opensFence(body); n > 0 {
		s.fenceChar, s.fenceLen = c, n
		s.prevCodeish = true
		return candidate{}, false
	}
	s.prevCodeish = false

	if strings.HasPrefix(body, ">") || strings.HasPrefix(body, `\::`) {
		return candidate{}, false // blockquote, or an escaped line
	}

	cand := candidate{indented: indent >= 4, runes: utf8.RuneCountInString(text)}
	at := len(text) - len(body) // byte offset of body
	rest := body
	switch {
	case strings.HasPrefix(rest, "::"):
	case strings.HasPrefix(rest, "|"):
		cell := strings.TrimLeft(rest[1:], " \t")
		if !strings.HasPrefix(cell, "::") {
			return candidate{}, false
		}
		at += len(rest) - len(cell)
		rest = cell
		if end := strings.IndexByte(rest, '|'); end >= 0 {
			rest = rest[:end] // the cell ends at the next pipe
		}
		cand.prefix = prefixTable
	default:
		n := listMarker(rest)
		if n == 0 {
			return candidate{}, false
		}
		item := strings.TrimLeft(rest[n:], " \t")
		if !strings.HasPrefix(item, "::") {
			return candidate{}, false
		}
		at += len(rest) - len(item)
		rest = item
		cand.prefix = prefixList
	}
	cand.col = utf8.RuneCountInString(text[:at]) + 1

	rest = rest[2:]
	n := 0
	for n < len(rest) && isNameByte(rest[n], n == 0) {
		n++
	}
	if n == 0 || n > maxNameLen || (n < len(rest) && rest[n] != ' ' && rest[n] != '\t') {
		return candidate{}, false
	}
	cand.command, cand.rest = rest[:n], rest[n:]
	return cand, true
}

func isNameByte(b byte, first bool) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	return !first && (b >= '0' && b <= '9' || b == '_' || b == '-')
}

// leadingIndent returns the indentation width (a tab advances to the next
// multiple of four) and the text after it.
func leadingIndent(s string) (int, string) {
	w := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			w++
		case '\t':
			w += 4 - w%4
		default:
			return w, s[i:]
		}
	}
	return w, ""
}

// opensFence reports the fence character and length when s opens a fenced
// code block: three or more backticks or tildes (a backtick fence's info
// string may not contain a backtick).
func opensFence(s string) (byte, int) {
	if s == "" || (s[0] != '`' && s[0] != '~') {
		return 0, 0
	}
	c := s[0]
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	if c == '`' && strings.IndexByte(s[n:], '`') >= 0 {
		return 0, 0
	}
	return c, n
}

func closesFence(s string, c byte, n int) bool {
	k := 0
	for k < len(s) && s[k] == c {
		k++
	}
	return k >= n && strings.TrimSpace(s[k:]) == ""
}

// listMarker returns the length of a list marker ("- ", "* ", "+ ", "1. ",
// "1) ") at the start of s, or 0.
func listMarker(s string) int {
	if len(s) >= 2 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (s[1] == ' ' || s[1] == '\t') {
		return 1
	}
	d := 0
	for d < len(s) && d < 9 && s[d] >= '0' && s[d] <= '9' {
		d++
	}
	if d > 0 && d+1 < len(s) && (s[d] == '.' || s[d] == ')') && (s[d+1] == ' ' || s[d+1] == '\t') {
		return d + 1
	}
	return 0
}

// argToken reads one key=value token at the start of s (after optional
// whitespace). It returns the key, the unquoted value and the rest of s.
func argToken(s string) (key, value, rest string, ok bool) {
	t := strings.TrimLeft(s, " \t")
	k := 0
	for k < len(t) && isNameByte(t[k], k == 0) {
		k++
	}
	if k == 0 || k > maxNameLen || k >= len(t) || t[k] != '=' {
		return "", "", s, false
	}
	key, v := t[:k], t[k+1:]
	if strings.HasPrefix(v, `"`) {
		var b strings.Builder
		for i := 1; i < len(v); i++ {
			switch c := v[i]; {
			case c == '\\' && i+1 < len(v) && (v[i+1] == '"' || v[i+1] == '\\'):
				b.WriteByte(v[i+1])
				i++
			case c == '"':
				after := v[i+1:]
				if after != "" && after[0] != ' ' && after[0] != '\t' {
					return "", "", s, false
				}
				return key, b.String(), after, true
			default:
				b.WriteByte(c)
			}
		}
		return "", "", s, false // unterminated quote
	}
	e := strings.IndexAny(v, " \t")
	if e < 0 {
		e = len(v)
	}
	value = strings.TrimSuffix(v[:e], ",")
	if value == "" {
		return "", "", s, false
	}
	return key, value, v[e:], true
}

// splitArgs separates the arguments from the prompt. A known command takes
// the keys its schema declares (any key when the schema is open) and stops
// at the first other token. An unknown command takes arguments only when
// the whole rest of the line is key=value tokens, the one unambiguous form.
func splitArgs(rest string, cmd *Command) (map[string]string, string) {
	args := map[string]string{}
	if cmd == nil {
		s := rest
		for strings.TrimSpace(s) != "" {
			k, v, r, ok := argToken(s)
			if !ok {
				return nil, strings.TrimSpace(rest)
			}
			args[k] = v
			s = r
		}
		if len(args) == 0 {
			return nil, ""
		}
		return args, ""
	}
	if cmd.Args == nil || (!cmd.Args.Open && len(cmd.Args.Keys) == 0) {
		return nil, strings.TrimSpace(rest)
	}
	s := rest
	for {
		k, v, r, ok := argToken(s)
		if !ok {
			break
		}
		if _, declared := cmd.Args.arg(k); !declared && !cmd.Args.Open {
			break
		}
		args[k] = v
		s = r
	}
	if len(args) == 0 {
		args = nil
	}
	return args, strings.TrimSpace(s)
}

// lineTags returns the #tag and +tag tokens of s: a sigil at the start or
// after whitespace or "(", a letter, then letters, digits, "_", "-" or "/".
func lineTags(s string) []string {
	var tags []string
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '#' && c != '+' {
			continue
		}
		if i > 0 && s[i-1] != ' ' && s[i-1] != '\t' && s[i-1] != '(' {
			continue
		}
		j := i + 1
		if j >= len(s) || !isASCIILetter(s[j]) {
			continue
		}
		for j < len(s) && (isASCIILetter(s[j]) || s[j] >= '0' && s[j] <= '9' || s[j] == '_' || s[j] == '-' || s[j] == '/') {
			j++
		}
		tag := strings.TrimRight(s[i:j], "-/")
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
		i = j - 1
	}
	return tags
}

func isASCIILetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }
