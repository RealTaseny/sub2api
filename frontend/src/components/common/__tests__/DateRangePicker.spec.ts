import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick, ref } from 'vue'

import DateRangePicker from '../DateRangePicker.vue'

const messages: Record<string, string> = {
  'dates.today': 'Today',
  'dates.yesterday': 'Yesterday',
  'dates.last24Hours': 'Yesterday & today',
  'dates.last7Days': 'Last 7 Days',
  'dates.last14Days': 'Last 14 Days',
  'dates.last30Days': 'Last 30 Days',
  'dates.thisMonth': 'This Month',
  'dates.lastMonth': 'Last Month',
  'dates.startDate': 'Start Date',
  'dates.endDate': 'End Date',
  'dates.apply': 'Apply',
  'dates.selectDateRange': 'Select date range'
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
    locale: ref('en')
  })
}))

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

describe('DateRangePicker', () => {
  it('can display the inclusive dates instead of the two-day preset label', async () => {
    const now = new Date()
    const yesterday = new Date(now)
    yesterday.setDate(now.getDate() - 1)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: formatLocalDate(yesterday),
        endDate: formatLocalDate(now)
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('Yesterday & today')
    await wrapper.setProps({ showRange: true })
    expect(wrapper.get('.date-picker-value').text()).toContain(
      `${formatLocalDate(yesterday)} ~ ${formatLocalDate(now)}`
    )
    wrapper.unmount()
  })

  it('emits range updates with last24Hours preset when applied', async () => {
    const now = new Date()
    const today = formatLocalDate(now)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: today,
        endDate: today
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    await wrapper.find('.date-picker-trigger').trigger('click')
    const presetButton = wrapper.findAll('.date-picker-preset').find((node) =>
      node.text().includes('Yesterday & today')
    )
    expect(presetButton).toBeDefined()

    await presetButton!.trigger('click')
    await wrapper.find('.date-picker-apply').trigger('click')

    const nowAfterClick = new Date()
    const yesterdayAfterClick = new Date(nowAfterClick)
    yesterdayAfterClick.setDate(nowAfterClick.getDate() - 1)
    const expectedStart = formatLocalDate(yesterdayAfterClick)
    const expectedEnd = formatLocalDate(nowAfterClick)

    expect(wrapper.emitted('update:startDate')?.[0]).toEqual([expectedStart])
    expect(wrapper.emitted('update:endDate')?.[0]).toEqual([expectedEnd])
    expect(wrapper.emitted('change')?.[0]).toEqual([
      {
        startDate: expectedStart,
        endDate: expectedEnd,
        preset: 'last24Hours'
      }
    ])
    wrapper.unmount()
  })

  it('discards draft edits on Escape and returns focus to the trigger', async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: { startDate: '2024-02-04', endDate: '2024-02-08' }
    })
    const trigger = wrapper.get('.date-picker-trigger')
    const applied = trigger.text()
    await trigger.trigger('click')
    await wrapper.get('.date-picker-preset').trigger('click')
    expect(trigger.text()).toBe(applied)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(wrapper.emitted('change')).toBeUndefined()
    await trigger.trigger('click')
    const dates = wrapper.findAll<HTMLInputElement>('input[type="date"]').map((input) => input.element.value)
    expect(dates).toEqual(['2024-02-04', '2024-02-08'])
    wrapper.unmount()
  })

  it('waits for a complete calendar range and applies it once', async () => {
    const wrapper = mount(DateRangePicker, {
      props: { startDate: '2024-02-04', endDate: '2024-02-08' }
    })
    await wrapper.get('.date-picker-trigger').trigger('click')
    await wrapper.get('[data-value="2024-02-19"]').trigger('click')
    const apply = wrapper.get('.date-picker-apply')
    expect(apply.attributes('disabled')).toBeDefined()
    await wrapper.get('[data-value="2024-02-29"]').trigger('click')
    expect(apply.attributes('disabled')).toBeUndefined()
    expect(wrapper.emitted('change')).toBeUndefined()
    await apply.trigger('click')
    expect(wrapper.emitted('change')).toEqual([
      [{ startDate: '2024-02-19', endDate: '2024-02-29', preset: null }]
    ])
    wrapper.unmount()
  })
})
