//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIWebSocketDownstreamTokenScalingPreservesRawUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, mode := range []string{OpenAIWSIngressModeCtxPool, OpenAIWSIngressModePassthrough, OpenAIWSIngressModeHTTPBridge} {
		t.Run(mode, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Security.URLAllowlist.Enabled = false
			cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.APIKeyEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			cfg.Gateway.OpenAIWS.IngressModeDefault = OpenAIWSIngressModeCtxPool
			cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 1
			cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 1
			cfg.Gateway.OpenAIWS.QueueLimitPerConn = 8
			cfg.Gateway.OpenAIWS.DialTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3

			rawEvent := `{"type":"response.completed","response":{"id":"resp_scaled_usage","model":"gpt-5.4","output":[],"usage":{"input_tokens":101,"output_tokens":51,"total_tokens":152,"input_tokens_details":{"cached_tokens":80}}}}`
			upstreamBytes := []byte(rawEvent)
			upstream := &openAIWSCaptureConn{events: [][]byte{upstreamBytes}}
			dialer := &openAIWSCaptureDialer{conn: upstream}
			pool := newOpenAIWSConnPool(cfg)
			pool.setClientDialerForTest(dialer)
			httpUpstream := &httpUpstreamRecorder{}
			if mode == OpenAIWSIngressModeHTTPBridge {
				httpUpstream.responses = []*http.Response{{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: " + rawEvent + "\n\n")),
				}}
			}
			svc := &OpenAIGatewayService{
				cfg: cfg, httpUpstream: httpUpstream, cache: &stubGatewayCache{},
				openaiWSResolver: NewOpenAIWSProtocolResolver(cfg), toolCorrector: NewCodexToolCorrector(),
				openaiWSPool: pool, openaiWSPassthroughDialer: dialer,
			}
			account := downstreamScalingWriterTestAccount()
			account.Platform = PlatformOpenAI
			account.Type = AccountTypeAPIKey
			account.Status = StatusActive
			account.Schedulable = true
			account.Concurrency = 1
			account.Credentials = map[string]any{"api_key": "sk-test"}
			account.Extra["openai_apikey_responses_websockets_v2_mode"] = mode

			resultCh := make(chan *OpenAIForwardResult, 1)
			serverDone := make(chan error, 1)
			hooks := &OpenAIWSIngressHooks{
				AfterTurn: func(_ int, result *OpenAIForwardResult, _ error) {
					if result != nil {
						resultCh <- result
					}
				},
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					serverDone <- err
					return
				}
				defer func() { _ = conn.CloseNow() }()
				readCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				_, firstMessage, err := conn.Read(readCtx)
				cancel()
				if err != nil {
					serverDone <- err
					return
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = r.Clone(r.Context())
				serverDone <- svc.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, account, "sk-test", firstMessage, hooks)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			defer func() { _ = client.CloseNow() }()
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.4","input":"hello"}`)))
			kind, clientEvent, err := client.Read(ctx)
			require.NoError(t, err)
			require.Equal(t, coderws.MessageText, kind)
			require.Equal(t, int64(202), gjson.GetBytes(clientEvent, "response.usage.input_tokens").Int())
			require.Equal(t, int64(153), gjson.GetBytes(clientEvent, "response.usage.output_tokens").Int())
			require.Equal(t, int64(355), gjson.GetBytes(clientEvent, "response.usage.total_tokens").Int())
			require.Equal(t, int64(80), gjson.GetBytes(clientEvent, "response.usage.input_tokens_details.cached_tokens").Int())
			select {
			case result := <-resultCh:
				require.Equal(t, 101, result.Usage.InputTokens)
				require.Equal(t, 51, result.Usage.OutputTokens)
				require.Equal(t, 80, result.Usage.CacheReadInputTokens)
			case <-ctx.Done():
				t.Fatal("no raw usage result was reported")
			}
			require.Equal(t, rawEvent, string(upstreamBytes))
			_ = client.Close(coderws.StatusNormalClosure, "done")
			select {
			case <-serverDone:
			case <-ctx.Done():
				t.Fatal("websocket proxy did not finish")
			}
		})
	}
}
