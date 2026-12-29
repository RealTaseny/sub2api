import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import GroupSelector from '../GroupSelector.vue'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const groups = [
  { id: 1, name: 'Basic', platform: 'openai', status: 'active' },
  { id: 2, name: 'Legacy', platform: 'legacy', status: 'active' },
  { id: 3, name: 'Retired', platform: 'openai', status: 'inactive' }
] as any

const mountSelector = (modelValue: number[] = []) => mount(GroupSelector, {
  props: { modelValue, groups },
  global: { stubs: { GroupBadge: { props: ['name'], template: '<span>{{ name }}</span>' }, Icon: true } }
})

describe('GroupSelector', () => {
  it('offers only active OpenAI groups', () => {
    const wrapper = mountSelector()
    expect(wrapper.text()).toContain('Basic')
    expect(wrapper.text()).not.toContain('Legacy')
    expect(wrapper.text()).not.toContain('Retired')
  })

  it('preserves the selection until the user changes it', async () => {
    const wrapper = mountSelector([1])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.get('input[type=checkbox]').setValue(false)
    expect(wrapper.emitted('update:modelValue')).toEqual([[[]]])
  })
})
