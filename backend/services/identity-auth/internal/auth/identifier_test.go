package auth

import "testing"

func TestNormalizeIdentifier(t *testing.T) {
	tests := map[string]string{
		"  +251 91-123 (456)  ": "+25191123456",
		"  User@Example.COM ":   "user@example.com",
		"Apple: subject-1":      "apple:subject-1",
		"opaque-id":             "opaque-id",
	}
	for input, want := range tests {
		if got := NormalizeIdentifier(input); got != want {
			t.Errorf("NormalizeIdentifier(%q) = %q, want %q", input, got, want)
		}
	}
}
