<template>
  <div ref="dropdownRef" class="relative" @keydown.esc="isOpen = false">
    <button
      type="button"
      :disabled="switching"
      :aria-label="currentName"
      :aria-expanded="isOpen"
      :title="currentName"
      class="flex items-center rounded-lg text-sm transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
      :class="inline ? 'h-10 w-full gap-3 px-3' : compact ? 'h-9 w-9 justify-center text-gray-600 dark:text-dark-200' : 'gap-1.5 px-2 py-1.5'"
      @click="toggleDropdown"
    >
      <Icon name="globe" class="!h-[18px] !w-[18px]" />
      <template v-if="!compact">
        <span :class="{ 'hidden sm:inline': !inline }">{{ currentName }}</span>
        <Icon
          name="chevronDown"
          size="xs"
          class="text-gray-500 transition-transform dark:text-dark-400"
          :class="{ 'rotate-180': isOpen, 'ml-auto': inline }"
        />
      </template>
    </button>
    <Transition name="dropdown">
      <div
        v-if="isOpen"
        class="rounded-[10px] border bg-white p-1.5 text-gray-700 dark:bg-dark-800 dark:text-dark-100"
        :class="inline ? 'mx-2' : 'absolute right-0 z-50 mt-1 w-36 shadow-lg'"
      >
        <button
          v-for="choice in availableLocales"
          :key="choice.code"
          type="button"
          :disabled="switching"
          class="flex h-9 w-full items-center justify-between rounded-md px-2.5 text-sm transition-colors hover:bg-gray-50 dark:hover:bg-dark-700"
          :class="{ 'bg-gray-100 font-medium text-gray-900 dark:bg-dark-700 dark:text-white': choice.code === currentLocaleCode }"
          @click="selectLocale(choice.code)"
        >
          {{ choice.name }}
          <Icon v-if="choice.code === currentLocaleCode" name="check" size="sm" />
        </button>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { setLocale, availableLocales } from '@/i18n'

defineProps<{ compact?: boolean; inline?: boolean }>()

const { locale } = useI18n()

const isOpen = ref(false)
const dropdownRef = ref<HTMLElement | null>(null)
const switching = ref(false)

const currentLocaleCode = computed(() => locale.value)
const currentLocale = computed(() => availableLocales.find((l) => l.code === locale.value))

const currentName = computed(() => currentLocale.value?.code === 'zh' ? '简体中文' : currentLocale.value?.name)

function toggleDropdown() {
  isOpen.value = !isOpen.value
}

async function selectLocale(code: string) {
  if (switching.value || code === currentLocaleCode.value) {
    isOpen.value = false
    return
  }
  switching.value = true
  try {
    await setLocale(code)
    isOpen.value = false
    // 分组名称等内容由后端按请求语言返回，整页刷新让已加载的数据换成新语言
    window.location.reload()
  } finally {
    switching.value = false
  }
}

function handleClickOutside(event: MouseEvent) {
  if (dropdownRef.value && !dropdownRef.value.contains(event.target as Node)) {
    isOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleClickOutside)
})
</script>

<style scoped>
.dropdown-enter-active,
.dropdown-leave-active {
  transition: all 0.15s ease;
}

.dropdown-enter-from,
.dropdown-leave-to {
  opacity: 0;
  transform: scale(0.95) translateY(-4px);
}
</style>
