// Package feed — cex.go
// Connects to Binance and Coinbase WebSocket streams to receive real-time
// stablecoin prices. These prices are used for:
//   - A-7: CEX-DEX Arbitrage opportunity detection
//   - F-1: Funding rate monitoring (future phase)
//
// Binance: wss://stream.binance.com:9443/ws — bookTicker stream
// Coinbase: wss://advanced-trade-ws.coinbase.com — ticker channel
package feed

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shopspring/decimal"
)

// BinanceClient subscribes to Binance bookTicker streams and forwards CEXPrice
// updates to the Out channel.
type BinanceClient struct {
	// symbols is a list of Binance trading pairs in lowercase, e.g. ["usdcusdt"].
	symbols []string
	Out     chan CEXPrice
}

// NewBinanceClient creates a BinanceClient for the given trading pairs.
func NewBinanceClient(symbols []string) *BinanceClient {
	return &BinanceClient{
		symbols: symbols,
		Out:     make(chan CEXPrice, 50),
	}
}

// Run starts the Binance WebSocket loop. It reconnects on disconnect.
func (b *BinanceClient) Run(ctx context.Context) {
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := b.connect(ctx); err != nil {
			log.Printf("[binance] error: %v — retrying in %s", err, backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (b *BinanceClient) connect(ctx context.Context) error {
	// Build combined stream URL: /stream?streams=sym1@bookTicker/sym2@bookTicker
	streams := make([]string, len(b.symbols))
	for i, s := range b.symbols {
		streams[i] = strings.ToLower(s) + "@bookTicker"
	}
	url := "wss://stream.binance.com:9443/stream?streams=" + strings.Join(streams, "/")

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, url, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	log.Println("[binance] connected")

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}

		// Combined stream envelope: {"stream":"...","data":{...}}
		var envelope struct {
			Stream string          `json:"stream"`
			Data   json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			continue
		}

		// bookTicker data: {"s":"USDCUSDT","b":"1.00000","B":"<qty>","a":"1.00010","A":"<qty>"}
		// bookTicker data contains mixed types (u is number, b/a are strings).
		// Use RawMessage map to distinguish lowercase "b"/"a" (prices) from "B"/"A" (qty).
		var tickerRaw map[string]json.RawMessage
		if err := json.Unmarshal(envelope.Data, &tickerRaw); err != nil {
			continue
		}
		var sym, bidStr, askStr string
		if v, ok := tickerRaw["s"]; ok {
			_ = json.Unmarshal(v, &sym)
		}
		if v, ok := tickerRaw["b"]; ok {
			_ = json.Unmarshal(v, &bidStr)
		}
		if v, ok := tickerRaw["a"]; ok {
			_ = json.Unmarshal(v, &askStr)
		}
		if sym == "" || bidStr == "" || askStr == "" {
			continue
		}

		bid, err1 := decimal.NewFromString(bidStr)
		ask, err2 := decimal.NewFromString(askStr)
		if err1 != nil || err2 != nil {
			continue
		}
		mid := bid.Add(ask).Div(decimal.NewFromInt(2))

		cp := CEXPrice{
			Exchange:  "binance",
			Symbol:    sym,
			BestBid:   bid,
			BestAsk:   ask,
			Mid:       mid,
			UpdatedAt: time.Now(),
		}
		log.Printf("[binance] %s bid=%.6f ask=%.6f mid=%.6f",
			sym, bid.InexactFloat64(), ask.InexactFloat64(), mid.InexactFloat64())
		select {
		case b.Out <- cp:
		default:
		}
	}
}

// CoinbaseClient subscribes to Coinbase Advanced Trade WebSocket ticker channel.
type CoinbaseClient struct {
	// productIDs are Coinbase product IDs, e.g. ["USDT-USDC"].
	productIDs []string
	Out        chan CEXPrice
}

// NewCoinbaseClient creates a CoinbaseClient for the given product IDs.
func NewCoinbaseClient(productIDs []string) *CoinbaseClient {
	return &CoinbaseClient{
		productIDs: productIDs,
		Out:        make(chan CEXPrice, 50),
	}
}

// Run starts the Coinbase WebSocket loop. It reconnects on disconnect.
func (c *CoinbaseClient) Run(ctx context.Context) {
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := c.connect(ctx); err != nil {
			log.Printf("[coinbase] error: %v — retrying in %s", err, backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (c *CoinbaseClient) connect(ctx context.Context) error {
	conn, _, err := websocket.DefaultDialer.DialContext(
		ctx, "wss://advanced-trade-ws.coinbase.com", nil,
	)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Subscribe message for ticker channel.
	sub := map[string]interface{}{
		"type":        "subscribe",
		"product_ids": c.productIDs,
		"channel":     "ticker",
	}
	if err := conn.WriteJSON(sub); err != nil {
		return err
	}
	log.Println("[coinbase] connected and subscribed")

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}

		// Coinbase Advanced Trade envelope:
		// {"channel":"ticker","events":[{"tickers":[{"product_id":"...","best_bid":"...","best_ask":"..."}]}]}
		var envelope struct {
			Channel string `json:"channel"`
			Events  []struct {
				Tickers []struct {
					ProductID string `json:"product_id"`
					BestBid   string `json:"best_bid"`
					BestAsk   string `json:"best_ask"`
				} `json:"tickers"`
			} `json:"events"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Channel != "ticker" {
			continue
		}

		for _, event := range envelope.Events {
			for _, t := range event.Tickers {
				bid, err1 := decimal.NewFromString(t.BestBid)
				ask, err2 := decimal.NewFromString(t.BestAsk)
				if err1 != nil || err2 != nil || t.ProductID == "" {
					continue
				}
				mid := bid.Add(ask).Div(decimal.NewFromInt(2))
				cp := CEXPrice{
					Exchange:  "coinbase",
					Symbol:    t.ProductID,
					BestBid:   bid,
					BestAsk:   ask,
					Mid:       mid,
					UpdatedAt: time.Now(),
				}
				log.Printf("[coinbase] %s bid=%.6f ask=%.6f mid=%.6f",
					t.ProductID, bid.InexactFloat64(), ask.InexactFloat64(), mid.InexactFloat64())
				select {
				case c.Out <- cp:
				default:
				}
			}
		}
	}
}
