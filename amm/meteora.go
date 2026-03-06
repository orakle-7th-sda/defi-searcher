// Package amm — meteora.go
// Parses Meteora DLMM (Dynamic Liquidity Market Maker) pool accounts and
// calculates the current price from the active bin.
//
// DLMM pricing model:
//   Each bin has a discrete price: price(binId) = (1 + binStep/10000)^(binId - baseBinId)
//   The active bin's price is the current market price of the pool.
//
// Key account fields:
//   - activeBinId: the currently active bin (i32)
//   - binStep: price gap between adjacent bins in basis points (u16)
//
// IMPORTANT: These offsets are for the Meteora DLMM program as of early 2026.
// Cross-reference with the Meteora IDL before production deployment.
package amm

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"
)

// Meteora DLMM account field offsets.
// Source: https://github.com/meteora-ag/dlmm-sdk
const (
	meteoraActiveBinIDOffset = 72  // i32 (4 bytes), little-endian
	meteoraBinStepOffset     = 76  // u16 (2 bytes), little-endian
	meteoraBaseBinIDOffset   = 78  // i32 (4 bytes) — base/initial bin ID
	meteoraReserveXOffset    = 82  // u64 (8 bytes) — token X reserve
	meteoraReserveYOffset    = 90  // u64 (8 bytes) — token Y reserve

	meteoraMinSize = 200
)

// calcMeteoraDLMM parses a Meteora DLMM pool account and returns the price.
func calcMeteoraDLMM(poolAddr string, data []byte, tokenA, tokenB string) (*PoolPrice, error) {
	if len(data) < meteoraMinSize {
		return nil, fmt.Errorf("meteora: account too small (%d bytes)", len(data))
	}

	activeBinID := readI32LE(data, meteoraActiveBinIDOffset)
	binStep := readU16LE(data, meteoraBinStepOffset)
	baseBinID := readI32LE(data, meteoraBaseBinIDOffset)

	// Price = (1 + binStep/10000)^(activeBinId - baseBinId)
	// This gives the price of token X in terms of token Y.
	exponent := float64(activeBinID - baseBinID)
	base := 1.0 + float64(binStep)/10000.0
	priceF := math.Pow(base, exponent)
	price := decimal.NewFromFloat(priceF)

	// Read reserves for TVL estimation.
	reserveX := readU64LE(data, meteoraReserveXOffset)
	reserveY := readU64LE(data, meteoraReserveYOffset)

	return &PoolPrice{
		PoolAddr:     poolAddr,
		PriceAInB:    price,
		TokenA:       tokenA,
		TokenB:       tokenB,
		TVLEstimateA: reserveX,
		TVLEstimateB: reserveY,
	}, nil
}

// readU64LE reads a little-endian uint64 from data at offset.
func readU64LE(data []byte, offset int) uint64 {
	_ = data[offset+7] // bounds check
	return uint64(data[offset]) |
		uint64(data[offset+1])<<8 |
		uint64(data[offset+2])<<16 |
		uint64(data[offset+3])<<24 |
		uint64(data[offset+4])<<32 |
		uint64(data[offset+5])<<40 |
		uint64(data[offset+6])<<48 |
		uint64(data[offset+7])<<56
}
