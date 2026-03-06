// Package arb — okx.go
// OKX DEX Aggregator API client for fetching swap quotes (Strategy A-5).
//
// Endpoint: GET https://www.okx.com/api/v5/dex/aggregator/quote
// Chain ID for Solana: 501
//
// OKX is used as a secondary quote source alongside Jupiter.
// Latency: 100–300ms. Only used if OKX finds a better route than own + Jupiter.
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

const okxQuoteURL = "https://www.okx.com/api/v5/dex/aggregator/quote"

// OKXClient queries the OKX DEX Aggregator API for swap quotes.
type OKXClient struct {
	httpClient *http.Client
}

// NewOKXClient creates an OKXClient.
func NewOKXClient() *OKXClient {
	return &OKXClient{
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// Quote fetches the best swap route from OKX DEX Aggregator.
//
// Parameters:
//   - inputMint, outputMint: Solana token mint addresses
//   - amountRaw: input amount in the token's smallest unit (string)
//   - slippagePct: allowed slippage as a decimal fraction string (e.g. "0.005")
func (o *OKXClient) Quote(
	ctx context.Context,
	inputMint, outputMint string,
	amountRaw uint64,
	slippagePct string,
) (*Route, error) {
	url := fmt.Sprintf(
		"%s?chainId=501&fromTokenAddress=%s&toTokenAddress=%s&amount=%d&slippage=%s",
		okxQuoteURL, inputMint, outputMint, amountRaw, slippagePct,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("okx quote request: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("okx status %d: %s", resp.StatusCode, raw)
	}

	// OKX response: {"code":"0","data":[{"toTokenAmount":"...","priceImpactPercentage":"..."}]}
	var result struct {
		Code string `json:"code"`
		Data []struct {
			ToTokenAmount       string `json:"toTokenAmount"`
			PriceImpactPercentage string `json:"priceImpactPercentage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("okx unmarshal: %w", err)
	}
	if result.Code != "0" || len(result.Data) == 0 {
		return nil, fmt.Errorf("okx: no quote data (code=%s)", result.Code)
	}

	outAmt, err := decimal.NewFromString(result.Data[0].ToTokenAmount)
	if err != nil {
		return nil, fmt.Errorf("okx invalid toTokenAmount: %w", err)
	}

	impactPct, _ := decimal.NewFromString(result.Data[0].PriceImpactPercentage)

	return &Route{
		Source:         "okx",
		OutAmount:      outAmt,
		PriceImpactPct: impactPct,
		RawQuote:       raw,
	}, nil
}
