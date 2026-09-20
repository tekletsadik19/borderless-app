package pin

import (
	"errors"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		pin  string
		want error
	}{
		{"482915", nil},
		{"12345", ErrFormat},
		{"1234567", ErrFormat},
		{"48291a", ErrFormat},
		{"", ErrFormat},
		{"111111", ErrWeak},
		{"123456", ErrWeak},
		{"654321", ErrWeak},
		{"012345", ErrWeak},
	}
	for _, tt := range tests {
		if got := Validate(tt.pin); !errors.Is(got, tt.want) {
			t.Errorf("Validate(%q) = %v, want %v", tt.pin, got, tt.want)
		}
	}
}

func TestHashVerify_RoundTrip(t *testing.T) {
	h, err := Hash("482915")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if !strings.HasPrefix(h, "$argon2id$") {
		t.Fatalf("hash %q is not PHC argon2id", h)
	}
	ok, err := Verify("482915", h)
	if err != nil || !ok {
		t.Fatalf("Verify(correct) = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = Verify("482916", h)
	if err != nil || ok {
		t.Fatalf("Verify(wrong) = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestHash_SaltedSoIdenticalPinsDiffer(t *testing.T) {
	a, _ := Hash("482915")
	b, _ := Hash("482915")
	if a == b {
		t.Fatal("two hashes of the same PIN are identical — salt is not being applied")
	}
}

func TestVerify_MalformedStoredHash_IsAnErrorNotAMismatch(t *testing.T) {
	for _, bad := range []string{"", "plaintext", "$argon2id$v=19$m=1$x", "$bcrypt$v=19$m=1,t=1,p=1$YQ$YQ"} {
		if ok, err := Verify("482915", bad); err == nil || ok {
			t.Errorf("Verify(%q) = (%v, %v), want (false, error)", bad, ok, err)
		}
	}
}
