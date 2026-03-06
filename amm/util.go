// Package amm — util.go
// Shared helper functions for AMM account parsing.
package amm

import "math/big"

// toLEBigInt converts a little-endian byte slice into a *big.Int.
// Used for reading u128 fixed-point values from Solana account data.
func toLEBigInt(b []byte) *big.Int {
	// Reverse bytes (little-endian → big-endian) then parse.
	rev := make([]byte, len(b))
	for i, v := range b {
		rev[len(b)-1-i] = v
	}
	return new(big.Int).SetBytes(rev)
}
