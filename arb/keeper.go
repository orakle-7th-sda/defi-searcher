// Package arb — keeper.go
// Jupiter Limit Order Keeper — Intent Solver (Strategy A-6).
//
// Keeper role:
//   1. Scan for open Jupiter Limit Orders on-chain.
//   2. Check if the current market price satisfies the order's expected output.
//   3. If profitable (keeper fee > execution cost), fill the order atomically.
//
// Jupiter Limit Order program ID: jupoNjAxXgZ4rjzxzPMP4oxduvQsQtZzyknqvzYNrNu
//
// Orders are discovered via Helius WebSocket subscription to the program
// account changes (preferred, low latency) or RPC getProgramAccounts polling.
package arb

import (
	"context"
	"log"
	"time"

	"github.com/shopspring/decimal"
)

// LimitOrder represents an open Jupiter Limit Order account.
type LimitOrder struct {
	// Address is the on-chain account address of the order.
	Address string
	// InputMint is the token the maker is selling.
	InputMint string
	// OutputMint is the token the maker wants to receive.
	OutputMint string
	// InputAmount is the total input tokens locked in the order (raw units).
	InputAmount uint64
	// ExpectedOutput is the minimum output the maker will accept (raw units).
	ExpectedOutput uint64
	// Maker is the wallet address of the order creator.
	Maker string
	// CreatedAt is when the order was placed.
	CreatedAt time.Time
}

// Keeper scans and fills Jupiter Limit Orders when profitable.
type Keeper struct {
	jupiter    *JupiterClient
	bundleSub  BundleSubmitter
	// minKeeperFeeUSD is the minimum USD profit from a fill to execute.
	minKeeperFeeUSD decimal.Decimal
}

// NewKeeper creates a Keeper.
func NewKeeper(jupiter *JupiterClient, sub BundleSubmitter, minFeeUSD float64) *Keeper {
	return &Keeper{
		jupiter:         jupiter,
		bundleSub:       sub,
		minKeeperFeeUSD: decimal.NewFromFloat(minFeeUSD),
	}
}

// ScanAndFill checks a list of open orders against current market prices
// and fills any that are profitable.
//
// marketPrices maps stablecoin symbol → current USD price.
func (k *Keeper) ScanAndFill(
	ctx context.Context,
	orders []LimitOrder,
	marketPrices map[string]decimal.Decimal,
) {
	for _, order := range orders {
		k.tryFill(ctx, order, marketPrices)
	}
}

// tryFill evaluates a single order and fills it if conditions are met.
func (k *Keeper) tryFill(
	ctx context.Context,
	order LimitOrder,
	marketPrices map[string]decimal.Decimal,
) {
	// Fetch current market quote for the order's pair.
	route, err := k.jupiter.Quote(ctx, order.InputMint, order.OutputMint, order.InputAmount, 20)
	if err != nil {
		log.Printf("[keeper] quote error for order %s: %v", order.Address, err)
		return
	}

	// Check if current market output meets the maker's expected output.
	currentOut := route.OutAmount
	expectedOut := decimal.NewFromUint64(order.ExpectedOutput)

	if currentOut.LessThan(expectedOut) {
		// Market cannot satisfy the order yet.
		return
	}

	// Keeper fee = surplus above the maker's minimum requirement.
	keeperFee := currentOut.Sub(expectedOut)

	// Convert to USD (simplified: assume both tokens are stablecoins ≈ $1).
	keeperFeeUSD := keeperFee.Div(decimal.NewFromInt(1_000_000)) // 6-decimal normalisation

	if keeperFeeUSD.LessThan(k.minKeeperFeeUSD) {
		log.Printf("[keeper] order %s: fee $%.4f below threshold, skipping",
			order.Address, keeperFeeUSD.InexactFloat64())
		return
	}

	log.Printf("[keeper] FILL OPPORTUNITY: order=%s keeperFee=$%.4f",
		order.Address, keeperFeeUSD.InexactFloat64())

	// TODO: build fillOrder transaction + Jito bundle submission.
	// The fillOrder instruction ABI must be sourced from the Jupiter Limit Order IDL.
	// For now, log the opportunity.
}
