// Package monitor provides structured logging, Telegram alerting, and Prometheus
// metrics for the defi-searcher pipeline.
package monitor

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"defi-searcher/detector"
)

// DepegLog is a single record written to the JSONL log file.
type DepegLog struct {
	EventID       string          `json:"event_id"`
	DetectedAt    time.Time       `json:"detected_at"`
	ResolvedAt    *time.Time      `json:"resolved_at,omitempty"`
	Stable        string          `json:"stable"`
	Pool          string          `json:"pool"`
	Type          string          `json:"type"`
	Grade         string          `json:"grade"`
	PeakDeviation decimal.Decimal `json:"peak_deviation"`
	Duration      string          `json:"duration,omitempty"`
	ActionTaken   string          `json:"action_taken"`
}

// Logger writes depeg events and trade outcomes to a daily JSONL file.
type Logger struct {
	mu      sync.Mutex
	logDir  string
	file    *os.File
	fileDay int // day of month when the file was opened
}

// NewLogger creates a Logger that writes to logDir/depeg-YYYY-MM-DD.jsonl.
func NewLogger(logDir string) (*Logger, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	l := &Logger{logDir: logDir}
	if err := l.openFile(); err != nil {
		return nil, err
	}
	return l, nil
}

// LogDepegEvent writes a depeg event to the JSONL file.
func (l *Logger) LogDepegEvent(event detector.DepegEvent, action string) {
	record := DepegLog{
		EventID:       fmt.Sprintf("%s-%d", event.Pool[:8], event.DetectedAt.UnixNano()),
		DetectedAt:    event.DetectedAt,
		Stable:        event.Stable,
		Pool:          event.Pool,
		Type:          event.Type.String(),
		Grade:         event.Grade.String(),
		PeakDeviation: event.Deviation,
		ActionTaken:   action,
	}
	l.write(record)
}

// write serialises a record to JSON and appends it to the log file.
func (l *Logger) write(record interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Rotate file if the day has changed.
	if time.Now().Day() != l.fileDay {
		_ = l.file.Close()
		if err := l.openFile(); err != nil {
			log.Printf("[logger] file rotation error: %v", err)
			return
		}
	}

	data, err := json.Marshal(record)
	if err != nil {
		log.Printf("[logger] marshal error: %v", err)
		return
	}

	if _, err := fmt.Fprintf(l.file, "%s\n", data); err != nil {
		log.Printf("[logger] write error: %v", err)
	}
}

// openFile opens or creates today's JSONL log file.
// Must be called with l.mu held (or during initialisation).
func (l *Logger) openFile() error {
	today := time.Now().UTC()
	filename := fmt.Sprintf("%s/depeg-%s.jsonl",
		l.logDir, today.Format("2006-01-02"))
	f, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	l.file = f
	l.fileDay = today.Day()
	return nil
}

// Close flushes and closes the log file.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		return l.file.Close()
	}
	return nil
}
