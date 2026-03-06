// Package arb — jupiter.go
// Jupiter Swap API v1 client for fetching optimal DEX swap quotes.
//
// Endpoint: https://api.jup.ag/swap/v1/quote
// Note: quote-api.jup.ag/v6 is deprecated since October 2025.
// All requests require the x-api-key header.
//
// The quote is used as a cross-check against our own on-chain calculation.
// If Jupiter finds a better route, we use their instruction set instead.
package arb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

const jupiterQuoteURL = "https://api.jup.ag/swap/v1/quote"

// JupiterQuote holds the relevant fields from a Jupiter /quote response.
type JupiterQuote struct {
	// InAmount is the input token amount (raw, as string).
	InAmount string `json:"inAmount"`
	// OutAmount is the expected output token amount (raw, as string).
	OutAmount string `json:"outAmount"`
	// PriceImpactPct is the estimated price impact as a percentage string.
	PriceImpactPct string `json:"priceImpactPct"`
	// RoutePlan lists the pools Jupiter will route through.
	RoutePlan []RoutePlanItem `json:"routePlan"`
}

// RoutePlanItem describes one hop in the Jupiter route.
type RoutePlanItem struct {
	SwapInfo struct {
		AmmKey   string `json:"ammKey"`
		Label    string `json:"label"`
		InputMint  string `json:"inputMint"`
		OutputMint string `json:"outputMint"`
		InAmount   string `json:"inAmount"`
		OutAmount  string `json:"outAmount"`
		FeeAmount  string `json:"feeAmount"`
		FeeMint    string `json:"feeMint"`
	} `json:"swapInfo"`
	Percent int `json:"percent"`
}

// Route is the normalised output from any quote source (Jupiter, OKX, or own).
type Route struct {
	// Source identifies where this route came from: "own", "jupiter", or "okx".
	Source string
	// OutAmount is the expected output in raw token units.
	OutAmount decimal.Decimal
	// PriceImpactPct is the price impact expressed as a fraction (0.001 = 0.1%).
	PriceImpactPct decimal.Decimal
	// RawQuote holds the original response for building swap instructions.
	RawQuote []byte
}

// JupiterClient queries the Jupiter Swap API for optimal swap routes.
type JupiterClient struct {
	apiKey     string
	httpClient *http.Client
}

// NewJupiterClient creates a JupiterClient. apiKey is the portal.jup.ag API key.
func NewJupiterClient(apiKey string) *JupiterClient {
	return &JupiterClient{
		apiKey: apiKey,
		httpClient: &http.Client{Timeout: 3 * time.Second},
	}
}

// Quote fetches the best swap route from Jupiter for the given pair.
//
// Parameters:
//   - inputMint, outputMint: Solana token mint addresses
//   - amountRaw: input amount in the token's smallest unit
//   - slippageBps: allowed slippage in basis points (e.g. 10 = 0.1%)
func (j *JupiterClient) Quote(
	ctx context.Context,
	inputMint, outputMint string,
	amountRaw uint64,
	slippageBps int,
) (*Route, error) {
	url := fmt.Sprintf(
		"%s?inputMint=%s&outputMint=%s&amount=%d&slippageBps=%d",
		jupiterQuoteURL, inputMint, outputMint, amountRaw, slippageBps,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if j.apiKey != "" {
		req.Header.Set("x-api-key", j.apiKey)
	}

	resp, err := j.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jupiter quote request: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jupiter status %d: %s", resp.StatusCode, raw)
	}

	var q JupiterQuote
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("jupiter unmarshal: %w", err)
	}

	outAmt, err := decimal.NewFromString(q.OutAmount)
	if err != nil {
		return nil, fmt.Errorf("jupiter invalid outAmount: %w", err)
	}

	impactPct, _ := decimal.NewFromString(q.PriceImpactPct)

	return &Route{
		Source:         "jupiter",
		OutAmount:      outAmt,
		PriceImpactPct: impactPct,
		RawQuote:       raw,
	}, nil
}
