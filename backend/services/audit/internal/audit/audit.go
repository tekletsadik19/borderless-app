// Package audit is the pure core of the audit log: what a record is, which
// records are acceptable, how a record is encoded and hashed into the
// chain, and how a run of stored records is verified. It has no I/O.
//
// The chain: every record stores the hash of the record before it
// (PrevHash, 32 zero bytes for the first) and its own Hash =
// SHA-256(Canonical(record) || PrevHash). Changing any field of a stored
// record changes its hash; removing or inserting a record breaks the
// PrevHash of the next one. What the chain alone cannot show is the most
// recent records being cut off the end, which is why chain heads are also
// exported elsewhere (anchoring; see the service README).
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ActorType says what kind of principal acted.
type ActorType string

// The actor types.
const (
	ActorUser    ActorType = "user"
	ActorStaff   ActorType = "staff"
	ActorSystem  ActorType = "system"
	ActorService ActorType = "service"
)

// Outcome says whether the action took effect.
type Outcome string

// The outcomes.
const (
	Succeeded Outcome = "succeeded"
	Failed    Outcome = "failed"
	Denied    Outcome = "denied"
)

// Entry is one action as a producer reports it.
type Entry struct {
	ID         string // UUIDv7, the idempotency key
	OccurredAt time.Time
	ActorType  ActorType
	ActorID    string
	Action     string
	TargetType string
	TargetID   string
	Reason     string
	RequestID  string
	TraceID    string
	Simulated  bool
	Outcome    Outcome
	Details    map[string]string
}

// Record is a stored Entry and its place in the chain.
type Record struct {
	Entry
	Seq        int64
	RecordedAt time.Time
	PrevHash   []byte
	Hash       []byte
}

// Appender adds entries to the end of the chain. The gRPC Append handler
// uses it today; a domain-event consumer can feed the same path later.
type Appender interface {
	// Append stores e as the next record. If a record with e.ID already
	// exists it returns that record and created=false when the content is
	// the same, and ErrConflict when it is not.
	Append(ctx context.Context, e Entry) (r Record, created bool, err error)
}

// ErrConflict is a record ID reused for different content.
var ErrConflict = errors.New("audit: record id already used for a different entry")

// GenesisHash is the PrevHash of the first record.
var GenesisHash = make([]byte, sha256.Size)

// Limits on what one record may carry.
const (
	MaxDetails      = 32
	MaxDetailKey    = 64
	MaxDetailValue  = 512
	MaxReason       = 2000
	maxIdentifier   = 256
	maxAction       = 128
	encodingVersion = "borderless.audit.v1"
)

var (
	actionRE    = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	detailKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	typeRE      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// piiWords are key words that name personal data. A details key made of
// lower_snake_case words is refused if any word is one of these, or if
// adjacent words spell one of piiPhrases. Details carry references (an ID,
// a status, a count), never the data itself.
var piiWords = []string{
	"name", "names", "surname", "phone", "msisdn", "email", "iban",
	"address", "street", "postcode", "dob", "birthday", "birthdate",
	"passport", "ssn", "pan", "cvv", "password",
}

var piiPhrases = []string{"accountnumber", "cardnumber", "dateofbirth", "nationalid", "taxid", "idnumber"}

// Validate reports why e cannot be stored, or nil. It does not fill in
// defaults; Normalize does.
func Validate(e Entry) error {
	id, err := uuid.Parse(e.ID)
	if err != nil || id.Version() != 7 || e.ID != id.String() {
		return errors.New("record_id must be a lower-case UUIDv7")
	}
	switch e.ActorType {
	case ActorUser, ActorStaff, ActorSystem, ActorService:
	default:
		return errors.New("actor_type is required")
	}
	if err := text("actor_id", e.ActorID, maxIdentifier, true); err != nil {
		return err
	}
	if len(e.Action) > maxAction || !actionRE.MatchString(e.Action) {
		return errors.New(`action must be a dotted lower-case code such as "transfer.refund.approved"`)
	}
	if len(e.TargetType) > maxAction || !typeRE.MatchString(e.TargetType) {
		return errors.New("target_type must be a lower_snake_case word")
	}
	for _, f := range []struct {
		name, v  string
		max      int
		required bool
	}{
		{"target_id", e.TargetID, maxIdentifier, true},
		{"reason", e.Reason, MaxReason, false},
		{"request_id", e.RequestID, maxIdentifier, false},
		{"trace_id", e.TraceID, maxIdentifier, false},
	} {
		if err := text(f.name, f.v, f.max, f.required); err != nil {
			return err
		}
	}
	switch e.Outcome {
	case Succeeded, Failed, Denied:
	default:
		return errors.New("outcome is required")
	}
	if e.OccurredAt.IsZero() {
		return errors.New("occurred_at is required")
	}
	if len(e.Details) > MaxDetails {
		return fmt.Errorf("at most %d details", MaxDetails)
	}
	for k, v := range e.Details {
		if len(k) > MaxDetailKey || !detailKeyRE.MatchString(k) {
			return fmt.Errorf("details key %q must be lower_snake_case, up to %d characters", k, MaxDetailKey)
		}
		if IsPersonalDataKey(k) {
			return fmt.Errorf("details key %q names personal data: record a reference (an ID) instead", k)
		}
		if err := text("details value", v, MaxDetailValue, false); err != nil {
			return err
		}
	}
	return nil
}

// IsPersonalDataKey reports whether a lower_snake_case details key names
// personal data.
func IsPersonalDataKey(key string) bool {
	words := strings.Split(key, "_")
	for i, w := range words {
		if slices.Contains(piiWords, w) {
			return true
		}
		for j := i + 1; j <= len(words); j++ {
			if slices.Contains(piiPhrases, strings.Join(words[i:j], "")) {
				return true
			}
		}
	}
	return false
}

func text(name, v string, maxLen int, required bool) error {
	switch {
	case required && strings.TrimSpace(v) == "":
		return fmt.Errorf("%s is required", name)
	case utf8.RuneCountInString(v) > maxLen:
		return fmt.Errorf("%s is longer than %d characters", name, maxLen)
	case !utf8.ValidString(v) || strings.ContainsRune(v, 0):
		return fmt.Errorf("%s must be valid UTF-8 without NUL", name)
	}
	return nil
}

// Normalize fills defaults and fixes precision so the entry hashes the
// same before and after a round trip through Postgres: a zero OccurredAt
// becomes now, times are UTC with microsecond precision (what timestamptz
// keeps), and an empty details map is nil.
func Normalize(e Entry, now time.Time) Entry {
	if e.OccurredAt.IsZero() {
		e.OccurredAt = now
	}
	e.OccurredAt = e.OccurredAt.UTC().Truncate(time.Microsecond)
	if len(e.Details) == 0 {
		e.Details = nil
	}
	return e
}

// Canonical is the byte encoding a record is hashed over: a version tag,
// then every field in a fixed order, each as a 4-byte big-endian length
// followed by its bytes; details are sorted by key. Length prefixes make
// the encoding unambiguous (no field can bleed into the next). Changing
// it invalidates every stored hash, so it never changes: a new encoding
// would be a new version tag, verified by version.
func Canonical(r Record) []byte {
	var b []byte
	put := func(s string) {
		b = binary.BigEndian.AppendUint32(b, uint32(len(s))) // #nosec G115 -- fields are length-limited by Validate
		b = append(b, s...)
	}
	put(encodingVersion)
	put(strconv.FormatInt(r.Seq, 10))
	put(r.ID)
	put(strconv.FormatInt(r.OccurredAt.UnixMicro(), 10))
	put(strconv.FormatInt(r.RecordedAt.UnixMicro(), 10))
	put(string(r.ActorType))
	put(r.ActorID)
	put(r.Action)
	put(r.TargetType)
	put(r.TargetID)
	put(r.Reason)
	put(r.RequestID)
	put(r.TraceID)
	put(strconv.FormatBool(r.Simulated))
	put(string(r.Outcome))
	keys := make([]string, 0, len(r.Details))
	for k := range r.Details {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	put(strconv.Itoa(len(keys)))
	for _, k := range keys {
		put(k)
		put(r.Details[k])
	}
	return b
}

// Hash is SHA-256(Canonical(r) || r.PrevHash).
func Hash(r Record) []byte {
	sum := sha256.Sum256(append(Canonical(r), r.PrevHash...))
	return sum[:]
}

// SameEntry reports whether two entries carry the same content, which is
// what an idempotent retry must do.
func SameEntry(a, b Entry) bool {
	return a.ID == b.ID && a.OccurredAt.Equal(b.OccurredAt) && a.ActorType == b.ActorType && a.ActorID == b.ActorID &&
		a.Action == b.Action && a.TargetType == b.TargetType && a.TargetID == b.TargetID && a.Reason == b.Reason &&
		a.RequestID == b.RequestID && a.TraceID == b.TraceID && a.Simulated == b.Simulated && a.Outcome == b.Outcome &&
		maps.Equal(a.Details, b.Details)
}
