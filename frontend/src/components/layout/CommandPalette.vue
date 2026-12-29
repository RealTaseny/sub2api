<template>
  <Teleport to="body">
    <dialog
      ref="dialog"
      :aria-label="t('workspace.search')"
      class="search-dialog"
      @click.self="dismiss"
      @close="$emit('close')"
    >
      <CommandRoot :label="t('workspace.search')" loop :vim-bindings="false" class="outline-none">
        <div class="flex h-16 items-center gap-3.5 border-b px-5">
          <Icon name="search" class="shrink-0 text-primary-600 dark:text-primary-300" />
          <CommandInput
            autofocus
            :placeholder="t('workspace.placeholder')"
            class="min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-gray-500 focus-visible:outline-none dark:placeholder:text-dark-400"
            @value-change="search = $event"
          />
          <button type="button" :title="t('common.close')" class="text-xs text-gray-500 dark:text-dark-300" @click="dismiss">Esc</button>
        </div>
        <CommandList class="max-h-[min(298px,55dvh)] overflow-y-auto overscroll-contain px-2.5 py-3">
          <CommandEmpty class="px-3 py-10 text-center text-sm text-gray-500">{{ t('workspace.noResults') }}</CommandEmpty>
          <CommandGroup :heading="t(search ? 'workspace.results' : 'workspace.favorites')">
            <CommandItem
              v-for="(entry, index) in links"
              :key="entry.path"
              :value="entry.path"
              :keywords="[entry.label, entry.section]"
              @select="choose(entry.path)"
            >
              <GlyphIcon :index="index" :size="27">
                <component :is="entry.icon" v-if="entry.icon" class="!h-4 !w-4" />
                <Icon v-else name="document" size="sm" />
              </GlyphIcon>
              <span class="flex-1 truncate">{{ entry.label }}</span>
              <span class="text-xs text-gray-500 dark:text-dark-300">{{ entry.section }}</span>
            </CommandItem>
          </CommandGroup>
          <CommandGroup :heading="t('workspace.commands')">
            <CommandItem value="theme" :keywords="[themeLabel]" @select="toggleTheme">
              <GlyphIcon :name="dark ? 'sun' : 'moon'" :size="27" :index="3" />
              {{ themeLabel }}
            </CommandItem>
          </CommandGroup>
        </CommandList>
        <div class="flex items-center gap-4 border-t bg-gray-50 px-5 py-3.5 text-xs text-gray-500 dark:bg-dark-900 dark:text-dark-300">
          <span>↑ ↓ &nbsp;{{ t('workspace.move') }}</span>
          <span>Enter &nbsp;{{ t('workspace.go') }}</span>
          <span>Esc &nbsp;{{ t('common.close') }}</span>
        </div>
      </CommandRoot>
    </dialog>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandRoot } from 'cmdk-vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import Icon from '@/components/icons/Icon.vue'

interface Entry {
  path: string
  label: string
  section: string
  icon: unknown
}

const props = defineProps<{ entries: Entry[]; dark?: boolean }>()
const emit = defineEmits<{ navigate: [path: string]; close: []; theme: [] }>()
const { t } = useI18n()
const themeLabel = computed(() => t(props.dark ? 'nav.lightMode' : 'nav.darkMode'))
const dialog = ref<HTMLDialogElement>()
const search = ref('')
const favorites = ['/admin/dashboard', '/dashboard', '/admin/accounts', '/keys', '/admin/users', '/admin/settings', '/usage', '/profile']
const links = computed(() => {
  const entries = new Map(props.entries.map((entry) => [entry.path, entry]))
  const sorted: Entry[] = []
  for (const path of favorites) {
    const item = entries.get(path)
    if (item) sorted.push(item)
    entries.delete(path)
  }
  return [...sorted, ...entries.values()]
})

onMounted(() => dialog.value?.showModal())

function dismiss() {
  dialog.value?.close()
}

function choose(path: string) {
  dismiss()
  emit('navigate', path)
}

function toggleTheme() {
  dismiss()
  emit('theme')
}
</script>

<style scoped>
.search-dialog {
  @apply fixed inset-x-0 top-[min(148px,16vh)] m-0 mx-auto overflow-hidden rounded-[20px] border bg-white p-0 text-gray-900 shadow-xl dark:bg-dark-800 dark:text-white;
  width: min(560px, calc(100vw - 24px));
  max-height: 80dvh;
  animation: search-in 165ms ease-out;
}
.search-dialog:focus-within {
  @apply border-primary-400 ring-2 ring-primary-500/10;
}
@keyframes search-in {
  from { opacity: 0; transform: translateY(-6px) scale(.99); }
  to { opacity: 1; transform: none; }
}
.search-dialog::backdrop {
  background: rgb(0 0 0 / 35%);
}
.search-dialog :deep([cmdk-item]) {
  @apply flex min-h-11 cursor-pointer items-center gap-3 rounded-lg px-3 text-sm font-medium text-gray-700 dark:text-dark-100;
}
.search-dialog :deep([cmdk-item][data-selected='true']) {
  @apply bg-primary-50 text-primary-700 dark:bg-dark-700 dark:text-white;
}
.search-dialog :deep([cmdk-item] > svg) {
  @apply h-[18px] w-[18px] shrink-0;
}
.search-dialog :deep([cmdk-group-heading]) {
  @apply flex h-7 items-center px-3 text-xs text-gray-500 dark:text-dark-400;
}
</style>
