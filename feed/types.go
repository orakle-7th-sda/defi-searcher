// Package feed provides real-time data feeds from Helius WebSocket,
// Pyth Hermes oracle API, and CEX (Binance/Coinbase) WebSocket streams.
// All data is passed downstream via typed Go channels.
package feed

import (
	"time"

	"github.com/shopspring/decimal"
)

// DEXType identifies the AMM protocol of a pool.
type DEXType int

const (
	DEXRaydiumCLMM DEXType = iota
	DEXOrcaWhirlpool
	DEXMeteoraDLMM
)

// String returns a human-readable DEX name for logging.
func (d DEXType) String() string {
	switch d {
	case DEXRaydiumCLMM:
		return "raydium_clmm"
	case DEXOrcaWhirlpool:
		return "orca_whirlpool"
	case DEXMeteoraDLMM:
		return "meteora_dlmm"
	default:
		return "unknown"
	}
}

// PoolUpdate carries raw account data received from Helius WebSocket for a
// single pool account. The raw bytes must be parsed by the amm package.
type PoolUpdate struct {
	// Pool is the on-chain account address of the pool.
	Pool string
	// DEX identifies the AMM type so the correct parser is selected.
	DEX DEXType
	// RawData is the base64-decoded account data as received from the RPC.
	RawData []byte
	// ReceivedAt is recorded immediately on arrival for latency tracking.
	ReceivedAt time.Time
}

// OraclePrice holds a single price snapshot from Pyth Hermes.
type OraclePrice struct {
	// Asset is the human-readable symbol, e.g. "USDC".
	Asset string
	// Price is the mid-price in USD.
	Price decimal.Decimal
	// Confidence is the ±confidence interval. Use to filter noisy feeds.
	Confidence decimal.Decimal
	// PublishTime is the Unix timestamp when Pyth published this price.
	PublishTime time.Time
}

// CEXPrice holds a best-bid / best-ask snapshot from a centralised exchange.
type CEXPrice struct {
	// Exchange is "binance" or "coinbase".
	Exchange string
	// Symbol is the trading pair, e.g. "USDTUSDC".
	Symbol string
	// BestBid is the highest buy order price.
	BestBid decimal.Decimal
	// BestAsk is the lowest sell order price.
	BestAsk decimal.Decimal
	// Mid is (BestBid + BestAsk) / 2 — used as reference price.
	Mid decimal.Decimal
	// UpdatedAt is when this snapshot was received.
	UpdatedAt time.Time
}

// PoolConfig holds static metadata for a pool we wish to monitor.
type PoolConfig struct {
	// Address is the on-chain pool account address.
	Address string
	// DEX identifies the AMM type.
	DEX DEXType
	// TokenA is the mint address of token A.
	TokenA string
	// TokenB is the mint address of token B.
	TokenB string
	// Label is a human-readable name for logging (e.g. "USDC/USDT Orca").
	Label string
}
