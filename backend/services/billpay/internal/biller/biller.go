// Package biller is the port to the organisations a sender can pay
// (schools, hospitals, utilities, telecom, vouchers), and a simulated
// implementation used until a real aggregator contract exists (#85, #92).
package biller

import (
	"context"
	"errors"
)

// Category of a biller.
type Category string

// The categories.
const (
	School    Category = "SCHOOL"
	Medical   Category = "MEDICAL"
	Utilities Category = "UTILITIES"
	Airtime   Category = "AIRTIME"
	Voucher   Category = "VOUCHER"
)

// Biller is something that can be paid.
type Biller struct {
	ID, Name       string
	Category       Category
	ReferenceLabel string
}

// Errors the adapter returns. Anything else is treated as "unknown outcome":
// the payment is retried with the same key and never refunded blindly.
var (
	// ErrNotFound: the biller has no account for the reference.
	ErrNotFound = errors.New("biller: reference not found")
	// ErrDeclined: the biller refused the payment, finally.
	ErrDeclined = errors.New("biller: declined")
)

// Result of a paid bill.
type Result struct {
	TxnID       string
	VoucherCode string
}

// Adapter is the BillerAdapter.
type Adapter interface {
	Billers(ctx context.Context) ([]Biller, error)
	// Lookup returns the name the biller has on file for the reference.
	Lookup(ctx context.Context, billerID, reference string) (string, error)
	// Pay must be idempotent on key: paying twice with one key pays once.
	Pay(ctx context.Context, billerID, reference string, amountETB int64, key string) (Result, error)
}
