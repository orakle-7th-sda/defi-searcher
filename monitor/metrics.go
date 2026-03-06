// Package monitor — metrics.go
// Prometheus metrics for latency tracking and P&L monitoring.
//
// Exposed metrics:
//   defi_searcher_pipeline_latency_ms — histogram of end-to-end pipeline latency
//   defi_searcher_depeg_events_total  — counter of depeg events by type
//   defi_searcher_arb_profit_usd      — histogram of arb trade net profit
//   defi_searcher_bundle_outcomes     — counter of Jito bundle outcomes
//
// Serve metrics at /metrics via the standard Prometheus HTTP handler.
package monitor

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds all Prometheus instruments.
type Metrics struct {
	PipelineLatencyMs *prometheus.HistogramVec
	DepegEventsTotal  *prometheus.CounterVec
	ArbProfitUSD      prometheus.Histogram
	BundleOutcomes    *prometheus.CounterVec
}

// NewMetrics registers and returns the Prometheus metric instruments.
func NewMetrics() *Metrics {
	return &Metrics{
		PipelineLatencyMs: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "defi_searcher_pipeline_latency_ms",
			Help:    "End-to-end pipeline latency in milliseconds.",
			Buckets: []float64{1, 5, 10, 20, 50, 100, 200, 500},
		}, []string{"stage"}),

		DepegEventsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "defi_searcher_depeg_events_total",
			Help: "Total depeg events detected, partitioned by type.",
		}, []string{"stable", "type"}),

		ArbProfitUSD: promauto.NewHistogram(prometheus.HistogramOpts{
			Name:    "defi_searcher_arb_profit_usd",
			Help:    "Net profit per arbitrage trade in USD.",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 50, 100},
		}),

		BundleOutcomes: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "defi_searcher_bundle_outcomes_total",
			Help: "Jito bundle submission outcomes.",
		}, []string{"outcome"}), // outcome: "success", "dropped", "simulation_failed", "timeout"
	}
}

// ServeHTTP starts a Prometheus HTTP server on the given address (e.g. ":9090").
func ServeHTTP(addr string) {
	http.Handle("/metrics", promhttp.Handler())
	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil {
			// Non-fatal — metrics are optional.
			_ = err
		}
	}()
}
