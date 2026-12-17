import type { GroupPlatform } from '@/types'
import { buildCodexApiKeyAuthConfig } from '@/utils/codexAuthConfig'

export const OPENAI_CC_SWITCH_CODEX_MODEL = 'gpt-6.1-sol'
export const GROK_CC_SWITCH_MODEL = 'grok-4.5'

export type CcSwitchClientType = 'claude' | 'gemini' | 'codex-http' | 'codex-websocket'

export type CcSwitchAppId =
  | 'claude'
  | 'claude-desktop'
  | 'codex'
  | 'gemini'
  | 'grokbuild'
  | 'dsh'
  | 'agy'
  | 'kimi'
  | 'mcode'
  | 'opencode'
  | 'openclaw'
  | 'hermes'
  | 'pi'
  | 'omp'
  | 'copilot'
  | 'workbuddy'
  | 'zcode'

export type CcSwitchApiFormat = 'anthropic' | 'openai_chat' | 'openai_responses' | 'gemini_native'

export interface CcSwitchAppOption {
  id: CcSwitchAppId
  label: string
  category: 'common' | 'more'
  iconPlatform?: GroupPlatform
}

/**
 * Deeplink-importable CC Switch applications (matches CC Switch v4.0.44
 * `parse_provider_deeplink` + `build_provider_from_request`).
 * `codebuddy` is excluded because CC Switch rejects deeplink imports for it.
 */
export const CC_SWITCH_APP_OPTIONS: readonly CcSwitchAppOption[] = [
  { id: 'claude', label: 'Claude Code', category: 'common', iconPlatform: 'anthropic' },
  { id: 'codex', label: 'Codex', category: 'common', iconPlatform: 'openai' },
  { id: 'gemini', label: 'Gemini CLI', category: 'common', iconPlatform: 'gemini' },
  { id: 'grokbuild', label: 'Grok Build', category: 'common', iconPlatform: 'grok' },
  { id: 'dsh', label: 'DeepSeek Harness', category: 'common', iconPlatform: 'deepseek' },
  { id: 'claude-desktop', label: 'Claude Desktop', category: 'common', iconPlatform: 'anthropic' },
  { id: 'agy', label: 'Antigravity', category: 'common', iconPlatform: 'antigravity' },
  { id: 'kimi', label: 'Kimi Code', category: 'common', iconPlatform: 'kimi' },
  { id: 'mcode', label: 'MiniMax Code', category: 'common', iconPlatform: 'minimax' },
  { id: 'opencode', label: 'OpenCode', category: 'more', iconPlatform: 'opencode_go' },
  { id: 'openclaw', label: 'OpenClaw', category: 'more' },
  { id: 'hermes', label: 'Hermes', category: 'more' },
  { id: 'pi', label: 'Pi', category: 'more' },
  { id: 'omp', label: 'Oh My Pi', category: 'more' },
  { id: 'copilot', label: 'Copilot CLI', category: 'more' },
  { id: 'workbuddy', label: 'WorkBuddy', category: 'more' },
  { id: 'zcode', label: 'ZCode', category: 'more' }
] as const

export interface CcSwitchImportConfig {
  app: CcSwitchAppId
  endpoint: string
  model?: string
  apiFormat?: CcSwitchApiFormat
}

export interface CcSwitchImportDeeplinkInput {
  baseUrl: string
  platform?: GroupPlatform | null
  clientType?: CcSwitchClientType
  app?: CcSwitchAppId
  providerName: string
  apiKey: string
  usageScript: string
}

/**
 * Balance query CC Switch runs against the imported provider. CC Switch fills
 * `{{baseUrl}}` with the provider's base URL as stored — Codex imports carry
 * the root URL, Grok/multi-protocol imports carry `/v1`, WorkBuddy imports
 * carry `/v1/chat/completions`, Claude ones do not, and users may edit it
 * afterwards — then evaluates the script, so the URL strips trailing path
 * suffixes instead of blindly appending `/v1/usage`.
 */
export const CC_SWITCH_USAGE_SCRIPT = `({
    request: {
      url: "{{baseUrl}}".replace(/\\/+$/, "").replace(/\\/chat\\/completions$/, "").replace(/\\/v1$/, "") + "/v1/usage",
      method: "GET",
      headers: { "Authorization": "Bearer {{apiKey}}" }
    },
    extractor: function(response) {
      const remaining = response?.remaining ?? response?.quota?.remaining ?? response?.balance;
      const unit = response?.unit ?? response?.quota?.unit ?? "USD";
      return {
        isValid: response?.is_active ?? response?.isValid ?? true,
        remaining,
        unit
      };
    }
  })`

function withoutTrailingSlashes(baseUrl: string): string {
  return baseUrl.replace(/\/+$/, '')
}

function withV1Endpoint(baseUrl: string): string {
  const normalizedBaseUrl = withoutTrailingSlashes(baseUrl)
  return normalizedBaseUrl.endsWith('/v1') ? normalizedBaseUrl : `${normalizedBaseUrl}/v1`
}

function withChatCompletionsEndpoint(baseUrl: string): string {
  const normalizedBaseUrl = withoutTrailingSlashes(baseUrl)
  if (normalizedBaseUrl.endsWith('/chat/completions')) {
    return normalizedBaseUrl
  }
  return `${withV1Endpoint(normalizedBaseUrl)}/chat/completions`
}

function withAntigravityEndpoint(baseUrl: string): string {
  const normalizedBaseUrl = withoutTrailingSlashes(baseUrl)
  return normalizedBaseUrl.endsWith('/antigravity')
    ? normalizedBaseUrl
    : `${normalizedBaseUrl}/antigravity`
}

export function getDefaultCcSwitchApp(platform: GroupPlatform | undefined | null): CcSwitchAppId {
  switch (platform) {
    case 'openai':
      return 'codex'
    case 'gemini':
      return 'gemini'
    case 'grok':
      return 'grokbuild'
    case 'deepseek':
      return 'dsh'
    case 'kimi':
      return 'kimi'
    case 'minimax':
      return 'mcode'
    case 'opencode_go':
      return 'opencode'
    default:
      return 'claude'
  }
}

const PLATFORM_DEFAULT_MODELS: Record<string, string> = {
  openai: OPENAI_CC_SWITCH_CODEX_MODEL,
  composite: OPENAI_CC_SWITCH_CODEX_MODEL,
  grok: GROK_CC_SWITCH_MODEL,
  anthropic: 'claude-sonnet-4-6',
  antigravity: 'claude-sonnet-4-6',
  gemini: 'gemini-2.5-pro',
  deepseek: 'deepseek-v4-pro',
  kimi: 'kimi-k2.5',
  minimax: 'MiniMax-M3',
  zhipu: 'glm-4.7',
  opencode_go: 'glm-5.3',
  ollama_cloud: 'gpt-oss:120b'
}

const APP_FALLBACK_MODELS: Record<CcSwitchAppId, string | undefined> = {
  claude: undefined,
  'claude-desktop': undefined,
  gemini: undefined,
  agy: undefined,
  codex: OPENAI_CC_SWITCH_CODEX_MODEL,
  grokbuild: GROK_CC_SWITCH_MODEL,
  dsh: 'deepseek-v4-pro',
  kimi: 'kimi-k2.5',
  mcode: 'MiniMax-M3',
  zcode: 'glm-4.7',
  opencode: 'claude-sonnet-4-6',
  openclaw: 'claude-sonnet-4-6',
  hermes: 'claude-sonnet-4-6',
  pi: 'claude-sonnet-4-6',
  omp: 'claude-sonnet-4-6',
  copilot: 'claude-sonnet-4-6',
  workbuddy: 'claude-sonnet-4-6'
}

function resolveDefaultModel(
  app: CcSwitchAppId,
  platform: GroupPlatform | undefined | null
): string | undefined {
  if (app === 'claude' || app === 'claude-desktop' || app === 'gemini' || app === 'agy') {
    return undefined
  }
  if (platform && PLATFORM_DEFAULT_MODELS[platform]) {
    return PLATFORM_DEFAULT_MODELS[platform]
  }
  return APP_FALLBACK_MODELS[app] ?? 'claude-sonnet-4-6'
}

export function resolveCcSwitchImportConfig(
  platform: GroupPlatform | undefined | null,
  clientType: CcSwitchClientType | undefined,
  baseUrl: string,
  explicitApp?: CcSwitchAppId
): CcSwitchImportConfig {
  const effectivePlatform = platform || 'anthropic'
  const targetApp: CcSwitchAppId =
    explicitApp ??
    (effectivePlatform === 'antigravity'
      ? clientType === 'gemini'
        ? 'gemini'
        : 'claude'
      : effectivePlatform === 'composite'
        ? clientType === 'gemini'
          ? 'gemini'
          : clientType === 'codex-http' || clientType === 'codex-websocket'
            ? 'codex'
            : 'claude'
        : getDefaultCcSwitchApp(effectivePlatform))

  const model = resolveDefaultModel(targetApp, platform)

  switch (targetApp) {
    case 'claude':
    case 'claude-desktop':
    case 'gemini':
    case 'agy':
      return {
        app: targetApp,
        endpoint: effectivePlatform === 'antigravity' ? withAntigravityEndpoint(baseUrl) : baseUrl
      }
    case 'codex':
      return {
        app: 'codex',
        // CC Switch's Codex provider appends the OpenAI-compatible path itself.
        // Passing /v1 here can make the client request /v1/v1/....
        endpoint: withoutTrailingSlashes(baseUrl),
        model
      }
    case 'grokbuild':
      return {
        app: 'grokbuild',
        endpoint: withV1Endpoint(baseUrl),
        model
      }
    case 'workbuddy':
      return {
        app: 'workbuddy',
        endpoint: withChatCompletionsEndpoint(baseUrl),
        model
      }
    default: {
      const apiFormat: CcSwitchApiFormat | undefined =
        effectivePlatform === 'openai' || effectivePlatform === 'grok'
          ? 'openai_responses'
          : undefined
      return {
        app: targetApp,
        endpoint: withV1Endpoint(baseUrl),
        model,
        ...(apiFormat ? { apiFormat } : {})
      }
    }
  }
}

export function buildCcSwitchImportDeeplink(input: CcSwitchImportDeeplinkInput): string {
  const config = resolveCcSwitchImportConfig(
    input.platform,
    input.clientType,
    input.baseUrl,
    input.app
  )
  const entries: [string, string][] = [
    ['resource', 'provider'],
    ['app', config.app],
    ['name', input.providerName],
    ['homepage', input.baseUrl],
    ['endpoint', config.endpoint],
    ['apiKey', input.apiKey],
    ['configFormat', 'json'],
    ['usageEnabled', 'true'],
    ['usageScript', btoa(input.usageScript)],
    ['usageAutoInterval', '30']
  ]

  if (config.apiFormat) {
    entries.push(['apiFormat', config.apiFormat])
  }

  if (config.model) {
    entries.splice(2, 0, ['model', config.model])
  }

  if (config.app === 'codex') {
    // CC Switch's embedded-config import preserves provider auth and headers.
    // It deliberately leaves global [features] settings to the user.
    const transport = input.clientType === 'codex-http' || input.clientType === 'codex-websocket'
      ? `supports_websockets = ${input.clientType === 'codex-websocket'}\n`
      : ''
    const codexConfig = `model_provider = "sub2api"
model = ${JSON.stringify(config.model)}
web_search = "live"

[model_providers.sub2api]
name = "Sub2API"
base_url = ${JSON.stringify(config.endpoint)}
wire_api = "responses"
${transport}${buildCodexApiKeyAuthConfig(input.apiKey)}
`
    const payload = JSON.stringify({ config: codexConfig })
    const bytes = new TextEncoder().encode(payload)
    entries.push(['config', btoa(Array.from(bytes, (byte) => String.fromCharCode(byte)).join(''))])
  }

  return `ccswitch://v1/import?${new URLSearchParams(entries).toString()}`
}
