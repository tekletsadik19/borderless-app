// Package rbac decides what a staff member may do: which roles they hold
// (from the staff directory, a reviewed config file) and which roles each
// RPC admits. Everything is denied unless a rule allows it.
package rbac

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
)

// Role is a staff role.
type Role string

// The roles. A person may hold several.
const (
	// Support answers customers: looks them up, keeps case notes, freezes
	// an account in an emergency, and proposes refunds and unfreezes.
	Support Role = "support"
	// Compliance works the hold queue and decides holds and unfreezes.
	Compliance Role = "compliance"
	// Finance owns money corrections: approves refunds, proposes and
	// approves ledger adjustments, reviews reconciliation and safeguarding.
	Finance Role = "finance"
	// Admin may do anything a role above may do. Admin is still one
	// person: maker-checker applies to admins exactly as to anyone else.
	Admin Role = "admin"
)

// AllRoles lists every role, in display order.
var AllRoles = []Role{Support, Compliance, Finance, Admin}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return slices.Contains(AllRoles, r) }

// ErrDenied is returned for anything a rule does not allow.
var ErrDenied = errors.New("rbac: permission denied")

// Rule says who may call an RPC.
type Rule struct {
	// AnyStaff admits every authenticated staff member, even one with no
	// role (used only for WhoAmI).
	AnyStaff bool
	// Roles admitted. Admin is never implied: list it.
	Roles []Role
}

// Allows reports whether someone holding roles passes the rule.
func (r Rule) Allows(roles []Role) bool {
	if r.AnyStaff {
		return true
	}
	for _, have := range roles {
		if slices.Contains(r.Roles, have) {
			return true
		}
	}
	return false
}

// Policy maps a full gRPC method name to its rule.
type Policy map[string]Rule

// Authorize returns nil if someone with roles may call method. A method
// with no rule is denied: a new RPC is unreachable until someone decides
// who may call it.
func (p Policy) Authorize(method string, roles []Role) error {
	rule, ok := p[method]
	if !ok || !rule.Allows(roles) {
		return ErrDenied
	}
	return nil
}

// Directory maps a staff e-mail address to the roles it holds.
type Directory struct {
	roles map[string][]Role
}

// Roles returns what email holds; none for an unknown address.
func (d Directory) Roles(email string) []Role {
	return slices.Clone(d.roles[normalize(email)])
}

// Len is how many people hold at least one role.
func (d Directory) Len() int { return len(d.roles) }

// directoryFile is the config format:
//
//	{"staff": {"amina@borderless.example": ["support"],
//	           "dawit@borderless.example": ["finance", "compliance"]}}
type directoryFile struct {
	Staff map[string][]Role `json:"staff"`
}

// ParseDirectory reads the staff directory. Anything doubtful (unknown
// key, unknown role, an address that is not one plain e-mail address, a
// person listed twice) is an error, so a typo stops the service from
// starting rather than silently granting or dropping access.
func ParseDirectory(data []byte) (Directory, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var f directoryFile
	if err := dec.Decode(&f); err != nil {
		return Directory{}, fmt.Errorf("rbac: staff directory: %w", err)
	}
	if dec.More() {
		return Directory{}, errors.New("rbac: staff directory: trailing data")
	}
	d := Directory{roles: make(map[string][]Role, len(f.Staff))}
	for email, roles := range f.Staff {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Name != "" || addr.Address != strings.TrimSpace(email) {
			return Directory{}, fmt.Errorf("rbac: staff directory: %q is not a plain e-mail address", email)
		}
		key := normalize(email)
		if _, dup := d.roles[key]; dup {
			return Directory{}, fmt.Errorf("rbac: staff directory: %q is listed twice", email)
		}
		if len(roles) == 0 {
			return Directory{}, fmt.Errorf("rbac: staff directory: %q has no roles; remove the entry instead", email)
		}
		var clean []Role
		for _, r := range roles {
			if !r.Valid() {
				return Directory{}, fmt.Errorf("rbac: staff directory: %q: unknown role %q", email, r)
			}
			if !slices.Contains(clean, r) {
				clean = append(clean, r)
			}
		}
		d.roles[key] = clean
	}
	return d, nil
}

func normalize(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
