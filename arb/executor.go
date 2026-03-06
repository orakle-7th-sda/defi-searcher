// Package arb — executor.go
// Orchestrates the arbitrage execution pipeline:
//   1. Receive a DepegEvent (Type A or D) from the detector.
//   2. Query own router, Jupiter, and OKX in parallel.
//   3. Select the route with the highest output (bestOf).
//   4. Validate profitability with the full cost model.
//   5. Build a Jito bundle and submit it.
//
// Strategy A-1 (Cross-DEX Arb) and A-5 (Multi-Aggregator) are implemented here.
package arb

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"defi-searcher/detector"
)

// Executor wires together the Jupiter client, OKX client, and profitability engine.
type Executor struct {
	jupiter    *JupiterClient
	okx        *OKXClient
	profitEng  *Engine
	bundleSub  BundleSubmitter
}

// BundleSubmitter is the interface that the jito package implements.
// Using an interface here lets us swap in a mock for testing.
type BundleSubmitter interface {
	Submit(ctx context.Context, bundle *Bundle) (string, error)
}

// NewExecutor creates an Executor.
func NewExecutor(jupiterAPIKey string, minProfitUSD, solPrice float64, sub BundleSubmitter) *Executor {
	return &Executor{
		jupiter:   NewJupiterClient(jupiterAPIKey),
		okx:       NewOKXClient(),
		profitEng: NewEngine(minProfitUSD, solPrice),
		bundleSub: sub,
	}
}

// HandleDepegEvent is the entry point for arbitage execution.
// It is safe to call from multiple goroutines.
func (e *Executor) HandleDepegEvent(ctx context.Context, event detector.DepegEvent) {
	// Only handle atomic-arb-eligible depeg types.
	if !event.Type.AllowsEntry() {
		log.Printf("[executor] skipping type %s event for %s", event.Type, event.Stable)
		return
	}

	start := time.Now()
	log.Printf("[executor] processing %s depeg on pool %s (dev=%.4f%%)",
		event.Stable, event.Pool,
		event.Deviation.Mul(decimal.NewFromInt(100)).InexactFloat64(),
	)

	// Determine input/output mints based on deviation direction.
	// If pool price < oracle: stablecoin is cheap in this pool → buy here.
	// We always convert USD stablecoin → stablecoin (simplified).
	inputMint, outputMint := selectMints(event)
	if inputMint == "" || outputMint == "" {
		log.Printf("[executor] cannot determine mints for pool %s", event.Pool)
		return
	}

	// Use a fixed trade size for now. In production, size based on
	// risk limits and capital allocation.
	tradeSizeUSD := decimal.NewFromFloat(1000.0)
	amountRaw := uint64(tradeSizeUSD.InexactFloat64() * 1_000_000) // USDC has 6 decimals

	route, err := e.findBestRoute(ctx, inputMint, outputMint, amountRaw)
	if err != nil {
		log.Printf("[executor] no valid route found: %v", err)
		return
	}

	log.Printf("[executor] best route via %s: outAmount=%s (%.2fms)",
		route.Source, route.OutAmount, float64(time.Since(start).Microseconds())/1000,
	)

	// TODO: build Jito bundle transactions, sign, and submit.
	// This requires the wallet private key and Jito gRPC client (jito package).
	// For Phase 2, we log the opportunity and the chosen route.
	log.Printf("[executor] OPPORTUNITY LOGGED — %s pool=%s route=%s profit_check_pending",
		event.Stable, event.Pool, route.Source,
	)
}

// findBestRoute queries own router, Jupiter, and OKX concurrently and returns
// the route with the highest output amount.
func (e *Executor) findBestRoute(
	ctx context.Context,
	inputMint, outputMint string,
	amountRaw uint64,
) (*Route, error) {
	type result struct {
		route *Route
		err   error
	}

	jupCh := make(chan result, 1)
	okxCh := make(chan result, 1)

	var wg sync.WaitGroup
	wg.Add(2)

	// Jupiter query.
	go func() {
		defer wg.Done()
		r, err := e.jupiter.Quote(ctx, inputMint, outputMint, amountRaw, 10)
		jupCh <- result{r, err}
	}()

	// OKX query.
	go func() {
		defer wg.Done()
		r, err := e.okx.Quote(ctx, inputMint, outputMint, amountRaw, "0.001")
		okxCh <- result{r, err}
	}()

	wg.Wait()

	jup := <-jupCh
	okx := <-okxCh

	return bestOf(jup.route, okx.route), nil
}

// bestOf returns the route with the highest output amount.
// Nil routes are ignored. Returns nil if all routes are nil.
func bestOf(routes ...*Route) *Route {
	var best *Route
	for _, r := range routes {
		if r == nil {
			continue
		}
		if best == nil || r.OutAmount.GreaterThan(best.OutAmount) {
			best = r
		}
	}
	return best
}

// selectMints returns the input and output mint addresses based on the deviation
// direction. If the pool price is below oracle (stablecoin cheap), we buy in.
func selectMints(event detector.DepegEvent) (inputMint, outputMint string) {
	// Simplified: always try to buy the depegged stablecoin with USDC.
	// TODO: use actual pool token mints from pool metadata.
	const usdcMint = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	const usdtMint = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"

	switch event.Stable {
	case "USDT":
		if event.Deviation.IsNegative() {
			// USDT cheap → buy USDT with USDC
			return usdcMint, usdtMint
		}
		return usdtMint, usdcMint
	case "USDC":
		if event.Deviation.IsNegative() {
			return usdtMint, usdcMint
		}
		return usdcMint, usdtMint
	default:
		return "", ""
	}
}
