package directives

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"maps"
	"strconv"
)

// Default thresholds and limits.
const (
	DefaultAccept        = 0.8
	DefaultReview        = 0.5
	DefaultMaxLineLength = 500
	// MaxDepth is how deeply segments nest. A structure directive that
	// would open a deeper segment is not applied.
	MaxDepth = 32
)

// Confidence deductions, in hundredths. A candidate starts at 100.
const (
	penUnknownCommand = 30 // unknown_command
	penListItem       = 25 // in_list_item
	penTable          = 35 // in_table
	penIndented       = 15 // indented
	penLongLine       = 20 // long_line
	penArg            = 15 // missing_arg:<key>, invalid_arg:<key>, each
	penArgsMax        = 30 // cap for all argument deductions together
	penUnbalanced     = 30 // unbalanced_end
	penEmptyConfig    = 30 // empty_config
	penMissingTitle   = 10 // missing_title
	penTooDeep        = 30 // too_deep
)

// Options configures [Parse]. The zero value uses the default registry and
// thresholds, extracts line tags and penalises list items and tables.
type Options struct {
	// Registry is the command set; nil means [DefaultRegistry].
	Registry *Registry
	// Accept is the lowest confidence that is accepted; 0 means
	// [DefaultAccept].
	Accept float64
	// Review is the lowest confidence kept for review; 0 means
	// [DefaultReview]. A Review above Accept is lowered to Accept.
	Review float64
	// NoLineTags turns off #tag and +tag extraction from the prompt.
	NoLineTags bool
	// AllowListItems removes the deduction for a directive written as a
	// list item ("- ::todo ...").
	AllowListItems bool
	// AllowTables removes the deduction for a directive in a table cell.
	AllowTables bool
	// MaxLineLength is the length in code points above which a line is
	// "overly long"; 0 means [DefaultMaxLineLength].
	MaxLineLength int
}

// openSeg is a segment on the stack.
type openSeg struct {
	at    int // index in Result.Segments
	kind  SegmentKind
	start int // line index of the opening line
}

type parser struct {
	opts     Options
	ix       index
	lines    []line
	res      *Result
	stack    []openSeg
	implicit int // index in Result.Segments, or -1
	boundary int // line index of the last boundary (accepted action, closed segment), or -1
	hashers  map[int]*scopeHasher
}

// Parse finds the directives in the input, splits it into segments and
// resolves each action's scope. It never fails: malformed input becomes
// diagnostics.
func Parse(in Input, opts Options) Result {
	res := Result{Version: Version, Directives: []Directive{}, Segments: []Segment{}, Diagnostics: []Diagnostic{}}
	if opts.Accept <= 0 || opts.Accept > 1 {
		opts.Accept = DefaultAccept
	}
	if opts.Review <= 0 || opts.Review > 1 {
		opts.Review = DefaultReview
	}
	opts.Review = min(opts.Review, opts.Accept)
	if opts.MaxLineLength <= 0 {
		opts.MaxLineLength = DefaultMaxLineLength
	}

	units := splitLines(in)
	p := &parser{opts: opts, res: &res, implicit: -1, boundary: -1, hashers: map[int]*scopeHasher{}}
	for _, u := range units {
		p.lines = append(p.lines, u...)
	}

	var reg Registry
	if opts.Registry == nil {
		reg = DefaultRegistry()
	} else {
		reg = *opts.Registry
		if err := reg.Validate(); err != nil {
			start := Position{Unit: UnitLine, Line: 1}
			if len(p.lines) > 0 {
				start = p.lines[0].pos
			}
			p.diag(Diagnostic{Severity: Warning, Code: "invalid_registry", Message: err.Error(), Position: start})
		}
	}
	p.ix, _ = newIndex(reg)

	i := 0
	for _, u := range units {
		sc := newScanner()
		for range u {
			if c, ok := sc.scan(p.lines[i].text); ok {
				p.directive(i, c)
			}
			i++
		}
	}
	p.closeRemaining()
	return res
}

func (p *parser) diag(d Diagnostic) { p.res.Diagnostics = append(p.res.Diagnostics, d) }

func (p *parser) pos(i int) Position { return p.lines[i].pos }

// directive scores one candidate at line i and applies it.
func (p *parser) directive(i int, c candidate) {
	cmd := p.ix.byName[c.command]
	canonical, category := c.command, Action
	if cmd != nil {
		canonical, category = cmd.Name, cmd.Category
	}
	args, prompt := splitArgs(c.rest, cmd)

	score := 100
	var reasons []string
	deduct := func(n int, reason string) { score -= n; reasons = append(reasons, reason) }
	if cmd == nil {
		deduct(penUnknownCommand, "unknown_command")
	}
	switch {
	case c.prefix == prefixList && !p.opts.AllowListItems:
		deduct(penListItem, "in_list_item")
	case c.prefix == prefixTable && !p.opts.AllowTables:
		deduct(penTable, "in_table")
	}
	if c.indented {
		deduct(penIndented, "indented")
	}
	if c.runes > p.opts.MaxLineLength {
		deduct(penLongLine, "long_line")
	}
	if cmd != nil && cmd.Args != nil {
		argPen := 0
		for _, a := range cmd.Args.Keys {
			v, ok := args[a.Name]
			switch {
			case !ok && a.Required:
				reasons = append(reasons, "missing_arg:"+a.Name)
				argPen += penArg
			case ok && !a.check(v):
				reasons = append(reasons, "invalid_arg:"+a.Name)
				argPen += penArg
			}
		}
		score -= min(argPen, penArgsMax)
	}
	if category == Config && len(args) == 0 {
		deduct(penEmptyConfig, "empty_config")
	}
	closes := -1 // stack index an end marker closes
	if category == Structure {
		switch cmd.Structure {
		case RoleContextEnd, RoleZoomOut:
			closes = p.findOpen(endKind(cmd.Structure))
			if closes < 0 {
				deduct(penUnbalanced, "unbalanced_end")
			}
		case RoleTopic:
			if prompt == "" {
				deduct(penMissingTitle, "missing_title")
			}
		default:
			if len(p.stack) >= MaxDepth {
				deduct(penTooDeep, "too_deep")
			}
		}
	}
	score = max(score, 0)
	conf := float64(score) / 100
	pos := p.pos(i)
	pos.Col = c.col

	if conf < p.opts.Review {
		p.diag(Diagnostic{
			Severity: Info, Code: "dropped", Position: pos, Command: c.command,
			Message:    fmt.Sprintf("not a directive: confidence %s is below the review threshold %s", ftoa(conf), ftoa(p.opts.Review)),
			Confidence: &conf, Reasons: reasons,
		})
		return
	}
	status := Review
	if conf >= p.opts.Accept {
		status = Accepted
	}

	d := Directive{
		ID:         "d" + strconv.Itoa(len(p.res.Directives)+1),
		Command:    c.command,
		Canonical:  canonical,
		Category:   category,
		Args:       args,
		Prompt:     prompt,
		Position:   pos,
		Confidence: conf,
		Status:     status,
		Reasons:    reasons,
		SegmentID:  p.innermostID(),
	}
	if cmd != nil {
		d.MapsTo = cmd.MapsTo
	}
	if !p.opts.NoLineTags {
		d.Tags = lineTags(prompt)
	}
	scopeHash := emptyHash

	switch category {
	case Action:
		var from, to int
		d.Scope, from, to = p.scope(i)
		if d.Scope != nil {
			scopeHash = p.scopeHash(from, to)
		}
		d.Config = p.effectiveConfig()
		if status == Accepted {
			p.boundary = i
		}
	case Meta:
		d.Config = p.effectiveConfig()
	case Config:
		if status == Accepted {
			d.SegmentID = p.applyConfig(i, args)
		} else {
			p.diag(Diagnostic{Severity: Info, Code: "config_not_applied", Position: pos, Command: c.command,
				Message: "config directive held for review; its settings are not applied"})
		}
	case Structure:
		switch {
		case closes < 0 && (cmd.Structure == RoleContextEnd || cmd.Structure == RoleZoomOut):
			p.diag(Diagnostic{Severity: Warning, Code: "unbalanced_end", Position: pos, Command: c.command,
				Message: fmt.Sprintf("%s with no open %s segment", c.command, endKind(cmd.Structure))})
		case cmd.Structure != RoleTopic && cmd.Structure != RoleContextEnd && cmd.Structure != RoleZoomOut && len(p.stack) >= MaxDepth:
			p.diag(Diagnostic{Severity: Warning, Code: "too_deep", Position: pos, Command: c.command,
				Message: fmt.Sprintf("segments nest at most %d deep; not applied", MaxDepth)})
		case status == Accepted:
			d.SegmentID = p.applyStructure(i, cmd.Structure, prompt, closes)
		default:
			p.diag(Diagnostic{Severity: Info, Code: "structure_not_applied", Position: pos, Command: c.command,
				Message: "structure directive held for review; the segments do not change"})
		}
	}
	d.Hash = hashWithScope(canonical, args, prompt, scopeHash)
	p.res.Directives = append(p.res.Directives, d)
}

func endKind(r StructureRole) SegmentKind {
	if r == RoleZoomOut {
		return Zoom
	}
	return Context
}

// findOpen returns the stack index of the innermost open segment of kind k,
// or -1.
func (p *parser) findOpen(k SegmentKind) int {
	for j := len(p.stack) - 1; j >= 0; j-- {
		if p.stack[j].kind == k {
			return j
		}
	}
	return -1
}

func (p *parser) innermostID() string {
	if n := len(p.stack); n > 0 {
		return p.res.Segments[p.stack[n-1].at].ID
	}
	return ""
}

func (p *parser) open(i int, kind SegmentKind, title string) string {
	s := Segment{
		ID:    "s" + strconv.Itoa(len(p.res.Segments)+1),
		Kind:  kind,
		Title: title,
		Span:  Span{Start: p.pos(i), End: p.pos(i)},
	}
	if kind != Implicit {
		s.ParentID = p.innermostID()
	}
	p.res.Segments = append(p.res.Segments, s)
	at := len(p.res.Segments) - 1
	if kind != Implicit {
		p.stack = append(p.stack, openSeg{at: at, kind: kind, start: i})
	}
	return s.ID
}

// closeFrom closes the stack from index k up, the innermost first, ending
// at line end. Contexts and zooms other than the one at k (all of them when
// all is set) are closed implicitly by the directive at line by, which is
// reported.
func (p *parser) closeFrom(k, end, by int, all bool) {
	for j := len(p.stack) - 1; j >= k; j-- {
		s := &p.res.Segments[p.stack[j].at]
		s.Span.End = p.pos(end)
		implicit := j > k || all
		if implicit && s.Kind != Topic {
			p.diag(Diagnostic{Severity: Warning, Code: "implicitly_closed", Position: p.pos(by), SegmentID: s.ID,
				Message: fmt.Sprintf("%s segment %s was still open; closed here", s.Kind, s.ID)})
		}
	}
	p.stack = p.stack[:k]
}

func (p *parser) applyStructure(i int, role StructureRole, title string, closes int) string {
	switch role {
	case RoleTopic:
		if len(p.stack) > 0 {
			p.closeFrom(0, i-1, i, true)
		}
		return p.open(i, Topic, title)
	case RoleContextStart:
		return p.open(i, Context, title)
	case RoleZoom:
		return p.open(i, Zoom, title)
	default: // an end marker with an open segment to close
		id := p.res.Segments[p.stack[closes].at].ID
		p.closeFrom(closes, i, i, false)
		p.boundary = i
		return id
	}
}

func (p *parser) applyConfig(i int, args map[string]string) string {
	var s *Segment
	if n := len(p.stack); n > 0 {
		s = &p.res.Segments[p.stack[n-1].at]
	} else {
		if p.implicit < 0 {
			p.open(i, Implicit, "")
			p.implicit = len(p.res.Segments) - 1
		}
		s = &p.res.Segments[p.implicit]
	}
	if s.Config == nil {
		s.Config = map[string]string{}
	}
	maps.Copy(s.Config, args)
	return s.ID
}

// effectiveConfig merges the implicit segment's config and the open
// segments' configs, outermost first.
func (p *parser) effectiveConfig() map[string]string {
	out := map[string]string{}
	if p.implicit >= 0 {
		maps.Copy(out, p.res.Segments[p.implicit].Config)
	}
	for _, o := range p.stack {
		maps.Copy(out, p.res.Segments[o.at].Config)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// scope resolves an action's default scope at line i: from the start of
// the innermost open segment, or else from after the last boundary, to the
// line before the action, without blank lines at either end.
func (p *parser) scope(i int) (*Span, int, int) {
	from := p.boundary + 1
	if n := len(p.stack); n > 0 {
		from = p.stack[n-1].start
	}
	to := i - 1
	for from <= to && p.lines[from].blank {
		from++
	}
	for to >= from && p.lines[to].blank {
		to--
	}
	if from > to {
		return nil, 0, 0
	}
	return &Span{Start: p.pos(from), End: p.pos(to)}, from, to
}

// closeRemaining ends every open segment at the last line.
func (p *parser) closeRemaining() {
	last := len(p.lines) - 1
	for j := len(p.stack) - 1; j >= 0; j-- {
		s := &p.res.Segments[p.stack[j].at]
		s.Span.End = p.pos(last)
		if s.Kind != Topic {
			p.diag(Diagnostic{Severity: Warning, Code: "unclosed_segment", Position: s.Span.Start, SegmentID: s.ID,
				Message: fmt.Sprintf("%s segment %s is never closed; it runs to the end of the input", s.Kind, s.ID)})
		}
	}
	p.stack = nil
	if p.implicit >= 0 {
		p.res.Segments[p.implicit].Span.End = p.pos(last)
	}
}

// scopeHasher hashes the lines from a fixed first line, extended as later
// actions need more, so hashing every action's scope stays linear.
type scopeHasher struct {
	h  hash.Hash
	to int // last line absorbed
}

var emptyHash = func() string { s := sha256.Sum256(nil); return hex.EncodeToString(s[:]) }()

func (p *parser) scopeHash(from, to int) string {
	sh := p.hashers[from]
	if sh == nil {
		sh = &scopeHasher{h: sha256.New(), to: from - 1}
		p.hashers[from] = sh
	}
	if to < sh.to { // never happens: to only grows for a fixed from
		h := sha256.New()
		for j := from; j <= to; j++ {
			if j > from {
				h.Write([]byte{'\n'})
			}
			h.Write([]byte(p.lines[j].text))
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	for sh.to < to {
		sh.to++
		if sh.to > from {
			sh.h.Write([]byte{'\n'})
		}
		sh.h.Write([]byte(p.lines[sh.to].text))
	}
	return hex.EncodeToString(sh.h.Sum(nil))
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
