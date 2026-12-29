import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import PublicSearch from '../PublicSearch.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

enableAutoUnmount(afterEach)

function mountSearch() {
  return mount(PublicSearch, {
    attachTo: document.body,
    props: {
      items: [
        { label: 'Sign in', href: '/login', icon: 'grid' },
        { label: 'Examples', href: '#quickstart', icon: 'terminal' },
        { label: 'Docs', href: 'https://example.com', icon: 'book', external: true }
      ]
    },
    global: { stubs: { Icon: true } }
  })
}

describe('Public search', () => {
  it.each(['ctrlKey', 'metaKey'])('opens with %s + K, filters by destination, then clears the query', async (modifier) => {
    const w = mountSearch()
    await nextTick()
    const event = new KeyboardEvent('keydown', { key: 'k', [modifier]: true, cancelable: true })
    window.dispatchEvent(event)
    await nextTick()
    expect(event.defaultPrevented).toBe(true)
    const input = w.get('input')
    expect(document.activeElement).toBe(input.element)
    expect(w.findAll('[role=option]')).toHaveLength(3)
    await input.setValue('QUICK')
    expect(w.get('[role=option]').attributes('href')).toBe('#quickstart')
    await input.setValue('no-matching-route')
    expect(w.get('[role=option]').attributes('aria-disabled')).toBe('true')
    await w.get('button').trigger('click')
    expect(input.element.value).toBe('')
    expect(w.findAll('[role=option]')).toHaveLength(3)
    await input.trigger('keydown.esc')
    expect(input.attributes('aria-expanded')).toBe('false')
  })

  it('keeps an accessible link for each result and only follows Enter after composition', async () => {
    const w = mountSearch()
    const input = w.get('input')
    await input.setValue('docs')
    const link = w.get('a[role=option]')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toContain('noopener')
    expect(input.attributes('aria-activedescendant')).toBe(link.attributes('id'))
    const click = vi.fn((event: Event) => event.preventDefault())
    link.element.addEventListener('click', click)
    await input.trigger('keydown.enter', { isComposing: true })
    expect(click).not.toHaveBeenCalled()
    await input.trigger('keydown.enter')
    expect(click).toHaveBeenCalledOnce()
    expect(input.attributes('aria-expanded')).toBe('false')
  })
})
