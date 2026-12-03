package directives

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// Hash returns the idempotency hash of a directive: the lowercase hex
// SHA-256 of
//
//	canonical US args US prompt US hex(sha256(scope))
//
// where US is the byte 0x1F, args is each "key=value" pair sorted by key
// (byte order) and joined with the byte 0x1E, and scope is the scope's
// lines joined with "\n" (empty when there is no scope). The source and
// the position are not part of it, so the same directive over the same
// text hashes the same wherever it appears.
func Hash(canonical string, args map[string]string, prompt, scope string) string {
	sh := sha256.Sum256([]byte(scope))
	return hashWithScope(canonical, args, prompt, hex.EncodeToString(sh[:]))
}

// hashWithScope is [Hash] with the scope already hashed (lowercase hex).
func hashWithScope(canonical string, args map[string]string, prompt, scopeHash string) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + args[k]
	}
	payload := canonical + "\x1f" + strings.Join(pairs, "\x1e") + "\x1f" + prompt + "\x1f" + scopeHash
	h := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(h[:])
}
