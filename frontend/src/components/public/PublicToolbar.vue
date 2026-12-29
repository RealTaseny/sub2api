<template>
  <div class="public-toolbar flex shrink-0 items-center gap-1">
    <LocaleSwitcher />
    <button
      type="button"
      class="theme-toggle inline-flex h-10 w-10 items-center justify-center rounded-lg transition-colors"
      :title="t(isDark ? 'home.switchToLight' : 'home.switchToDark')"
      :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')"
      @click="toggleTheme"
    >
      <Icon :name="isDark ? 'sun' : 'moon'" size="md" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const isDark = ref(document.documentElement.classList.contains('dark'))

function toggleTheme() {
  isDark.value = document.documentElement.classList.toggle('dark')
  localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
}
</script>

<style scoped>
.theme-toggle {
  @apply text-gray-700 hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700;
}
@media (max-width: 639px) {
  .public-toolbar :deep(button[aria-expanded] svg:last-child) { display: none; }
  .public-toolbar :deep(button[aria-expanded]) { width: 36px; height: 40px; justify-content: center; }
}
</style>
