<template>
  <section :aria-label="t('personal.plans')" class="min-w-0">
    <div ref="viewport" class="-mx-2 -my-4 overflow-hidden px-2 py-4">
      <slot />
    </div>
    <div v-if="pages > 1" class="mt-4 flex items-center justify-center gap-3">
      <button
        type="button"
        data-plan-prev
        class="plan-control"
        :disabled="current === 0"
        :aria-label="t('personal.prevPlan')"
        @click="carousel?.scrollPrev()"
      >
        <Icon name="chevronLeft" size="sm" />
      </button>
      <div class="flex items-center">
        <button
          v-for="page in indicators"
          :key="page"
          type="button"
          class="flex h-8 w-6 items-center justify-center rounded-lg"
          :aria-label="t('personal.selectPlan', { number: page + 1 })"
          :aria-current="page === current ? 'true' : undefined"
          @click="carousel?.scrollTo(page)"
        >
          <span
            class="h-1.5 rounded-full motion-safe:transition-all"
            :class="page === current ? 'w-5 bg-gray-900 dark:bg-white' : 'w-1.5 bg-gray-300 dark:bg-dark-500'"
          ></span>
        </button>
      </div>
      <button
        type="button"
        data-plan-next
        class="plan-control"
        :disabled="current === pages - 1"
        :aria-label="t('personal.nextPlan')"
        @click="carousel?.scrollNext()"
      >
        <Icon name="chevronRight" size="sm" />
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import emblaCarouselVue from 'embla-carousel-vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const [viewport, carousel] = emblaCarouselVue({
  align: 'start',
  slidesToScroll: 'auto',
  breakpoints: { '(prefers-reduced-motion: reduce)': { duration: 0 } }
})

const pages = ref(0)
const current = ref(0)
const indicators = computed(() => {
  const count = Math.min(pages.value, 5)
  const first = Math.max(0, Math.min(current.value - 2, pages.value - count))
  return Array.from({ length: count }, (_, i) => first + i)
})

watch(carousel, (api, _, onCleanup) => {
  if (!api) return
  const syncPosition = () => {
    pages.value = api.scrollSnapList().length
    current.value = api.selectedScrollSnap()
  }
  syncPosition()
  api.on('select', syncPosition).on('reInit', syncPosition)
  onCleanup(() => api.off('select', syncPosition).off('reInit', syncPosition))
})
</script>

<style scoped>
.plan-control {
  @apply inline-flex h-9 w-9 items-center justify-center rounded-full border border-gray-200 bg-white shadow-sm transition enabled:hover:text-primary-700 disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800 dark:enabled:hover:text-primary-300;
}
</style>
