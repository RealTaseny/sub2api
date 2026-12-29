import { computed, ref } from 'vue'
import { createSharedComposable, useMutationObserver, usePreferredReducedMotion } from '@vueuse/core'
import type { ScriptableContext } from 'chart.js'

const palette = [
  '#2178F7', '#29BF83', '#F08638', '#805DDC', '#E95280', '#C9506D',
  '#487486', '#AF9140', '#3274AE', '#A45EAF', '#8D7284', '#B45C33'
]

export const useChartTheme = createSharedComposable(() => {
  const root = document.documentElement
  const dark = ref(root.classList.contains('dark'))
  useMutationObserver(root, () => { dark.value = root.classList.contains('dark') }, {
    attributes: true, attributeFilter: ['class']
  })
  const motion = usePreferredReducedMotion()
  return computed(() => ({
    dark: dark.value,
    animation: { duration: motion.value === 'reduce' ? 0 : 280 },
    text: dark.value ? '#BEC1C9' : '#636B78',
    grid: dark.value ? '#383B42' : '#E5E7EB',
    colors: dark.value ? ['#69A9FF', '#4CDEA8', '#FFAF75', '#AD8FF6', ...palette.slice(4)] : palette
  }))
})

export const seriesGradient = (color: string) => ({ chart }: ScriptableContext<'line'>) => {
  const { ctx, chartArea } = chart
  if (!chartArea) return 'transparent'
  const gradient = ctx.createLinearGradient(0, chartArea.top, 0, chartArea.bottom)
  gradient.addColorStop(0, color + '28')
  gradient.addColorStop(1, color + '03')
  return gradient
}

export { formatTokens, formatCost, formatTickDate, numberValue } from './format'
