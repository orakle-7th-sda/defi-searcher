// Package jito — tip.go
// Dynamic Jito tip calculation with feedback-loop adjustment.
//
// Strategy:
//   - Initial tip ratio: 35% of expected gross profit.
//   - If bundle success rate > 70%: lower ratio by 5% (save profit).
//   - If bundle success rate < 40%: raise ratio by 5% (compete harder).
//   - Hard floor: 15%. Hard ceiling: 60%.
//   - Absolute minimum: 1,000 lamports (Jito's minimum accepted tip).
package jito

import (
	"sync"

	"github.com/shopspring/decimal"
)

// TipCalculator computes the Jito bundle tip and adjusts based on outcomes.
type TipCalculator struct {
	mu          sync.Mutex
	tipRatio    decimal.Decimal // fraction of gross profit offered as tip
	minLamports uint64          // absolute minimum tip (lamports)

	// Rolling success rate tracking.
	totalBundles   int
	successBundles int
}

// NewTipCalculator creates a TipCalculator with default parameters.
func NewTipCalculator(minLamports uint64) *TipCalculator {
	return &TipCalculator{
		tipRatio:    decimal.NewFromFloat(0.35),
		minLamports: minLamports,
	}
}

// Calculate returns the tip in lamports for the given expected profit (USD).
// solPriceUSD is used to convert the USD tip to lamports.
func (t *TipCalculator) Calculate(expectedProfitUSD, solPriceUSD decimal.Decimal) uint64 {
	t.mu.Lock()
	ratio := t.tipRatio
	t.mu.Unlock()

	tipUSD := expectedProfitUSD.Mul(ratio)
	if tipUSD.IsNegative() || tipUSD.IsZero() {
		return t.minLamports
	}

	// Convert USD → SOL → lamports.
	if solPriceUSD.IsZero() {
		return t.minLamports
	}
	tipSOL := tipUSD.Div(solPriceUSD)
	tipLamports := tipSOL.Mul(decimal.NewFromInt(1_000_000_000))
	lamports := uint64(tipLamports.IntPart())

	if lamports < t.minLamports {
		return t.minLamports
	}
	return lamports
}

// RecordOutcome records whether a bundle was included (success=true) or dropped.
// After every 20 bundles, the tip ratio is adjusted based on the success rate.
func (t *TipCalculator) RecordOutcome(success bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.totalBundles++
	if success {
		t.successBundles++
	}

	// Adjust every 20 bundles.
	if t.totalBundles%20 != 0 {
		return
	}

	rate := float64(t.successBundles) / float64(t.totalBundles)
	adj := decimal.NewFromFloat(0.05)

	switch {
	case rate > 0.70:
		t.tipRatio = t.tipRatio.Sub(adj)
		if t.tipRatio.LessThan(decimal.NewFromFloat(0.15)) {
			t.tipRatio = decimal.NewFromFloat(0.15)
		}
	case rate < 0.40:
		t.tipRatio = t.tipRatio.Add(adj)
		if t.tipRatio.GreaterThan(decimal.NewFromFloat(0.60)) {
			t.tipRatio = decimal.NewFromFloat(0.60)
		}
	}

	// Reset rolling window to avoid stale data.
	t.totalBundles = 0
	t.successBundles = 0
}

// Ratio returns the current tip ratio (for logging).
func (t *TipCalculator) Ratio() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, _ := t.tipRatio.Float64()
	return f
}
