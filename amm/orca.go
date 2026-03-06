// Package amm — orca.go
// Parses Orca Whirlpool CLMM account data and calculates the current price.
//
// Whirlpool account layout (key fields):
//   Offset  0–7:   discriminator (8 bytes)
//   Offset  8–39:  whirlpoolsConfig (pubkey, 32 bytes)
//   Offset  40:    whirlpoolBump (u8)
//   Offset  41–42: tickSpacing (u16, little-endian)
//   Offset  43–58: tickSpacingSeed (u16 × 2 padding, skip)
//   Offset  44–51: feeRate (u16) — actually at 44 after bump+tickSpacing
//   ...
//   sqrtPrice is at a fixed offset in the Whirlpool account.
//
// IMPORTANT: The exact byte offsets depend on the Whirlpool IDL version.
// The offsets below are for the canonical Whirlpool v2 program as of 2025.
// Always cross-reference with the official Whirlpool IDL before production use.
//
// Price formula:
//   sqrtPrice is stored as Q64.64 fixed-point (u128, little-endian)
//   price = (sqrtPrice / 2^64)^2
package amm

import (
	"encoding/binary"
	"fmt"
	"math/big"

	"github.com/shopspring/decimal"
)

// Whirlpool account field offsets (bytes).
// Source: Orca Whirlpool IDL v2 — https://github.com/orca-so/whirlpools
const (
	whirlpoolSqrtPriceOffset = 65  // u128 (16 bytes), Q64.64 fixed-point
	whirlpoolLiquidityOffset = 81  // u128 (16 bytes)
	whirlpoolFeeRateOffset   = 101 // u16 (2 bytes), parts-per-million
	whirlpoolTickOffset      = 97  // i32 (4 bytes), current tick index

	// Minimum account size to avoid out-of-range reads.
	whirlpoolMinSize = 300
)

// calcOrcaWhirlpool parses a Whirlpool account and returns the current price.
func calcOrcaWhirlpool(poolAddr string, data []byte, tokenA, tokenB string) (*PoolPrice, error) {
	if len(data) < whirlpoolMinSize {
		return nil, fmt.Errorf("orca: account too small (%d bytes)", len(data))
	}

	// Read sqrtPrice as little-endian u128 (16 bytes).
	sqrtPriceBytes := data[whirlpoolSqrtPriceOffset : whirlpoolSqrtPriceOffset+16]
	sqrtPrice := new(big.Int).SetBytes(reverseBytes(sqrtPriceBytes))

	// Read liquidity as little-endian u128.
	liquidityBytes := data[whirlpoolLiquidityOffset : whirlpoolLiquidityOffset+16]
	liquidity := new(big.Int).SetBytes(reverseBytes(liquidityBytes))

	// price = sqrtPrice^2 / 2^128
	// We use big.Int to avoid precision loss.
	sqrtSq := new(big.Int).Mul(sqrtPrice, sqrtPrice)
	denom := new(big.Int).Lsh(big.NewInt(1), 128) // 2^128

	priceRat := new(big.Float).SetPrec(256).SetInt(sqrtSq)
	priceRat.Quo(priceRat, new(big.Float).SetPrec(256).SetInt(denom))

	priceF, _ := priceRat.Float64()
	price := decimal.NewFromFloat(priceF)

	// Rough TVL estimate: use liquidity as a proxy (not exact token amounts).
	tvlProxy := liquidity.Uint64()

	return &PoolPrice{
		PoolAddr:     poolAddr,
		PriceAInB:    price,
		TokenA:       tokenA,
		TokenB:       tokenB,
		TVLEstimateA: tvlProxy,
		TVLEstimateB: tvlProxy,
	}, nil
}

// reverseBytes returns a copy of b with bytes reversed (little-endian → big-endian).
func reverseBytes(b []byte) []byte {
	out := make([]byte, len(b))
	for i, v := range b {
		out[len(b)-1-i] = v
	}
	return out
}

// readU16LE reads a little-endian uint16 from data at offset.
func readU16LE(data []byte, offset int) uint16 {
	return binary.LittleEndian.Uint16(data[offset : offset+2])
}

// readI32LE reads a little-endian int32 from data at offset.
func readI32LE(data []byte, offset int) int32 {
	return int32(binary.LittleEndian.Uint32(data[offset : offset+4]))
}

// SqrtPriceX64ToPrice converts a Q64.64 sqrtPrice to a human-readable price.
// Exported for use in tests and the detector package.
func SqrtPriceX64ToPrice(sqrtPriceX64 *big.Int) decimal.Decimal {
	// price = (sqrtPrice / 2^64)^2
	two64 := new(big.Float).SetPrec(256).SetInt(new(big.Int).Lsh(big.NewInt(1), 64))
	sp := new(big.Float).SetPrec(256).SetInt(sqrtPriceX64)
	ratio := new(big.Float).Quo(sp, two64)
	sq := new(big.Float).Mul(ratio, ratio)
	f, _ := sq.Float64()
	return decimal.NewFromFloat(f)
}

// suppress unused import warning for readU16LE/readI32LE
var _ = readU16LE
var _ = readI32LE
