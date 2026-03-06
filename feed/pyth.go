// Package feed — pyth.go
// Fetches real-time stablecoin prices from the Pyth Hermes REST/SSE API.
//
// Pyth uses a Pull model on Solana (push oracle was retired June 2024).
// We poll the Hermes REST endpoint every ~400ms (Pythnet consensus interval)
// rather than holding an SSE connection, to keep the implementation simple.
//
// Hermes endpoint: https://hermes.pyth.network
// Docs: https://hermes.pyth.network/docs/
package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const hermesBaseURL = "https://hermes.pyth.network/v2/updates/price/latest"

// PythFeed holds a mapping of asset symbol → Pyth feed ID, and pushes
// OraclePrice updates to the Out channel.
type PythFeed struct {
	// feeds maps human-readable symbol (e.g. "USDC") to Pyth hex feed ID.
	feeds map[string]string
	// pollInterval controls how often Hermes is queried.
	pollInterval time.Duration
	Out          chan OraclePrice
}

// NewPythFeed creates a PythFeed. feeds is a map of symbol → feedID (hex).
func NewPythFeed(feeds map[string]string, pollInterval time.Duration) *PythFeed {
	return &PythFeed{
		feeds:        feeds,
		pollInterval: pollInterval,
		Out:          make(chan OraclePrice, 50),
	}
}

// Run polls Pyth Hermes in a loop until ctx is cancelled.
// Call it via go p.Run(ctx).
func (p *PythFeed) Run(ctx context.Context) {
	client := &http.Client{Timeout: 5 * time.Second}
	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[pyth] stopped")
			return
		case <-ticker.C:
			p.fetchAll(ctx, client)
		}
	}
}

// fetchAll queries Hermes for all configured feed IDs in a single request.
func (p *PythFeed) fetchAll(ctx context.Context, client *http.Client) {
	// Build the query string: ids[]=<id>&ids[]=<id>...
	var ids []string
	symbolByID := make(map[string]string)
	for symbol, id := range p.feeds {
		// Strip leading "0x" for the query parameter.
		cleanID := strings.TrimPrefix(id, "0x")
		ids = append(ids, "ids[]="+cleanID)
		symbolByID[cleanID] = symbol
	}
	url := hermesBaseURL + "?" + strings.Join(ids, "&")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("[pyth] build request error: %v", err)
		return
	}

	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[pyth] HTTP error: %v", err)
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		log.Printf("[pyth] status %d: %s", resp.StatusCode, body)
		return
	}

	// Hermes v2 response:
	// {"parsed":[{"id":"...","price":{"price":"100000000","conf":"50000","expo":-8,"publish_time":...}}]}
	var result struct {
		Parsed []struct {
			ID    string `json:"id"`
			Price struct {
				Price       string `json:"price"`
				Conf        string `json:"conf"`
				Expo        int    `json:"expo"`
				PublishTime int64  `json:"publish_time"`
			} `json:"price"`
		} `json:"parsed"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		log.Printf("[pyth] unmarshal error: %v body=%s", err, body)
		return
	}

	now := time.Now()
	for _, item := range result.Parsed {
		symbol, ok := symbolByID[item.ID]
		if !ok {
			continue
		}

		var rawPrice, rawConf int64
		fmt.Sscanf(item.Price.Price, "%d", &rawPrice)
		fmt.Sscanf(item.Price.Conf, "%d", &rawConf)
		mult := math.Pow10(item.Price.Expo) // typically -8 → 1e-8

		price := decimal.NewFromFloat(float64(rawPrice) * mult)
		conf := decimal.NewFromFloat(float64(rawConf) * mult)

		op := OraclePrice{
			Asset:       symbol,
			Price:       price,
			Confidence:  conf,
			PublishTime: time.Unix(item.Price.PublishTime, 0),
		}

		select {
		case p.Out <- op:
		default:
			// Non-blocking: if the consumer is slow, skip this tick.
			_ = now
		}
	}
}
