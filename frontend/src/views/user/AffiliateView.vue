<template>
  <AppLayout>
    <template #actions>
      <button
        class="btn btn-primary"
        type="button"
        :title="t('affiliate.transfer.description')"
        :disabled="!detail || transferring || detail.aff_quota <= 0"
        @click="transferQuota"
      >
        <Icon :name="transferring ? 'refresh' : 'dollar'" size="sm" :class="{ 'animate-spin': transferring }" />
        {{ transferring ? t('affiliate.transfer.transferring') : t('affiliate.transfer.button') }}
      </button>
    </template>

    <div v-if="loading" class="card flex justify-center py-12" role="status">
      <Icon name="refresh" class="animate-spin text-primary-600" size="lg" />
      <span class="sr-only">{{ t('common.loading') }}</span>
    </div>
    <div v-else-if="detail" class="space-y-5">
      <dl class="grid min-w-0 grid-cols-2 gap-3 lg:grid-cols-4 lg:gap-4">
        <div class="card min-h-[110px] min-w-0 p-4 lg:min-h-[126px] lg:px-5">
          <dt class="flex items-center gap-2 text-[13px] text-gray-500 dark:text-dark-400" :title="t('affiliate.stats.rebateRateHint')">
            <GlyphIcon name="chart" :index="0" />
            {{ t('affiliate.stats.rebateRate') }}
          </dt>
          <dd class="mt-1 text-2xl font-semibold tabular-nums sm:text-[28px]">{{ formattedRebateRate }}%</dd>
        </div>
        <div class="card min-h-[110px] min-w-0 p-4 lg:min-h-[126px] lg:px-5">
          <dt class="flex items-center gap-2 text-[13px] text-gray-500 dark:text-dark-400">
            <GlyphIcon name="users" :index="1" />
            {{ t('affiliate.stats.invitedUsers') }}
          </dt>
          <dd class="mt-1 break-words text-2xl font-semibold tabular-nums sm:text-[28px]">
            {{ formatCount(detail.aff_count) }}
          </dd>
        </div>
        <div class="card min-h-[110px] min-w-0 p-4 lg:min-h-[126px] lg:px-5">
          <dt class="flex items-center gap-2 text-[13px] text-gray-500 dark:text-dark-400">
            <GlyphIcon name="dollar" :index="2" />
            {{ t('affiliate.stats.availableQuota') }}
          </dt>
          <dd class="mt-1 break-words text-2xl font-semibold tabular-nums sm:text-[28px]">
            {{ formatCurrency(detail.aff_quota) }}
          </dd>
          <dd v-if="detail.aff_quota <= 0" class="mt-1 text-xs text-gray-500 dark:text-dark-400">
            {{ t('affiliate.transfer.empty') }}
          </dd>
        </div>
        <div class="card min-h-[110px] min-w-0 p-4 lg:min-h-[126px] lg:px-5">
          <dt class="flex items-center gap-2 text-[13px] text-gray-500 dark:text-dark-400">
            <GlyphIcon name="creditCard" :index="3" />
            {{ t('affiliate.stats.totalQuota') }}
          </dt>
          <dd class="mt-1 break-words text-2xl font-semibold tabular-nums sm:text-[28px]">
            {{ formatCurrency(detail.aff_history_quota) }}
          </dd>
          <dd v-if="detail.aff_frozen_quota > 0" class="mt-1 text-xs text-gray-500 dark:text-dark-400">
            {{ t('affiliate.stats.frozenQuota') }} {{ formatCurrency(detail.aff_frozen_quota) }}
          </dd>
        </div>
      </dl>

      <div class="grid gap-5 xl:grid-cols-[minmax(0,1fr)_36.6%]">
        <section class="card min-w-0 space-y-5 p-5 sm:p-6">
          <div v-for="entry in invitationFields" :key="entry.label" class="space-y-2.5">
            <h2 class="text-sm font-semibold">{{ entry.label }}</h2>
            <div
              class="flex flex-col items-stretch gap-3 rounded-[9px] bg-gray-50 px-3 py-2 dark:bg-dark-900 sm:flex-row sm:items-center"
            >
              <code
                class="min-w-0 break-all text-sm font-medium text-gray-700 dark:text-gray-200 sm:flex-1 sm:truncate"
                :title="entry.value"
              >
                {{ entry.value }}
              </code>
              <button class="btn btn-secondary w-full sm:w-auto sm:shrink-0" type="button" @click="entry.copy">
                <Icon name="copy" size="sm" />
                {{ entry.action }}
              </button>
            </div>
          </div>
        </section>
        <aside class="card p-5 sm:p-6">
          <h2 class="text-[17px] font-semibold">{{ t('affiliate.tips.title') }}</h2>
          <ol class="mt-5 space-y-4 text-[13px] leading-6">
            <li v-for="(copy, index) in instructions" :key="index" class="flex gap-3.5">
              <span aria-hidden="true" class="font-mono text-gray-500 dark:text-dark-400">{{ String(index + 1).padStart(2, '0') }}</span>
              {{ copy }}
            </li>
          </ol>
        </aside>
      </div>
      <section class="min-w-0">
        <h2 class="mb-4 text-[17px] font-semibold">{{ t('affiliate.invitees.title') }}</h2>
        <div
          v-if="detail.invitees.length === 0"
          class="card px-5 py-10 text-center text-sm text-gray-500 dark:text-dark-400"
        >
          {{ t('affiliate.invitees.empty') }}
        </div>
        <div v-else class="card overflow-x-auto" tabindex="0" role="region" :aria-label="t('affiliate.invitees.title')">
          <table class="w-full min-w-[620px] text-left text-sm">
            <thead>
              <tr class="bg-gray-50 text-[13px] text-gray-500 dark:bg-dark-900 dark:text-dark-300">
                <th class="px-4 py-3 font-medium">{{ t('affiliate.invitees.columns.email') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('affiliate.invitees.columns.username') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('affiliate.invitees.columns.rebate') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('affiliate.invitees.columns.joinedAt') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in detail.invitees"
                :key="item.user_id"
                class="border-t text-gray-700 dark:text-gray-300"
              >
                <td class="max-w-xs break-all px-4 py-[18px] font-semibold text-gray-900 dark:text-white">
                  {{ item.email || '-' }}
                </td>
                <td class="max-w-xs break-all px-4 py-[18px]">{{ item.username || '-' }}</td>
                <td class="px-4 py-[18px] font-medium tabular-nums text-primary-600 dark:text-primary-300">
                  {{ formatCurrency(item.total_rebate) }}
                </td>
                <td class="px-4 py-[18px]">{{ formatDateTime(item.created_at) || '-' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
    <div v-else class="card space-y-4 p-8 text-center">
      <p role="alert">{{ t('affiliate.loadFailed') }}</p>
      <button class="btn btn-secondary" type="button" @click="loadAffiliateDetail()">
        {{ t('common.refresh') }}
      </button>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import userAPI from '@/api/user'
import type { UserAffiliateDetail } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useClipboard } from '@/composables/useClipboard'
import { formatCurrency, formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const { copyToClipboard } = useClipboard()

const loading = ref(true)
const transferring = ref(false)
const detail = ref<UserAffiliateDetail | null>(null)

const inviteLink = computed(() => {
  if (!detail.value) return ''
  if (typeof window === 'undefined') return `/register?aff=${encodeURIComponent(detail.value.aff_code)}`
  return `${window.location.origin}/register?aff=${encodeURIComponent(detail.value.aff_code)}`
})

// Rebate rate is a percentage in the range [0, 100]; backend already clamps it.
// We trim trailing zeros (e.g. 20.00 → "20", 12.50 → "12.5") for a cleaner UI.
const formattedRebateRate = computed(() => {
  const v = detail.value?.effective_rebate_rate_percent ?? 0
  const rounded = Math.round(v * 100) / 100
  return Number.isInteger(rounded) ? String(rounded) : rounded.toString()
})

const invitationFields = computed(() => [
  { label: t('affiliate.yourCode'), value: detail.value?.aff_code ?? '', action: t('affiliate.copyCode'), copy: copyCode },
  { label: t('affiliate.inviteLink'), value: inviteLink.value, action: t('affiliate.copyLink'), copy: copyInviteLink }
])

const instructions = computed(() => [
  t('affiliate.tips.line1'),
  t('affiliate.tips.line2', { rate: formattedRebateRate.value + '%' }),
  t('affiliate.tips.line3'),
  ...(detail.value && detail.value.aff_frozen_quota > 0 ? [t('affiliate.tips.line4')] : [])
])

function formatCount(value: number): string {
  return value.toLocaleString()
}

async function loadAffiliateDetail(silent = false): Promise<void> {
  if (!silent) {
    loading.value = true
  }
  try {
    detail.value = await userAPI.getAffiliateDetail()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('affiliate.loadFailed')))
  } finally {
    if (!silent) {
      loading.value = false
    }
  }
}

async function copyCode(): Promise<void> {
  if (!detail.value?.aff_code) return
  await copyToClipboard(detail.value.aff_code, t('affiliate.codeCopied'))
}

async function copyInviteLink(): Promise<void> {
  if (!inviteLink.value) return
  await copyToClipboard(inviteLink.value, t('affiliate.linkCopied'))
}

async function transferQuota(): Promise<void> {
  if (!detail.value || detail.value.aff_quota <= 0 || transferring.value) return
  transferring.value = true
  try {
    const resp = await userAPI.transferAffiliateQuota()
    appStore.showSuccess(t('affiliate.transfer.success', { amount: formatCurrency(resp.transferred_quota) }))
    await Promise.all([
      loadAffiliateDetail(true),
      authStore.refreshUser().catch(() => undefined),
    ])
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('affiliate.transferFailed')))
  } finally {
    transferring.value = false
  }
}

onMounted(() => {
  void loadAffiliateDetail()
})
</script>
