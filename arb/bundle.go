// Package arb — bundle.go
// Defines the Bundle type used by the arb package.
// The actual Jito submission is handled by the jito package; this file
// provides the data structure that links the two packages.
package arb

// Bundle holds base64-encoded signed transactions to be submitted as a Jito bundle.
// All transactions execute atomically — if any fails, all are rolled back.
type Bundle struct {
	// Transactions holds signed, base64-encoded transactions in execution order.
	// Maximum 5 per Jito bundle.
	Transactions []string
	// TipLamports is the tip paid to the Jito validator.
	TipLamports uint64
	// TipAccount is the selected Jito tip account address.
	TipAccount string
}

// NewBundle creates an empty Bundle.
func NewBundle(tipLamports uint64, tipAccount string) *Bundle {
	return &Bundle{
		Transactions: make([]string, 0, 5),
		TipLamports:  tipLamports,
		TipAccount:   tipAccount,
	}
}

// AddTx appends a signed transaction to the bundle.
func (b *Bundle) AddTx(encodedTx string) {
	b.Transactions = append(b.Transactions, encodedTx)
}
