<template>
  <span
    class="glyph-icon"
    :style="{ '--glyph-color': colors[index % colors.length], '--glyph-size': size + 'px' }"
    :aria-hidden="name ? 'true' : undefined"
  >
    <Icon v-if="name" :name="name" :stroke-width="2" />
    <slot v-else />
  </span>
</template>

<script setup lang="ts">
import Icon from './Icon.vue'

withDefaults(defineProps<{
  name?: InstanceType<typeof Icon>['$props']['name']
  index?: number
  size?: number
}>(), { index: 0, size: 24 })

const colors = ['#2178f7', '#f08638', '#29bf83', '#805ddc', '#e95280', '#16a6af']
</script>

<style scoped>
.glyph-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  width: var(--glyph-size);
  height: var(--glyph-size);
  font-size: calc(var(--glyph-size) * .47);
  font-weight: 600;
  line-height: 1;
  color: white;
  background-color: var(--glyph-color);
  border-radius: 30%;
  box-shadow: 0 2px 5px color-mix(in srgb, var(--glyph-color) 18%, transparent), inset 0 1px rgb(255 255 255 / 18%);
}
.glyph-icon > svg {
  width: 60%;
  height: 60%;
}
</style>
