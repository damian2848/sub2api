package handler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type geminiPoolHandlerGroupRepo struct {
	service.GroupRepository
	group *service.Group
}

func (r *geminiPoolHandlerGroupRepo) GetByID(context.Context, int64) (*service.Group, error) {
	return r.group, nil
}

func (r *geminiPoolHandlerGroupRepo) GetByIDLite(context.Context, int64) (*service.Group, error) {
	return r.group, nil
}

type geminiPoolHandlerSchedulerCache struct {
	service.SchedulerCache
	accounts []*service.Account
}

func (c *geminiPoolHandlerSchedulerCache) GetSnapshot(_ context.Context, _ service.SchedulerBucket) ([]*service.Account, bool, error) {
	return c.accounts, true, nil
}

func (c *geminiPoolHandlerSchedulerCache) GetAccount(_ context.Context, id int64) (*service.Account, error) {
	for _, a := range c.accounts {
		if a != nil && a.ID == id {
			return a, nil
		}
	}
	return nil, nil
}

type geminiPoolHandlerConcurrencyCache struct {
	service.ConcurrencyCache
}

func (c *geminiPoolHandlerConcurrencyCache) AcquireAccountSlot(context.Context, int64, int, string) (bool, error) {
	return true, nil
}
func (c *geminiPoolHandlerConcurrencyCache) ReleaseAccountSlot(context.Context, int64, string) error {
	return nil
}
func (c *geminiPoolHandlerConcurrencyCache) AcquireUserSlot(context.Context, int64, int, string) (bool, error) {
	return true, nil
}
func (c *geminiPoolHandlerConcurrencyCache) ReleaseUserSlot(context.Context, int64, string) error {
	return nil
}
func (c *geminiPoolHandlerConcurrencyCache) GetAccountsLoadBatch(context.Context, []service.AccountWithConcurrency) (map[int64]*service.AccountLoadInfo, error) {
	return map[int64]*service.AccountLoadInfo{}, nil
}

type geminiPoolHandlerUpstream struct {
	requests  []*http.Request
	responder func(call int, req *http.Request) (*http.Response, error)
}

func (u *geminiPoolHandlerUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req != nil && req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(b))
	}
	call := len(u.requests)
	u.requests = append(u.requests, req)
	return u.responder(call, req)
}

func (u *geminiPoolHandlerUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func setupGeminiResponsesHandlerTest(t *testing.T, accounts []*service.Account, upstream *geminiPoolHandlerUpstream) (*GatewayHandler, *service.Group) {
	t.Helper()
	cfg := &config.Config{RunMode: config.RunModeSimple}
	groupID := int64(9800)
	group := &service.Group{
		ID:             groupID,
		Hydrated:       true,
		Platform:       service.PlatformGemini,
		Status:         service.StatusActive,
		RateMultiplier: 1,
	}
	for _, a := range accounts {
		a.AccountGroups = []service.AccountGroup{{AccountID: a.ID, GroupID: groupID}}
	}

	schedCache := &geminiPoolHandlerSchedulerCache{accounts: accounts}
	concSvc := service.NewConcurrencyService(&geminiPoolHandlerConcurrencyCache{})
	snapshotSvc := service.NewSchedulerSnapshotService(schedCache, nil, nil, nil, nil)
	gw := service.NewGatewayService(
		nil, &geminiPoolHandlerGroupRepo{group: group}, nil, nil, nil, nil, nil, nil, cfg,
		snapshotSvc, concSvc, service.NewBillingService(cfg, nil), nil, nil, nil, upstream,
		&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	geminiCompat := service.NewGeminiMessagesCompatService(nil, &geminiPoolHandlerGroupRepo{group: group}, nil, nil, nil, nil, upstream, nil, cfg)
	billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)

	h := &GatewayHandler{
		gatewayService:           gw,
		geminiCompatService:      geminiCompat,
		billingCacheService:      billingCache,
		concurrencyHelper:        NewConcurrencyHelper(concSvc, SSEPingFormatClaude, 0),
		maxAccountSwitches:       3,
		maxAccountSwitchesGemini: 3,
		cfg:                      cfg,
	}
	return h, group
}

func TestGatewayHandlerResponses_GeminiPoolModeNativePassthroughAndEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	poolAccount := &service.Account{
		ID:          392,
		Name:        "agm-pool",
		Platform:    service.PlatformGemini,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key":   "sk-agm",
			"base_url":  "https://agm.example.com",
			"pool_mode": true,
		},
	}

	upstream := &geminiPoolHandlerUpstream{
		responder: func(_ int, _ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"resp_1","object":"response","model":"gemini-2.5-pro","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"direct ok"}]}],"usage":{"input_tokens":20,"output_tokens":5}}`)),
			}, nil
		},
	}

	h, group := setupGeminiResponsesHandlerTest(t, []*service.Account{poolAccount}, upstream)
	groupID := group.ID

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reqBody := `{"model":"gemini-2.5-pro","input":"hello","stream":false}`
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", "sess-affinity-42")
	c.Request = req
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 5001, UserID: 6001, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 6001, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 6001, Concurrency: 10})

	h.Responses(c)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, upstream.requests, 1)
	require.Equal(t, "https://agm.example.com/v1/responses", upstream.requests[0].URL.String())
	require.Equal(t, "sess-affinity-42", upstream.requests[0].Header.Get("X-Session-ID"))
	require.Equal(t, EndpointResponses, GetUpstreamEndpoint(c, service.PlatformGemini))
}

func TestGatewayHandlerResponses_SinglePoolModeAccount503DoesNotReenterFourTimes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	poolAccount := &service.Account{
		ID:          326,
		Name:        "geminiweb-pool",
		Platform:    service.PlatformGemini,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key":   "sk-geminiweb",
			"base_url":  "https://geminiweb.example.com",
			"pool_mode": true,
		},
	}

	upstream := &geminiPoolHandlerUpstream{
		responder: func(_ int, _ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"server_error","message":"upstream pool exhausted"}}`)),
			}, nil
		},
	}

	h, group := setupGeminiResponsesHandlerTest(t, []*service.Account{poolAccount}, upstream)
	groupID := group.ID

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reqBody := `{"model":"gemini-2.5-flash","input":"hello","stream":false}`
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 5002, UserID: 6002, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 6002, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 6002, Concurrency: 10})

	start := time.Now()
	h.Responses(c)
	elapsed := time.Since(start)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Len(t, upstream.requests, 1, "single pool-mode account must not re-enter 4 times on 503")
	require.Less(t, elapsed, 500*time.Millisecond, "must not sleep 2s x 3 backoff rounds")
}

func TestGatewayHandlerResponses_GeminiNonPoolRecordsV1BetaUpstreamEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	nonPoolAccount := &service.Account{
		ID:          501,
		Name:        "aistudio-key",
		Platform:    service.PlatformGemini,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key":  "ai-studio-key",
			"base_url": "https://generativelanguage.googleapis.com",
		},
	}

	upstream := &geminiPoolHandlerUpstream{
		responder: func(_ int, _ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"role":"model","parts":[{"text":"v1beta ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":4}}`)),
			}, nil
		},
	}

	h, group := setupGeminiResponsesHandlerTest(t, []*service.Account{nonPoolAccount}, upstream)
	groupID := group.ID

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reqBody := `{"model":"gemini-2.5-flash","input":"hello","stream":false}`
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 5003, UserID: 6003, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 6003, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 6003, Concurrency: 10})

	h.Responses(c)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, upstream.requests, 1)
	require.Contains(t, upstream.requests[0].URL.Path, "/v1beta/models/gemini-2.5-flash:generateContent")
	require.Equal(t, EndpointGeminiModels, GetUpstreamEndpoint(c, service.PlatformGemini))
}
