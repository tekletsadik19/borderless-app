package audit

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func goldenRecord() Record {
	return Record{
		Entry: Entry{
			ID:         "01890a5d-ac96-774b-bcce-b302099a8057",
			OccurredAt: time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC),
			ActorType:  ActorStaff,
			ActorID:    "ops@borderless",
			Action:     "reconciliation.exception.resolved",
			TargetType: "reconciliation_item",
			TargetID:   "7d1c1f8e-2b7a-4c1e-9a55-0f4a2f9c1b11",
			Reason:     "partner confirmed late settlement",
			RequestID:  "req-1",
			Simulated:  true,
			Outcome:    Succeeded,
			Details:    map[string]string{"run_id": "r-1", "partner_id": "telebirr"},
		},
		Seq:        2,
		RecordedAt: time.Date(2026, 12, 1, 9, 30, 1, 0, time.UTC),
		PrevHash:   GenesisHash,
	}
}

// The encoding is a contract with every hash already stored: if this test
// fails, the change would make the whole existing chain fail verification.
// The expected values were computed independently of this code (Python's
// hashlib over the encoding spelled out in Canonical's doc comment).
func TestCanonicalAndHash_GoldenVector(t *testing.T) {
	r := goldenRecord()
	const wantCanonical = "00000013626f726465726c6573732e61756469742e7631" + // "borderless.audit.v1"
		"0000000132" + // seq "2"
		"0000002430313839306135642d616339362d373734622d626363652d623330323039396138303537" + // id
		"000000103137393631313734303031323334353600000010313739363131373430313030303030300" + // occurred_at, recorded_at (µs)
		"000000573746166660000000e6f707340626f726465726c657373" + // actor_type, actor_id
		"000000217265636f6e63696c696174696f6e2e657863657074696f6e2e7265736f6c766564" + // action
		"000000137265636f6e63696c696174696f6e5f6974656d" + // target_type
		"0000002437643163316638652d326237612d346331652d396135352d306634613266396331623131" + // target_id
		"00000021706172746e657220636f6e6669726d6564206c61746520736574746c656d656e74" + // reason
		"000000057265712d3100000000" + // request_id, trace_id ""
		"00000004747275650000000973756363656564656400000001320000000a706172746e65725f6964" + // simulated, outcome, 2 details, key
		"0000000874656c65626972720000000672756e5f696400000003722d31" // details sorted by key
	if got := hex.EncodeToString(Canonical(r)); got != wantCanonical {
		t.Fatalf("Canonical() =\n%s\nwant\n%s", got, wantCanonical)
	}
	const wantHash = "9ad986f2778a15a661ca1e1c67a3da1141cc979580ca5be65727546bdeecff0c"
	if got := hex.EncodeToString(Hash(r)); got != wantHash {
		t.Fatalf("Hash() = %s, want %s", got, wantHash)
	}
}

func TestHash_EveryFieldMatters(t *testing.T) {
	base := Hash(goldenRecord())
	for name, mutate := range map[string]func(*Record){
		"seq":         func(r *Record) { r.Seq++ },
		"id":          func(r *Record) { r.ID = "01890a5d-ac96-774b-bcce-b302099a8058" },
		"occurred_at": func(r *Record) { r.OccurredAt = r.OccurredAt.Add(time.Microsecond) },
		"recorded_at": func(r *Record) { r.RecordedAt = r.RecordedAt.Add(time.Microsecond) },
		"actor_type":  func(r *Record) { r.ActorType = ActorSystem },
		"actor_id":    func(r *Record) { r.ActorID = "x" },
		"action":      func(r *Record) { r.Action = "a.b" },
		"target_type": func(r *Record) { r.TargetType = "transfer" },
		"target_id":   func(r *Record) { r.TargetID = "x" },
		"reason":      func(r *Record) { r.Reason = "" },
		"request_id":  func(r *Record) { r.RequestID = "" },
		"trace_id":    func(r *Record) { r.TraceID = "t" },
		"simulated":   func(r *Record) { r.Simulated = false },
		"outcome":     func(r *Record) { r.Outcome = Failed },
		"details":     func(r *Record) { r.Details = map[string]string{"run_id": "r-2", "partner_id": "telebirr"} },
		"detail key":  func(r *Record) { r.Details = map[string]string{"run_idx": "r-1", "partner_id": "telebirr"} },
		"prev_hash":   func(r *Record) { r.PrevHash = make([]byte, 32); r.PrevHash[31] = 1 },
		// Length prefixes: moving a byte between adjacent fields changes the hash.
		"field boundary": func(r *Record) { r.Reason, r.RequestID = "partner confirmed late settlementr", "eq-1" },
	} {
		r := goldenRecord()
		mutate(&r)
		if string(Hash(r)) == string(base) {
			t.Errorf("changing %s did not change the hash", name)
		}
	}
}

func TestHash_DetailOrderDoesNotMatter(t *testing.T) {
	a, b := goldenRecord(), goldenRecord()
	b.Details = map[string]string{}
	b.Details["partner_id"] = "telebirr"
	b.Details["run_id"] = "r-1"
	if string(Hash(a)) != string(Hash(b)) {
		t.Fatal("details order changed the hash")
	}
	a.Details, b.Details = nil, map[string]string{}
	if string(Hash(a)) != string(Hash(b)) {
		t.Fatal("nil and empty details hash differently")
	}
}

func validEntry() Entry {
	return goldenRecord().Entry
}

func TestValidate(t *testing.T) {
	if err := Validate(validEntry()); err != nil {
		t.Fatalf("Validate(valid) = %v", err)
	}
	long := strings.Repeat("x", MaxReason+1)
	for name, mutate := range map[string]func(*Entry){
		"missing id":        func(e *Entry) { e.ID = "" },
		"uuid v4":           func(e *Entry) { e.ID = "7d1c1f8e-2b7a-4c1e-9a55-0f4a2f9c1b11" },
		"upper-case uuid":   func(e *Entry) { e.ID = strings.ToUpper(e.ID) },
		"no actor type":     func(e *Entry) { e.ActorType = "" },
		"unknown actor":     func(e *Entry) { e.ActorType = "robot" },
		"no actor id":       func(e *Entry) { e.ActorID = " " },
		"undotted action":   func(e *Entry) { e.Action = "resolved" },
		"upper action":      func(e *Entry) { e.Action = "Transfer.Refund" },
		"no target type":    func(e *Entry) { e.TargetType = "" },
		"no target id":      func(e *Entry) { e.TargetID = "" },
		"long reason":       func(e *Entry) { e.Reason = long },
		"nul in reason":     func(e *Entry) { e.Reason = "a\x00b" },
		"no outcome":        func(e *Entry) { e.Outcome = "" },
		"no time":           func(e *Entry) { e.OccurredAt = time.Time{} },
		"bad detail key":    func(e *Entry) { e.Details = map[string]string{"Run-ID": "x"} },
		"pii detail key":    func(e *Entry) { e.Details = map[string]string{"recipient_phone": "+251..."} },
		"long detail value": func(e *Entry) { e.Details = map[string]string{"note_ref": long} },
		"too many details": func(e *Entry) {
			e.Details = map[string]string{}
			for i := range MaxDetails + 1 {
				e.Details["k"+strings.Repeat("a", i)] = "v"
			}
		},
	} {
		e := validEntry()
		mutate(&e)
		if err := Validate(e); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
}

func TestIsPersonalDataKey(t *testing.T) {
	for key, want := range map[string]bool{
		"name": true, "recipient_name": true, "first_name": true, "sender_phone": true, "msisdn": true,
		"email": true, "iban": true, "home_address": true, "date_of_birth": true, "account_number": true,
		"card_number": true, "national_id": true, "passport": true,
		"recipient_id": false, "transfer_id": false, "company_id": false, "phone_verified_at": true,
		"partner_id": false, "run_id": false, "amount_minor": false, "currency": false, "rename_count": false,
		"account_id": false, "status": false,
	} {
		if got := IsPersonalDataKey(key); got != want {
			t.Errorf("IsPersonalDataKey(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 999, time.FixedZone("EAT", 3*3600))
	e := Normalize(Entry{Details: map[string]string{}}, now)
	if !e.OccurredAt.Equal(now.Truncate(time.Microsecond)) || e.OccurredAt.Location() != time.UTC {
		t.Errorf("OccurredAt = %v, want now in UTC at microsecond precision", e.OccurredAt)
	}
	if e.Details != nil {
		t.Errorf("empty details not normalized to nil")
	}
}

func chain(n int) []Record {
	out := make([]Record, n)
	prev := GenesisHash
	for i := range out {
		r := goldenRecord()
		r.Seq = int64(i + 1)
		r.PrevHash = prev
		r.Hash = Hash(r)
		out[i], prev = r, r.Hash
	}
	return out
}

func TestChainCheck(t *testing.T) {
	check := func(rs []Record) *ChainCheck {
		c := NewChainCheck(1, GenesisHash)
		for _, r := range rs {
			if !c.Add(r) {
				break
			}
		}
		c.End(int64(len(rs)))
		return c
	}

	if c := check(chain(5)); c.Broken != nil || c.Checked != 5 || c.LastSeq != 5 {
		t.Fatalf("intact chain: broken=%+v checked=%d last=%d", c.Broken, c.Checked, c.LastSeq)
	}

	rs := chain(5)
	rs[2].Reason = "edited"
	if c := check(rs); c.Broken == nil || *c.Broken != (BrokenLink{Seq: 3, RecordID: rs[2].ID, Reason: BrokenHash}) || c.Checked != 2 {
		t.Errorf("edited record: broken=%+v checked=%d", c.Broken, c.Checked)
	}

	rs = chain(5)
	rs[2].Reason = "edited"
	rs[2].Hash = Hash(rs[2]) // rehashed to hide the edit: the next link shows it
	if c := check(rs); c.Broken == nil || c.Broken.Seq != 4 || c.Broken.Reason != BrokenPrevHash {
		t.Errorf("rehashed record: broken=%+v", c.Broken)
	}

	rs = chain(5)
	if c := check(append(rs[:1:1], rs[2:]...)); c.Broken == nil || *c.Broken != (BrokenLink{Seq: 2, Reason: BrokenGap}) {
		t.Errorf("deleted record: broken=%+v", c.Broken)
	}

	c := NewChainCheck(1, GenesisHash)
	for _, r := range chain(3) {
		c.Add(r)
	}
	if c.End(4); c.Broken == nil || c.Broken.Seq != 4 || c.Broken.Reason != BrokenGap {
		t.Errorf("short range: broken=%+v", c.Broken)
	}
}
