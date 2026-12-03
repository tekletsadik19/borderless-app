package audit

import "bytes"

// Why a link is broken.
const (
	BrokenGap      = "gap"       // a position is missing: a record was deleted
	BrokenPrevHash = "prev_hash" // does not point at the previous record's hash
	BrokenHash     = "hash"      // content no longer matches the stored hash
)

// BrokenLink is the first place a chain does not hold.
//
// Reading it: "hash" at N means record N itself was altered. "prev_hash"
// at N means record N's link was altered, or record N-1 was altered and
// its hash recomputed to hide it. "gap" at N means record N is missing.
type BrokenLink struct {
	Seq      int64
	RecordID string // empty for a gap
	Reason   string
}

// ChainCheck verifies records fed to it in position order, one at a time,
// so a long chain can be streamed rather than held in memory.
type ChainCheck struct {
	next     int64
	prevHash []byte
	// Checked counts the records that passed.
	Checked int64
	// Last is the last record that passed (zero if none).
	LastSeq  int64
	LastHash []byte
	// Broken is set at the first failure; Add does nothing after it.
	Broken *BrokenLink
}

// NewChainCheck starts a check at position from, whose predecessor has
// hash prevHash (GenesisHash when from is 1).
func NewChainCheck(from int64, prevHash []byte) *ChainCheck {
	return &ChainCheck{next: from, prevHash: prevHash}
}

// Add checks the next record and reports whether the chain still holds.
func (c *ChainCheck) Add(r Record) bool {
	if c.Broken != nil {
		return false
	}
	switch {
	case r.Seq != c.next:
		c.Broken = &BrokenLink{Seq: c.next, Reason: BrokenGap}
	case !bytes.Equal(r.PrevHash, c.prevHash):
		c.Broken = &BrokenLink{Seq: r.Seq, RecordID: r.ID, Reason: BrokenPrevHash}
	case !bytes.Equal(Hash(r), r.Hash):
		c.Broken = &BrokenLink{Seq: r.Seq, RecordID: r.ID, Reason: BrokenHash}
	default:
		c.next, c.prevHash = r.Seq+1, r.Hash
		c.Checked++
		c.LastSeq, c.LastHash = r.Seq, r.Hash
		return true
	}
	return false
}

// End reports a gap if the chain is known to reach position head but the
// records fed stopped short of it (records cut from the end of a range).
func (c *ChainCheck) End(head int64) {
	if c.Broken == nil && c.next <= head {
		c.Broken = &BrokenLink{Seq: c.next, Reason: BrokenGap}
	}
}
