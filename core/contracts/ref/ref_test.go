package ref_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/ref"
)

func TestParse(t *testing.T) {
	for _, ok := range []string{
		"https://example.com/post", "http://example.com", "tracker.task:T-12", "git:owner/repo#41", "tracker.task:12",
		"urn:isbn:0451450523", "objects:01J00000000000000000000000", "file://machine/abs/path", "mailto:a@example.com",
		"  https://example.com/x  ", "http://[::1]:8080/x",
	} {
		if _, err := ref.Parse(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "example.com/post", "no scheme", "1x:abc", "x:", "https://", "https:///path", "https://u:p@example.com/",
		"tracker.task:has space", "a:\x00", "https://example.com/" + strings.Repeat("a", ref.MaxLen),
		`C:\data\file.txt`, "c:/data/file", `https://example.com/a\b`, "localhost:8080", "localhost:8080/x",
		"example.com:8080/path", "https://example.com:99999999/", "https://example.com/%zz", "https://example.com:99999/", "https://example.com:0/", "https://example.com:000/",
		"http://[fe80::1%25en0]/x", "https://a\u00adb\u200d.example/",
	} {
		if _, err := ref.Parse(bad); !errors.Is(err, ref.ErrInvalid) {
			t.Errorf("%q: accepted (%v)", bad, err)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"HTTPS://Example.COM:443/Post?utm_source=x&b=2&a=1&fbclid=z#frag": "https://example.com/Post?a=1&b=2",
		"http://example.com:80":                      "http://example.com/",
		"https://example.com:8443/x":                 "https://example.com:8443/x",
		"Tracker.Task:T-12":                          "tracker.task:T-12",
		"git:Owner/Repo#41":                          "git:Owner/Repo#41",
		"https://example.com/p?UTM_Medium=m&q=a%20b": "https://example.com/p?q=a%20b",
		// Pairs that do not decode are kept, never dropped.
		"https://x.com/p?id=1;2": "https://x.com/p?id=1;2",
		"https://x.com/p?a=%zz":  "https://x.com/p?a=%zz",
		"https://x.com/p?b=1&&a": "https://x.com/p?a&b=1",
		// IPv6 literals keep their brackets.
		"http://[::1]:8080/x":   "http://[::1]:8080/x",
		"http://[::1:8080]/x":   "http://[::1:8080]/x",
		"https://[2001:DB8::1]": "https://[2001:db8::1]/",
		// Percent-encoding, IDNA, a trailing dot, an empty '?', dot segments.
		"https://example.com/%7euser/%e2%82%ac": "https://example.com/~user/%E2%82%AC",
		"https://example.com/caf\u00e9":         "https://example.com/caf%C3%A9",
		"https://B\u00fccher.example/x":         "https://xn--bcher-kva.example/x",
		"https://example.com./x":                "https://example.com/x",
		"https://example.com/x?":                "https://example.com/x",
		"https://example.com/a/./b/../c":        "https://example.com/a/c",
		"https://example.com/a/..":              "https://example.com/",
		// Single-page application routes keep their fragment.
		"https://app.example/#/item/1":  "https://app.example/#/item/1",
		"https://app.example/#!/item/2": "https://app.example/#!/item/2",
		"https://app.example/#section":  "https://app.example/",
		// A repeated key keeps the order of its values; ports read as numbers.
		"https://x.com/p?b=2&a=z&a=y": "https://x.com/p?a=z&a=y&b=2",
		"https://x.com:0443/p":        "https://x.com/p",
		"http://x.com:080/p":          "http://x.com/p",
		"https://x.com:08443/p":       "https://x.com:8443/p",
	} {
		got, err := ref.Normalize(in)
		if err != nil || string(got) != want {
			t.Errorf("%q: %q, %v (want %q)", in, got, err, want)
		}
	}
	distinct := [][2]string{
		{"https://x.com/p?id=1;2", "https://x.com/p"},
		{"https://x.com/p?a=%zz", "https://x.com/p"},
		{"http://[::1]:8080/x", "http://[::1:8080]/x"},
		{"https://app.example/#/item/1", "https://app.example/#/item/2"},
		{"git:owner/repo", "https://git.example/owner/repo"},
	}
	for _, d := range distinct {
		a, _ := ref.Normalize(d[0])
		b, _ := ref.Normalize(d[1])
		if a == b {
			t.Errorf("%q and %q collapse to %q", d[0], d[1], a)
		}
	}
	same := [][2]string{
		{"https://example.com/post?utm_campaign=1", "https://EXAMPLE.com/post#top"},
		{"https://example.com/%41b", "https://example.com/Ab"},
		{"https://example.com/a%2fb", "https://example.com/a%2Fb"},
		{"https://example.com.:443/x?", "https://example.com/x"},
	}
	for _, d := range same {
		a, _ := ref.Normalize(d[0])
		b, _ := ref.Normalize(d[1])
		if a != b {
			t.Errorf("%q and %q differ: %q %q", d[0], d[1], a, b)
		}
	}
	// Normalizing is idempotent.
	for _, s := range []string{"https://B\u00fccher.example/a/../%7e?b=%zz&a=1#/r", "http://[::1]:80/", "tracker.task:T-1"} {
		a, _ := ref.Normalize(s)
		b, _ := ref.Normalize(string(a))
		if a != b {
			t.Errorf("not idempotent: %q -> %q -> %q", s, a, b)
		}
	}
	if r := ref.Ref("https://example.com/x"); !r.IsWeb() || r.Scheme() != "https" || ref.Ref("tracker.task:1").IsWeb() {
		t.Fatal("IsWeb/Scheme")
	}
}

func TestParseMessages(t *testing.T) {
	for in, want := range map[string]string{
		"https://ex.com/%":   "percent-encoding",
		"https://ex.com/%zz": "percent-encoding",
		"https:///x":         "needs a host",
	} {
		if _, err := ref.Parse(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v (want %q)", in, err, want)
		}
	}
}

func TestTrackingParamsAreCopies(t *testing.T) {
	names, prefixes := ref.TrackingParams()
	names[0], prefixes[0] = "q", "q"
	if got, _ := ref.Normalize("https://example.com/?q=1&fbclid=2&utm_x=3"); got != "https://example.com/?q=1" {
		t.Fatalf("the rules changed through a returned slice: %q", got)
	}
}
