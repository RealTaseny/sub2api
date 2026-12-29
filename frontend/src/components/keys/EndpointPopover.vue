<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useI18n } from 'vue-i18n'
import { useClipboard } from '@/composables/useClipboard'
import type { CustomEndpoint } from '@/types'

const props = defineProps<{
  apiBaseUrl: string
  customEndpoints: CustomEndpoint[]
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const copiedEndpoint = ref<string | null>(null)

let copiedResetTimer: number | undefined

const allEndpoints = computed(() => {
  const items: Array<{ name: string; endpoint: string; description: string; isDefault: boolean }> = []
  if (props.apiBaseUrl) {
    items.push({
      name: t('keys.endpoints.title'),
      endpoint: props.apiBaseUrl,
      description: '',
      isDefault: true,
    })
  }
  for (const ep of props.customEndpoints) {
    items.push({ ...ep, isDefault: false })
  }
  return items
})

async function copy(url: string) {
  const success = await copyToClipboard(url, t('keys.endpoints.copied'))
  if (!success) return

  copiedEndpoint.value = url
  if (copiedResetTimer !== undefined) {
    window.clearTimeout(copiedResetTimer)
  }
  copiedResetTimer = window.setTimeout(() => {
    if (copiedEndpoint.value === url) {
      copiedEndpoint.value = null
    }
  }, 1800)
}

function tooltipHint(endpoint: string): string {
  return copiedEndpoint.value === endpoint
    ? t('keys.endpoints.copiedHint')
    : t('keys.endpoints.clickToCopy')
}

function speedTestUrl(endpoint: string): string {
  return `https://www.tcptest.cn/http/${encodeURIComponent(endpoint)}`
}

onBeforeUnmount(() => {
  if (copiedResetTimer !== undefined) {
    window.clearTimeout(copiedResetTimer)
  }
})
</script>

<template>
  <div v-if="allEndpoints.length" class="card divide-y px-4 dark:divide-dark-700 sm:px-[22px]">
    <div
      v-for="(item, index) in allEndpoints"
      :key="index"
      class="flex min-h-[72px] flex-wrap items-center gap-x-4 gap-y-2 py-3"
    >
      <div class="flex min-w-0 items-center gap-3">
        <Icon name="terminal" size="lg" class="shrink-0 text-primary-600 dark:text-primary-300" />
        <span class="break-all text-sm font-semibold">{{ item.name }}</span>
        <span v-if="item.isDefault" class="shrink-0 text-xs text-gray-500 dark:text-dark-400">
          {{ t('keys.endpoints.default') }}
        </span>
      </div>
      <div
        class="group/endpoint relative order-last flex w-full min-w-0 items-center gap-2 sm:order-none sm:w-auto sm:flex-1"
      >
        <code
          role="button"
          tabindex="0"
          class="min-w-0 flex-1 cursor-pointer break-all rounded text-[13px] leading-5 hover:underline sm:text-sm"
          @click="copy(item.endpoint)"
          @keydown.enter.prevent="copy(item.endpoint)"
          @keydown.space.prevent="copy(item.endpoint)"
        >
          {{ item.endpoint }}
        </code>
        <button
          type="button"
          class="rounded-lg p-2 text-primary-600 hover:bg-primary-50 dark:text-primary-300 dark:hover:bg-dark-700"
          :aria-label="tooltipHint(item.endpoint)"
          @click="copy(item.endpoint)"
        >
          <Icon :name="copiedEndpoint === item.endpoint ? 'check' : 'copy'" size="sm" />
        </button>
        <div
          class="pointer-events-none absolute bottom-full left-0 z-20 mb-2 hidden w-max max-w-full rounded-xl bg-gray-900/95 px-3 py-2 text-xs text-white shadow-lg group-hover/endpoint:block group-focus-within/endpoint:block dark:border dark:border-dark-600 dark:bg-dark-900"
        >
          <p v-if="item.description" class="mb-1 break-words">{{ item.description }}</p>
          <p>{{ tooltipHint(item.endpoint) }}</p>
        </div>
      </div>
      <a
        :href="speedTestUrl(item.endpoint)"
        target="_blank"
        rel="noopener noreferrer"
        class="ml-auto inline-flex items-center gap-1.5 rounded-lg py-1.5 text-[13px] text-gray-500 dark:text-dark-400 hover:underline"
      >
        <Icon name="bolt" size="sm" class="text-primary-600 dark:text-primary-300" />
        {{ t('keys.endpoints.speedTest') }}
      </a>
    </div>
  </div>
</template>
