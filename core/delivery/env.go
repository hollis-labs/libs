package delivery

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// EnvAllowlist are the variables a cli destination's command inherits from the
// process environment. Nothing else is inherited: credentials the delivering
// process holds (database passwords, API tokens) never reach the command. A
// destination passes more with its env entries.
var EnvAllowlist = []string{"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "TMPDIR"}

// childEnv builds a child process environment: the allowlisted variables that
// are set, then entries in order. An entry "NAME=value" sets NAME; a bare
// "NAME" passes NAME through from the process environment when it is set. A
// later entry for a name replaces an earlier one.
func childEnv(entries []string) ([]string, error) {
	order := []string{}
	vals := map[string]string{}
	set := func(k, v string) {
		if _, ok := vals[k]; !ok {
			order = append(order, k)
		}
		vals[k] = v
	}
	for _, k := range EnvAllowlist {
		if v, ok := os.LookupEnv(k); ok {
			set(k, v)
		}
	}
	for _, e := range entries {
		k, v, hasValue := strings.Cut(e, "=")
		if k == "" || strings.ContainsAny(k, " \t\n") {
			return nil, fmt.Errorf("env entry %q: want NAME=value or NAME", redactEnvEntry(e))
		}
		if !hasValue {
			if pv, ok := os.LookupEnv(k); ok {
				set(k, pv)
			}
			continue
		}
		set(k, v)
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+vals[k])
	}
	return out, nil
}

// redactEnvEntry keeps an entry's name only (its value may be a secret).
func redactEnvEntry(e string) string {
	if k, _, ok := strings.Cut(e, "="); ok {
		return k + "=…"
	}
	return e
}

// callTimeout is a destination's timeout_seconds: 30s when unset (zero or
// negative), else the value given (a small value is honoured, not raised).
func callTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return 30 * time.Second
	}
	return time.Duration(seconds) * time.Second
}
