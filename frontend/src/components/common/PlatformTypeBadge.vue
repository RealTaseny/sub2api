<template>
  <span v-if="platform === 'openai' && type === 'oauth'" class="badge badge-success inline-flex items-center gap-1">
    <PlatformIcon platform="openai" size="xs" />
    {{ t('siwc.signIn') }}
  </span>
  <span v-else class="badge badge-gray">{{ t('siwc.state.retired') }}</span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PlatformIcon from './PlatformIcon.vue'
defineProps<{ platform: string; type: string }>()
const { t } = useI18n()
</script>
