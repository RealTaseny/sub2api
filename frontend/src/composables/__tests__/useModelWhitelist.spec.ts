import { describe, expect, it } from 'vitest'
import { allModels } from '../useModelWhitelist'

describe('OpenAI model suggestions', () => {
  it('contains only unique exact IDs', () => {
    const ids = allModels.map(m => m.value)
    expect(ids).toContain('gpt-5.5')
    expect(new Set(ids).size).toBe(ids.length)
    for (const model of allModels) {
      expect(model.value).toMatch(/^gpt-[a-z0-9.-]+$/)
      expect(model.label).toBe(model.value)
    }
  })
})
