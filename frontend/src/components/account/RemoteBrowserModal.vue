<template>
  <BaseDialog
    :show="true"
    :title="t('remoteBrowser.title')"
    width="full"
    :z-index="60"
    :show-close-button="!busy"
    :close-on-escape="false"
    @close="dismiss"
  >
    <section
      ref="panel"
      class="flex flex-col gap-3 bg-white text-sm text-gray-700 dark:bg-dark-800 dark:text-dark-100"
      :class="{ 'fixed inset-0 z-10 overflow-auto p-3': fullscreen }"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <template v-if="session">
          <span
            v-if="session.proxy_mode === 'proxy'"
            :class="{ 'w-full sm:w-auto': !chaining }"
            class="inline-flex items-center gap-1.5 break-all rounded-lg bg-emerald-50 px-3 py-2 font-medium text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200"
          >
            <Icon name="shield" size="sm" class="shrink-0" />
            {{ t('remoteBrowser.proxy', { label: session.proxy_label }) }}
          </span>
          <span
            v-else
            role="alert"
            :class="{ 'w-full sm:w-auto': !chaining }"
            class="inline-flex items-center gap-2 rounded-lg bg-amber-100 px-3 py-2 font-semibold text-amber-900 dark:bg-amber-900/50 dark:text-amber-200"
          >
            <Icon name="exclamationTriangle" size="md" class="shrink-0" />
            {{ t('remoteBrowser.direct') }}
          </span>
          <span v-if="!chaining" class="mr-auto flex items-center gap-1.5 tabular-nums sm:ml-auto sm:mr-0">
            <Icon name="clock" size="sm" />
            {{ t('remoteBrowser.remaining', { time }) }}
          </span>
        </template>
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :aria-pressed="fullscreen"
          @click="toggleFullscreen"
        >
          {{ t(fullscreen ? 'remoteBrowser.exitFullscreen' : 'remoteBrowser.fullscreen') }}
        </button>
      </div>

      <div v-if="chaining" class="my-auto space-y-4 py-10 text-center">
        <Icon name="checkCircle" size="xl" class="mx-auto text-emerald-600" />
        <h4 class="text-lg font-semibold text-gray-900 dark:text-white" role="status">
          {{ t(reauthorizing ? 'remoteBrowser.renewed' : 'remoteBrowser.created') }}
        </h4>
        <p>{{ t('remoteBrowser.reuse', { seconds: chainRemaining }) }}</p>
        <div class="flex flex-wrap justify-center gap-3">
          <button class="btn btn-secondary" type="button" :disabled="busy" @click="emit('finish')">
            {{ t('remoteBrowser.finish') }}
          </button>
          <button class="btn btn-primary" type="button" :disabled="busy" @click="emit('continue')">
            {{ t(busy ? 'common.loading' : 'remoteBrowser.continue') }}
          </button>
        </div>
      </div>

      <template v-else>
        <div v-if="session" class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="action in navigation" :key="action.name"
            class="btn btn-ghost btn-icon" type="button"
            :disabled="!ready" :aria-label="t('remoteBrowser.' + action.name)"
            :title="t('remoteBrowser.' + action.name)"
            @click="send({ type: 'nav', action: action.name })"
          >
            <Icon :name="action.icon" size="sm" />
          </button>
          <div
            class="order-first flex w-full min-w-0 items-center gap-2 rounded-lg bg-gray-100 px-3 py-2 text-[13px] dark:bg-dark-900 sm:order-none sm:w-auto sm:flex-1"
            :title="address"
          >
            <Icon
              :name="meta?.https && address.startsWith('https://') ? 'lock' : 'globe'"
              size="sm" class="shrink-0"
            />
            <span class="truncate" dir="ltr">{{ address }}</span>
          </div>
          <span v-if="meta?.popups" class="ml-auto px-2 text-xs font-medium text-primary-700 dark:text-primary-300">
            {{ t('remoteBrowser.popup') }}
          </span>
        </div>

        <div
          class="relative flex min-h-48 items-center justify-center rounded-xl bg-gray-100 dark:bg-dark-900"
          :class="{ 'flex-1': fullscreen }"
        >
          <canvas
            v-if="session"
            ref="canvas"
            :width="session.viewport.width"
            :height="session.viewport.height"
            :tabindex="ready ? 0 : -1"
            :aria-label="t('remoteBrowser.canvas')"
            class="h-auto max-w-full touch-none rounded-lg bg-white focus:outline-none focus:ring-2 focus:ring-primary-500"
            :style="{ width: canvasWidth }"
            @contextmenu.prevent
            @pointerdown.prevent="pointer($event, 'down')"
            @pointermove="pointer($event, 'move')"
            @pointerup.prevent="pointer($event, 'up')"
            @pointercancel="pointer($event, 'up')"
            @wheel.prevent="pointer($event, 'wheel')"
            @keydown.stop="key"
            @keyup.stop="key"
            @paste.stop="paste"
          />
          <div
            v-if="!ready"
            class="absolute inset-0 flex flex-col items-center justify-center gap-4 rounded-xl bg-gray-50 px-4 text-center dark:bg-dark-900"
          >
            <template v-if="problem">
              <p role="alert">{{ t('remoteBrowser.' + problem) }}</p>
              <button
                v-if="problem === 'disconnected'" class="btn btn-primary" type="button"
                @click="reconnect"
              >
                {{ t('remoteBrowser.reconnect') }}
              </button>
            </template>
            <div v-else class="flex items-center gap-2" role="status">
              <Icon name="refresh" size="md" class="animate-spin" />
              {{ t(state === 'authorizing' ? 'remoteBrowser.verifying' : session ? 'remoteBrowser.connecting' : 'remoteBrowser.starting') }}
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3">
          <form v-if="ready" class="flex w-full max-w-lg gap-2" autocomplete="off" @submit.prevent="submit">
            <div class="relative flex-1">
              <input
                v-model="draft"
                :type="revealed ? 'text' : 'password'"
                class="input pr-11"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                :placeholder="t('remoteBrowser.text')"
                :aria-label="t('remoteBrowser.text')"
              />
              <button
                type="button"
                class="btn btn-ghost btn-icon absolute inset-y-0 right-0"
                :aria-label="t(revealed ? 'remoteBrowser.hide' : 'remoteBrowser.reveal')"
                @click="revealed = !revealed"
              >
                <Icon :name="revealed ? 'eyeOff' : 'eye'" size="sm" />
              </button>
            </div>
            <button class="btn btn-primary" type="submit" :disabled="!draft">
              {{ t('remoteBrowser.send') }}
            </button>
          </form>
          <button type="button" class="btn btn-secondary ml-auto" :disabled="busy" @click="emit('manual')">
            {{ t('remoteBrowser.manual') }}
          </button>
        </div>
        <p v-if="textTooLong" role="alert" class="text-red-600 dark:text-red-400">
          {{ t('remoteBrowser.tooLong') }}
        </p>
      </template>
    </section>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type { useRemoteBrowser } from '@/composables/useRemoteBrowser'

const props = defineProps<{
  browser: ReturnType<typeof useRemoteBrowser>
  busy: boolean
  reauthorizing: boolean
  saved: boolean
}>()
const emit = defineEmits<{ manual: []; finish: []; continue: [] }>()
const { t } = useI18n()
const {
  canvas, state, session, meta, remaining, chainRemaining, problem, textTooLong,
  send, pointer, key, paste, insert, reconnect
} = props.browser
const navigation = [
  { name: 'back', icon: 'arrowLeft' },
  { name: 'forward', icon: 'arrowRight' },
  { name: 'reload', icon: 'refresh' }
] as const
const ready = computed(() => state.value === 'connected')
const chaining = computed(() => state.value === 'awaiting_chain')
const time = computed(() => Math.floor(remaining.value / 60) + ':' + String(remaining.value % 60).padStart(2, '0'))
const address = computed(() => {
  try {
    const url = new URL(meta.value?.url ?? '')
    if (url.protocol === 'https:' || url.protocol === 'http:') return url.origin + url.pathname
  } catch { /* No page metadata yet. */ }
  return ''
})

const panel = ref<HTMLElement>()
const fullscreen = ref(false)
const canvasWidth = computed(() => {
  const viewport = session.value?.viewport
  if (!viewport) return '100%'
  const height = fullscreen.value ? '100dvh - 184px' : '90dvh - 256px'
  return `calc(max(192px, ${height}) * ${viewport.width / viewport.height})`
})
useEventListener(document, 'fullscreenchange', () => {
  fullscreen.value = document.fullscreenElement === panel.value
})
async function toggleFullscreen() {
  if (document.fullscreenElement === panel.value) {
    await document.exitFullscreen()
  } else if (!fullscreen.value && panel.value?.requestFullscreen) {
    try {
      await panel.value.requestFullscreen()
    } catch {
      fullscreen.value = true
    }
  } else {
    fullscreen.value = !fullscreen.value
  }
}

function dismiss() {
  if (props.busy) return
  if (props.saved) emit('finish')
  else emit('manual')
}

const draft = ref('')
const revealed = ref(false)
function clearDraft() {
  draft.value = ''
  revealed.value = false
}
watch(ready, clearDraft)
function submit() {
  if (insert(draft.value)) {
    clearDraft()
    canvas.value?.focus({ preventScroll: true })
  }
}
</script>
