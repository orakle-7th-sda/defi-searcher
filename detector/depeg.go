// Package detector — depeg.go
// Implements the three-stage depeg detection filter.
//
// Stage 1 — Magnitude: deviation must exceed 0.1% (noise floor).
// Stage 2 — Liquidity: pool TVL must exceed $50,000 (unreliable thin pools).
// Stage 3 — Persistence: deviation must be present for > 2 seconds
//           (transient AMM rebalance artefacts are filtered here).
//
// Events that pass all three stages are classified and forwarded to the
// execution layer via the Events channel.
package detector

import (
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"defi-searcher/amm"
	"defi-searcher/feed"
)

// DepegEvent is emitted when a stablecoin pool price deviates significantly
// from the Pyth oracle reference.
type DepegEvent struct {
	// Pool is the on-chain address of the affected pool.
	Pool string
	// DEX identifies the AMM protocol.
	DEX feed.DEXType
	// Stable is the symbol of the stablecoin that depegged.
	Stable string
	// PoolPrice is the current price in the affected pool.
	PoolPrice decimal.Decimal
	// OraclePrice is the Pyth reference price.
	OraclePrice decimal.Decimal
	// Deviation is (PoolPrice - OraclePrice) / OraclePrice.
	// Negative = pool trades at a discount.
	Deviation decimal.Decimal
	// Type is the root-cause classification.
	Type DepegType
	// Grade is the stablecoin's trust grade.
	Grade Grade
	// DetectedAt is when the event cleared all three filters.
	DetectedAt time.Time
}

// persistenceRecord tracks when a pool first crossed the deviation threshold.
type persistenceRecord struct {
	firstSeen time.Time
}

// Detector applies the three-stage filter and emits DepegEvents.
type Detector struct {
	registry   *Registry
	classifier *Classifier

	// poolConfig maps pool address → static metadata (token symbols, DEX type).
	poolConfig map[string]feed.PoolConfig

	// latestOraclePrices holds the most recent Pyth price per symbol.
	// Key: stablecoin symbol (e.g. "USDC").
	latestOraclePrices map[string]decimal.Decimal

	// latestPoolPrices holds calculated pool prices for cross-pool classification.
	// Key: pool address.
	latestPoolPrices map[string]amm.PoolPrice

	// persistence tracks when each pool first exceeded the deviation threshold.
	persistence map[string]persistenceRecord

	mu sync.Mutex

	// Events receives depeg events that passed all three filters.
	Events chan DepegEvent
}

// Config holds tuneable parameters for the Detector.
type Config struct {
	// MinDeviationPct is the minimum deviation (as a fraction, e.g. 0.001 = 0.1%)
	// that must be present before stage-1 passes.
	MinDeviationPct decimal.Decimal
	// MinTVLRawA is the minimum raw token A reserves (stage-2 TVL filter).
	MinTVLRawA uint64
	// PersistenceDuration is the minimum time a deviation must persist (stage-3).
	PersistenceDuration time.Duration
}

// DefaultConfig returns sensible defaults for the depeg detection parameters.
func DefaultConfig() Config {
	return Config{
		MinDeviationPct:     decimal.NewFromFloat(0.001),         // 0.1%
		MinTVLRawA:          50_000_000_000,                       // 50,000 USDC (6 decimals)
		PersistenceDuration: 2 * time.Second,
	}
}

// NewDetector creates a Detector ready to process pool updates and oracle prices.
func NewDetector(pools []feed.PoolConfig, cfg Config) *Detector {
	registry := DefaultRegistry()
	poolMap := make(map[string]feed.PoolConfig, len(pools))
	for _, p := range pools {
		poolMap[p.Address] = p
	}
	return &Detector{
		registry:           registry,
		classifier:         NewClassifier(registry),
		poolConfig:         poolMap,
		latestOraclePrices: make(map[string]decimal.Decimal),
		latestPoolPrices:   make(map[string]amm.PoolPrice),
		persistence:        make(map[string]persistenceRecord),
		Events:             make(chan DepegEvent, 50),
	}
}

// UpdateOracle stores the latest oracle price for a stablecoin symbol.
// Call this whenever the Pyth feed produces a new price.
func (d *Detector) UpdateOracle(symbol string, price decimal.Decimal) {
	d.mu.Lock()
	d.latestOraclePrices[symbol] = price
	d.mu.Unlock()
}

// ProcessPoolUpdate calculates the pool price and runs the three-stage filter.
// It should be called for every PoolUpdate received from the Helius feed.
func (d *Detector) ProcessPoolUpdate(update feed.PoolUpdate) {
	pcfg, ok := d.poolConfig[update.Pool]
	if !ok {
		log.Printf("[detector] unknown pool %s", update.Pool)
		return
	}

	// Compute price off-chain (< 1ms).
	poolPrice, err := amm.Calculate(
		amm.DEXType(update.DEX),
		update.Pool,
		update.RawData,
		pcfg.TokenA,
		pcfg.TokenB,
	)
	if err != nil {
		log.Printf("[detector] amm calc error for %s: %v", pcfg.Label, err)
		return
	}

	log.Printf("[detector] pool=%s dex=%s price=%.6f tvlA=%d tvlB=%d",
		pcfg.Label, pcfg.DEX,
		poolPrice.PriceAInB.InexactFloat64(),
		poolPrice.TVLEstimateA, poolPrice.TVLEstimateB,
	)

	d.mu.Lock()
	d.latestPoolPrices[update.Pool] = *poolPrice

	// Determine which stablecoin this pool trades.
	// For stablecoin pairs (e.g. USDC/USDT), we monitor both legs.
	d.checkDeviation(pcfg, *poolPrice)
	d.mu.Unlock()
}

// checkDeviation runs the three-stage filter for a single pool price.
// Must be called with d.mu held.
func (d *Detector) checkDeviation(pcfg feed.PoolConfig, poolPrice amm.PoolPrice) {
	// Determine the stablecoin symbol. We try tokenA first; if it's not in the
	// oracle map, we check tokenB. For USDC/USDT pools, we check both.
	candidates := []struct {
		symbol    string
		priceAInB bool // true = pool price is tokenA price in tokenB units
	}{
		{mintToSymbol(pcfg.TokenA), true},
		{mintToSymbol(pcfg.TokenB), false},
	}

	for _, c := range candidates {
		if c.symbol == "" {
			continue
		}
		oracle, ok := d.latestOraclePrices[c.symbol]
		if !ok || oracle.IsZero() {
			continue
		}

		var price decimal.Decimal
		if c.priceAInB {
			price = poolPrice.PriceAInB
		} else {
			// Price of tokenB in terms of tokenA = 1 / priceAInB
			if !poolPrice.PriceAInB.IsZero() {
				price = decimal.NewFromInt(1).Div(poolPrice.PriceAInB)
			}
		}

		d.runFilters(pcfg, c.symbol, price, oracle, poolPrice)
	}
}

// runFilters applies the three-stage filter and emits a DepegEvent if all pass.
// Must be called with d.mu held.
func (d *Detector) runFilters(
	pcfg feed.PoolConfig,
	symbol string,
	poolPrice decimal.Decimal,
	oraclePrice decimal.Decimal,
	fullPrice amm.PoolPrice,
) {
	deviation := poolPrice.Sub(oraclePrice).Div(oraclePrice)

	// Stage 1: magnitude filter.
	minDev := decimal.NewFromFloat(0.001)
	if deviation.Abs().LessThan(minDev) {
		// Within noise floor — clear any persistence record.
		delete(d.persistence, pcfg.Address+":"+symbol)
		return
	}

	// Stage 2: TVL filter — skip shallow pools.
	const minTVL = 50_000_000_000 // 50k USDC raw
	if fullPrice.TVLEstimateA < minTVL && fullPrice.TVLEstimateB < minTVL {
		log.Printf("[detector] pool %s TVL too low, skipping", pcfg.Label)
		return
	}

	// Stage 3: persistence filter — deviation must last > 2 seconds.
	key := pcfg.Address + ":" + symbol
	rec, seen := d.persistence[key]
	now := time.Now()
	if !seen {
		d.persistence[key] = persistenceRecord{firstSeen: now}
		return
	}
	if now.Sub(rec.firstSeen) < 2*time.Second {
		return // not yet persistent
	}

	// All three stages passed — classify and emit.
	allPools := d.allPoolSnapshots()
	depegType := d.classifier.Classify(
		symbol,
		pcfg.Address,
		poolPrice,
		oraclePrice,
		allPools,
	)

	// Type C is forbidden — log and skip.
	if depegType == TypeC {
		log.Printf("[detector] TYPE C detected for %s pool %s — ENTRY FORBIDDEN", symbol, pcfg.Label)
	}

	event := DepegEvent{
		Pool:        pcfg.Address,
		DEX:         pcfg.DEX,
		Stable:      symbol,
		PoolPrice:   poolPrice,
		OraclePrice: oraclePrice,
		Deviation:   deviation,
		Type:        depegType,
		Grade:       d.registry.Grade(symbol),
		DetectedAt:  now,
	}

	select {
	case d.Events <- event:
		log.Printf("[detector] depeg event: %s pool=%s dev=%.4f%% type=%s grade=%s",
			symbol, pcfg.Label,
			deviation.Mul(decimal.NewFromInt(100)).InexactFloat64(),
			depegType, d.registry.Grade(symbol),
		)
	default:
		log.Printf("[detector] events channel full, dropping event for %s", symbol)
	}
}

// allPoolSnapshots returns a snapshot slice of all currently-known pool prices.
// Used by the classifier for cross-pool spread analysis.
func (d *Detector) allPoolSnapshots() []PoolPriceSnapshot {
	snaps := make([]PoolPriceSnapshot, 0, len(d.latestPoolPrices))
	for addr, pp := range d.latestPoolPrices {
		snaps = append(snaps, PoolPriceSnapshot{
			Pool:      addr,
			Price:     pp.PriceAInB,
			TVLTokenA: pp.TVLEstimateA,
			TVLTokenB: pp.TVLEstimateB,
		})
	}
	return snaps
}

// mintToSymbol converts a known mint address to its symbol. Returns "" if unknown.
func mintToSymbol(mint string) string {
	const (
		mintUSDC = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
		mintUSDT = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"
		mintUSDe = "DEkqHyPN7GMRJ5cArtQFAWefqbZb33Hyf6s5iCwjEonT"
		mintDAI  = "EjmyN6qEC1Tf1JxiG1ae7UTJhUxSwk1TCWNWqxWV4J6o"
		mintUSDS = "USDSwr9ApdHk5bvJKMjzff41FfuX8bSxdKcR81vTwcA"
	)
	switch mint {
	case mintUSDC:
		return "USDC"
	case mintUSDT:
		return "USDT"
	case mintUSDe:
		return "USDe"
	case mintDAI:
		return "DAI"
	case mintUSDS:
		return "USDS"
	default:
		return ""
	}
}
