package main

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Preserve the legacy default for unconfigured installations. Docker's stop
// grace must also cover application cleanup after HTTP shutdown.
func gracefulShutdownTimeout(raw string) time.Duration {
	const fallback = 5 * time.Second
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if sec, err := strconv.ParseUint(raw, 10, 32); err == nil {
		if sec >= 1 && sec <= 3600 {
			return time.Duration(sec) * time.Second
		}
	} else if d, err := time.ParseDuration(raw); err == nil && d >= time.Second && d <= time.Hour {
		return d
	}
	log.Print("Invalid SERVER_GRACEFUL_SHUTDOWN_TIMEOUT; expected seconds or a duration from 1s to 1h, using 5s")
	return fallback
}

func drainHTTPServer(server *http.Server, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return server.Shutdown(ctx)
}
