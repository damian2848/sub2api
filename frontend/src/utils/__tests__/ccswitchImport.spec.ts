import { describe, expect, it } from 'vitest'
import {
  CC_SWITCH_APP_OPTIONS,
  CC_SWITCH_USAGE_SCRIPT,
  GROK_CC_SWITCH_MODEL,
  OPENAI_CC_SWITCH_CODEX_MODEL,
  buildCcSwitchImportDeeplink,
  getDefaultCcSwitchApp,
  type CcSwitchAppId
} from '@/utils/ccswitchImport'
import type { GroupPlatform } from '@/types'

function paramsFromDeeplink(deeplink: string): URLSearchParams {
  const query = deeplink.split('?')[1] || ''
  return new URLSearchParams(query)
}

describe('ccswitchImport utils', () => {
  it('defaults OpenAI CC Switch imports to the current Codex model', () => {
    expect(OPENAI_CC_SWITCH_CODEX_MODEL).toBe('gpt-6.1-sol')
  })

  it('defaults Grok Build imports to the current Grok model', () => {
    expect(GROK_CC_SWITCH_MODEL).toBe('grok-4.5')
  })

  const baseInput = {
    baseUrl: 'https://api.example.com',
    providerName: 'Sub2API',
    apiKey: 'sk-test',
    usageScript: 'return true'
  }

  it.each([
    ['https://api.example.com', 'https://api.example.com'],
    ['https://api.example.com/', 'https://api.example.com'],
    ['https://api.example.com/v1', 'https://api.example.com/v1'],
    ['https://api.example.com/v1/', 'https://api.example.com/v1']
  ])('keeps Codex imports on the configured endpoint for base URL %s', (baseUrl, endpoint) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl,
        platform: 'openai',
        clientType: 'claude'
      })
    )

    expect(params.get('resource')).toBe('provider')
    expect(params.get('app')).toBe('codex')
    expect(params.get('endpoint')).toBe(endpoint)
    expect(params.get('model')).toBe(OPENAI_CC_SWITCH_CODEX_MODEL)
    expect(atob(params.get('usageScript') || '')).toBe(baseInput.usageScript)
    const payload = JSON.parse(atob(params.get('config') || '')) as { config: string }
    expect(params.get('configFormat')).toBe('json')
    expect(payload.config).toContain(`base_url = "${endpoint}"`)
    expect(payload.config).toContain(`model = "${OPENAI_CC_SWITCH_CODEX_MODEL}"`)
    expect(payload.config.split('[model_providers.')[0]).toContain('web_search = "live"')
    expect(payload.config).toContain('requires_openai_auth = false')
    expect(payload.config).not.toContain('supports_websockets')
    expect(payload.config).toContain('experimental_bearer_token = "sk-test"')
    expect(payload.config).toContain('"x-openai-actor-authorization" = "local-image-extension"')
    // Global feature choices are preserved by CC Switch, not imported per provider.
    expect(payload.config).not.toContain('[features]')
  })

  it('encodes embedded Codex configuration as UTF-8 and escapes TOML strings', () => {
    const apiKey = 'sk-"test\\key'
    const params = paramsFromDeeplink(buildCcSwitchImportDeeplink({
      ...baseInput,
      apiKey,
      baseUrl: 'https://example.com/网关',
      platform: 'openai',
      clientType: 'claude'
    }))
    const bytes = Uint8Array.from(atob(params.get('config') || ''), (char) => char.charCodeAt(0))
    const payload = JSON.parse(new TextDecoder().decode(bytes)) as { config: string }
    expect(payload.config).toContain('base_url = "https://example.com/网关"')
    expect(payload.config).toContain(`experimental_bearer_token = ${JSON.stringify(apiKey)}`)
    expect(params.get('apiKey')).toBe(apiKey)
  })

  it.each([
    'https://api.example.com',
    'https://api.example.com/',
    'https://api.example.com/v1',
    'https://api.example.com/v1/'
  ])('imports Grok Build with one /v1 suffix for base URL %s', (baseUrl) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl,
        platform: 'grok',
        clientType: 'claude'
      })
    )

    expect(params.get('app')).toBe('grokbuild')
    expect(params.get('endpoint')).toBe('https://api.example.com/v1')
    expect(params.get('model')).toBe(GROK_CC_SWITCH_MODEL)
    expect(params.has('config')).toBe(false)
  })

  it.each([
    { platform: 'anthropic' as GroupPlatform, clientType: 'claude' as const, app: 'claude' },
    { platform: 'gemini' as GroupPlatform, clientType: 'gemini' as const, app: 'gemini' }
  ])('does not add a model parameter for $platform imports', ({ platform, clientType, app }) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform,
        clientType
      })
    )

    expect(params.get('app')).toBe(app)
    expect(params.get('endpoint')).toBe(baseInput.baseUrl)
    expect(params.has('model')).toBe(false)
    expect(params.has('config')).toBe(false)
  })

  it('keeps Antigravity imports on the selected client endpoint without a model parameter', () => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'antigravity',
        clientType: 'gemini'
      })
    )

    expect(params.get('app')).toBe('gemini')
    expect(params.get('endpoint')).toBe(`${baseInput.baseUrl}/antigravity`)
    expect(params.has('model')).toBe(false)
    expect(params.has('config')).toBe(false)
  })

  it('lists 17 unique deeplink-importable CC Switch apps and excludes codebuddy', () => {
    const ids = CC_SWITCH_APP_OPTIONS.map((item) => item.id)
    expect(ids).toHaveLength(17)
    expect(new Set(ids).size).toBe(17)
    expect(ids).not.toContain('codebuddy')
  })

  it.each([
    ['anthropic', 'claude'],
    ['openai', 'codex'],
    ['gemini', 'gemini'],
    ['grok', 'grokbuild'],
    ['deepseek', 'dsh'],
    ['kimi', 'kimi'],
    ['minimax', 'mcode'],
    ['opencode_go', 'opencode'],
    ['antigravity', 'claude'],
    ['zhipu', 'claude'],
    ['composite', 'claude'],
    [null, 'claude'],
    [undefined, 'claude']
  ] as Array<[GroupPlatform | null | undefined, CcSwitchAppId]>)(
    'recommends %s -> %s as default CC Switch app',
    (platform, expectedApp) => {
      expect(getDefaultCcSwitchApp(platform)).toBe(expectedApp)
    }
  )

  it('allows explicit app override across platforms', () => {
    const geminiToClaude = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'gemini',
        app: 'claude'
      })
    )
    expect(geminiToClaude.get('app')).toBe('claude')
    expect(geminiToClaude.get('endpoint')).toBe(baseInput.baseUrl)
    expect(geminiToClaude.has('model')).toBe(false)
    expect(geminiToClaude.has('apiFormat')).toBe(false)

    const geminiToCodex = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'gemini',
        app: 'codex'
      })
    )
    expect(geminiToCodex.get('app')).toBe('codex')
    expect(geminiToCodex.get('endpoint')).toBe(baseInput.baseUrl)
    expect(geminiToCodex.get('model')).toBe('gemini-2.5-pro')
    expect(geminiToCodex.has('config')).toBe(true)

    const geminiToDsh = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'gemini',
        app: 'dsh'
      })
    )
    expect(geminiToDsh.get('app')).toBe('dsh')
    expect(geminiToDsh.get('endpoint')).toBe('https://api.example.com/v1')
    expect(geminiToDsh.get('model')).toBe('gemini-2.5-pro')
    expect(geminiToDsh.has('apiFormat')).toBe(false)

    const anthropicToClaudeDesktop = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'anthropic',
        app: 'claude-desktop'
      })
    )
    expect(anthropicToClaudeDesktop.get('app')).toBe('claude-desktop')
    expect(anthropicToClaudeDesktop.get('endpoint')).toBe(baseInput.baseUrl)
    expect(anthropicToClaudeDesktop.has('model')).toBe(false)

    const antigravityToAgy = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'antigravity',
        app: 'agy'
      })
    )
    expect(antigravityToAgy.get('app')).toBe('agy')
    expect(antigravityToAgy.get('endpoint')).toBe('https://api.example.com/antigravity')
    expect(antigravityToAgy.has('model')).toBe(false)
  })

  it.each([
    'dsh',
    'kimi',
    'mcode',
    'pi',
    'omp',
    'copilot',
    'workbuddy',
    'zcode'
  ] as CcSwitchAppId[])('always emits a non-empty model parameter for required-model app %s', (app) => {
    for (const platform of ['anthropic', 'deepseek', null, undefined] as Array<GroupPlatform | null | undefined>) {
      const params = paramsFromDeeplink(
        buildCcSwitchImportDeeplink({
          ...baseInput,
          platform,
          app
        })
      )
      expect(params.get('app')).toBe(app)
      expect(params.get('model')?.trim()).toBeTruthy()
    }
  })

  it.each([
    'https://api.example.com',
    'https://api.example.com/',
    'https://api.example.com/v1',
    'https://api.example.com/v1/chat/completions',
    'https://api.example.com/v1/chat/completions/'
  ])('normalizes WorkBuddy endpoint to one /v1/chat/completions suffix for %s', (baseUrl) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl,
        platform: 'anthropic',
        app: 'workbuddy'
      })
    )
    expect(params.get('app')).toBe('workbuddy')
    expect(params.get('endpoint')).toBe('https://api.example.com/v1/chat/completions')
    expect(params.get('model')).toBe('claude-sonnet-4-6')
    expect(params.has('apiFormat')).toBe(false)
  })

  it.each([
    { platform: 'openai' as GroupPlatform, app: 'dsh' as CcSwitchAppId, apiFormat: 'openai_responses', model: OPENAI_CC_SWITCH_CODEX_MODEL },
    { platform: 'grok' as GroupPlatform, app: 'openclaw' as CcSwitchAppId, apiFormat: 'openai_responses', model: GROK_CC_SWITCH_MODEL },
    { platform: 'openai' as GroupPlatform, app: 'opencode' as CcSwitchAppId, apiFormat: 'openai_responses', model: OPENAI_CC_SWITCH_CODEX_MODEL },
    { platform: 'deepseek' as GroupPlatform, app: 'dsh' as CcSwitchAppId, apiFormat: null, model: 'deepseek-v4-pro' },
    { platform: 'anthropic' as GroupPlatform, app: 'hermes' as CcSwitchAppId, apiFormat: null, model: 'claude-sonnet-4-6' }
  ])('sets apiFormat=$apiFormat for $platform -> $app', ({ platform, app, apiFormat, model }) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform,
        app
      })
    )
    expect(params.get('app')).toBe(app)
    expect(params.get('endpoint')).toBe('https://api.example.com/v1')
    expect(params.get('model')).toBe(model)
    expect(params.get('apiFormat')).toBe(apiFormat)
  })

  it('imports composite keys as Claude Code when Claude Code is chosen', () => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'composite',
        clientType: 'claude'
      })
    )

    expect(params.get('app')).toBe('claude')
    expect(params.get('endpoint')).toBe(baseInput.baseUrl)
    expect(params.has('model')).toBe(false)
    expect(params.has('config')).toBe(false)
  })

  it('imports composite keys as Gemini CLI when Gemini CLI is chosen', () => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'composite',
        clientType: 'gemini'
      })
    )

    expect(params.get('app')).toBe('gemini')
    expect(params.get('endpoint')).toBe(baseInput.baseUrl)
    expect(params.has('config')).toBe(false)
  })

  it('imports composite keys as Codex over HTTP when Codex is chosen', () => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl: 'https://api.example.com/',
        platform: 'composite',
        clientType: 'codex-http'
      })
    )

    expect(params.get('app')).toBe('codex')
    expect(params.get('endpoint')).toBe('https://api.example.com')
    expect(params.get('model')).toBe(OPENAI_CC_SWITCH_CODEX_MODEL)
    const payload = JSON.parse(atob(params.get('config') || '')) as { config: string }
    expect(payload.config).toContain('base_url = "https://api.example.com"')
    expect(payload.config).toContain(`model = "${OPENAI_CC_SWITCH_CODEX_MODEL}"`)
    expect(payload.config).toContain('wire_api = "responses"')
    expect(payload.config).toContain('\nsupports_websockets = false\n')
    expect(payload.config).toContain('experimental_bearer_token = "sk-test"')
  })
})

describe('CC Switch usage script', () => {
  // Mirrors CC Switch: substitute the template vars as text, evaluate, read request.url.
  function usageUrlFor(baseUrl: string): string {
    const script = CC_SWITCH_USAGE_SCRIPT.split('{{baseUrl}}').join(baseUrl).split('{{apiKey}}').join('sk-test')
    // eslint-disable-next-line no-new-func
    const config = new Function(`return ${script}`)() as { request: { url: string } }
    return config.request.url
  }

  it.each([
    'https://api.example.com',
    'https://api.example.com/',
    'https://api.example.com/v1',
    'https://api.example.com/v1/',
    'https://api.example.com/v1/chat/completions',
    'https://api.example.com/v1/chat/completions/'
  ])('queries exactly one /v1/usage for base URL %s', (baseUrl) => {
    expect(usageUrlFor(baseUrl)).toBe('https://api.example.com/v1/usage')
  })

  it('works against the endpoint every CC Switch app import stores', () => {
    for (const option of CC_SWITCH_APP_OPTIONS) {
      const endpoint = paramsFromDeeplink(
        buildCcSwitchImportDeeplink({
          baseUrl: 'https://api.example.com',
          platform: 'anthropic',
          app: option.id,
          providerName: 'Sub2API',
          apiKey: 'sk-test',
          usageScript: CC_SWITCH_USAGE_SCRIPT
        })
      ).get('endpoint') as string
      expect(usageUrlFor(endpoint)).toBe('https://api.example.com/v1/usage')
    }
  })

  it('works against the endpoint every platform import stores', () => {
    for (const platform of ['anthropic', 'openai', 'grok', 'gemini'] as GroupPlatform[]) {
      const endpoint = paramsFromDeeplink(
        buildCcSwitchImportDeeplink({
          baseUrl: 'https://api.example.com',
          platform,
          clientType: platform === 'gemini' ? 'gemini' : 'claude',
          providerName: 'Sub2API',
          apiKey: 'sk-test',
          usageScript: CC_SWITCH_USAGE_SCRIPT
        })
      ).get('endpoint') as string
      expect(usageUrlFor(endpoint)).toBe('https://api.example.com/v1/usage')
    }
  })
})
