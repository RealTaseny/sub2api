import { computed } from 'vue'
import type { ChartOptions } from 'chart.js'
import type { UserBreakdownParams } from '@/api/admin/dashboard'
import type { UserSpendingRankingItem } from '@/types'
import { formatCost, formatTokens, useChartTheme } from './insights'

export type DistributionMetric = 'tokens' | 'actual_cost'

export interface DistributionProps {
  metric?: DistributionMetric
  loading?: boolean
  showMetricToggle?: boolean
  enableBreakdown?: boolean
  showAccountCost?: boolean
  startDate?: string
  endDate?: string
  filters?: Record<string, unknown>
}

export interface DistributionRow {
  key: string | number
  label: string
  requests: number
  total_tokens: number
  actual_cost: number
  cost?: number
  account_cost?: number
  breakdown?: UserBreakdownParams
  user?: UserSpendingRankingItem
}

export function useDoughnutOptions(metric: () => DistributionMetric) {
  const theme = useChartTheme()
  return computed<ChartOptions<'doughnut'>>(() => ({
    responsive: true,
    maintainAspectRatio: false,
    cutout: '73%',
    spacing: 2,
    animation: theme.value.animation,
    plugins: {
      legend: { display: false },
      tooltip: {
        callbacks: {
          label(context) {
            const value = Number(context.raw)
            const total = context.dataset.data.reduce((sum, current) => sum + current, 0)
            const share = total > 0 ? (value / total * 100).toFixed(1) : '0.0'
            const formatted = metric() === 'actual_cost' ? '$' + formatCost(value) : formatTokens(value)
            return context.label + ': ' + formatted + ' (' + share + '%)'
          }
        }
      }
    }
  }))
}
