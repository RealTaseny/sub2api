import { describe, expect, it } from 'vitest'
import { listPlatformIds, getPlatformSpec, supportsPricingModelSync } from '../platformCatalog'
import { CONCRETE_PLATFORM_OPTIONS, GROUP_PLATFORM_OPTIONS } from '../platforms'

describe('platform catalog', () => {
  it('offers only OpenAI for groups, accounts and pricing', () => {
    const expected = [{ value: 'openai', label: 'OpenAI' }]
    expect(listPlatformIds()).toEqual(['openai'])
    expect(GROUP_PLATFORM_OPTIONS).toEqual(expected)
    expect(CONCRETE_PLATFORM_OPTIONS).toEqual(expected)
    expect(getPlatformSpec('openai')?.gateway).toBe('openai')
    expect(supportsPricingModelSync('openai')).toBe(true)
  })

  it.each(['retired', '', null, undefined])('does not resolve an unknown platform %s', id => {
    expect(getPlatformSpec(id)).toBeUndefined()
    expect(supportsPricingModelSync(id)).toBe(false)
  })
})
