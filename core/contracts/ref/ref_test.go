package ref_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/core/contracts/ref"
)

func TestParse(t *testing.T) {
	for _, ok := range []string{
		"https://example.com/post", "http://example.com", "tracker.task:T-12", "git:owner/repo#41",
		"urn:isbn:0451450523", "objects:01J00000000000000000000000", "file://machine/abs/path", "mailto:a@example.com",
		"  https://example.com/x  ",
	} {
		if _, err := ref.Parse(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "example.com/post", "no scheme", "1x:abc", "x:", "https://", "https:///path", "https://u:p@example.com/",
		"tracker.task:has space", "a:\x00", "https://example.com/" + strings.Repeat("a", ref.MaxLen),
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
		"https://example.com/p?UTM_Medium=m&q=a%20b": "https://example.com/p?q=a+b",
	} {
		got, err := ref.Normalize(in)
		if err != nil || string(got) != want {
			t.Errorf("%q: %q, %v (want %q)", in, got, err, want)
		}
	}
	a, _ := ref.Normalize("https://example.com/post?utm_campaign=1")
	b, _ := ref.Normalize("https://EXAMPLE.com/post#top")
	if a != b {
		t.Fatalf("the same page normalizes differently: %q %q", a, b)
	}
	if r := ref.Ref("https://example.com/x"); !r.IsWeb() || r.Scheme() != "https" || ref.Ref("tracker.task:1").IsWeb() {
		t.Fatal("IsWeb/Scheme")
	}
}
