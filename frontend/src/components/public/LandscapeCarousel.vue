<template>
  <section
    class="landscape"
    :class="{ identity }"
    :aria-label="t('entry.overview')"
    :aria-roledescription="t('entry.carousel')"
    @keydown.left.prevent="carousel?.scrollPrev()"
    @keydown.right.prevent="carousel?.scrollNext()"
  >
    <div ref="viewport" class="landscape-viewport">
      <div class="flex h-full touch-pan-y" aria-live="polite" aria-atomic="true">
        <figure
          v-for="(slide, index) in slides"
          :key="slide.image"
          class="landscape-slide"
          :aria-hidden="index !== current"
        >
          <img
            :src="slide.image"
            alt=""
            width="1584"
            height="1080"
            :fetchpriority="index === 0 ? 'high' : 'auto'"
            :loading="index === 0 ? 'eager' : 'lazy'"
            class="absolute inset-0 h-full w-full object-cover"
          />
          <figcaption>
            <span class="landscape-title">
              {{ identity && index === 0 ? t('entry.identityLead') + t('entry.identityTail') : t(slide.title) }}
            </span>
            <span v-if="identity" class="mt-2 hidden text-base leading-[26px] lg:line-clamp-3">{{ index === 0 && subtitle ? subtitle : t(slide.body) }}</span>
            <span v-else class="text-[13px] font-medium sm:text-[15px]">{{ slide.tag }}</span>
          </figcaption>
        </figure>
      </div>
    </div>
    <button type="button" class="round-arrow left-3 sm:left-[18px]" :aria-label="t('entry.previousImage')" @click="carousel?.scrollPrev()">
      <Icon name="chevronLeft" size="sm" :stroke-width="1.9" />
    </button>
    <button type="button" class="round-arrow right-3 sm:right-[18px]" :aria-label="t('entry.nextImage')" @click="carousel?.scrollNext()">
      <Icon name="chevronRight" size="sm" :stroke-width="1.9" />
    </button>
    <div class="absolute inset-x-0 top-full flex h-7 items-center justify-center">
      <button
        v-for="(slide, index) in slides"
        :key="slide.title"
        class="flex h-7 min-w-6 items-center justify-center rounded-lg"
        type="button"
        :aria-label="t(slide.title)"
        :aria-current="index === current ? 'true' : undefined"
        @click="carousel?.scrollTo(index)"
      >
        <span
          class="h-1.5 rounded-full motion-safe:transition-all"
          :class="index === current ? 'w-5 bg-gray-900 dark:bg-white' : 'w-1.5 bg-gray-300 dark:bg-dark-500'"
        ></span>
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'
import emblaCarouselVue from 'embla-carousel-vue'
import Icon from '@/components/icons/Icon.vue'
// Photography under the Unsplash License (https://unsplash.com/license).
import summit from '@/assets/entry/summit.webp' // Denis Linine · unsplash.com/photos/W4o1oWx0k0g
import dunes from '@/assets/entry/dunes.webp' // Dylan Jenkinson · unsplash.com/photos/NZy-F0JNbXc
import lagoon from '@/assets/entry/lagoon.webp' // Erick Morales Oyola · unsplash.com/photos/fZiv-3kAXUw

defineProps<{ identity?: boolean; subtitle?: string }>()
const current = defineModel<number>({ default: 0 })
const { t } = useI18n()
const slides = [
  { image: summit, title: 'entry.keyTitle', body: 'entry.keyBody', tag: 'OpenAI' },
  { image: dunes, title: 'entry.routingTitle', body: 'entry.routingBody', tag: 'ChatGPT' },
  { image: lagoon, title: 'entry.billingTitle', body: 'entry.billingBody', tag: 'API Key' }
]
const [viewport, carousel] = emblaCarouselVue({
  loop: true,
  startIndex: current.value,
  duration: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 24
})

watch(carousel, (api, _, onCleanup) => {
  if (!api) return
  const sync = () => { current.value = api.selectedScrollSnap() }
  api.on('select', sync).on('reInit', sync)
  onCleanup(() => api.off('select', sync).off('reInit', sync))
})
watch(current, (index) => {
  if (index !== carousel.value?.selectedScrollSnap()) carousel.value?.scrollTo(index)
})
</script>

<style scoped>
.landscape {
  position: relative;
  isolation: isolate;
  min-width: 0;
  height: clamp(180px, 53.33vw, 338px);
}
.landscape.identity { height: clamp(160px, 46.15vw, 300px); }
.landscape-viewport {
  @apply h-full overflow-hidden rounded-[18px] bg-gray-200 sm:rounded-[20px] dark:bg-dark-800;
  box-shadow: 0 8px 20px -4px rgb(14 23 43 / 12%), 0 2px 5px -1px rgb(14 23 43 / 5%);
}
.landscape-slide {
  position: relative;
  flex: 0 0 100%;
  min-width: 0;
  height: 100%;
}
.landscape-slide::after {
  content: '';
  pointer-events: none;
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, transparent 50%, rgb(3 11 26 / 49%) 82%, rgb(3 11 26 / 78%));
}
.landscape-slide figcaption {
  @apply absolute inset-x-[18px] bottom-[18px] z-10 flex items-baseline gap-3 text-white sm:inset-x-[26px] sm:bottom-[26px];
  text-shadow: 0 1px 4px rgb(0 0 0 / 24%);
  overflow-wrap: anywhere;
}
.landscape-title {
  @apply text-[22px] font-bold leading-8 sm:text-[27px] sm:leading-10;
}
.identity figcaption { display: block; }
.identity .landscape-title { font-size: 20px; line-height: 30px; }
.round-arrow {
  @apply absolute top-1/2 z-10 grid h-8 w-8 -translate-y-1/2 place-items-center rounded-full bg-white text-gray-900 shadow-control hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-600 active:scale-95 sm:h-[38px] sm:w-[38px];
}
@media (min-width: 1024px) {
  .landscape.identity { height: 560px; }
  .identity figcaption { inset-inline: 32px; bottom: 28px; }
  .identity .landscape-title { font-size: clamp(27px, 2.45vw, 34px); line-height: 48px; }
}
</style>
