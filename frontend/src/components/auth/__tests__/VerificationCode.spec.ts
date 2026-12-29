import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import VerificationCode from '../VerificationCode.vue'

describe('VerificationCode', () => {
  it('retains one native one-time-code field and filters non-digit input', async () => {
    const wrapper = mount(VerificationCode, {
      props: { modelValue: '' },
      attrs: { id: 'code', required: true, 'aria-label': 'Verification code' }
    })
    const input = wrapper.get('input')
    expect(input.attributes('autocomplete')).toBe('one-time-code')
    expect(input.attributes('id')).toBe('code')
    expect(input.attributes('aria-label')).toBe('Verification code')
    expect(input.element.validity.valueMissing).toBe(true)
    await input.setValue('2a4')
    expect(wrapper.emitted('update:modelValue')).toEqual([['24']])
    expect(input.element.validity.patternMismatch).toBe(true)
  })

  it('accepts a complete formatted code from the clipboard in one update', async () => {
    const wrapper = mount(VerificationCode, { props: { modelValue: '12' } })
    await wrapper.get('input').trigger('paste', { clipboardData: { getData: () => '728-416' } })
    expect(wrapper.emitted('update:modelValue')).toEqual([['728416']])
    await wrapper.setProps({ modelValue: '728416', disabled: true, verified: true })
    expect(wrapper.get('input').element.disabled).toBe(true)
    expect(wrapper.findAll('[aria-hidden="true"]').map(box => box.text()).join('')).toBe('728416')
  })
})
