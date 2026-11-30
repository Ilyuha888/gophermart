// AI-log: ported by an agent (Claude) from the owner's metrics-alerting logger; the owner chose to port it.

// Package logger builds the slog logger the service uses.
package logger

import (
	"log/slog"
	"os"
)

// New returns a text logger to stderr that drops records below level.
func New(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}
