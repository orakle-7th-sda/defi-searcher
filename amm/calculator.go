// Package amm provides off-chain price calculation for Solana AMM pools.
// Prices are computed from raw account data without any RPC calls,
// keeping the hot path to < 1ms.
//
// Each DEX has its own parser (raydium.go, orca.go, meteora.go).
// This file defines the shared interface and dispatcher.
package amm

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// PoolPrice holds the calculated price for a pool at a given moment.
type PoolPrice struct {
	// PoolAddr is the on-chain address of the pool.
	PoolAddr string
	// PriceAInB is the price of token A denominated in token B.
	// For stablecoin pairs (e.g. USDC/USDT), this is close to 1.0.
	PriceAInB decimal.Decimal
	// TokenA and TokenB are the mint addresses.
	TokenA string
	TokenB string
	// TVLEstimateA is the token A reserves (used for TVL filtering).
	TVLEstimateA uint64
	// TVLEstimateB is the token B reserves.
	TVLEstimateB uint64
}

// DEXType mirrors feed.DEXType to avoid a circular import.
type DEXType int

const (
	DEXRaydiumCLMM  DEXType = 0
	DEXOrcaWhirlpool DEXType = 1
	DEXMeteoraDLMM  DEXType = 2
)

// Calculator computes pool prices from raw account bytes.
// Select the correct implementation based on the DEX type.
func Calculate(dex DEXType, poolAddr string, rawData []byte, tokenA, tokenB string) (*PoolPrice, error) {
	switch dex {
	case DEXOrcaWhirlpool:
		return calcOrcaWhirlpool(poolAddr, rawData, tokenA, tokenB)
	case DEXMeteoraDLMM:
		return calcMeteoraDLMM(poolAddr, rawData, tokenA, tokenB)
	case DEXRaydiumCLMM:
		return calcRaydiumCLMM(poolAddr, rawData, tokenA, tokenB)
	default:
		return nil, fmt.Errorf("unknown DEX type %d", dex)
	}
}
