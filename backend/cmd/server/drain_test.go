package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGracefulShutdownTimeout(t *testing.T) {
	for _, raw := range []string{"", "0", "-9", "broken", "3601", "99999999999999999999", "1ms", "2h"} {
		require.Equal(t, 5*time.Second, gracefulShutdownTimeout(raw), raw)
	}
	for _, raw := range []string{"240", " 240s ", "4m"} {
		require.Equal(t, 240*time.Second, gracefulShutdownTimeout(raw), raw)
	}
}

func TestHTTPShutdownDrain(t *testing.T) {
	for _, expires := range []bool{false, true} {
		release := make(chan struct{})
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "data: first\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			_, _ = io.WriteString(w, "data: last\n\n")
		}))
		defer s.Close()
		resp, err := s.Client().Get(s.URL)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		started := make(chan struct{})
		s.Config.RegisterOnShutdown(func() { close(started) })
		timeout := 3 * time.Second
		if expires {
			timeout = 50 * time.Millisecond
		}
		done := make(chan error, 1)
		go func() { done <- drainHTTPServer(s.Config, timeout) }()
		<-started
		if expires {
			require.ErrorIs(t, <-done, context.DeadlineExceeded)
		} else {
			select {
			case <-done:
				t.Fatal("shutdown returned with live SSE")
			default:
			}
		}
		close(release)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, "data: first\n\ndata: last\n\n", string(body))
		if !expires {
			require.NoError(t, <-done)
		}
	}
}
