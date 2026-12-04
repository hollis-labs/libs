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
// stable identities from them). Its rules are versioned
// (NormalizationVersion): a change to them is a new version, so identities
// derived under one version are never silently remapped. Different schemes are
// different identities: "git:owner/repo" and "https://git.example/owner/repo"
// never normalize to one ref.
package ref

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// MaxLen is the longest ref, in bytes.
const MaxLen = 2048

// NormalizationVersion names the rules Normalize applies. Identities derived
// from normalized refs should include it.
const NormalizationVersion = 1

// Ref is a reference: an absolute URI.
type Ref string

// A scheme is at least two characters: a single letter is a drive letter
// ("C:\..."), not a scheme.
var schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]{1,63}$`)

// hostPortRe is a rest that is a port and a path: "example.com:8080/path" is a
// host and port written without a scheme, not a <kind>:<id> ref.
var hostPortRe = regexp.MustCompile(`^[0-9]{1,5}/`)

// unsafeSchemes carry code or inline content, not a pointer to a thing.
var unsafeSchemes = []string{"javascript", "vbscript", "data", "about", "blob"}

var portRe = regexp.MustCompile(`^[0-9]{1,5}$`)

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid ref")

// Parse checks s and returns it as a Ref, trimmed (not normalized).
//
// Refused besides the grammar: whitespace, control characters and
// backslashes anywhere; a one-letter scheme; the schemes that carry code or
// content rather than point (javascript, vbscript, data, about, blob); "localhost:<anything>"; and a
// rest that is a port followed by a path ("example.com:8080/x"), which is a
// host and port without a scheme. A numeric id with no path
// ("tracker.task:12", and so also "example.com:8080") is a valid ref: write
// web addresses as URLs.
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
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' }) >= 0 {
		return fmt.Errorf("%w: whitespace, control characters or backslashes", ErrInvalid)
	}
	scheme, rest, ok := strings.Cut(s, ":")
	if !ok || !schemeRe.MatchString(scheme) {
		return fmt.Errorf("%w: no scheme (want <scheme>:<rest>, the scheme at least two characters)", ErrInvalid)
	}
	if rest == "" || rest == "//" {
		return fmt.Errorf("%w: nothing after the scheme", ErrInvalid)
	}
	lower := strings.ToLower(scheme)
	if slices.Contains(unsafeSchemes, lower) {
		return fmt.Errorf("%w: scheme %s is not a pointer to a thing", ErrInvalid, lower)
	}
	if lower == "localhost" || hostPortRe.MatchString(rest) {
		return fmt.Errorf("%w: a host and port, not a ref (write it as a URL: http://%s)", ErrInvalid, s)
	}
	if web(lower) {
		u, err := url.Parse(s)
		var esc url.EscapeError
		if errors.As(err, &esc) {
			return fmt.Errorf("%w: invalid percent-encoding (%q)", ErrInvalid, string(esc))
		}
		if err != nil {
			return fmt.Errorf("%w: not a URL: %v", ErrInvalid, err)
		}
		if u.Host == "" || u.Hostname() == "" {
			return fmt.Errorf("%w: an %s ref needs a host", ErrInvalid, lower)
		}
		if strings.Contains(u.Hostname(), "%") {
			return fmt.Errorf("%w: an IPv6 zone id is local to a machine, not a ref", ErrInvalid)
		}
		if h := u.Hostname(); !isASCII(h) {
			if _, err := idna.Lookup.ToASCII(strings.ToLower(h)); err != nil {
				return fmt.Errorf("%w: a host that is not a valid internationalized name", ErrInvalid)
			}
		}
		if u.User != nil {
			return fmt.Errorf("%w: credentials in a URL", ErrInvalid)
		}
		if p := u.Port(); p != "" && (!portRe.MatchString(p) || atoi(p) < 1 || atoi(p) > 65535) {
			return fmt.Errorf("%w: a bad port", ErrInvalid)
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

// The query parameters Normalize drops from web refs (exact names, matched
// case-insensitively) and the prefixes of the ones it drops. Part of
// NormalizationVersion 1; read them with TrackingParams.
var (
	trackingParams   = []string{"fbclid", "gclid", "dclid", "msclkid", "mc_cid", "mc_eid", "ref_src", "igshid", "yclid"}
	trackingPrefixes = []string{"utm_"}
)

// TrackingParams returns (copies of) the query parameter names and prefixes
// Normalize drops.
func TrackingParams() (names, prefixes []string) {
	return slices.Clone(trackingParams), slices.Clone(trackingPrefixes)
}

// Normalize parses s and returns its canonical form.
func Normalize(s string) (Ref, error) {
	r, err := Parse(s)
	if err != nil {
		return "", err
	}
	return r.Normalize(), nil
}

// Normalize returns the canonical form of a valid ref (r unchanged when it is
// not valid). Rules (NormalizationVersion 1):
//
//   - the scheme lowercased; for refs other than http and https, nothing else;
//   - for http and https: the host lowercased, a trailing dot dropped,
//     internationalized names in their ASCII (IDNA) form, IPv6 literals kept
//     in brackets, the default port dropped;
//   - percent-encoding normalized in the path, query and kept fragment:
//     unreserved characters decoded, other escapes in uppercase hex, bytes
//     outside ASCII escaped; a malformed escape kept as written;
//   - dot segments resolved; an empty path is "/";
//   - the query split on '&' by hand (pairs that do not decode are kept as
//     written, never dropped), empty pairs and tracking parameters dropped,
//     the rest sorted by key (the values of a repeated key keep their order);
//     an empty query dropped with its '?';
//   - a port written with leading zeros read as its number (0443 is the
//     default port of https);
//   - the fragment dropped, unless it starts with "/" or "!" (a route of a
//     single-page application: "#/item/1").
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
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(host); ip == nil {
		if a, err := idna.Lookup.ToASCII(host); err == nil && a != "" {
			host = a
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" {
		if port := atoi(p); !(scheme == "http" && port == 80) && !(scheme == "https" && port == 443) {
			host += ":" + strconv.Itoa(port) // 0443 is 443
		}
	}
	path := removeDotSegments(pctNormalize(u.EscapedPath()))
	if path == "" {
		path = "/"
	}
	var b strings.Builder
	b.WriteString(scheme + "://" + host + path)
	if q := normalizeQuery(u.RawQuery); q != "" {
		b.WriteString("?" + q)
	}
	frag := u.EscapedFragment()
	if strings.HasPrefix(frag, "/") || strings.HasPrefix(frag, "!") {
		b.WriteString("#" + pctNormalize(frag))
	}
	return Ref(b.String())
}

func normalizeQuery(raw string) string {
	var pairs []string
	for _, p := range strings.Split(raw, "&") {
		if p == "" {
			continue
		}
		key, _, _ := strings.Cut(p, "=")
		if k, err := url.QueryUnescape(key); err == nil && dropParam(k) {
			continue
		}
		pairs = append(pairs, pctNormalize(p))
	}
	// Sorted by key only: the values of a repeated key keep their order.
	slices.SortStableFunc(pairs, func(a, b string) int {
		ka, _, _ := strings.Cut(a, "=")
		kb, _, _ := strings.Cut(b, "=")
		return strings.Compare(ka, kb)
	})
	return strings.Join(pairs, "&")
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func dropParam(k string) bool {
	k = strings.ToLower(k)
	if slices.Contains(trackingParams, k) {
		return true
	}
	for _, p := range trackingPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

const upperHex = "0123456789ABCDEF"

func unreserved(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// pctNormalize decodes escaped unreserved characters, uppercases the hex of
// the other escapes and escapes bytes outside ASCII. A '%' not followed by
// two hex digits is kept as written.
func pctNormalize(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '%' && i+2 < len(s):
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if !ok1 || !ok2 {
				b.WriteByte(c)
				continue
			}
			if d := hi<<4 | lo; unreserved(d) {
				b.WriteByte(d)
			} else {
				b.WriteByte('%')
				b.WriteByte(upperHex[d>>4])
				b.WriteByte(upperHex[d&15])
			}
			i += 2
		case c >= 0x80:
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&15])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// removeDotSegments is RFC 3986 section 5.2.4.
func removeDotSegments(p string) string {
	if !strings.Contains(p, ".") {
		return p
	}
	var out []string
	segs := strings.Split(p, "/")
	for i, s := range segs {
		last := i == len(segs)-1
		switch s {
		case ".":
			if last {
				out = append(out, "")
			}
		case "..":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, s)
		}
	}
	r := strings.Join(out, "/")
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(r, "/") {
		r = "/" + r
	}
	return r
}
