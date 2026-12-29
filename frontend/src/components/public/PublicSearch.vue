<template>
  <div ref="root" class="relative z-10 min-w-0" @focusout="onFocusOut">
    <div
      class="flex h-12 items-center gap-3 rounded-2xl bg-white px-[18px] shadow-card transition-shadow focus-within:ring-2 focus-within:ring-primary-500 sm:h-[54px] dark:bg-dark-800"
    >
      <Icon name="search" class="shrink-0 text-gray-500 dark:text-dark-300" />
      <input
        ref="input"
        v-model="query"
        role="combobox"
        aria-autocomplete="list"
        aria-controls="public-results"
        :aria-expanded="open"
        :aria-activedescendant="open && results.length ? 'option-' + selected : undefined"
        :aria-label="t('entry.search')"
        :placeholder="t('entry.search')"
        class="h-full min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-gray-500 dark:placeholder:text-dark-300"
        autocomplete="off"
        @focus="open = true"
        @click="open = true"
        @input="startSearch"
        @keydown.down.prevent="move(1)"
        @keydown.up.prevent="move(-1)"
        @keydown.esc.prevent="close"
        @keydown.enter="choose"
      />
      <button v-if="query" type="button" class="grid h-9 w-9 place-items-center rounded-full" :aria-label="t('common.clear')" @click="reset">
        <Icon name="x" size="sm" />
      </button>
      <kbd v-else class="rounded-lg bg-gray-50 px-2 py-1 font-sans text-xs text-gray-600 dark:bg-dark-700 dark:text-dark-200">
        {{ shortcut }}
      </kbd>
    </div>
    <ul
      v-if="open"
      id="public-results"
      role="listbox"
      :aria-label="t('entry.search')"
      class="absolute inset-x-0 top-full mt-2 max-h-[min(320px,60vh)] overflow-auto rounded-2xl bg-white p-2 shadow-lg dark:bg-dark-800"
    >
      <li v-for="(item, index) in results" :key="item.href" role="none">
        <a
          :id="'option-' + index"
          role="option"
          :aria-selected="selected === index"
          :href="item.href"
          :target="item.external ? '_blank' : undefined"
          :rel="item.external ? 'noopener noreferrer' : undefined"
          class="flex min-h-12 items-center gap-3 rounded-xl px-3 py-2 text-sm font-medium"
          :class="{ 'bg-primary-50 dark:bg-primary-950': index === selected }"
          tabindex="-1"
          @mouseenter="selected = index"
          @mousedown.prevent
          @click="close"
        >
          <span class="grid h-7 w-7 shrink-0 place-items-center rounded-[9px] text-white" :class="iconColors[item.icon] || 'bg-primary-500'">
            <Icon :name="item.icon" size="sm" />
          </span>
          {{ item.label }}
          <Icon class="ml-auto text-gray-500" :name="item.external ? 'externalLink' : 'arrowRight'" size="sm" />
        </a>
      </li>
      <li v-if="!results.length" role="option" aria-disabled="true" class="px-3 py-4 text-sm text-gray-500 dark:text-dark-300">
        {{ t('entry.noMatches') }}
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onClickOutside, useEventListener } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'

interface SearchLink {
  label: string
  href: string
  icon: InstanceType<typeof Icon>['$props']['name']
  external?: boolean
}

const props = defineProps<{ items: SearchLink[] }>()
const { t } = useI18n()
const iconColors: Record<string, string> = {
  terminal: 'bg-[#f58643]',
  chart: 'bg-[#8254d6]',
  cube: 'bg-[#1ab39b]',
  key: 'bg-[#f58643]',
  book: 'bg-[#647386]'
}
const root = ref<HTMLElement>()
const input = ref<HTMLInputElement>()
const query = ref('')
const open = ref(false)
const selected = ref(0)
const shortcut = /Mac|iPad|iPhone/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'
const results = computed(() => {
  const match = query.value.trim().toLowerCase()
  return props.items.filter(item => (item.label + ' ' + item.href).toLowerCase().includes(match))
})

function startSearch() {
  selected.value = 0
  open.value = true
}

function close() {
  open.value = false
  selected.value = 0
}

function reset() {
  query.value = ''
  input.value?.focus()
  startSearch()
}

function move(step: number) {
  const count = results.value.length
  if (!open.value || !count) return startSearch()
  selected.value = (selected.value + step + count) % count
  document.getElementById('option-' + selected.value)?.scrollIntoView({ block: 'nearest' })
}

function choose(event: KeyboardEvent) {
  if (event.isComposing) return
  event.preventDefault()
  if (!open.value) return startSearch()
  root.value?.querySelector<HTMLAnchorElement>('#option-' + selected.value)?.click()
}

function onFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !root.value?.contains(event.relatedTarget)) close()
}
onClickOutside(root, close)
useEventListener(window, 'keydown', (event) => {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    input.value?.focus()
    input.value?.select()
    startSearch()
  }
})
</script>
