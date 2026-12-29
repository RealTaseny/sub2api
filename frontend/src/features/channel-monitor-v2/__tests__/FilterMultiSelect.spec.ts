import { afterEach, describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import FilterMultiSelect from '../FilterMultiSelect.vue'

enableAutoUnmount(afterEach)

function mountFilter() {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { channelMonitorV2: { filters: { labelValue: '{label}: {value}' } } } }
  })
  return mount(FilterMultiSelect, {
    attachTo: document.body,
    props: {
      label: 'Platform',
      allLabel: 'All',
      modelValue: ['one'],
      options: [{ label: 'First', value: 'one' }, { label: 'Second', value: 'two' }]
    },
    global: { plugins: [i18n], stubs: { Teleport: true } }
  })
}

describe('channel filters', () => {
  it('opens on the selected option, allows multiple choices and restores keyboard focus', async () => {
    const wrapper = mountFilter()
    const trigger = wrapper.get('button')
    expect(trigger.attributes('aria-label')).toBe('Platform: First')
    await trigger.trigger('click')
    await flushPromises()
    const [all, first, second] = wrapper.findAll('[role="option"]')
    expect(document.activeElement).toBe(first.element)
    await first.trigger('keydown.down')
    expect(document.activeElement).toBe(second.element)
    await second.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[['one', 'two']]])
    expect(trigger.attributes('aria-expanded')).toBe('true')
    await second.trigger('keydown.down')
    expect(document.activeElement).toBe(all.element)
    await all.trigger('click')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([[]])
    await all.trigger('keydown.esc')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
  })
})
