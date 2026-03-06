// Package jito handles submission of transaction bundles to the Jito block engine.
//
// A Jito bundle is a group of up to 5 signed transactions that execute atomically
// in a single slot. If any transaction fails, the entire bundle is discarded.
//
// Submission endpoint: POST https://mainnet.block-engine.jito.wtf/api/v1/bundles
// Protocol: JSON-RPC over HTTPS (no gRPC required for basic submission).
//
// Bundle tip: the first (or last) transaction in the bundle must transfer SOL
// to one of the 8 official Jito tip accounts. The tip incentivises Jito validators
// to include the bundle in the next slot.
package jito

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"defi-searcher/arb"
)

// Client submits bundles to the Jito block engine.
type Client struct {
	endpointURL string
	httpClient  *http.Client
}

// NewClient creates a Jito bundle client.
// endpointURL is the block engine HTTP endpoint (e.g. mainnet or regional).
func NewClient(endpointURL string) *Client {
	return &Client{
		endpointURL: endpointURL,
		httpClient:  &http.Client{Timeout: 10 * time.Second},
	}
}

// bundleRequest is the JSON-RPC payload for sending a bundle.
type bundleRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      int           `json:"id"`
	Method  string        `json:"method"`
	Params  []interface{} `json:"params"`
}

// bundleResponse is the JSON-RPC response from the block engine.
type bundleResponse struct {
	Result string `json:"result"` // bundle UUID on success
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Submit sends a bundle to the Jito block engine and returns the bundle UUID.
// The UUID can be used to poll for bundle inclusion status.
//
// Error handling by failure reason:
//   - "bundle_dropped": tip too low vs competitors → caller should increase tip and retry once
//   - "simulation_failed": transaction logic error → do not retry, investigate
//   - network/timeout: transient → caller may retry with fresh blockhash
func (c *Client) Submit(ctx context.Context, bundle *arb.Bundle) (string, error) {
	payload := bundleRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "sendBundle",
		Params:  []interface{}{bundle.Transactions},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal bundle: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpointURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("http post: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("jito status %d: %s", resp.StatusCode, raw)
	}

	var result bundleResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("unmarshal response: %w", err)
	}
	if result.Error != nil {
		return "", fmt.Errorf("jito error %d: %s", result.Error.Code, result.Error.Message)
	}

	log.Printf("[jito] bundle submitted: uuid=%s txCount=%d tip=%d lamports",
		result.Result, len(bundle.Transactions), bundle.TipLamports)

	return result.Result, nil
}
