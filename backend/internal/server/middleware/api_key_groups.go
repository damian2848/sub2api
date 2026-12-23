package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const modelListingGroupsKey = "api_key.model_listing_groups"

func isMultiGroupBillingInfoRequest(c *gin.Context, key *service.APIKey) bool {
	return key != nil && c.Request != nil && c.Request.URL != nil &&
		c.Request.URL.Path == "/v1/sub2api/billing" && len(key.ConfiguredGroupIDs()) > 1
}

// Only the ordinary collection uses a union. Explicit model selection, model
// retrieval and Codex manifests retain their existing request-group semantics.
func isMultiGroupModelListing(c *gin.Context, key *service.APIKey) bool {
	return key != nil && len(key.ConfiguredGroupIDs()) > 1 &&
		c.Request != nil && c.Request.URL != nil &&
		c.Request.Method == http.MethodGet &&
		(c.Request.URL.Path == "/v1/models" || c.Request.URL.Path == "/models") &&
		!c.Request.URL.Query().Has("model") && c.Query("client_version") == ""
}

func GetModelListingGroups(c *gin.Context) ([]*service.APIKey, bool) {
	value, ok := c.Get(modelListingGroupsKey)
	groups, valid := value.([]*service.APIKey)
	return groups, ok && valid
}

func groupAllowsGooglePlatform(path string, group *service.Group) bool {
	if group == nil {
		return false
	}
	if strings.HasPrefix(path, "/antigravity/") {
		return group.Platform == service.PlatformAntigravity
	}
	return group.Platform == service.PlatformGemini ||
		group.Platform == service.PlatformAntigravity ||
		group.Platform == service.PlatformComposite
}

func selectAPIKeyRequestGroup(c *gin.Context, keys *service.APIKeyService, subscriptions *service.SubscriptionService, cfg *config.Config, key *service.APIKey, google bool) (*service.APIKey, error) {
	if key == nil || len(key.ConfiguredGroupIDs()) < 2 ||
		isMultiGroupBillingInfoRequest(c, key) ||
		c.Request.URL.Path == "/v1/usage" ||
		isAsyncImageTaskRead(c.Request.Method, c.Request.URL.Path) ||
		isStagedFileDelete(c.Request.Method, c.Request.URL.Path) {
		return key, nil
	}
	var models []string
	var body []byte
	if model := groupModelAllowlistModelFromParams(c); model != "" {
		models = []string{model}
	}
	if !isResponsesWebSocketRoute(c) && !isStagedFilesUploadRoute(c) &&
		(c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut || c.Request.Method == http.MethodPatch) {
		var err error
		body, err = httputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if !RejectRequestBodyReadError(c, "middleware.api_key_groups", err) {
				AbortWithRequestBodyReadFailure(c, "middleware.api_key_groups", err)
			}
			return nil, err
		}
		requestmodel.ResetRequestBody(c.Request, body)
		if len(models) == 0 {
			models = requestmodel.FromBodyCandidates(c.FullPath(), c.GetHeader("Content-Type"), body)
		}
	}
	if len(models) == 0 && c.Query("model") != "" {
		models = []string{c.Query("model")}
	}
	kind := "token"
	path := c.Request.URL.Path
	if strings.Contains(path, "/images/") {
		kind = "image"
	}
	if strings.Contains(path, "/videos") {
		kind = "video"
	}
	checkBilling := cfg != nil && cfg.RunMode != config.RunModeSimple &&
		c.Request.Method != http.MethodGet && !strings.HasSuffix(path, "/count_tokens")
	balanceDenied := false
	accepts := func(candidate *service.APIKey) bool {
		group := candidate.Group
		if google && !groupAllowsGooglePlatform(path, group) {
			return false
		}
		if strings.HasPrefix(path, "/antigravity/") && group.Platform != service.PlatformAntigravity {
			return false
		}
		if kind == "image" && !service.GroupAllowsImageGeneration(group) {
			return false
		}
		// Report balance only after this group passes every request policy.
		// A forbidden model/platform must not become a misleading top-up prompt.
		if checkBilling && !group.IsSubscriptionType() && apiKeyBalanceBelowAuthThreshold(candidate.User.Balance, cfg) {
			balanceDenied = true
			return false
		}
		return true
	}
	ctx := context.WithValue(c.Request.Context(), ctxkey.UserID, key.UserID)
	if isMultiGroupModelListing(c, key) {
		groups, err := keys.ModelListingGroups(ctx, key, accepts)
		if err != nil {
			status := infraerrors.Code(err)
			if status == 0 {
				status = http.StatusServiceUnavailable
			}
			AbortWithError(c, status, "MODEL_LISTING_UNAVAILABLE", "Model listing authorization is unavailable")
			return nil, err
		}
		c.Set(modelListingGroupsKey, groups)
		SetOpsFallbackAPIKey(c, groups[0])
		return groups[0], nil
	}
	selected, err := keys.SelectRequestGroup(ctx, key, models, kind, subscriptions, accepts, checkBilling)
	if err != nil {
		if balanceDenied && infraerrors.Reason(err) == "NO_ELIGIBLE_API_KEY_GROUP" {
			err = infraerrors.Forbidden("INSUFFICIENT_BALANCE", "Insufficient account balance")
		}
		status := infraerrors.Code(err)
		message, reason := infraerrors.Message(err), infraerrors.Reason(err)
		if status >= 500 {
			message = "No selected group is currently available for this request"
		}
		if google {
			abortWithGoogleError(c, status, message)
		} else {
			AbortWithError(c, status, reason, message)
		}
		return nil, err
	}
	SetOpsFallbackAPIKey(c, selected)
	return selected, nil
}
