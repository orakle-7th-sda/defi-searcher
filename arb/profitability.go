// Package arb — profitability.go
// Implements the full cost model for cross-DEX arbitrage.
// A trade is executed only when net profit > MinProfitUSD after ALL costs.
//
// Cost components:
//   - Swap fee DEX A (pool-specific basis points)
//   - Swap fee DEX B
//   - Slippage estimate (proportional to trade size / liquidity)
//   - Jito bundle tip (dynamic, based on expected profit)
//   - Solana network fee (~0.000005 SOL × 2 transactions)
//   - Price impact (how much the trade moves the price against us)
package arb

import (
	"github.com/shopspring/decimal"
)

// CostModel holds all cost components for a two-leg arbitrage trade.
type CostModel struct {
	SwapFeeA    decimal.Decimal // DEX A pool fee (e.g. 0.01% of trade size)
	SwapFeeB    decimal.Decimal // DEX B pool fee
	SlippageA   decimal.Decimal // estimated slippage on DEX A
	SlippageB   decimal.Decimal // estimated slippage on DEX B
	JitoTip     decimal.Decimal // Jito bundle tip in USD
	NetworkFee  decimal.Decimal // Solana base fee for 2 transactions (USD)
	PriceImpact decimal.Decimal // adverse price impact from trade size
}

// Total sums all cost components.
func (c CostModel) Total() decimal.Decimal {
	return c.SwapFeeA.
		Add(c.SwapFeeB).
		Add(c.SlippageA).
		Add(c.SlippageB).
		Add(c.JitoTip).
		Add(c.NetworkFee).
		Add(c.PriceImpact)
}

// TradeResult holds the output of the profitability calculation.
type TradeResult struct {
	GrossProfit  decimal.Decimal
	Cost         CostModel
	NetProfit    decimal.Decimal
	ShouldExecute bool
}

// Engine calculates trade profitability using the full cost model.
type Engine struct {
	// MinProfitUSD is the minimum net profit threshold (default $0.50).
	MinProfitUSD decimal.Decimal
	// SOLPriceUSD is the current SOL price for converting lamports → USD.
	SOLPriceUSD decimal.Decimal
	// TipRatio is the fraction of expected profit offered as Jito tip (0–1).
	TipRatio decimal.Decimal
}

// NewEngine creates a ProfitabilityEngine with the given thresholds.
func NewEngine(minProfitUSD, solPriceUSD float64) *Engine {
	return &Engine{
		MinProfitUSD: decimal.NewFromFloat(minProfitUSD),
		SOLPriceUSD:  decimal.NewFromFloat(solPriceUSD),
		TipRatio:     decimal.NewFromFloat(0.35), // start at 35%
	}
}

// Calculate computes gross profit, all costs, and net profit for a trade.
//
// Parameters:
//   - tradeSize: amount of capital in USD deployed for the trade
//   - deviation: fractional price gap between pools (e.g. 0.005 = 0.5%)
//   - feeBpsA, feeBpsB: pool swap fees in basis points
//   - liquidityA, liquidityB: pool TVL in raw token units (same denomination)
func (e *Engine) Calculate(
	tradeSize decimal.Decimal,
	deviation decimal.Decimal,
	feeBpsA, feeBpsB uint64,
	liquidityA, liquidityB uint64,
) TradeResult {
	gross := tradeSize.Mul(deviation.Abs())

	// Swap fees: feeBps / 10000 * tradeSize
	feeA := tradeSize.Mul(decimal.NewFromInt(int64(feeBpsA))).Div(decimal.NewFromInt(10000))
	feeB := tradeSize.Mul(decimal.NewFromInt(int64(feeBpsB))).Div(decimal.NewFromInt(10000))

	// Slippage: simplified model — tradeSize^2 / (2 * liquidity * price).
	// For stablecoin pairs at ~$1, denominator ≈ 2 * liquidityUSD.
	slippageA := e.estimateSlippage(tradeSize, liquidityA)
	slippageB := e.estimateSlippage(tradeSize, liquidityB)

	// Jito tip: fraction of gross profit.
	tip := gross.Mul(e.TipRatio)

	// Network fee: ~0.000005 SOL × 2 transactions.
	// 10,000 lamports × SOL price.
	lamports := decimal.NewFromInt(10_000)
	networkFee := lamports.Div(decimal.NewFromInt(1_000_000_000)).Mul(e.SOLPriceUSD)

	// Price impact: simplified constant 0.05% of trade size (placeholder).
	// In production, compute from pool depth and CLMM tick ranges.
	priceImpact := tradeSize.Mul(decimal.NewFromFloat(0.0005))

	cost := CostModel{
		SwapFeeA:    feeA,
		SwapFeeB:    feeB,
		SlippageA:   slippageA,
		SlippageB:   slippageB,
		JitoTip:     tip,
		NetworkFee:  networkFee,
		PriceImpact: priceImpact,
	}

	net := gross.Sub(cost.Total())

	return TradeResult{
		GrossProfit:   gross,
		Cost:          cost,
		NetProfit:     net,
		ShouldExecute: net.GreaterThan(e.MinProfitUSD),
	}
}

// UpdateTipRatio adjusts the Jito tip ratio based on recent bundle outcomes.
// successRate is the fraction of recent bundles that were included (0–1).
func (e *Engine) UpdateTipRatio(successRate float64) {
	adj := decimal.NewFromFloat(0.05)
	if successRate > 0.70 {
		// High success rate — we can lower the tip to save profit.
		e.TipRatio = e.TipRatio.Sub(adj)
		if e.TipRatio.LessThan(decimal.NewFromFloat(0.15)) {
			e.TipRatio = decimal.NewFromFloat(0.15) // floor
		}
	} else if successRate < 0.40 {
		// Low success rate — increase tip to compete.
		e.TipRatio = e.TipRatio.Add(adj)
		if e.TipRatio.GreaterThan(decimal.NewFromFloat(0.60)) {
			e.TipRatio = decimal.NewFromFloat(0.60) // ceiling
		}
	}
}

// estimateSlippage returns an approximate slippage cost for a trade.
// Uses a linear approximation: slippage ≈ tradeSize / (2 * liquidityUSD).
// liquidityRaw is the pool's token A reserve in raw units (6 decimals for USDC).
func (e *Engine) estimateSlippage(tradeSize decimal.Decimal, liquidityRaw uint64) decimal.Decimal {
	if liquidityRaw == 0 {
		return tradeSize.Mul(decimal.NewFromFloat(0.01)) // 1% fallback for empty pool
	}
	// Convert raw 6-decimal USDC units to USD.
	liquidityUSD := decimal.NewFromUint64(liquidityRaw).Div(decimal.NewFromInt(1_000_000))
	if liquidityUSD.IsZero() {
		return decimal.Zero
	}
	// slippage = tradeSize^2 / (2 * liquidityUSD)
	return tradeSize.Mul(tradeSize).Div(decimal.NewFromInt(2).Mul(liquidityUSD))
}
