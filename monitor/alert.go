// Package monitor — alert.go
// Sends Telegram notifications for critical events.
//
// Alert triggers:
//   - Type C depeg detected (structural collapse warning)
//   - Arbitrage execution success (profit amount, strategy, latency)
//   - Circuit breaker tripped (reason + current state)
//   - Consecutive failures >= 3
package monitor

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"
)

// TelegramAlerter sends messages to a Telegram chat.
type TelegramAlerter struct {
	botToken string
	chatID   string
	client   *http.Client
}

// NewTelegramAlerter creates an alerter. Pass empty strings to disable.
func NewTelegramAlerter(botToken, chatID string) *TelegramAlerter {
	return &TelegramAlerter{
		botToken: botToken,
		chatID:   chatID,
		client:   &http.Client{Timeout: 10 * time.Second},
	}
}

// Send transmits a message to the configured Telegram chat.
// Silently skips if botToken or chatID is empty (useful in development).
func (a *TelegramAlerter) Send(message string) {
	if a.botToken == "" || a.chatID == "" {
		log.Printf("[alert] (telegram disabled) %s", message)
		return
	}

	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", a.botToken)
	params := url.Values{
		"chat_id": {a.chatID},
		"text":    {message},
	}

	resp, err := a.client.PostForm(endpoint, params)
	if err != nil {
		log.Printf("[alert] telegram error: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[alert] telegram status: %d", resp.StatusCode)
	}
}

// AlertTypeC sends an urgent structural collapse warning.
func (a *TelegramAlerter) AlertTypeC(stable, pool string) {
	a.Send(fmt.Sprintf(
		"⚠️ TYPE C DEPEG DETECTED\n"+
			"Stable: %s\nPool: %s\n"+
			"ENTRY FORBIDDEN — possible structural collapse.\n"+
			"Review positions immediately.",
		stable, pool,
	))
}

// AlertCircuitBreaker sends a circuit breaker notification.
func (a *TelegramAlerter) AlertCircuitBreaker(reason string) {
	a.Send(fmt.Sprintf(
		"🔴 CIRCUIT BREAKER TRIPPED\n"+
			"Reason: %s\n"+
			"All trading halted. Cool-down in progress.",
		reason,
	))
}

// AlertArbSuccess sends a trade execution success notification.
func (a *TelegramAlerter) AlertArbSuccess(stable, pool, route string, profitUSD float64, latencyMs float64) {
	a.Send(fmt.Sprintf(
		"✅ ARB EXECUTED\n"+
			"Stable: %s | Pool: %s\n"+
			"Route: %s | Profit: $%.4f\n"+
			"Latency: %.1fms",
		stable, pool, route, profitUSD, latencyMs,
	))
}

// AlertConsecFailures sends a warning when too many consecutive failures occur.
func (a *TelegramAlerter) AlertConsecFailures(count int, lastReason string) {
	a.Send(fmt.Sprintf(
		"⚡ %d CONSECUTIVE FAILURES\n"+
			"Last reason: %s\n"+
			"System check recommended.",
		count, lastReason,
	))
}
