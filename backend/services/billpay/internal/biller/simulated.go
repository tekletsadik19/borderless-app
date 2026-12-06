package biller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Simulated is a stand-in biller network. It remembers payments by key so a
// retry pays once. References ending 9999 are declined; ending 8888 fail once
// with an unknown outcome (a timeout) and succeed on the retry.
type Simulated struct {
	mu    sync.Mutex
	paid  map[string]Result
	flaky map[string]bool
}

var directory = []Biller{
	{"aais", "Addis Ababa International School", School, "Student ID"},
	{"bole-academy", "Bole Academy", School, "Student ID"},
	{"black-lion", "Black Lion Hospital", Medical, "Patient card number"},
	{"st-paul", "St. Paul's Hospital", Medical, "Patient card number"},
	{"eeu", "Ethiopian Electric Utility", Utilities, "Contract number"},
	{"aawsa", "Addis Ababa Water", Utilities, "Customer number"},
	{"ethio-telecom", "Ethio telecom airtime", Airtime, "Phone number"},
	{"shoa-voucher", "Shoa Supermarket gift voucher", Voucher, "Their phone number"},
}

var names = []string{"Abebe K.", "Tigist M.", "Yonas B.", "Selamawit G.", "Dawit A.", "Meron T."}

// Billers implements Adapter.
func (*Simulated) Billers(context.Context) ([]Biller, error) { return directory, nil }

func find(id string) (Biller, bool) {
	for _, b := range directory {
		if b.ID == id {
			return b, true
		}
	}
	return Biller{}, false
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Lookup implements Adapter.
func (*Simulated) Lookup(_ context.Context, billerID, reference string) (string, error) {
	if _, ok := find(billerID); !ok {
		return "", ErrNotFound
	}
	d := digits(reference)
	if len(d) < 6 {
		return "", ErrNotFound
	}
	sum := 0
	for _, r := range d {
		sum += int(r - '0')
	}
	return names[sum%len(names)], nil
}

// Pay implements Adapter.
func (s *Simulated) Pay(ctx context.Context, billerID, reference string, amountETB int64, key string) (Result, error) {
	b, ok := find(billerID)
	if !ok {
		return Result{}, ErrDeclined
	}
	if _, err := s.Lookup(ctx, billerID, reference); err != nil {
		return Result{}, ErrDeclined
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.paid[key]; ok {
		return r, nil
	}
	d := digits(reference)
	if strings.HasSuffix(d, "9999") {
		return Result{}, ErrDeclined
	}
	if strings.HasSuffix(d, "8888") {
		if s.flaky == nil {
			s.flaky = map[string]bool{}
		}
		if !s.flaky[key] {
			s.flaky[key] = true
			return Result{}, errors.New("biller: timed out")
		}
	}
	r := Result{TxnID: "sim-" + key[:min(8, len(key))]}
	if b.Category == Voucher {
		r.VoucherCode = voucherCode(key)
	}
	if s.paid == nil {
		s.paid = map[string]Result{}
	}
	s.paid[key] = r
	return r, nil
}

func voucherCode(key string) string {
	var hash uint64 = 0xcbf29ce484222325
	for i := 0; i < len(key); i++ {
		hash = (hash ^ uint64(key[i])) * 0x100000001b3
	}
	t := fmt.Sprintf("%08X", hash&0xffffffff)
	return "BL-" + t[:4] + "-" + t[4:]
}
