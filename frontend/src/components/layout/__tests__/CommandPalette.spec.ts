import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import CommandPalette from '../CommandPalette.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key })
}))

const entries = [
  { path: '/profile', label: '个人资料', section: '我的账户', icon: null },
  { path: '/keys', label: 'API 密钥', section: '工作台', icon: null }
]

function openSearch() {
  const wrapper = mount(CommandPalette, { props: { entries } })
  const dialog = new DOMWrapper(document.querySelector('dialog')!)
  return { wrapper, dialog, input: dialog.get('input') }
}

describe('CommandPalette', () => {
  beforeEach(() => {
    // jsdom does not implement the native modal or scrolling APIs.
    HTMLDialogElement.prototype.showModal = function () { this.open = true }
    HTMLDialogElement.prototype.close = function () {
      this.open = false
      this.dispatchEvent(new Event('close'))
    }
    HTMLElement.prototype.scrollIntoView = vi.fn()
  })

  afterEach(() => {
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'close')
    Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView')
  })

  it('limits results to the supplied navigation and selects a Chinese match with Enter', async () => {
    const { wrapper, dialog, input } = openSearch()
    await flushPromises()
    expect(dialog.element.open).toBe(true)
    expect(dialog.findAll('[cmdk-item]').map((item) => item.attributes('data-value')))
      .toEqual(['/keys', '/profile', 'theme'])
    await input.setValue('个人资料')
    await flushPromises()
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('navigate')).toEqual([['/profile']])
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('can switch themes without navigating away', async () => {
    const { wrapper, dialog } = openSearch()
    await flushPromises()
    await dialog.get('[data-value="theme"]').trigger('click')
    expect(wrapper.emitted('theme')).toHaveLength(1)
    expect(wrapper.emitted('navigate')).toBeUndefined()
    expect(dialog.element.open).toBe(false)
    wrapper.unmount()
  })
})
