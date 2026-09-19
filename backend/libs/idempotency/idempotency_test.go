package idempotency

import "testing"

func TestNew_Unique(t *testing.T) {
	seen := make(map[Key]bool)
	for i := 0; i < 1000; i++ {
		k, err := New()
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}
		if seen[k] {
			t.Fatalf("duplicate key generated: %s", k)
		}
		seen[k] = true
	}
}

func TestNew_ParsesAsValidUUID(t *testing.T) {
	k, err := New()
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	if _, err := Parse(string(k)); err != nil {
		t.Fatalf("Parse(%s) error: %v", k, err)
	}
}

func TestParse_RejectsMalformed(t *testing.T) {
	if _, err := Parse("not-a-uuid"); err == nil {
		t.Fatal("expected error for malformed key, got nil")
	}
}
