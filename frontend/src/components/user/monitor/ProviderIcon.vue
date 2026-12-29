<template>
  <PlatformIcon v-if="provider === 'openai'" platform="openai" aria-hidden="true" :style="{ width: size + 'px', height: size + 'px' }" />
</template>

<script setup lang="ts">
import PlatformIcon from '@/components/common/PlatformIcon.vue'

withDefaults(defineProps<{ provider: string; size?: number }>(), { size: 20 })
</script>
