package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

var (
	userGroupPricingResolversMu sync.RWMutex
	userGroupPricingResolvers   = map[*userGroupPricingResolver]struct{}{}
)

// InvalidateAllUserGroupPricingCaches invalidates cached user×group model pricing
// for the given group across all active resolvers in this process.
func InvalidateAllUserGroupPricingCaches(groupID int64) {
	if groupID <= 0 {
		return
	}
	userGroupPricingResolversMu.RLock()
	targets := make([]*userGroupPricingResolver, 0, len(userGroupPricingResolvers))
	for r := range userGroupPricingResolvers {
		targets = append(targets, r)
	}
	userGroupPricingResolversMu.RUnlock()
	for _, r := range targets {
		r.InvalidateGroup(groupID)
	}
}

// userGroupPricingResolver caches per-(userID, groupID) exclusive model pricing
// overrides with singleflight deduplication so hot-path billing does not hit the DB
// on every request.
type userGroupPricingResolver struct {
	repo         UserGroupRateRepository
	cache        *gocache.Cache
	cacheTTL     time.Duration
	sf           *singleflight.Group
	logComponent string
}

func newUserGroupPricingResolver(repo UserGroupRateRepository, cacheTTL time.Duration) *userGroupPricingResolver {
	if cacheTTL <= 0 {
		cacheTTL = defaultUserGroupRateCacheTTL
	}
	r := &userGroupPricingResolver{
		repo:         repo,
		cache:        gocache.New(cacheTTL, time.Minute),
		cacheTTL:     cacheTTL,
		sf:           &singleflight.Group{},
		logComponent: "service.pricing",
	}
	userGroupPricingResolversMu.Lock()
	userGroupPricingResolvers[r] = struct{}{}
	userGroupPricingResolversMu.Unlock()
	return r
}

func userGroupPricingCacheKey(userID, groupID int64) string {
	return fmt.Sprintf("%d:%d", userID, groupID)
}

// Resolve returns the exclusive model pricing list for (userID, groupID), or nil when none is configured.
func (r *userGroupPricingResolver) Resolve(ctx context.Context, userID, groupID int64) []ChannelModelPricing {
	if r == nil || r.repo == nil || userID <= 0 || groupID <= 0 {
		return nil
	}

	key := userGroupPricingCacheKey(userID, groupID)
	if r.cache != nil {
		if cached, ok := r.cache.Get(key); ok {
			if entries, castOK := cached.([]ChannelModelPricing); castOK {
				return entries
			}
			return nil
		}
	}

	value, err, _ := r.sf.Do(key, func() (any, error) {
		if r.cache != nil {
			if cached, ok := r.cache.Get(key); ok {
				return cached, nil
			}
		}

		entries, repoErr := r.repo.GetModelPricingByUserAndGroup(ctx, userID, groupID)
		if repoErr != nil {
			return nil, repoErr
		}
		if r.cache != nil {
			r.cache.Set(key, entries, r.cacheTTL)
		}
		return entries, nil
	})
	if err != nil {
		logger.LegacyPrintf(r.logComponent, "get user group model pricing failed, fallback to group/channel pricing: user=%d group=%d err=%v", userID, groupID, err)
		return nil
	}

	entries, _ := value.([]ChannelModelPricing)
	return entries
}

// InvalidateGroup evicts all cached pricing entries belonging to groupID.
func (r *userGroupPricingResolver) InvalidateGroup(groupID int64) {
	if r == nil || r.cache == nil || groupID <= 0 {
		return
	}
	suffix := fmt.Sprintf(":%d", groupID)
	for key := range r.cache.Items() {
		if strings.HasSuffix(key, suffix) {
			r.cache.Delete(key)
		}
	}
}
