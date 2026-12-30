<template>
  <BaseDialog
    show
    width="fingerprint"
    :title="t('fingerprint.batch.title')"
    :close-on-escape="!running"
    :show-close-button="!running"
    @close="close"
  >
    <div class="space-y-4 text-sm text-gray-700 dark:text-dark-200">
      <div>
        <label for="batch-fp-model" class="input-label">{{ t('fingerprint.model') }}</label>
        <Select
          id="batch-fp-model"
          v-model="model"
          :options="options"
          :disabled="loading || started || !options.length"
          :aria-label="t('fingerprint.model')"
          :placeholder="loading ? t('fingerprint.loading') : t('fingerprint.model')"
        />
      </div>
      <div role="status" class="space-y-2 text-[13px] leading-5">
        <p v-if="loading">{{ t('fingerprint.batch.discovering', { done: listed, total: rows.length }) }}</p>
        <template v-else-if="started">
          <div class="flex flex-wrap justify-between gap-1 tabular-nums">
            <span>{{ t('fingerprint.batch.progress', { done: completed, total: eligible.length }) }}</span>
            <span>{{ t('fingerprint.batch.summary', { saved, failed: completed - saved, skipped: rows.length - eligible.length }) }}</span>
          </div>
          <div class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
            <div class="h-full bg-primary-600" :style="{ width: (100 * completed / eligible.length) + '%' }" />
          </div>
        </template>
        <p v-else-if="!options.length">{{ t('fingerprint.batch.none') }}</p>
        <p v-else-if="!model">{{ t('fingerprint.batch.choose', { count: rows.length }) }}</p>
        <p v-else>{{ t('fingerprint.batch.preview', { count: eligible.length, total: rows.length, requests: eligible.length * 3 }) }}</p>
      </div>
      <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
      <ul class="max-h-[40vh] divide-y divide-gray-100 overflow-y-auto border-y border-gray-200 dark:divide-dark-700 dark:border-dark-700">
        <li v-for="row in rows" :key="row.id" class="flex items-center justify-between gap-3 py-2.5">
          <div class="flex min-w-0 items-baseline gap-1.5">
            <span class="truncate font-medium" :title="row.name">{{ row.name }}</span>
            <span class="text-xs text-gray-500 dark:text-dark-300">#{{ row.id }}</span>
          </div>
          <div class="max-w-[60%] break-words text-right text-[13px] tabular-nums">
            <div v-if="row.report" :class="row.report.result === 'match' ? 'text-primary-700 dark:text-primary-300' : 'text-amber-700 dark:text-amber-400'">
              {{ t('fingerprint.result.' + row.report.result) }}
              <strong v-if="row.report.result !== 'invalid'">{{ row.report.score.toFixed(1) }}%</strong>
              <div v-if="row.report.top_model" class="text-xs text-gray-500 dark:text-dark-300">
                {{ t('fingerprint.batch.top', { model: row.report.top_model }) }}
              </div>
            </div>
            <span v-if="row.error" class="text-red-600 dark:text-red-400">{{ row.error }}</span>
            <span v-else-if="!row.report" class="text-gray-500 dark:text-dark-300">{{ status(row) }}</span>
          </div>
        </li>
      </ul>
      <p class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('fingerprint.disclaimer') }}</p>
    </div>
    <template #footer>
      <button v-if="running" class="btn btn-secondary" type="button" :disabled="stopping" @click="cancel">
          {{ t(stopping ? 'fingerprint.batch.saving' : 'fingerprint.cancel') }}
        </button>
      <template v-else>
        <button type="button" class="btn btn-secondary" @click="close">{{ t('fingerprint.close') }}</button>
        <button v-if="!started" type="button" class="btn btn-primary" :disabled="loading || !eligible.length" @click="start">
          {{ t('fingerprint.start') }}
        </button>
      </template>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import { getAvailableModels, saveFingerprintResult } from '@/api/admin/accounts'
import { detect } from '@/fingerprint/detect'
import { generateChallenges } from '@/fingerprint/prompts'
import { loadReferences } from '@/fingerprint/referenceCache'
import { summarize } from '@/fingerprint/scorer'

export interface FingerprintTarget {
  id: number
  name: string
  ready: boolean
}
interface Row extends FingerprintTarget {
  models?: string[]
  rounds?: number
  report?: ReturnType<typeof summarize>
  error?: string
}

const props = defineProps<{ targets: FingerprintTarget[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const rows = ref<Row[]>(props.targets.map(target => ({ ...target })))
const model = ref('')
const loading = ref(true)
const listed = ref(0)
const started = ref(false)
const running = ref(false)
const stopping = ref(false)
const savingId = ref<number | null>(null)
const completed = ref(0)
const saved = ref(0)
const error = ref('')
const listing = new AbortController()
let active: AbortController | undefined

const options = computed(() => {
  if (loading.value) return []
  const counts = new Map<string, number>()
  for (const row of rows.value) {
    for (const id of row.models ?? []) counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  return [...counts].sort(([a, n], [b, m]) => m - n || a.localeCompare(b))
    .map(([value, count]) => ({ value, label: value + ' (' + count + '/' + rows.value.length + ')' }))
})
const eligible = computed(() => rows.value.filter(row => row.models?.includes(model.value)))

function status(row: Row) {
  if (!row.ready) return t('fingerprint.batch.notReady')
  if (!row.models) return t('fingerprint.loading')
  if (!row.models.length) return t('fingerprint.noModels')
  if (model.value && !row.models.includes(model.value)) return t('fingerprint.batch.unsupported')
  if (started.value && !running.value) return t('fingerprint.batch.cancelled')
  if (savingId.value === row.id) return t('fingerprint.batch.saving')
  if (row.rounds != null) return row.rounds === 3 ? t('fingerprint.ranking') : t('fingerprint.batch.running', { count: row.rounds })
  return t('fingerprint.batch.queued')
}

onMounted(async () => {
  // Limit catalog lookups even when the entire filtered list is selected.
  let next = 0
  const { signal } = listing
  async function listModels() {
    while (!signal.aborted && next < rows.value.length) {
      const row = rows.value[next++]
      try {
        if (!row.ready) continue
        const models = await getAvailableModels(row.id, signal)
        row.models = [...new Set(models.map(item => item.id))]
      } catch {
        if (!signal.aborted) row.error = t('fingerprint.modelFailed')
      } finally {
        listed.value++
      }
    }
  }
  await Promise.all([listModels(), listModels(), listModels()])
  if (signal.aborted) return
  loading.value = false
  if (options.value.length === 1) model.value = options.value[0].value
})

function cancel() {
  // A PUT may already have committed. Wait for its response before tallying results.
  stopping.value = true
  if (savingId.value === null) active?.abort()
}
function close() {
  listing.abort()
  cancel()
  emit('close')
}
onBeforeUnmount(() => {
  listing.abort()
  stopping.value = true
  active?.abort()
})

async function start() {
  if (loading.value || started.value || !eligible.value.length) return
  if (typeof globalThis.crypto?.getRandomValues !== 'function') {
    error.value = t('fingerprint.randomUnavailable')
    return
  }
  error.value = ''
  running.value = true
  started.value = true
  active = new AbortController()
  const { signal } = active
  try {
    const references = await loadReferences(signal)
    for (const row of eligible.value) {
      if (stopping.value) break
      // Each account already sends three parallel probes. Abort only its
      // sibling requests on failure and let the next account proceed.
      active = new AbortController()
      const probe = active.signal
      row.rounds = 0
      try {
        const result = await detect(row.id, model.value, generateChallenges(), probe, () => {
          if (!probe.aborted) row.rounds = (row.rounds ?? 0) + 1
        }, references)
        if (probe.aborted) break
        const report = summarize(result, model.value, result.mappedModel)
        if (!report) {
          row.error = t(result.decision === 'insufficient' ? 'fingerprint.short' : 'fingerprint.unlisted')
        } else {
          savingId.value = row.id
          try {
            await saveFingerprintResult(row.id, report, probe)
          } catch {
            if (probe.aborted) break
            row.error = t('fingerprint.saveFailed')
          } finally {
            savingId.value = null
          }
          row.report = report
          if (!row.error) saved.value++
        }
      } catch (cause) {
        if (probe.aborted) break
        active.abort()
        const message = (cause as Error)?.message
        row.error = message === 'MAPPING_CHANGED' ? t('fingerprint.changed') : message || t('fingerprint.failed')
      }
      completed.value++
    }
  } catch (cause) {
    if (!signal.aborted) {
      active?.abort()
      started.value = false
      error.value = t((cause as Error)?.message === 'INVALID_REFERENCE_CHECKSUM' ? 'fingerprint.checksumFailed' : 'fingerprint.failed')
    }
  } finally {
    running.value = false
    if (saved.value) emit('saved')
  }
}
</script>
