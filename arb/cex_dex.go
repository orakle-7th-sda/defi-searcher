// Package arb — cex_dex.go
// CEX-DEX Arbitrage (Strategy A-7).
//
// Compares real-time CEX (Binance / Coinbase) stablecoin prices against
// Solana DEX prices. When the spread exceeds 0.3% (covering fees), an
// opportunity is identified.
//
// Execution model (Phase 2 initial — safety first):
//   1. Submit Jito bundle on Solana DEX.
//   2. After confirmation, submit the opposite leg on CEX.
//   This sequential approach eliminates leg risk at the cost of latency.
//
// Capital management:
//   DEX and CEX balances are tracked separately. Periodic rebalancing
//   is required after several trades to restore parity.
package arb

import (
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"defi-searcher/feed"
)

// CEXDEXOpportunity describes a profitable price gap between a CEX and DEX.
type CEXDEXOpportunity struct {
	Stable    string
	DEXPrice  decimal.Decimal
	CEXPrice  decimal.Decimal
	Deviation decimal.Decimal // (CEXPrice - DEXPrice) / CEXPrice
	TradeSize decimal.Decimal
	NetProfit decimal.Decimal
}

// BalanceTracker tracks capital split between DEX and CEX for each stablecoin.
type BalanceTracker struct {
	mu  sync.Mutex
	dex map[string]decimal.Decimal // symbol → DEX balance (USD)
	cex map[string]decimal.Decimal // symbol → CEX balance (USD)
}

// NewBalanceTracker creates a zero-balance tracker.
func NewBalanceTracker() *BalanceTracker {
	return &BalanceTracker{
		dex: make(map[string]decimal.Decimal),
		cex: make(map[string]decimal.Decimal),
	}
}

// DEXBalance returns the current DEX balance for a symbol.
func (b *BalanceTracker) DEXBalance(symbol string) decimal.Decimal {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dex[symbol]
}

// CEXBalance returns the current CEX balance for a symbol.
func (b *BalanceTracker) CEXBalance(symbol string) decimal.Decimal {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cex[symbol]
}

// NeedsRebalance returns true if the DEX/CEX ratio for a symbol is more than
// threshold away from 50/50 (e.g. threshold=0.3 means >30% imbalance).
func (b *BalanceTracker) NeedsRebalance(symbol string, threshold float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	dex := b.dex[symbol]
	cex := b.cex[symbol]
	total := dex.Add(cex)
	if total.IsZero() {
		return false
	}

	dexRatio, _ := dex.Div(total).Float64()
	return dexRatio < (0.5-threshold) || dexRatio > (0.5+threshold)
}

// CEXDEXArb detects and logs CEX-DEX arbitrage opportunities.
type CEXDEXArb struct {
	profitEng       *Engine
	balances        *BalanceTracker
	maxTradeUSD     decimal.Decimal
	minDeviationPct decimal.Decimal // minimum spread to consider (0.003 = 0.3%)
	tradeEnabled    bool            // false = monitor only, do not execute

	// latestDEXPrices holds the most recent DEX price per stablecoin.
	mu           sync.Mutex
	dexPrices    map[string]decimal.Decimal
	cexPrices    map[string]feed.CEXPrice
}

// NewCEXDEXArb creates a CEXDEXArb engine.
func NewCEXDEXArb(eng *Engine, maxTradeUSD float64, tradeEnabled bool) *CEXDEXArb {
	return &CEXDEXArb{
		profitEng:       eng,
		balances:        NewBalanceTracker(),
		maxTradeUSD:     decimal.NewFromFloat(maxTradeUSD),
		minDeviationPct: decimal.NewFromFloat(0.003),
		tradeEnabled:    tradeEnabled,
		dexPrices:       make(map[string]decimal.Decimal),
		cexPrices:       make(map[string]feed.CEXPrice),
	}
}

// UpdateDEXPrice records the latest DEX price for a stablecoin.
// Called whenever the detector or pool calculator produces a new price.
func (a *CEXDEXArb) UpdateDEXPrice(symbol string, price decimal.Decimal) {
	a.mu.Lock()
	a.dexPrices[symbol] = price
	a.mu.Unlock()
	a.scan(symbol)
}

// UpdateCEXPrice records the latest CEX price for a stablecoin.
// Called whenever the CEX feed produces a new price.
func (a *CEXDEXArb) UpdateCEXPrice(cp feed.CEXPrice, symbol string) {
	a.mu.Lock()
	a.cexPrices[symbol] = cp
	a.mu.Unlock()
	a.scan(symbol)
}

// scan checks for a CEX-DEX opportunity for the given symbol after a price update.
func (a *CEXDEXArb) scan(symbol string) {
	a.mu.Lock()
	dexPrice, hasDEX := a.dexPrices[symbol]
	cexCP, hasCEX := a.cexPrices[symbol]
	a.mu.Unlock()

	if !hasDEX || !hasCEX {
		return
	}

	cexPrice := cexCP.Mid
	if cexPrice.IsZero() {
		return
	}

	deviation := cexPrice.Sub(dexPrice).Div(cexPrice)

	if deviation.Abs().LessThan(a.minDeviationPct) {
		return // spread too small to cover costs
	}

	opp := CEXDEXOpportunity{
		Stable:    symbol,
		DEXPrice:  dexPrice,
		CEXPrice:  cexPrice,
		Deviation: deviation,
		TradeSize: a.maxTradeUSD,
	}

	log.Printf("[cex_dex] OPPORTUNITY %s: DEX=%.6f CEX=%.6f spread=%.4f%% enabled=%v",
		symbol,
		dexPrice.InexactFloat64(),
		cexPrice.InexactFloat64(),
		deviation.Mul(decimal.NewFromInt(100)).InexactFloat64(),
		a.tradeEnabled,
	)

	if !a.tradeEnabled {
		// Monitor-only mode: log and track data for future calibration.
		_ = opp
		return
	}

	// TODO: execute sequential leg strategy when CEX_TRADE_ENABLED=true.
	// Leg 1: submit Jito bundle on Solana DEX.
	// Leg 2: after DEX confirmation, execute CEX order via REST API.
	log.Printf("[cex_dex] EXECUTION SKIPPED — not yet implemented (safe mode)")
	_ = time.Now() // placeholder to avoid import removal
}
