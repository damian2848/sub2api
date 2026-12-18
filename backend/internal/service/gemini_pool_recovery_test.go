//go:build unit

package service

import (
	"context"
	"net"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeminiPoolDialRefusalScopedRetry(t *testing.T) {
	t.Setenv("GEMINIWEB_POOL_ACCOUNT_IDS", "700")
	a := geminiPoolModeAPIKeyAccount()
	svc, _, repo := newGeminiTransportErrorService(nil)
	c, w := newGeminiNativeTestContext(t)
	err := svc.handleUpstreamTransportError(context.Background(), c, a, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED})
	var failure *UpstreamFailoverError
	require.ErrorAs(t, err, &failure)
	PrepareGeminiPoolFailure(a, failure)
	require.True(t, failure.RetryableOnSameAccount)
	require.Equal(t, 1, failure.SameAccountRetryMax)
	require.Equal(t, geminiWebRefused, failure.Reason)
	require.Zero(t, repo.calls)
	require.Empty(t, w.Body.String())
}
