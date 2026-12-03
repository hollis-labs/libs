package directives

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestHashSpec(t *testing.T) {
	// The hash is a contract shared with other implementations: pin the
	// exact payload layout.
	scope := sha256.Sum256([]byte("line one\nline two"))
	payload := "todo\x1fdue=friday\x1epriority=high\x1fShip it\x1f" + hex.EncodeToString(scope[:])
	want := sha256.Sum256([]byte(payload))
	got := Hash("todo", map[string]string{"priority": "high", "due": "friday"}, "Ship it", "line one\nline two")
	if got != hex.EncodeToString(want[:]) {
		t.Fatalf("Hash = %s, want %s", got, hex.EncodeToString(want[:]))
	}
	// No args, no scope.
	empty := sha256.Sum256(nil)
	want = sha256.Sum256([]byte("note\x1f\x1fx\x1f" + hex.EncodeToString(empty[:])))
	if got := Hash("note", nil, "x", ""); got != hex.EncodeToString(want[:]) {
		t.Fatalf("Hash without args = %s", got)
	}
}

func TestParseHashMatchesScope(t *testing.T) {
	in := "::topic T\nbody\n\n::note x"
	res := Parse(Text(in), Options{})
	d := res.Directives[1]
	if want := Hash("note", nil, "x", "::topic T\nbody"); d.Hash != want {
		t.Fatalf("hash %s, want %s", d.Hash, want)
	}
	// The hash ignores position and source: the same text in a turn input
	// hashes the same.
	res2 := Parse(Turns(Turn{ID: "x", Text: "preamble"}, Turn{ID: "y", Text: in}), Options{})
	if res2.Directives[1].Hash != d.Hash {
		t.Fatal("hash depends on position")
	}
}

func TestScopeHasherMatchesJoin(t *testing.T) {
	var b strings.Builder
	for i := range 50 {
		b.WriteString("line ")
		b.WriteString(strings.Repeat("x", i))
		b.WriteString("\n")
		if i%7 == 0 {
			b.WriteString("::note n\n")
		}
	}
	text := "::topic T\n" + b.String()
	res := Parse(Text(text), Options{})
	lines := strings.Split(text, "\n")
	for _, d := range res.Directives {
		if d.Category != Action {
			continue
		}
		scope := strings.Join(lines[d.Scope.Start.Line-1:d.Scope.End.Line], "\n")
		if want := Hash(d.Canonical, d.Args, d.Prompt, scope); d.Hash != want {
			t.Fatalf("%s: incremental scope hash differs from a fresh one", d.ID)
		}
	}
}

func TestResultSlicesNeverNil(t *testing.T) {
	raw, err := json.Marshal(Parse(Text(""), Options{}))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"version":"directives/1","directives":[],"segments":[],"diagnostics":[]}` {
		t.Fatalf("empty result = %s", raw)
	}
}

func TestMaxDepth(t *testing.T) {
	in := strings.Repeat("::zoom z\n", MaxDepth+3) + "::note deep"
	res := Parse(Text(in), Options{})
	if len(res.Segments) != MaxDepth {
		t.Fatalf("%d segments, want %d", len(res.Segments), MaxDepth)
	}
	tooDeep := 0
	for _, d := range res.Diagnostics {
		if d.Code == "too_deep" {
			tooDeep++
		}
	}
	if tooDeep != 3 {
		t.Fatalf("%d too_deep diagnostics, want 3", tooDeep)
	}
}

func TestThresholdNormalisation(t *testing.T) {
	// Review above accept is lowered to accept; out-of-range values fall
	// back to the defaults.
	res := Parse(Text("::blog-draft x"), Options{Accept: 0.6, Review: 0.9})
	if res.Directives[0].Status != Accepted {
		t.Fatalf("status %s", res.Directives[0].Status)
	}
	res = Parse(Text("::blog-draft x"), Options{Accept: 2, Review: -1})
	if res.Directives[0].Status != Review {
		t.Fatalf("status %s", res.Directives[0].Status)
	}
}

func TestScannerFences(t *testing.T) {
	cases := []struct {
		lines []string
		want  []bool
	}{
		{[]string{"```", "::note a", "```", "::note b"}, []bool{false, false, false, true}},
		{[]string{"``` go `x`", "::note a"}, []bool{false, true}}, // not a fence: backtick in info string
		{[]string{"````", "```", "::note a", "````", "::note b"}, []bool{false, false, false, false, true}},
		{[]string{"~~~", "```", "::note a", "~~~", "::note b"}, []bool{false, false, false, false, true}},
		{[]string{"``", "::note a"}, []bool{false, true}},
		{[]string{"text", "\t::note a"}, []bool{false, true}},
		{[]string{"", "\t::note a"}, []bool{false, false}},
		{[]string{"  ::note a"}, []bool{true}},
		{[]string{"> ::note a", "::note b"}, []bool{false, true}},
		{[]string{"- ::note a", "-::note b", "10) ::note c", "1234567890. ::note d"}, []bool{true, false, true, false}},
	}
	for _, c := range cases {
		s := newScanner()
		for i, l := range c.lines {
			_, ok := s.scan(l)
			if ok != c.want[i] {
				t.Errorf("%q line %d (%q): candidate=%v, want %v", c.lines, i+1, l, ok, c.want[i])
			}
		}
	}
}

func TestArgToken(t *testing.T) {
	cases := []struct {
		in, key, value, rest string
		ok                   bool
	}{
		{"a=b rest", "a", "b", " rest", true},
		{` k="x y" r`, "k", "x y", " r", true},
		{`k="a\"b\\c"`, "k", `a"b\c`, "", true},
		{`k="a\nb"`, "k", `a\nb`, "", true},
		{`k="x"y`, "", "", `k="x"y`, false},
		{`k="x`, "", "", `k="x`, false},
		{"k=", "", "", "k=", false},
		{"k=a,", "k", "a", "", true},
		{"K=a", "", "", "K=a", false},
		{"=a", "", "", "=a", false},
		{"k=,", "", "", "k=,", false},
	}
	for _, c := range cases {
		k, v, r, ok := argToken(c.in)
		if k != c.key || v != c.value || r != c.rest || ok != c.ok {
			t.Errorf("argToken(%q) = %q %q %q %v", c.in, k, v, r, ok)
		}
	}
}

func TestLineTags(t *testing.T) {
	cases := map[string][]string{
		"#a +b #a":            {"#a", "+b"},
		"x#a y+b":             nil,
		"#1 +2 #-x":           nil,
		"(#paren) #a/b- #c_d": {"#paren", "#a/b", "#c_d"},
		"#Tag":                {"#Tag"},
	}
	for in, want := range cases {
		got := lineTags(in)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("lineTags(%q) = %q, want %q", in, got, want)
		}
	}
}
