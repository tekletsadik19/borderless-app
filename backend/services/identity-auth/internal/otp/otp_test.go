package otp

import (
	"regexp"
	"testing"
)

func TestGenerateCode_SixDigitsIncludingLeadingZeros(t *testing.T) {
	re := regexp.MustCompile(`^[0-9]{6}$`)
	sawLeadingZero := false
	for i := 0; i < 5000; i++ {
		c, err := GenerateCode()
		if err != nil {
			t.Fatalf("GenerateCode() error = %v", err)
		}
		if !re.MatchString(c) {
			t.Fatalf("code %q is not exactly six digits", c)
		}
		if c[0] == '0' {
			sawLeadingZero = true
		}
	}
	if !sawLeadingZero {
		t.Fatal("no code with a leading zero in 5000 draws — codes are probably being generated as integers without padding")
	}
}

func TestHasher_EqualOnlyForSameRequestAndCode(t *testing.T) {
	h := NewHasher([]byte("server-secret"))
	stored := h.Hash("req-1", "123456")

	if !h.Equal("req-1", "123456", stored) {
		t.Fatal("Equal() = false for the correct request and code")
	}
	if h.Equal("req-1", "123457", stored) {
		t.Fatal("Equal() = true for a wrong code")
	}
	if h.Equal("req-2", "123456", stored) {
		t.Fatal("Equal() = true for a different request ID — hashes must be bound to their request")
	}
}

func TestHasher_DifferentKeysDisagree(t *testing.T) {
	a := NewHasher([]byte("key-a")).Hash("r", "123456")
	if NewHasher([]byte("key-b")).Equal("r", "123456", a) {
		t.Fatal("hashes verified under a different key — the code hash is not actually keyed")
	}
}
