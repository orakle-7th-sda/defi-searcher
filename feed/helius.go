// Package feed — helius.go
// Connects to the Helius WebSocket endpoint and subscribes to pool account
// changes using the Solana accountSubscribe JSON-RPC method.
//
// Design decisions:
//   - commitment: "processed" for minimum latency (saves ~200ms vs "confirmed")
//   - Channel buffer size: 100 to absorb bursts without blocking the WS reader
//   - Auto-reconnect: exponential backoff (1s → 2s → 4s … capped at 30s)
//   - Ping every 60s to keep the connection alive (Helius 10-min idle timeout)
package feed

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gorilla/websocket"
)

// HeliusClient subscribes to Solana pool accounts via Helius WebSocket and
// forwards raw account updates to the Out channel.
type HeliusClient struct {
	wsURL string
	pools []PoolConfig
	Out   chan PoolUpdate // downstream consumers read from this channel
}

// NewHeliusClient creates a HeliusClient. wsURL is the full WebSocket endpoint
// including the api-key query parameter.
func NewHeliusClient(wsURL string, pools []PoolConfig) *HeliusClient {
	return &HeliusClient{
		wsURL: wsURL,
		pools: pools,
		Out:   make(chan PoolUpdate, 100),
	}
}

// Run starts the WebSocket loop in a blocking manner. Call it via go h.Run(ctx).
// It reconnects automatically on disconnect until ctx is cancelled.
func (h *HeliusClient) Run(ctx context.Context) {
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			log.Println("[helius] context cancelled, stopping")
			return
		default:
		}

		if err := h.connect(ctx); err != nil {
			log.Printf("[helius] connection error: %v — retrying in %s", err, backoff)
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

// connect opens the WebSocket, subscribes to all configured pools, then reads
// messages until an error occurs or ctx is cancelled.
func (h *HeliusClient) connect(ctx context.Context) error {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, h.wsURL, nil)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close()
	log.Println("[helius] connected to WebSocket")

	// reqIDToPool maps our request ID → pool, used to match subscription confirms.
	reqIDToPool := make(map[int]PoolConfig, len(h.pools))
	// subIDToPool maps the Helius-assigned subscription ID → pool for routing updates.
	subIDToPool := make(map[int]PoolConfig)

	// Subscribe to each pool account with "processed" commitment.
	for i, pool := range h.pools {
		reqID := i + 1
		msg := map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      reqID,
			"method":  "accountSubscribe",
			"params": []interface{}{
				pool.Address,
				map[string]interface{}{
					"commitment": "processed",
					"encoding":   "base64",
				},
			},
		}
		if err := conn.WriteJSON(msg); err != nil {
			return fmt.Errorf("subscribe pool %s: %w", pool.Label, err)
		}
		reqIDToPool[reqID] = pool
		log.Printf("[helius] subscribed to %s (%s)", pool.Label, pool.Address)
	}

	// Start a goroutine that sends periodic pings to prevent idle timeout.
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	// Main read loop.
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}

		h.handleMessage(raw, reqIDToPool, subIDToPool)
	}
}

// accountNotification is the shape of an accountSubscribe push from Helius.
type accountNotification struct {
	Method string `json:"method"`
	Params struct {
		Result struct {
			Value struct {
				Data []interface{} `json:"data"` // [base64string, "base64"]
			} `json:"value"`
			Context struct {
				Slot uint64 `json:"slot"`
			} `json:"context"`
		} `json:"result"`
		Subscription int `json:"subscription"`
	} `json:"params"`
}

// subscribeConfirm is the shape of a subscription confirmation from Helius.
// {"jsonrpc":"2.0","result":92196098,"id":1}
type subscribeConfirm struct {
	Result *int `json:"result"` // Helius-assigned subscription ID (nil if not a confirm)
	ID     int  `json:"id"`     // our request ID
}

// handleMessage parses an incoming WebSocket message.
// Subscription confirms are used to register the Helius-assigned sub ID.
// Account notifications are forwarded to Out.
func (h *HeliusClient) handleMessage(raw []byte, reqIDToPool map[int]PoolConfig, subIDToPool map[int]PoolConfig) {
	// Try subscription confirm first.
	var confirm subscribeConfirm
	if err := json.Unmarshal(raw, &confirm); err == nil && confirm.Result != nil {
		pool, ok := reqIDToPool[confirm.ID]
		if ok {
			subIDToPool[*confirm.Result] = pool
			log.Printf("[helius] confirmed sub ID %d → %s", *confirm.Result, pool.Label)
		}
		return
	}

	var notif accountNotification
	if err := json.Unmarshal(raw, &notif); err != nil {
		log.Printf("[helius] unmarshal error: %v", err)
		return
	}
	if notif.Method != "accountNotification" {
		return
	}

	subID := notif.Params.Subscription
	pool, ok := subIDToPool[subID]
	if !ok {
		log.Printf("[helius] unknown subscription ID %d", subID)
		return
	}

	// data field is [base64EncodedString, "base64"].
	data := notif.Params.Result.Value.Data
	if len(data) < 1 {
		return
	}
	b64, ok := data[0].(string)
	if !ok {
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		log.Printf("[helius] base64 decode error for pool %s: %v", pool.Label, err)
		return
	}

	update := PoolUpdate{
		Pool:       pool.Address,
		DEX:        pool.DEX,
		RawData:    decoded,
		ReceivedAt: time.Now(),
	}
	log.Printf("[helius] pool update  pool=%s dex=%s slot=%d data_len=%d",
		pool.Label, pool.DEX, notif.Params.Result.Context.Slot, len(decoded))

	select {
	case h.Out <- update:
	default:
		// Channel full — drop oldest update to avoid blocking the reader.
		log.Printf("[helius] channel full, dropping update for %s", pool.Label)
		<-h.Out
		h.Out <- update
	}
}
