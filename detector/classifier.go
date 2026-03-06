// Package detector — classifier.go
// Classifies a depeg event into one of four types:
//
//	Type A: AMM pool imbalance — only a specific pool is affected.
//	         Oracle and other DEX pools are at $1.00. Safe to arb.
//	Type B: External shock fear depeg — chain-wide price drop, collateral OK.
//	         Wait for confirmation before entering a position.
//	Type C: Structural collapse — do not enter. Death spiral or fraud.
//	Type D: Temporary liquidity drain — single pool, TVL dropped sharply.
//	         Small cross-DEX arb only (high slippage risk).
//
// The classification logic follows the decision tree in defi_searcher_strategy.md §3.
package detector

import (
	"time"

	"github.com/shopspring/decimal"
)

// DepegType enumerates the root-cause classification of a depeg event.
type DepegType int

const (
	TypeUnknown DepegType = iota
	TypeA                 // Pool imbalance — local, harmless
	TypeB                 // Fear depeg — chain-wide, collateral intact
	TypeC                 // Structural collapse — entry forbidden
	TypeD                 // Liquidity drain — pool TVL collapsed
)

// String returns the label of a DepegType for logging.
func (t DepegType) String() string {
	switch t {
	case TypeA:
		return "A_pool_imbalance"
	case TypeB:
		return "B_fear_depeg"
	case TypeC:
		return "C_structural_collapse"
	case TypeD:
		return "D_liquidity_drain"
	default:
		return "unknown"
	}
}

// AllowsEntry returns true if the type permits automated trading.
func (t DepegType) AllowsEntry() bool {
	return t == TypeA || t == TypeD
}

// PoolPriceSnapshot is a lightweight price record for a single pool.
type PoolPriceSnapshot struct {
	Pool      string
	Price     decimal.Decimal
	TVLTokenA uint64
	TVLTokenB uint64
}

// DropRecord tracks the price at a recent point in time for speed calculation.
type DropRecord struct {
	Price     decimal.Decimal
	RecordedAt time.Time
}

// Classifier classifies depeg events using a multi-factor decision tree.
type Classifier struct {
	registry *Registry
	// recentPrices holds a short history for each stablecoin/pool to detect
	// drop speed. Key: "<stable>:<pool>".
	recentPrices map[string]DropRecord
}

// NewClassifier creates a Classifier with the default stablecoin registry.
func NewClassifier(registry *Registry) *Classifier {
	return &Classifier{
		registry:     registry,
		recentPrices: make(map[string]DropRecord),
	}
}

// Classify determines the depeg type for a given event.
//
// Parameters:
//   - stable: stablecoin symbol (e.g. "USDC")
//   - triggerPool: the pool where the deviation was first detected
//   - triggerPrice: the current price in that pool
//   - oraclePrice: Pyth oracle reference price
//   - allPools: all monitored pools for this stable (to check cross-pool spread)
func (c *Classifier) Classify(
	stable string,
	triggerPool string,
	triggerPrice decimal.Decimal,
	oraclePrice decimal.Decimal,
	allPools []PoolPriceSnapshot,
) DepegType {
	// Step 1: Pre-filter — Grade X stablecoins are always Type C.
	if c.registry.Grade(stable) == GradeX {
		return TypeC
	}

	// Check how many other pools also show a significant deviation.
	otherPoolsDown := c.countAffectedPools(stable, allPools, oraclePrice)
	chainWide := otherPoolsDown >= 2 // 2+ pools affected → chain-wide signal

	if !chainWide {
		// Only the trigger pool is affected.
		// Distinguish between imbalance (Type A) and liquidity drain (Type D).
		triggerSnap := findPool(allPools, triggerPool)
		if triggerSnap != nil && c.tvlCollapsed(triggerSnap) {
			return TypeD
		}
		return TypeA
	}

	// Chain-wide depeg — check for collapse indicators.
	dropSpeed := c.calcDropSpeedPerMinute(stable, triggerPool, triggerPrice)

	// Drop speed > 1%/min is a strong structural collapse signal.
	if dropSpeed > 1.0 {
		return TypeC
	}

	// High-grade stablecoins (S/A) with moderate drop → likely Type B.
	grade := c.registry.Grade(stable)
	if grade == GradeC {
		// Grade C stablecoins with chain-wide drop: treat conservatively as C.
		return TypeC
	}

	return TypeB
}

// countAffectedPools returns the number of pools (excluding the trigger) where
// the price deviates from oracle by more than 0.2%.
func (c *Classifier) countAffectedPools(
	stable string,
	pools []PoolPriceSnapshot,
	oraclePrice decimal.Decimal,
) int {
	threshold := decimal.NewFromFloat(0.002) // 0.2%
	count := 0
	for _, p := range pools {
		if oraclePrice.IsZero() {
			continue
		}
		dev := p.Price.Sub(oraclePrice).Div(oraclePrice).Abs()
		if dev.GreaterThan(threshold) {
			count++
		}
	}
	return count
}

// tvlCollapsed returns true if a pool's TVL dropped to a very low level,
// indicating liquidity drain rather than a price imbalance.
func (c *Classifier) tvlCollapsed(snap *PoolPriceSnapshot) bool {
	// Use token A reserves as a proxy for TVL.
	// Below $50,000 equivalent (rough estimate at 1:1 with decimals ignored here).
	const minTVLRaw = 50_000_000_000 // 50,000 USDC in 6-decimal raw units
	return snap.TVLTokenA < minTVLRaw && snap.TVLTokenB < minTVLRaw
}

// calcDropSpeedPerMinute returns the price drop rate in %/minute for a pool.
// It stores a snapshot on first call and computes speed on subsequent calls.
func (c *Classifier) calcDropSpeedPerMinute(stable, pool string, currentPrice decimal.Decimal) float64 {
	key := stable + ":" + pool
	now := time.Now()

	prev, ok := c.recentPrices[key]
	c.recentPrices[key] = DropRecord{Price: currentPrice, RecordedAt: now}

	if !ok {
		return 0 // first observation
	}

	elapsed := now.Sub(prev.RecordedAt).Minutes()
	if elapsed < 0.1 {
		return 0 // too short to measure
	}

	drop, _ := prev.Price.Sub(currentPrice).Div(prev.Price).Float64()
	if drop < 0 {
		drop = 0 // only measure downward movement
	}
	return (drop * 100) / elapsed // %/minute
}

// findPool returns the PoolPriceSnapshot matching the given address, or nil.
func findPool(pools []PoolPriceSnapshot, addr string) *PoolPriceSnapshot {
	for i := range pools {
		if pools[i].Pool == addr {
			return &pools[i]
		}
	}
	return nil
}
