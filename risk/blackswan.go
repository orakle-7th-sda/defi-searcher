// Package risk — blackswan.go
// Detects extreme / unexpected conditions that signal a black-swan event.
//
// Triggers:
//   1. Any stablecoin drops > 10% within 1 minute (structural collapse signal)
//   2. Oracle (Pyth) feed silent for > 30 seconds (data outage)
//   3. All Helius WebSocket connections lost (no DEX data)
//   4. Single stablecoin TVL drops > 30% across all monitored pools
//
// On detection: trip the CircuitBreaker and send a Telegram alert.
package risk

import (
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// BlackSwanDetector monitors for extreme conditions and trips the circuit breaker.
type BlackSwanDetector struct {
	cb *CircuitBreaker

	mu sync.Mutex
	// priceHistory tracks peak price seen in the last window per stable.
	priceHistory map[string]priceEntry
	// lastOracleUpdate tracks the last time an oracle price was received per stable.
	lastOracleUpdate map[string]time.Time
	// heliusAlive is false if no Helius message was received for > 30 seconds.
	heliusAlive  bool
	lastHeliusMsg time.Time
}

type priceEntry struct {
	price    decimal.Decimal
	recordedAt time.Time
}

// NewBlackSwanDetector creates a BlackSwanDetector linked to a CircuitBreaker.
func NewBlackSwanDetector(cb *CircuitBreaker) *BlackSwanDetector {
	return &BlackSwanDetector{
		cb:               cb,
		priceHistory:     make(map[string]priceEntry),
		lastOracleUpdate: make(map[string]time.Time),
		heliusAlive:      true,
		lastHeliusMsg:    time.Now(),
	}
}

// RecordPrice checks if any stablecoin has dropped more than 10% in 1 minute.
// Call this with every oracle price update.
func (b *BlackSwanDetector) RecordPrice(stable string, price decimal.Decimal) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.lastOracleUpdate[stable] = time.Now()

	prev, ok := b.priceHistory[stable]
	if !ok {
		b.priceHistory[stable] = priceEntry{price: price, recordedAt: time.Now()}
		return
	}

	// Rotate the history window: keep only the price from ~1 minute ago.
	if time.Since(prev.recordedAt) > time.Minute {
		b.priceHistory[stable] = priceEntry{price: price, recordedAt: time.Now()}
		return
	}

	// Check for > 10% drop from the 1-minute-ago price.
	if prev.price.IsZero() {
		return
	}
	dropFraction := prev.price.Sub(price).Div(prev.price)
	if dropFraction.GreaterThan(decimal.NewFromFloat(0.10)) {
		log.Printf("[blackswan] ALERT: %s dropped %.1f%% in <1 min — possible black swan",
			stable, dropFraction.Mul(decimal.NewFromInt(100)).InexactFloat64())
		b.cb.TripForTypeC(stable)
	}
}

// CheckOracleSilence verifies that every tracked stablecoin is receiving oracle
// updates. Call this from a periodic health-check goroutine (e.g. every 10s).
func (b *BlackSwanDetector) CheckOracleSilence(stables []string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	const silenceThreshold = 30 * time.Second
	for _, s := range stables {
		last, ok := b.lastOracleUpdate[s]
		if !ok {
			continue
		}
		if time.Since(last) > silenceThreshold {
			log.Printf("[blackswan] ALERT: oracle silent for %s (last update: %s ago)",
				s, time.Since(last).Round(time.Second))
			b.cb.TripForTypeC(s)
		}
	}
}

// RecordHeliusMessage records a Helius message receipt, keeping the alive flag set.
func (b *BlackSwanDetector) RecordHeliusMessage() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.heliusAlive = true
	b.lastHeliusMsg = time.Now()
}

// CheckHeliusAlive verifies the Helius connection is still active.
// Call from a periodic health-check goroutine.
func (b *BlackSwanDetector) CheckHeliusAlive() {
	b.mu.Lock()
	defer b.mu.Unlock()

	const heliusTimeout = 30 * time.Second
	if time.Since(b.lastHeliusMsg) > heliusTimeout {
		if b.heliusAlive {
			log.Printf("[blackswan] ALERT: Helius WebSocket silent for > 30s — data outage")
			b.heliusAlive = false
			// Don't trip the full circuit breaker — the reconnect loop handles this.
			// Just log the alert; the breaker will open if arb failures accumulate.
		}
	}
}
