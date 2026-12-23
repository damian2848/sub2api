package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// GetGroupModelCatalog is the fail-closed source for multi-group discovery.
// Unlike the legacy listing API, an error or missing accounts never means
// "advertise defaults". One repository snapshot supplies every concrete platform.
func (s *GatewayService) GetGroupModelCatalog(ctx context.Context, groupID int64, platform string, defaultModelIDs func(string) []string) ([]string, error) {
	if s == nil || s.accountRepo == nil || groupID <= 0 {
		return nil, fmt.Errorf("model discovery is unavailable")
	}
	accounts, err := s.accountRepo.ListSchedulableByGroupID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	platforms := []string{platform}
	if platform == PlatformComposite {
		platforms = domain.CompositePrecedencePlatformIDs()
	}
	seen := make(map[string]struct{})
	for _, concrete := range platforms {
		var visible []Account
		for _, account := range accounts {
			if account.Platform == concrete || mixedListingAccountAllowed(concrete, &account) {
				visible = append(visible, account)
			}
		}
		if len(visible) == 0 {
			continue
		}
		models, hasAnyMapping := collectCatalogModelsFromAccounts(visible, &groupID, concrete)
		if !hasAnyMapping && !IsMultiProtocolAPIKeyProvider(concrete) && defaultModelIDs != nil {
			// Defaults are a source only for an actual account that can expose
			// the model; group restrictions remain authoritative even when empty.
			for _, model := range defaultModelIDs(concrete) {
				for _, account := range visible {
					if account.Platform != concrete && !mixedListingModelAllowed(concrete, model) {
						continue
					}
					if account.IsModelAllowedInGroup(&groupID, model) && account.IsModelSupported(model) {
						models = append(models, model)
						break
					}
				}
			}
		}
		if concrete == PlatformOpenAI {
			models = filterRetiredOpenAIModelIDs(visible, models)
		}
		for _, model := range models {
			for _, account := range visible {
				if account.Platform != concrete && !mixedListingModelAllowed(concrete, model) {
					continue
				}
				if account.IsModelAllowedInGroup(&groupID, model) && account.IsModelSupported(model) {
					seen[model] = struct{}{}
					break
				}
			}
		}
	}
	if platform == PlatformComposite && s.compositeResolver != nil && s.compositeResolver.repo != nil {
		routes, err := s.compositeResolver.repo.ListByGroup(ctx, groupID, false)
		if err != nil {
			return nil, err
		}
		activeRoutes := make([]CompositeModelRoute, 0, len(routes))
		candidates := make(map[string]struct{}, len(seen)+len(routes))
		for model := range seen {
			candidates[model] = struct{}{}
		}
		for _, route := range routes {
			if !route.Enabled {
				continue
			}
			activeRoutes = append(activeRoutes, route)
			if public := strings.TrimSpace(route.PublicModel); public != "" && normalizeCompositeRouteMatchType(route.MatchType) == CompositeRouteMatchExact {
				candidates[public] = struct{}{}
			}
		}
		available := make(map[string]struct{}, len(candidates))
		for model := range candidates {
			// Ordinary discovery covers every endpoint. A selected explicit route
			// overrides account mappings, including when its target is unusable.
			for _, endpoint := range []string{
				CompositeRouteEndpointAny,
				CompositeRouteEndpointMessages,
				CompositeRouteEndpointCountTokens,
				CompositeRouteEndpointResponses,
				CompositeRouteEndpointChatCompletions,
				CompositeRouteEndpointEmbeddings,
				CompositeRouteEndpointImages,
				CompositeRouteEndpointGemini,
			} {
				route, matched := matchCompositeRoute(activeRoutes, model, endpoint)
				if !matched {
					if _, fromAccount := seen[model]; fromAccount {
						available[model] = struct{}{}
						break
					}
					continue
				}
				if route.TargetPlatform == PlatformTypeSafe && endpoint != CompositeRouteEndpointAny {
					continue
				}
				upstream := strings.TrimSpace(route.UpstreamModel)
				if upstream == "" {
					upstream = model
				}
				for _, account := range accounts {
					if account.Platform == route.TargetPlatform && account.IsModelAllowedInGroup(&groupID, upstream) && account.IsModelSupported(upstream) {
						available[model] = struct{}{}
						break
					}
				}
				if _, ok := available[model]; ok {
					break
				}
			}
		}
		seen = available
	}
	models := make([]string, 0, len(seen))
	for model := range seen {
		models = append(models, model)
	}
	sort.Strings(models)
	return models, nil
}

func collectCatalogModelsFromAccounts(accounts []Account, groupID *int64, platform string) ([]string, bool) {
	modelSet := make(map[string]struct{})
	hasAnyMapping := false
	for _, acc := range accounts {
		if platform == PlatformOpenAI && acc.IsOpenAIPassthroughEnabled() && !acc.IsOpenAIPassthroughModelFilterEnabled() {
			continue
		}
		mapping := acc.GetModelMapping()
		if len(mapping) > 0 {
			for model := range mapping {
				if platform != "" && acc.Platform != platform && !mixedListingModelAllowed(platform, model) {
					continue
				}
				if !acc.IsModelAllowedInGroup(groupID, model) {
					continue
				}
				modelSet[model] = struct{}{}
				hasAnyMapping = true
			}
		} else if acc.IsOllamaCloud() {
			if allowed := ollamaCloudOutboundModelNames(&acc); len(allowed) > 0 {
				for _, model := range allowed {
					if !acc.IsModelAllowedInGroup(groupID, model) {
						continue
					}
					modelSet[model] = struct{}{}
					hasAnyMapping = true
				}
			}
		} else {
			for _, model := range groupAllowedConcreteModels(&acc, groupID) {
				if platform != "" && acc.Platform != platform && !mixedListingModelAllowed(platform, model) {
					continue
				}
				modelSet[model] = struct{}{}
				hasAnyMapping = true
			}
		}
	}
	if !hasAnyMapping {
		return nil, false
	}
	models := make([]string, 0, len(modelSet))
	for model := range modelSet {
		models = append(models, model)
	}
	sort.Strings(models)
	if platform == PlatformOpenAI {
		models = supplementUnmappedOpenAIModels(accounts, groupID, models)
	}
	return models, true
}
