<template>
  <BaseDialog :show="show" :title="t('admin.groups.pricingOverridesTitle')" width="extra-wide" @close="handleClose">
    <div v-if="group" class="space-y-4">
      <!-- 分组信息 -->
      <div class="flex flex-wrap items-center gap-3 rounded-lg bg-gray-50 px-4 py-2.5 text-sm dark:bg-dark-700">
        <span class="inline-flex items-center gap-1.5" :class="platformColorClass">
          <PlatformIcon :platform="group.platform" size="sm" />
          {{ t('admin.groups.platforms.' + group.platform, platformLabel(group.platform)) }}
        </span>
        <span class="text-gray-400">|</span>
        <span class="font-medium text-gray-900 dark:text-white">{{ group.name }}</span>
        <span class="text-gray-400">|</span>
        <span class="text-gray-600 dark:text-gray-400">
          {{ t('admin.groups.rateMultiplier') }}: {{ group.rate_multiplier }}x
        </span>
      </div>

      <!-- 计费口径提示 -->
      <div class="rounded-lg border border-emerald-200 bg-emerald-50/70 px-3.5 py-2 text-xs text-emerald-800 dark:border-emerald-800/50 dark:bg-emerald-900/20 dark:text-emerald-300">
        {{ t('admin.groups.pricingOverridesHint') }}
      </div>

      <!-- 操作区：搜索添加用户 -->
      <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-600">
        <div class="mb-2 flex items-center justify-between gap-2">
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.groups.addUserPricing') }}
          </h4>
          <button
            v-if="localEntries.length > 0"
            type="button"
            :disabled="clearing"
            class="rounded-lg border border-red-200 bg-red-50 px-3 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-100 disabled:opacity-50 dark:border-red-800 dark:bg-red-900/20 dark:text-red-400 dark:hover:bg-red-900/40"
            @click="clearAllLocal"
          >
            <Icon v-if="clearing" name="refresh" size="xs" class="mr-1 inline animate-spin" />
            {{ t('admin.groups.clearAll') }}
          </button>
        </div>
        <div class="flex items-end gap-2">
          <div class="relative flex-1" @click.stop>
            <input
              v-model="searchQuery"
              type="text"
              autocomplete="off"
              class="input w-full"
              :placeholder="t('admin.groups.searchUserPlaceholder')"
              @input="handleSearchUsers"
              @focus="showDropdown = true"
            />
            <div
              v-if="showDropdown && searchResults.length > 0"
              class="absolute left-0 right-0 top-full z-20 mt-1 max-h-48 overflow-y-auto rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-500 dark:bg-dark-700"
            >
              <button
                v-for="user in searchResults"
                :key="user.id"
                type="button"
                class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-gray-50 dark:hover:bg-dark-600"
                @click="selectUser(user)"
              >
                <span class="text-gray-400">#{{ user.id }}</span>
                <span class="text-gray-900 dark:text-white">{{ user.username || user.email }}</span>
                <span v-if="user.username" class="text-xs text-gray-400">{{ user.email }}</span>
              </button>
            </div>
          </div>
          <button
            type="button"
            class="btn btn-primary shrink-0"
            :disabled="!selectedUser"
            @click="handleAddUser"
          >
            {{ t('common.add') }}
          </button>
        </div>
      </div>

      <!-- 加载状态 -->
      <div v-if="loading" class="flex justify-center py-8">
        <svg class="h-6 w-6 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
          <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
          <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
        </svg>
      </div>

      <!-- 主内容区：左侧用户列表 + 右侧定价卡片 -->
      <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-12">
        <!-- 用户列表 -->
        <div class="lg:col-span-4">
          <h4 class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.groups.pricingOverrides') }} ({{ localEntries.length }})
          </h4>
          <div
            v-if="localEntries.length === 0"
            class="rounded-lg border border-dashed border-gray-200 px-4 py-8 text-center text-sm text-gray-400 dark:border-dark-600 dark:text-gray-500"
          >
            {{ t('admin.groups.noPricingOverrides') }}
          </div>
          <div v-else class="max-h-[460px] space-y-1.5 overflow-y-auto pr-1">
            <div
              v-for="entry in localEntries"
              :key="entry.user_id"
              :class="[
                'flex cursor-pointer items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm transition-colors',
                activeUserId === entry.user_id
                  ? 'border-primary-500 bg-primary-50/60 dark:border-primary-500 dark:bg-primary-900/20'
                  : 'border-gray-200 bg-white hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:hover:bg-dark-700/60'
              ]"
              @click="activeUserId = entry.user_id"
            >
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span class="truncate font-medium text-gray-900 dark:text-white">
                    {{ entry.user_name || entry.user_email }}
                  </span>
                  <span class="shrink-0 text-xs text-gray-400">#{{ entry.user_id }}</span>
                </div>
                <div v-if="entry.user_name" class="truncate text-xs text-gray-500 dark:text-gray-400">
                  {{ entry.user_email }}
                </div>
                <div class="mt-1 flex items-center gap-1.5">
                  <span class="inline-flex rounded bg-emerald-100 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
                    {{ t('admin.groups.pricingRulesCount', { count: entry.pricing.length }) }}
                  </span>
                  <span v-if="entry.user_notes" class="truncate text-[11px] text-gray-400" :title="entry.user_notes">
                    {{ entry.user_notes }}
                  </span>
                </div>
              </div>
              <button
                type="button"
                class="shrink-0 rounded p-1 text-gray-400 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                @click.stop="removeUser(entry.user_id)"
              >
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </div>
        </div>

        <!-- 当前选中用户的专属定价规则 -->
        <div class="lg:col-span-8">
          <div
            v-if="!activeEntry"
            class="flex h-full min-h-[240px] items-center justify-center rounded-lg border border-dashed border-gray-200 p-6 text-center text-sm text-gray-400 dark:border-dark-600 dark:text-gray-500"
          >
            {{ t('admin.groups.selectUserToEditPricing') }}
          </div>
          <div v-else class="space-y-3 rounded-lg border border-gray-200 p-3.5 dark:border-dark-600">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 pb-2.5 dark:border-dark-600">
              <div class="min-w-0">
                <div class="flex items-center gap-2 text-sm font-medium text-gray-900 dark:text-white">
                  <span class="truncate">{{ activeEntry.user_name || activeEntry.user_email }}</span>
                  <span class="text-xs text-gray-400">#{{ activeEntry.user_id }}</span>
                </div>
                <div v-if="activeEntry.user_name" class="text-xs text-gray-500 dark:text-gray-400">
                  {{ activeEntry.user_email }}
                </div>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  :disabled="importing"
                  class="btn btn-secondary btn-sm inline-flex items-center gap-1"
                  @click="handleImportFromGroupOrChannel"
                >
                  <Icon v-if="importing" name="refresh" size="xs" class="animate-spin" />
                  <Icon v-else name="download" size="xs" />
                  {{ t('admin.groups.importFromGroupOrChannel') }}
                </button>
                <button
                  type="button"
                  class="btn btn-primary btn-sm inline-flex items-center gap-1"
                  @click="addPricingRule"
                >
                  <Icon name="plus" size="xs" />
                  {{ t('admin.groups.addPricingRule') }}
                </button>
              </div>
            </div>

            <div
              v-if="activeEntry.pricing.length === 0"
              class="rounded-lg border border-dashed border-gray-200 px-4 py-8 text-center text-sm text-gray-400 dark:border-dark-600 dark:text-gray-500"
            >
              {{ t('admin.groups.noPricingOverrides') }}
            </div>

            <div v-else class="max-h-[420px] space-y-3 overflow-y-auto pr-1">
              <PricingEntryCard
                v-for="(rule, index) in activeEntry.pricing"
                :key="`${activeEntry.user_id}-${index}`"
                :entry="rule"
                :platform="group.platform"
                hide-token-intervals
                @update="updatePricingRule(index, $event)"
                @remove="removePricingRule(index)"
              />
            </div>
          </div>
        </div>
      </div>

      <!-- 底部 -->
      <div class="flex items-center gap-3 border-t border-gray-200 pt-4 dark:border-dark-600">
        <template v-if="isDirty">
          <span class="text-xs text-amber-600 dark:text-amber-400">{{ t('admin.groups.unsavedChanges') }}</span>
          <button
            type="button"
            class="text-xs font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
            @click="handleCancel"
          >
            {{ t('admin.groups.revertChanges') }}
          </button>
        </template>
        <div class="ml-auto flex items-center gap-3">
          <button type="button" class="btn btn-sm px-4 py-1.5" @click="handleClose">
            {{ t('common.close') }}
          </button>
          <button
            v-if="isDirty"
            type="button"
            class="btn btn-primary btn-sm px-4 py-1.5"
            :disabled="saving"
            @click="handleSave"
          >
            <Icon v-if="saving" name="refresh" size="sm" class="mr-1 animate-spin" />
            {{ t('common.save') }}
          </button>
        </div>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type { ChannelModelPricing } from '@/api/admin/channels'
import type { GroupPricingOverrideEntry } from '@/api/admin/groups'
import type { AdminGroup, AdminUser } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import PricingEntryCard from '@/components/admin/channel/PricingEntryCard.vue'
import {
  apiIntervalsToForm,
  createDefaultTimePricingForm,
  formIntervalsToAPI,
  formReasoningEffortMultipliersToAPI,
  mTokToPerToken,
  perTokenToMTok,
  toNullableNumber,
  validateReasoningEffortMultipliers,
  type PricingFormEntry
} from '@/components/admin/channel/types'
import { platformLabel } from '@/utils/platformColors'
import { extractApiErrorMessage } from '@/utils/apiError'

interface LocalUserPricingEntry {
  user_id: number
  user_name: string
  user_email: string
  user_notes: string
  user_status: string
  pricing: PricingFormEntry[]
}

const props = defineProps<{
  show: boolean
  group: AdminGroup | null
}>()

const emit = defineEmits<{
  close: []
  success: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const saving = ref(false)
const clearing = ref(false)
const importing = ref(false)
const serverSnapshot = ref('')
const serverEntries = ref<GroupPricingOverrideEntry[]>([])
const localEntries = ref<LocalUserPricingEntry[]>([])
const activeUserId = ref<number | null>(null)
const searchQuery = ref('')
const searchResults = ref<AdminUser[]>([])
const showDropdown = ref(false)
const selectedUser = ref<AdminUser | null>(null)

let searchTimeout: ReturnType<typeof setTimeout>
let loadVersion = 0

const platformColorClass = computed(() => {
  switch (props.group?.platform) {
    case 'anthropic': return 'text-orange-700 dark:text-orange-400'
    case 'openai': return 'text-emerald-700 dark:text-emerald-400'
    case 'antigravity': return 'text-purple-700 dark:text-purple-400'
    default: return 'text-blue-700 dark:text-blue-400'
  }
})

const emptyPricingEntry = (): PricingFormEntry => ({
  models: [],
  billing_mode: 'per_request',
  input_price: null,
  output_price: null,
  cache_write_price: null,
  cache_write_1h_price: null,
  cache_write_12h_price: null,
  cache_read_price: null,
  reasoning_effort_multipliers: null,
  image_input_price: null,
  image_output_price: null,
  per_request_price: null,
  intervals: [],
  time_pricing: createDefaultTimePricingForm()
})

const apiPricingToForm = (pricing: ChannelModelPricing[] | undefined): PricingFormEntry[] =>
  (pricing || []).map((entry) => ({
    models: [...(entry.models || [])],
    billing_mode: entry.billing_mode || 'token',
    input_price: perTokenToMTok(entry.input_price),
    output_price: perTokenToMTok(entry.output_price),
    cache_write_price: perTokenToMTok(entry.cache_write_price),
    cache_write_1h_price: perTokenToMTok(entry.cache_write_1h_price ?? null),
    cache_write_12h_price: perTokenToMTok(entry.cache_write_12h_price ?? null),
    cache_read_price: perTokenToMTok(entry.cache_read_price),
    reasoning_effort_multipliers: entry.reasoning_effort_multipliers
      ? { ...entry.reasoning_effort_multipliers }
      : null,
    image_input_price: perTokenToMTok(entry.image_input_price),
    image_output_price: perTokenToMTok(entry.image_output_price),
    per_request_price: entry.per_request_price ?? null,
    intervals:
      (entry.billing_mode || 'token') === 'token'
        ? []
        : apiIntervalsToForm(entry.intervals || []),
    time_pricing: createDefaultTimePricingForm()
  }))

const formPricingToAPI = (
  platform: string,
  pricing: PricingFormEntry[]
): ChannelModelPricing[] =>
  pricing.map((entry) => ({
    platform,
    models: entry.models.map((m) => m.trim()).filter(Boolean),
    billing_mode: entry.billing_mode || 'token',
    input_price: mTokToPerToken(entry.input_price),
    output_price: mTokToPerToken(entry.output_price),
    cache_write_price: mTokToPerToken(entry.cache_write_price),
    cache_write_1h_price: mTokToPerToken(entry.cache_write_1h_price ?? null),
    cache_write_12h_price: mTokToPerToken(entry.cache_write_12h_price ?? null),
    cache_read_price: mTokToPerToken(entry.cache_read_price),
    reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(
      entry.reasoning_effort_multipliers
    ),
    image_input_price: mTokToPerToken(entry.image_input_price),
    image_output_price: mTokToPerToken(entry.image_output_price),
    per_request_price: toNullableNumber(entry.per_request_price),
    intervals:
      entry.billing_mode === 'token'
        ? []
        : formIntervalsToAPI(entry.intervals || []),
    time_pricing: null
  }))

const toLocalEntries = (entries: GroupPricingOverrideEntry[]): LocalUserPricingEntry[] =>
  entries.map((e) => ({
    user_id: e.user_id,
    user_name: e.user_name,
    user_email: e.user_email,
    user_notes: e.user_notes,
    user_status: e.user_status,
    pricing: apiPricingToForm(e.model_pricing)
  }))

const serializeLocal = (entries: LocalUserPricingEntry[]): string => {
  const platform = props.group?.platform || ''
  return JSON.stringify(
    entries.map((e) => ({
      user_id: e.user_id,
      model_pricing: formPricingToAPI(platform, e.pricing)
    }))
  )
}

const activeEntry = computed(() =>
  localEntries.value.find((e) => e.user_id === activeUserId.value) ?? null
)

const isDirty = computed(() => serializeLocal(localEntries.value) !== serverSnapshot.value)

const loadEntries = async () => {
  if (!props.group) return
  const version = loadVersion
  loading.value = true
  serverEntries.value = []
  localEntries.value = []
  activeUserId.value = null
  try {
    const entries = await adminAPI.groups.getGroupPricingOverrides(props.group.id)
    if (version !== loadVersion) return
    serverEntries.value = entries
    localEntries.value = toLocalEntries(entries)
    serverSnapshot.value = serializeLocal(localEntries.value)
    activeUserId.value = localEntries.value[0]?.user_id ?? null
  } catch (error) {
    if (version !== loadVersion) return
    appStore.showError(t('admin.groups.failedToLoad'))
    console.error('Error loading pricing overrides:', error)
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

watch([() => props.show, () => props.group?.id], ([show]) => {
  loadVersion++
  if (show && props.group) {
    searchQuery.value = ''
    searchResults.value = []
    selectedUser.value = null
    loadEntries()
  }
})

const handleSearchUsers = () => {
  clearTimeout(searchTimeout)
  selectedUser.value = null
  if (!searchQuery.value.trim()) {
    searchResults.value = []
    showDropdown.value = false
    return
  }
  searchTimeout = setTimeout(async () => {
    try {
      const res = await adminAPI.users.list(1, 10, { search: searchQuery.value.trim() })
      searchResults.value = res.items
      showDropdown.value = true
    } catch {
      searchResults.value = []
    }
  }, 300)
}

const selectUser = (user: AdminUser) => {
  selectedUser.value = user
  searchQuery.value = user.email
  showDropdown.value = false
  searchResults.value = []
}

const handleAddUser = () => {
  if (!selectedUser.value) return
  const user = selectedUser.value
  const existing = localEntries.value.find((e) => e.user_id === user.id)
  if (existing) {
    activeUserId.value = existing.user_id
  } else {
    localEntries.value.push({
      user_id: user.id,
      user_name: user.username || '',
      user_email: user.email,
      user_notes: user.notes || '',
      user_status: user.status || 'active',
      pricing: []
    })
    activeUserId.value = user.id
  }
  searchQuery.value = ''
  selectedUser.value = null
}

const removeUser = (userId: number) => {
  localEntries.value = localEntries.value.filter((e) => e.user_id !== userId)
  if (activeUserId.value === userId) {
    activeUserId.value = localEntries.value[0]?.user_id ?? null
  }
}

const addPricingRule = () => {
  if (!activeEntry.value) return
  activeEntry.value.pricing.push(emptyPricingEntry())
}

const updatePricingRule = (index: number, updated: PricingFormEntry) => {
  if (!activeEntry.value) return
  activeEntry.value.pricing[index] = updated
}

const removePricingRule = (index: number) => {
  if (!activeEntry.value) return
  activeEntry.value.pricing.splice(index, 1)
}

const handleImportFromGroupOrChannel = async () => {
  if (!props.group || !activeEntry.value || importing.value) return
  importing.value = true
  try {
    const groupPricing = Array.isArray(props.group.model_pricing) ? props.group.model_pricing : []
    const imported: ChannelModelPricing[] = [...groupPricing]
    const seenModels = new Set(
      groupPricing.flatMap((p) => (p.models || []).map((m) => m.trim().toLowerCase()))
    )

    try {
      const chRes = await adminAPI.channels.list(1, 200)
      const matchedChannels = (chRes.items || []).filter(
        (ch) => Array.isArray(ch.group_ids) && ch.group_ids.includes(props.group!.id)
      )
      for (const ch of matchedChannels) {
        for (const p of ch.model_pricing || []) {
          if (p.platform && p.platform !== props.group.platform) continue
          const remainingModels = (p.models || []).filter(
            (m) => !seenModels.has(m.trim().toLowerCase())
          )
          if (remainingModels.length === 0) continue
          for (const m of remainingModels) {
            seenModels.add(m.trim().toLowerCase())
          }
          imported.push({
            ...p,
            models: remainingModels,
            time_pricing: null
          })
        }
      }
    } catch {
      // 渠道列表拉取失败时仍可使用分组自带定价
    }

    if (imported.length === 0) {
      appStore.showInfo(t('admin.groups.noPricingToImport'))
      return
    }

    activeEntry.value.pricing.push(...apiPricingToForm(imported))
    appStore.showSuccess(t('admin.groups.importedPricingCount', { count: imported.length }))
  } finally {
    importing.value = false
  }
}

const clearAllLocal = async () => {
  if (!props.group || clearing.value) return
  clearing.value = true
  try {
    await adminAPI.groups.clearGroupPricingOverrides(props.group.id)
    localEntries.value = []
    serverEntries.value = []
    serverSnapshot.value = serializeLocal([])
    activeUserId.value = null
    appStore.showSuccess(t('admin.groups.pricingCleared'))
    emit('success')
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.groups.failedToSave')))
    console.error('Error clearing pricing overrides:', error)
  } finally {
    clearing.value = false
  }
}

const handleCancel = () => {
  localEntries.value = toLocalEntries(serverEntries.value)
  if (!localEntries.value.some((e) => e.user_id === activeUserId.value)) {
    activeUserId.value = localEntries.value[0]?.user_id ?? null
  }
}

const handleSave = async () => {
  if (!props.group) return
  const platform = props.group.platform
  for (const entry of localEntries.value) {
    for (const rule of entry.pricing) {
      const models = rule.models.map((m) => m.trim()).filter(Boolean)
      if (models.length === 0) {
        activeUserId.value = entry.user_id
        appStore.showError(t('admin.groups.pricingModelsRequired'))
        return
      }
      const errMsg = validateReasoningEffortMultipliers(rule.reasoning_effort_multipliers, t)
      if (errMsg) {
        activeUserId.value = entry.user_id
        appStore.showError(errMsg)
        return
      }
    }
  }

  saving.value = true
  try {
    const payload = localEntries.value
      .filter((e) => e.pricing.length > 0)
      .map((e) => ({
        user_id: e.user_id,
        model_pricing: formPricingToAPI(platform, e.pricing)
      }))
    await adminAPI.groups.batchSetGroupPricingOverrides(props.group.id, payload)
    appStore.showSuccess(t('admin.groups.pricingSaved'))
    emit('success')
    emit('close')
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.groups.failedToSave')))
    console.error('Error saving pricing overrides:', error)
  } finally {
    saving.value = false
  }
}

const handleClose = () => {
  if (isDirty.value) {
    localEntries.value = toLocalEntries(serverEntries.value)
  }
  emit('close')
}

const handleClickOutside = () => { showDropdown.value = false }
if (typeof document !== 'undefined') {
  document.addEventListener('click', handleClickOutside)
}
onUnmounted(() => {
  loadVersion++
  clearTimeout(searchTimeout)
  document.removeEventListener('click', handleClickOutside)
})
</script>
