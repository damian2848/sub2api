import type { Account } from '@/types'

/** Per-group model limits keyed by group ID; a missing group means no limit. */
export type GroupAllowedModels = Record<number, string[]>

/** Reads the per-group model limits stored on the account's group bindings. */
export function groupAllowedModelsFromAccount(account: Pick<Account, 'account_groups'> | null | undefined): GroupAllowedModels {
  const limits: GroupAllowedModels = {}
  for (const binding of account?.account_groups ?? []) {
    if (binding.allowed_models && binding.allowed_models.length > 0) {
      limits[binding.group_id] = [...binding.allowed_models]
    }
  }
  return limits
}

/**
 * Builds the update payload: only groups the account stays bound to, and only
 * non-empty lists. The backend treats every group left out as unrestricted.
 */
export function buildGroupAllowedModelsPayload(groupIds: number[], limits: GroupAllowedModels): GroupAllowedModels {
  const payload: GroupAllowedModels = {}
  for (const groupId of groupIds) {
    const models = (limits[groupId] ?? []).map((model) => model.trim()).filter(Boolean)
    if (models.length > 0) {
      payload[groupId] = [...new Set(models)]
    }
  }
  return payload
}

/** Per-group cache billing disable switch keyed by group ID; missing or false means normal billing. */
export type GroupDisableCacheBilling = Record<number, boolean>

/** Reads the per-group disable_cache_billing flags stored on the account's group bindings. */
export function groupDisableCacheBillingFromAccount(
  account: Pick<Account, 'account_groups'> | null | undefined
): GroupDisableCacheBilling {
  const disabled: GroupDisableCacheBilling = {}
  for (const binding of account?.account_groups ?? []) {
    if (binding.disable_cache_billing) {
      disabled[binding.group_id] = true
    }
  }
  return disabled
}

/**
 * Builds the update payload for per-group disable_cache_billing: only groups
 * the account stays bound to and explicitly enabled. The backend treats every
 * group left out as false (normal cache billing).
 */
export function buildGroupDisableCacheBillingPayload(
  groupIds: number[],
  disabled: GroupDisableCacheBilling
): GroupDisableCacheBilling {
  const payload: GroupDisableCacheBilling = {}
  for (const groupId of groupIds) {
    if (disabled[groupId]) {
      payload[groupId] = true
    }
  }
  return payload
}
