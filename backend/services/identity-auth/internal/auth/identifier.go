package auth

import "strings"

// NormalizeIdentifier produces the canonical value used for account
// uniqueness and lookup. Phone numbers are kept in their E.164 form while
// harmless presentation separators are removed; email identifiers are
// case-insensitive. The original value must not be used as a database key.
func NormalizeIdentifier(identifier string) string {
	id := strings.TrimSpace(identifier)
	if strings.HasPrefix(strings.ToLower(id), "apple:") {
		return "apple:" + strings.TrimSpace(id[len("apple:"):])
	}
	if strings.Contains(id, "@") {
		return strings.ToLower(id)
	}
	if strings.HasPrefix(id, "+") {
		var b strings.Builder
		b.WriteByte('+')
		for _, r := range id[1:] {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	return id
}
