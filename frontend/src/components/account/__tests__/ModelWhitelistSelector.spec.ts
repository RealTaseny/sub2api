import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ModelWhitelistSelector from '../ModelWhitelistSelector.vue'

const info = vi.hoisted(() => vi.fn())
const copy = vi.hoisted(() => vi.fn())
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showInfo: info }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

const render = (modelValue: string[] = []) =>
  mount(ModelWhitelistSelector, {
    props: { modelValue },
    global: { stubs: { Icon: true, ModelIcon: true } }
  })

describe('model allowlist', () => {
  it.each(['gpt-*', '*', 'gpt-*-mini'])('rejects wildcard %s and accepts a corrected ID', async (pattern) => {
    const wrapper = render()
    const input = wrapper.get('input')
    await input.setValue(pattern)
    await input.trigger('keydown.enter')
    expect(info).toHaveBeenCalledWith('admin.accounts.modelWildcardNotSupported')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await input.setValue(' custom-model ')
    await input.trigger('keydown.enter')
    expect(wrapper.emitted('update:modelValue')).toEqual([[['custom-model']]])
  })

  it('does not duplicate an existing exact model', async () => {
    const wrapper = render(['gpt-5.5'])
    const input = wrapper.get('input')
    await input.setValue('gpt-5.5')
    await input.trigger('keydown.enter')
    expect(info).toHaveBeenCalledWith('admin.accounts.modelExists')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('ignores Enter events while the input method is composing', async () => {
    const wrapper = render()
    const input = wrapper.get('input')
    await input.setValue('some-value')
    await input.trigger('compositionstart')
    await input.trigger('keydown.enter')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await input.trigger('compositionend')
    await input.trigger('keydown.enter')
    expect(wrapper.emitted('update:modelValue')).toEqual([[['some-value']]])
  })

  it('copies a filtered model without selecting it, then allows explicitly selecting it', async () => {
    const wrapper = render()
    await wrapper.get('.cursor-pointer').trigger('click')
    await wrapper.findAll('input')[0].setValue('GPT-5.5')
    expect(wrapper.findAll('[data-testid=model-option]')).toHaveLength(1)
    await wrapper.get('[data-testid=copy-model-id]').trigger('click')
    expect(copy).toHaveBeenCalledWith('gpt-5.5')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.get('[data-testid=select-model]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[['gpt-5.5']]])
  })
})
