package delivery

import (
	"errors"
	"net/url"
	"strings"
)

// displayURL is how an api destination's URL appears in receipts, errors and
// probe messages. Values expanded from the environment may hold credentials
// (a token in the path or the query), so when the configured URL names a $VAR
// the configured text is shown, not its expansion. In either case user info and
// the fragment are dropped and every query value is replaced.
func displayURL(configured, expanded string) string {
	s := expanded
	if strings.Contains(configured, "$") {
		s = configured
	}
	return redactURL(s)
}

func redactURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "<invalid url>"
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			q[k] = []string{"REDACTED"}
		}
		u.RawQuery = q.Encode()
	}
	out := u.String()
	// url.String escapes "$" "{" "}" in a path; keep a configured ${VAR} readable.
	return strings.NewReplacer("%7B", "{", "%7D", "}", "%24", "$").Replace(out)
}

// redactTransportError replaces the URL a *url.Error carries (it may hold a
// credential) with shown.
func redactTransportError(err error, shown string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return &url.Error{Op: ue.Op, URL: shown, Err: ue.Err}
	}
	return err
}
