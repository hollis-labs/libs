// Package ref defines references: a pointer to a thing anywhere, written as an
// absolute URI (RFC 3986). A web page is its URL ("https://example.com/post");
// a thing in another system is "<scheme>:<id>" ("tracker.task:T-12",
// "git:owner/repo#41") or any other absolute URI ("urn:isbn:0451450523").
//
// The contract is generic: any scheme that matches the grammar is a valid
// ref. Which schemes a deployment knows, and how it resolves them, is that
// deployment's business, never this package's.
//
// Normalize gives the canonical form used to compare refs (and to derive
// stable identities from them): the scheme lowercased; for http and https the
// host lowercased, the default port, the fragment and common tracking query
// parameters dropped. Other schemes are kept as written after the scheme.
package ref

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// MaxLen is the longest ref, in bytes.
const MaxLen = 2048

// Ref is a reference: an absolute URI.
type Ref string

var schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]{0,63}$`)

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid ref")

// Parse checks s and returns it as a Ref, trimmed (not normalized).
func Parse(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	if err := check(s); err != nil {
		return "", err
	}
	return Ref(s), nil
}

func check(s string) error {
	if s == "" {
		return fmt.Errorf("%w: empty", ErrInvalid)
	}
	if len(s) > MaxLen {
		return fmt.Errorf("%w: longer than %d bytes", ErrInvalid, MaxLen)
	}
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("%w: whitespace or control characters", ErrInvalid)
	}
	scheme, rest, ok := strings.Cut(s, ":")
	if !ok || !schemeRe.MatchString(scheme) {
		return fmt.Errorf("%w: no scheme (want <scheme>:<rest>)", ErrInvalid)
	}
	if rest == "" || rest == "//" {
		return fmt.Errorf("%w: nothing after the scheme", ErrInvalid)
	}
	if web(strings.ToLower(scheme)) {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return fmt.Errorf("%w: an %s ref needs a host", ErrInvalid, strings.ToLower(scheme))
		}
		if u.User != nil {
			return fmt.Errorf("%w: credentials in a URL", ErrInvalid)
		}
	}
	return nil
}

// Validate reports whether r is a valid ref.
func (r Ref) Validate() error { return check(string(r)) }

// Scheme is the ref's scheme, lowercased ("" when r is not valid).
func (r Ref) Scheme() string {
	scheme, _, ok := strings.Cut(string(r), ":")
	if !ok || !schemeRe.MatchString(scheme) {
		return ""
	}
	return strings.ToLower(scheme)
}

// Rest is what follows the scheme and its colon.
func (r Ref) Rest() string {
	_, rest, _ := strings.Cut(string(r), ":")
	return rest
}

// IsWeb reports whether r is an http or https URL.
func (r Ref) IsWeb() bool { return web(r.Scheme()) }

func web(scheme string) bool { return scheme == "http" || scheme == "https" }

// TrackingParams are the query parameters Normalize drops from web refs
// (exact names); TrackingPrefixes drops every parameter starting with one.
var (
	TrackingParams   = []string{"fbclid", "gclid", "dclid", "msclkid", "mc_cid", "mc_eid", "ref_src", "igshid", "yclid"}
	TrackingPrefixes = []string{"utm_"}
)

// Normalize parses s and returns its canonical form.
func Normalize(s string) (Ref, error) {
	r, err := Parse(s)
	if err != nil {
		return "", err
	}
	return r.Normalize(), nil
}

// Normalize returns the canonical form of a valid ref (r unchanged when it is
// not valid).
func (r Ref) Normalize() Ref {
	if r.Validate() != nil {
		return r
	}
	scheme := r.Scheme()
	if !web(scheme) {
		return Ref(scheme + ":" + r.Rest())
	}
	u, err := url.Parse(string(r))
	if err != nil {
		return r
	}
	u.Scheme = scheme
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	u.Fragment, u.RawFragment = "", ""
	if u.Path == "" {
		u.Path = "/"
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if dropParam(k) {
				q.Del(k)
			}
		}
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			for _, v := range q[k] {
				if b.Len() > 0 {
					b.WriteByte('&')
				}
				b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(v))
			}
		}
		u.RawQuery = b.String()
	}
	return Ref(u.String())
}

func dropParam(k string) bool {
	k = strings.ToLower(k)
	for _, p := range TrackingParams {
		if k == p {
			return true
		}
	}
	for _, p := range TrackingPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}
