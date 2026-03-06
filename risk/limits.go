// Package risk implements position limits, circuit breakers, and black-swan
// detection for the defi-searcher.
//
// Risk layers:
//   1. limits.go — per-stable capital exposure limits
//   2. circuit_breaker.go — halt-on-repeated-failure logic
//   3. blackswan.go — extreme event detection (10%+ depeg, feed outage)
package risk

import (
	"sync"

	"github.com/shopspring/decimal"
)

// Limits enforces per-stablecoin and overall capital exposure limits.
type Limits struct {
	mu sync.Mutex

	// maxSingleTradeUSD caps any single trade.
	maxSingleTradeUSD decimal.Decimal
	// maxDailyLossUSD halts trading if exceeded.
	maxDailyLossUSD decimal.Decimal
	// stableExposure tracks current open exposure per stablecoin (USD).
	stableExposure map[string]decimal.Decimal
	// dailyLoss accumulates realised losses for the current trading day.
	dailyLoss decimal.Decimal
	// totalCapital is the total capital under management (used for grade limits).
	totalCapital decimal.Decimal
}

// NewLimits creates a Limits enforcer.
func NewLimits(maxSingleTradeUSD, maxDailyLossUSD, totalCapitalUSD float64) *Limits {
	return &Limits{
		maxSingleTradeUSD: decimal.NewFromFloat(maxSingleTradeUSD),
		maxDailyLossUSD:   decimal.NewFromFloat(maxDailyLossUSD),
		stableExposure:    make(map[string]decimal.Decimal),
		totalCapital:      decimal.NewFromFloat(totalCapitalUSD),
	}
}

// CheckTrade returns true if a trade of tradeUSD for the given stable is within limits.
// It does NOT update state — call AddExposure after a successful trade.
func (l *Limits) CheckTrade(stable string, tradeUSD decimal.Decimal) (bool, string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if tradeUSD.GreaterThan(l.maxSingleTradeUSD) {
		return false, "exceeds single trade limit"
	}

	// Check per-stable grade-based exposure limit (using simplified 20% per stable).
	// In production, use the Registry.MaxExposure method.
	current := l.stableExposure[stable]
	limit := l.totalCapital.Mul(decimal.NewFromFloat(0.20))
	if current.Add(tradeUSD).GreaterThan(limit) {
		return false, "exceeds per-stable exposure limit"
	}

	return true, ""
}

// AddExposure records that tradeUSD was deployed for the given stable.
func (l *Limits) AddExposure(stable string, tradeUSD decimal.Decimal) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stableExposure[stable] = l.stableExposure[stable].Add(tradeUSD)
}

// RemoveExposure records that tradeUSD was returned for the given stable.
func (l *Limits) RemoveExposure(stable string, tradeUSD decimal.Decimal) {
	l.mu.Lock()
	defer l.mu.Unlock()
	current := l.stableExposure[stable]
	l.stableExposure[stable] = current.Sub(tradeUSD)
	if l.stableExposure[stable].IsNegative() {
		l.stableExposure[stable] = decimal.Zero
	}
}

// RecordLoss adds lossUSD to the daily loss counter.
// Returns true if the daily loss limit is now exceeded.
func (l *Limits) RecordLoss(lossUSD decimal.Decimal) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dailyLoss = l.dailyLoss.Add(lossUSD)
	return l.dailyLoss.GreaterThan(l.maxDailyLossUSD)
}

// DailyLoss returns the total realised loss for the current day.
func (l *Limits) DailyLoss() decimal.Decimal {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dailyLoss
}

// ResetDailyLoss resets the daily loss counter (call at midnight UTC).
func (l *Limits) ResetDailyLoss() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dailyLoss = decimal.Zero
}
