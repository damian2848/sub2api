package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	InputPrice         *float64
	OutputPrice        *float64
	CacheWritePrice    *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice  *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice *float64 // OpenAI 12h cache-write price
	CacheReadPrice     *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name            string
	Platform        string
	Pricing         *ChannelModelPricing
	OfficialPricing *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing *TimePricingSchedule
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	I18n               GroupI18n
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频独立倍率与图片独立倍率分别配置，开启时覆盖分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// ModelPlazaService 聚合模型广场数据。
//
// 当注入 accountRepo 时，按分组内实际可调度账号（active + schedulable，忽略限流/过载等
// 瞬态状态）的可用模型能力、账号分组模型限制、分组模型白名单与渠道模型限制裁剪/枚举模型；
// 渠道配置用于提供定价与 restrict_models 约束；token 模型的展示单价与阶梯由 BillingService
// 的阶梯表查询给出（与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo    ChannelRepository
	groupRepo      GroupRepository
	accountRepo    AccountRepository
	pricingService *PricingService
	billingService *BillingService
	resolver       *ModelPricingResolver
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		accountRepo:    accountRepo,
		pricingService: pricingService,
		billingService: billingService,
		resolver:       resolver,
	}
}

// ListGroups 返回模型广场数据：每个活跃分组附带其实际可调用的模型与定价。
//
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重与定价优先级确定；
//   - 注入 accountRepo 时，仅保留分组内至少一个持久可调度账号能服务的模型，并补充
//     账号显式 model_mapping / account_groups.allowed_models 中未单独列在渠道定价表里的模型；
//     同时遵守渠道 RestrictModels 与分组 ModelAllowlist；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      g.VideoRateIndependent,
			VideoRateMultiplier:       g.VideoRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// channelModelsByGroup[groupID] 收集绑定到该分组的所有活跃渠道提供的模型及定价。
	channelModelsByGroup := make(map[int64][]PlazaModel, len(groups))
	channelModelIdx := make(map[int64]map[modelKey]int, len(groups))
	boundChannelsByGroup := make(map[int64][]*Channel, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			boundChannelsByGroup[gid] = append(boundChannelsByGroup[gid], ch)
			idx := channelModelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				channelModelIdx[gid] = idx
			}
			list := channelModelsByGroup[gid]
			for j := range supported {
				m := supported[j]
				if pg.Platform == PlatformComposite {
					if !isConcreteRequestPlatform(m.Platform) {
						continue
					}
				} else if m.Platform != pg.Platform {
					continue
				}
				key := modelKey{platform: m.Platform, name: strings.ToLower(m.Name)}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if list[at].Pricing == nil && m.Pricing != nil {
						list[at].Pricing = m.Pricing
					}
					continue
				}
				idx[key] = len(list)
				list = append(list, PlazaModel{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  m.Pricing,
				})
			}
			channelModelsByGroup[gid] = list
		}
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		g := groupEnt[gid]
		var models []PlazaModel
		if s.accountRepo != nil {
			models, err = s.resolveGroupInvocableModels(ctx, g, channelModelsByGroup[gid], boundChannelsByGroup[gid])
			if err != nil {
				return nil, err
			}
		} else {
			models = filterModelsByGroupAllowlist(g, channelModelsByGroup[gid])
		}
		if len(models) == 0 {
			continue
		}
		sort.SliceStable(models, func(i, j int) bool {
			if models[i].Name != models[j].Name {
				return models[i].Name < models[j].Name
			}
			return models[i].Platform < models[j].Platform
		})
		for j := range models {
			s.fillDisplayPricing(ctx, &models[j], g)
			models[j].OfficialPricing = s.lookupOfficialPricing(ctx, models[j].Name, officialMemo)
		}
		pg.Models = models
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// resolveGroupInvocableModels 根据分组内持久可调度账号、渠道限制与分组白名单，
// 计算该分组实际可调用的模型列表。
func (s *ModelPlazaService) resolveGroupInvocableModels(
	ctx context.Context,
	g *Group,
	channelModels []PlazaModel,
	boundChannels []*Channel,
) ([]PlazaModel, error) {
	queryPlatforms := plazaAccountQueryPlatforms(g.Platform)
	if len(queryPlatforms) == 0 {
		return nil, nil
	}

	gid := g.ID
	rawAccounts, err := s.accountRepo.ListModelAvailabilityCandidates(ctx, &gid, queryPlatforms, false)
	if err != nil {
		return nil, fmt.Errorf("list model availability candidates for group %d: %w", g.ID, err)
	}

	accountsByPlatform := groupEligiblePlazaAccounts(g.Platform, rawAccounts)
	if len(accountsByPlatform) == 0 {
		return nil, nil
	}

	channelByPlatform := make(map[string][]PlazaModel)
	for _, cm := range channelModels {
		channelByPlatform[cm.Platform] = append(channelByPlatform[cm.Platform], cm)
	}

	type modelKey struct {
		platform string
		name     string
	}
	seen := make(map[modelKey]struct{})
	result := make([]PlazaModel, 0)

	addModel := func(m PlazaModel) {
		name := strings.TrimSpace(m.Name)
		if name == "" || strings.Contains(name, "*") {
			return
		}
		m.Name = name
		if isRestrictedByBoundChannels(boundChannels, m.Platform, m.Name) {
			return
		}
		if g.ModelAllowlistEnabled() && !g.ModelAllowlist.Allows(m.Name) {
			return
		}
		key := modelKey{platform: m.Platform, name: strings.ToLower(m.Name)}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		result = append(result, m)
	}

	// 按平台名排序以保证处理顺序确定。
	platforms := make([]string, 0, len(accountsByPlatform))
	for p := range accountsByPlatform {
		platforms = append(platforms, p)
	}
	sort.Strings(platforms)

	for _, targetPlatform := range platforms {
		platformAccounts := accountsByPlatform[targetPlatform]
		chModels := channelByPlatform[targetPlatform]

		// 1. 先保留渠道模型中被至少一个可调度账号支持的条目（保留渠道定价与规范大小写）。
		for _, cm := range chModels {
			if anyPlazaAccountSupportsModel(platformAccounts, targetPlatform, g.ID, cm.Name) {
				addModel(cm)
			}
		}

		// 2. 补充账号显式配置（model_mapping / account_groups.allowed_models）中未在
		//    渠道支持列表中单独列出的具体模型名，避免可用模型漏展。
		for i := range platformAccounts {
			acc := &platformAccounts[i]
			if targetPlatform == PlatformOpenAI && acc.IsOpenAIPassthroughEnabled() && !acc.IsOpenAIPassthroughModelFilterEnabled() {
				continue
			}
			mapping := acc.GetModelMapping()
			if len(mapping) > 0 {
				mappingKeys := make([]string, 0, len(mapping))
				for rawName := range mapping {
					mappingKeys = append(mappingKeys, rawName)
				}
				sort.Strings(mappingKeys)
				for _, rawName := range mappingKeys {
					name := strings.TrimSpace(rawName)
					if name == "" || strings.Contains(name, "*") {
						continue
					}
					if !isPlazaModelSupportedByAccount(acc, targetPlatform, g.ID, name) {
						continue
					}
					key := modelKey{platform: targetPlatform, name: strings.ToLower(name)}
					if _, ok := seen[key]; ok {
						continue
					}
					addModel(PlazaModel{
						Name:     name,
						Platform: targetPlatform,
						Pricing:  s.lookupModelInitialPricing(boundChannels, targetPlatform, name),
					})
				}
			} else if acc.IsOllamaCloud() {
				for _, rawName := range ollamaCloudOutboundModelNames(acc) {
					name := strings.TrimSpace(rawName)
					if name == "" || strings.Contains(name, "*") {
						continue
					}
					if !isPlazaModelSupportedByAccount(acc, targetPlatform, g.ID, name) {
						continue
					}
					key := modelKey{platform: targetPlatform, name: strings.ToLower(name)}
					if _, ok := seen[key]; ok {
						continue
					}
					addModel(PlazaModel{
						Name:     name,
						Platform: targetPlatform,
						Pricing:  s.lookupModelInitialPricing(boundChannels, targetPlatform, name),
					})
				}
			}
			for _, name := range groupAllowedConcreteModels(acc, &gid) {
				name = strings.TrimSpace(name)
				if name == "" || strings.Contains(name, "*") {
					continue
				}
				if !isPlazaModelSupportedByAccount(acc, targetPlatform, g.ID, name) {
					continue
				}
				key := modelKey{platform: targetPlatform, name: strings.ToLower(name)}
				if _, ok := seen[key]; ok {
					continue
				}
				addModel(PlazaModel{
					Name:     name,
					Platform: targetPlatform,
					Pricing:  s.lookupModelInitialPricing(boundChannels, targetPlatform, name),
				})
			}
		}

		// 3. 若该分组未绑定包含此平台模型的渠道，但存在无映射限制（或通配映射）的可调度账号，
		//    回落到平台默认模型列表并按账号支持度过滤，避免无渠道分组为空白。
		if len(chModels) == 0 && !IsMultiProtocolAPIKeyProvider(targetPlatform) &&
			hasBroadModelAccount(platformAccounts, targetPlatform, g.ID) {
			for _, name := range defaultModelsListCandidateIDs(targetPlatform) {
				if !anyPlazaAccountSupportsModel(platformAccounts, targetPlatform, g.ID, name) {
					continue
				}
				key := modelKey{platform: targetPlatform, name: strings.ToLower(name)}
				if _, ok := seen[key]; ok {
					continue
				}
				addModel(PlazaModel{
					Name:     name,
					Platform: targetPlatform,
					Pricing:  s.lookupModelInitialPricing(boundChannels, targetPlatform, name),
				})
			}
		}
	}

	return result, nil
}

func plazaAccountQueryPlatforms(groupPlatform string) []string {
	groupPlatform = strings.TrimSpace(groupPlatform)
	if groupPlatform == "" {
		return nil
	}
	if groupPlatform == PlatformComposite {
		return domain.ConcretePlatformIDs()
	}
	if groupPlatform == PlatformAnthropic || groupPlatform == PlatformGemini {
		return []string{groupPlatform, PlatformAntigravity}
	}
	return []string{groupPlatform}
}

func groupEligiblePlazaAccounts(groupPlatform string, accounts []Account) map[string][]Account {
	out := make(map[string][]Account)
	if groupPlatform == PlatformComposite {
		for i := range accounts {
			acc := accounts[i]
			if !isConcreteRequestPlatform(acc.Platform) {
				continue
			}
			out[acc.Platform] = append(out[acc.Platform], acc)
		}
		return out
	}

	useMixed := groupPlatform == PlatformAnthropic || groupPlatform == PlatformGemini
	for i := range accounts {
		acc := accounts[i]
		if acc.Platform == groupPlatform {
			out[groupPlatform] = append(out[groupPlatform], acc)
			continue
		}
		if useMixed && acc.Platform == PlatformAntigravity && acc.IsMixedSchedulingEnabled() {
			out[groupPlatform] = append(out[groupPlatform], acc)
		}
	}
	return out
}

func anyPlazaAccountSupportsModel(accounts []Account, targetPlatform string, groupID int64, model string) bool {
	for i := range accounts {
		if isPlazaModelSupportedByAccount(&accounts[i], targetPlatform, groupID, model) {
			return true
		}
	}
	return false
}

func isPlazaModelSupportedByAccount(account *Account, targetPlatform string, groupID int64, model string) bool {
	if account == nil {
		return false
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return false
	}
	if account.Platform == PlatformAntigravity && targetPlatform != PlatformAntigravity {
		switch targetPlatform {
		case PlatformGemini:
			if !isAntigravityGeminiModel(model) {
				return false
			}
		case PlatformAnthropic:
			if !strings.HasPrefix(strings.ToLower(model), "claude-") {
				return false
			}
		default:
			return false
		}
	}
	gid := groupID
	if !account.IsModelAllowedInGroup(&gid, model) {
		return false
	}
	if account.Platform == PlatformAntigravity {
		return mapAntigravityModel(account, model) != ""
	}
	if account.IsBedrock() {
		_, ok := ResolveBedrockModelID(account, model)
		return ok
	}
	if account.IsOpenAIPassthroughEnabled() && !account.IsOpenAIPassthroughModelFilterEnabled() {
		if account.IsOpenAIOAuthLike() && !isOpenAIOAuthServableModel(model) {
			return false
		}
		return true
	}
	checkModel := model
	if account.Platform == PlatformAnthropic && account.Type != AccountTypeAPIKey {
		if account.Type == AccountTypeServiceAccount {
			checkModel = normalizeVertexAnthropicModelID(claude.NormalizeModelID(checkModel))
		} else {
			checkModel = claude.NormalizeModelID(checkModel)
		}
	}
	return account.IsModelSupported(checkModel)
}

func hasBroadModelAccount(accounts []Account, targetPlatform string, groupID int64) bool {
	for i := range accounts {
		acc := &accounts[i]
		if targetPlatform == PlatformOpenAI && acc.IsOpenAIPassthroughEnabled() && !acc.IsOpenAIPassthroughModelFilterEnabled() {
			return true
		}
		mapping := acc.GetModelMapping()
		if len(mapping) == 0 {
			if acc.IsOllamaCloud() {
				continue
			}
			allowed := acc.GroupAllowedModels(groupID)
			if len(allowed) == 0 {
				return true
			}
			for _, pattern := range allowed {
				if strings.Contains(pattern, "*") {
					return true
				}
			}
			continue
		}
		for pattern := range mapping {
			if strings.Contains(pattern, "*") {
				return true
			}
		}
	}
	return false
}

func filterModelsByGroupAllowlist(g *Group, models []PlazaModel) []PlazaModel {
	if g == nil || !g.ModelAllowlistEnabled() || len(models) == 0 {
		return models
	}
	filtered := make([]PlazaModel, 0, len(models))
	for _, m := range models {
		if g.ModelAllowlist.Allows(m.Name) {
			filtered = append(filtered, m)
		}
	}
	return filtered
}

func isRestrictedByBoundChannels(boundChannels []*Channel, platform, model string) bool {
	for _, ch := range boundChannels {
		if ch == nil || !ch.RestrictModels {
			continue
		}
		lookupModel := model
		if ch.BillingModelSource == "" || ch.BillingModelSource == BillingModelSourceChannelMapped {
			if mapped, ok := matchChannelPlatformMapping(ch, platform, model); ok && mapped != "" {
				lookupModel = mapped
			}
		}
		if findChannelPricingForPlatform(ch, platform, lookupModel) == nil {
			return true
		}
	}
	return false
}

func (s *ModelPlazaService) lookupModelInitialPricing(boundChannels []*Channel, platform, model string) *ChannelModelPricing {
	var pricing *ChannelModelPricing
	for _, ch := range boundChannels {
		lookupKey := model
		if mapped, ok := matchChannelPlatformMapping(ch, platform, model); ok && mapped != "" {
			if _, targetWild := splitWildcardSuffix(mapped); !targetWild {
				lookupKey = mapped
			}
		}
		if p := findChannelPricingForPlatform(ch, platform, lookupKey); p != nil {
			pricing = p
			break
		}
		if lookupKey != model {
			if p := findChannelPricingForPlatform(ch, platform, model); p != nil {
				pricing = p
				break
			}
		}
	}
	if s.pricingService != nil && pricingNeedsFallback(pricing) {
		if lp := s.pricingService.GetModelPricing(model); lp != nil {
			pricing = synthesizePricingFromLiteLLM(lp, pricing)
		}
	}
	return pricing
}

func matchChannelPlatformMapping(ch *Channel, platform, model string) (string, bool) {
	if ch == nil || len(ch.ModelMapping) == 0 {
		return "", false
	}
	mapping := ch.ModelMapping[platform]
	if len(mapping) == 0 {
		return "", false
	}
	modelLower := strings.ToLower(model)
	var bestPrefix string
	var bestTarget string
	for src, target := range mapping {
		srcLower := strings.ToLower(src)
		if srcLower == modelLower {
			return target, true
		}
		if prefix, isWild := splitWildcardSuffix(srcLower); isWild && strings.HasPrefix(modelLower, prefix) {
			if len(prefix) > len(bestPrefix) || (len(prefix) == len(bestPrefix) && bestTarget == "") {
				bestPrefix = prefix
				bestTarget = target
			}
		}
	}
	if bestTarget != "" {
		return bestTarget, true
	}
	return "", false
}

func findChannelPricingForPlatform(ch *Channel, platform, model string) *ChannelModelPricing {
	if ch == nil || len(ch.ModelPricing) == 0 {
		return nil
	}
	modelLower := strings.ToLower(strings.TrimSpace(model))
	if modelLower == "" {
		return nil
	}
	var wildcardMatch *ChannelModelPricing
	wildcardLen := -1
	for i := range ch.ModelPricing {
		entry := &ch.ModelPricing[i]
		if entry.Platform != "" && entry.Platform != platform {
			continue
		}
		for _, pattern := range entry.Models {
			patternLower := strings.ToLower(strings.TrimSpace(pattern))
			if patternLower == "" {
				continue
			}
			if patternLower == modelLower {
				cp := entry.Clone()
				return &cp
			}
			if prefix, isWild := splitWildcardSuffix(patternLower); isWild && strings.HasPrefix(modelLower, prefix) {
				if len(prefix) > wildcardLen {
					wildcardLen = len(prefix)
					cp := entry.Clone()
					wildcardMatch = &cp
				}
			}
		}
	}
	return wildcardMatch
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) {
	if groupPricing := matchGroupModelPricing(g, m.Name); groupPricing != nil {
		m.Pricing = groupPricing
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest {
			return
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:          t.MinTokens,
			MaxTokens:          t.MaxTokens,
			TierLabel:          t.Label,
			InputPrice:         t.Input,
			OutputPrice:        t.Output,
			CacheWritePrice:    t.CacheWrite,
			CacheWrite1hPrice:  t.CacheWrite1h,
			CacheWrite12hPrice: t.CacheWrite12h,
			CacheReadPrice:     t.CacheRead,
			SortOrder:          i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
//   - 1K/2K/4K 单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价；
//   - 8K 仅在分组图片价或渠道 8K 档位价显式配置时展示（不回落到渠道默认按次价）；
//   - 无价的档不展示；分组未配任何图片价或定价非图片模式时原样返回。
//
// 返回克隆，不修改入参（渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil && g.ImagePrice8K == nil {
		return p
	}
	channelExplicitTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return nil
	}
	channelTierPrice := func(label string) *float64 {
		if explicit := channelExplicitTierPrice(label); explicit != nil {
			return explicit
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label            string
		groupPrice       *float64
		fallbackToPerReq bool
	}{
		{"1K", g.ImagePrice1K, true},
		{"2K", g.ImagePrice2K, true},
		{"4K", g.ImagePrice4K, true},
		{"8K", g.ImagePrice8K, false},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			if t.fallbackToPerReq {
				price = channelTierPrice(t.label)
			} else {
				price = channelExplicitTierPrice(t.label)
			}
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	if cached, ok := memo[modelName]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	if mp, err := s.billingService.GetModelPricing(modelName); err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:      nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:     nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice: nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:  nonZeroPtr(mp.CacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	memo[modelName] = result
	return result
}
