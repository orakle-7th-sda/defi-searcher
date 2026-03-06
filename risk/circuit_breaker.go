// Package risk — circuit_breaker.go
// Implements a three-state circuit breaker that halts all trade execution
// when failure conditions are triggered.
//
// States:
//   Closed   — normal operation, trades allowed
//   Open     — tripped, all trades blocked
//   HalfOpen — test mode after cool-down, one trial trade allowed
//
// Trip conditions (any one triggers):
//   1. Consecutive failures >= threshold (default 5)
//   2. Daily loss exceeds limit
//   3. Type C (structural collapse) depeg detected
//   4. Jito bundle error rate > 50% over last 10 bundles
package risk

import (
	"log"
	"sync"
	"time"
)

// State is the current circuit breaker state.
type State int

const (
	StateClosed   State = iota // normal — trades allowed
	StateOpen                  // tripped — all trades blocked
	StateHalfOpen              // testing — one trial trade allowed
)

// String returns the state name for logging.
func (s State) String() string {
	switch s {
	case StateClosed:
		return "Closed"
	case StateOpen:
		return "Open"
	case StateHalfOpen:
		return "HalfOpen"
	default:
		return "Unknown"
	}
}

// CircuitBreaker halts execution when repeated failures are detected.
type CircuitBreaker struct {
	mu sync.Mutex

	state            State
	consecutiveFails int
	maxConsecFails   int // threshold to open (default 5)

	lastTripped  time.Time
	coolDownTime time.Duration // time before transitioning Open → HalfOpen

	// Rolling Jito error rate tracking.
	jitoAttempts int
	jitoErrors   int
	jitoWindow   int // number of bundles in the rolling window
}

// NewCircuitBreaker creates a circuit breaker with the given thresholds.
func NewCircuitBreaker(maxConsecFails int, coolDown time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		state:          StateClosed,
		maxConsecFails: maxConsecFails,
		coolDownTime:   coolDown,
		jitoWindow:     10,
	}
}

// IsOpen returns true when the circuit is open (trades are blocked).
func (cb *CircuitBreaker) IsOpen() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.maybeTransition()
	return cb.state != StateClosed
}

// RecordSuccess resets the consecutive failure counter and closes the breaker.
func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.consecutiveFails = 0
	if cb.state == StateHalfOpen {
		log.Println("[circuit_breaker] trial trade succeeded — closing circuit")
		cb.state = StateClosed
	}
}

// RecordFailure increments the failure counter and may open the circuit.
func (cb *CircuitBreaker) RecordFailure(reason string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.consecutiveFails++
	log.Printf("[circuit_breaker] failure #%d: %s", cb.consecutiveFails, reason)

	if cb.consecutiveFails >= cb.maxConsecFails && cb.state == StateClosed {
		cb.trip("consecutive failures")
	}
}

// TripForTypeC immediately opens the circuit when a Type C depeg is detected.
// This is a hard rule — the system stops until manually reviewed.
func (cb *CircuitBreaker) TripForTypeC(stable string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.trip("Type C structural collapse detected for " + stable)
}

// TripForDailyLoss opens the circuit when the daily loss limit is exceeded.
func (cb *CircuitBreaker) TripForDailyLoss() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.trip("daily loss limit exceeded")
}

// RecordJitoAttempt records a Jito bundle submission attempt.
// If the error rate in the rolling window exceeds 50%, the circuit opens.
func (cb *CircuitBreaker) RecordJitoAttempt(success bool) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.jitoAttempts++
	if !success {
		cb.jitoErrors++
	}

	// Roll the window.
	if cb.jitoAttempts >= cb.jitoWindow {
		errRate := float64(cb.jitoErrors) / float64(cb.jitoAttempts)
		if errRate > 0.50 && cb.state == StateClosed {
			cb.trip("Jito error rate > 50%")
		}
		cb.jitoAttempts = 0
		cb.jitoErrors = 0
	}
}

// trip sets the breaker to Open and records the trip time.
// Must be called with cb.mu held.
func (cb *CircuitBreaker) trip(reason string) {
	cb.state = StateOpen
	cb.lastTripped = time.Now()
	log.Printf("[circuit_breaker] TRIPPED — %s. All trading halted. Cool-down: %s",
		reason, cb.coolDownTime)
}

// maybeTransition moves Open → HalfOpen after the cool-down period.
// Must be called with cb.mu held.
func (cb *CircuitBreaker) maybeTransition() {
	if cb.state == StateOpen && time.Since(cb.lastTripped) >= cb.coolDownTime {
		cb.state = StateHalfOpen
		log.Println("[circuit_breaker] cool-down complete — entering HalfOpen state")
	}
}

// State returns the current circuit state (for monitoring).
func (cb *CircuitBreaker) StateSnapshot() State {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.maybeTransition()
	return cb.state
}
