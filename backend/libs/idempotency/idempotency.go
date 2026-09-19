// Package idempotency generates and validates idempotency keys for
// money-mutating operations. Every service that writes to the ledger,
// or that calls a partner adapter, must thread a key generated here (or
// received from a client/workflow) through to the database's unique
// constraint — see docs/architecture/ARCHITECTURE.md "Idempotency".
package idempotency

import (
	"fmt"

	"github.com/google/uuid"
)

// Key is a UUIDv7 string: time-sortable, so ledger and audit rows stay
// roughly insertion-ordered even though keys are generated client-side
// or workflow-side, which makes debugging and reconciliation easier
// than a random v4 UUID would.
type Key string

// New generates a fresh idempotency key.
func New() (Key, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("idempotency: generate uuidv7: %w", err)
	}
	return Key(id.String()), nil
}

// Parse validates that s is a well-formed UUID and returns it as a Key.
// Use this when accepting a client- or workflow-supplied idempotency
// key, so a malformed key is rejected before it reaches a database
// unique constraint.
func Parse(s string) (Key, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return "", fmt.Errorf("idempotency: invalid key %q: %w", s, err)
	}
	return Key(id.String()), nil
}
