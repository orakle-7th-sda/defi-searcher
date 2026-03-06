// Package amm — raydium.go
// Parses Raydium CLMM v3 pool accounts and calculates the current price.
//
// Raydium CLMM uses the same sqrtPrice Q64.64 representation as Orca Whirlpool,
// but with a different account layout. The key field is sqrtPriceX64.
//
// IMPORTANT: Raydium CLMM v3 IDL must be consulted for exact offsets.
// The offsets below are approximate and based on public IDL analysis.
// Verify against https://github.com/raydium-io/raydium-clmm before production.
//
// For Raydium CPMM (constant-product), the formula is simpler:
//   price = reserveB / reserveA
package amm

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Raydium CLMM v3 account field offsets.
// Source: Raydium CLMM IDL v3
const (
	raydiumSqrtPriceOffset = 253 // u128 (16 bytes), Q64.64, little-endian
	raydiumLiquidityOffset = 269 // u128 (16 bytes)
	raydiumReserveAOffset  = 140 // u64 (8 bytes) — approximate, verify with IDL
	raydiumReserveBOffset  = 148 // u64 (8 bytes)

	raydiumMinSize = 400
)

// calcRaydiumCLMM parses a Raydium CLMM v3 pool account and returns the price.
func calcRaydiumCLMM(poolAddr string, data []byte, tokenA, tokenB string) (*PoolPrice, error) {
	if len(data) < raydiumMinSize {
		return nil, fmt.Errorf("raydium: account too small (%d bytes)", len(data))
	}

	// sqrtPrice stored as little-endian u128.
	sqrtPriceBytes := data[raydiumSqrtPriceOffset : raydiumSqrtPriceOffset+16]
	sqrtPriceBig := toLEBigInt(sqrtPriceBytes)

	price := SqrtPriceX64ToPrice(sqrtPriceBig)

	// Read reserves for TVL estimation.
	reserveA := readU64LE(data, raydiumReserveAOffset)
	reserveB := readU64LE(data, raydiumReserveBOffset)

	return &PoolPrice{
		PoolAddr:     poolAddr,
		PriceAInB:    price,
		TokenA:       tokenA,
		TokenB:       tokenB,
		TVLEstimateA: reserveA,
		TVLEstimateB: reserveB,
	}, nil
}

// RaydiumCPMMPrice computes the price for a constant-product AMM pool.
// Used for Raydium CPMM pools where price = reserveB / reserveA.
func RaydiumCPMMPrice(reserveA, reserveB uint64) decimal.Decimal {
	if reserveA == 0 {
		return decimal.Zero
	}
	return decimal.NewFromUint64(reserveB).Div(decimal.NewFromUint64(reserveA))
}
