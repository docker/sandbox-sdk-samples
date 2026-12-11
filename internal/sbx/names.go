package sbx

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// UniqueName returns prefix, reduced to lowercase letters, digits and
// dashes, followed by a short random suffix. Display names are unique per
// account, so throwaway sandboxes need one.
func UniqueName(prefix string) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return sanitize(prefix) + "-" + hex.EncodeToString(b[:])
}

func sanitize(s string) string {
	const maxPrefix = 40
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		default:
			sb.WriteByte('-')
		}
		if sb.Len() == maxPrefix {
			break
		}
	}
	out := strings.Trim(sb.String(), "-")
	if out == "" {
		return "sbx"
	}
	return out
}
