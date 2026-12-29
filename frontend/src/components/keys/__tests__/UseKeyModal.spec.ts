import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import UseKeyModal from '../UseKeyModal.vue'
import { maskApiKey } from '@/utils/maskApiKey'

const copy = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

const apiKey = 'sk-example-secret-for-testing'
function render(baseUrl: string, groupBound = true) {
  return mount(UseKeyModal, {
    props: { show: true, apiKey, baseUrl, groupBound },
    global: { stubs: { BaseDialog: { template: '<div><slot/></div>' }, Icon: true } }
  })
}

describe('OpenAI SDK usage', () => {
  it.each(['https://example.test/', 'https://example.test/v1', 'https://example.test/v1/'])(
    'normalizes the base URL %s and never embeds the key in a sample',
    async (baseUrl) => {
      const wrapper = render(baseUrl)
      expect(wrapper.get<HTMLInputElement>('#OPENAI_BASE_URL').element.value).toBe('https://example.test/v1')
      expect(wrapper.get<HTMLInputElement>('#OPENAI_API_KEY').element.value).toBe(maskApiKey(apiKey))
      expect(wrapper.html()).not.toContain(apiKey)
      const example = wrapper.get('code').text()
      for (const path of ['/models', '/responses', '/chat/completions']) {
        expect(example).toContain('$OPENAI_BASE_URL' + path)
      }
      expect(example).toContain('Bearer $OPENAI_API_KEY')
      await wrapper.get('[aria-label="common.copy OPENAI_API_KEY"]').trigger('click')
      expect(copy).toHaveBeenCalledWith(apiKey)
    }
  )

  it.each(['Python', 'Node.js'])(
    'provides SDK examples for %s using the configured environment',
    async (tab) => {
      const wrapper = render('https://example.test')
      await wrapper
        .findAll('button')
        .find((button) => button.text() === tab)!
        .trigger('click')
      expect(wrapper.get('code').text()).toContain('client.responses.create')
      expect(wrapper.get('code').text()).toContain('client.models.list()')
      expect(wrapper.html()).not.toContain(apiKey)
    }
  )

  it('uses server-sent events for Responses and Chat Completions', async () => {
    const wrapper = render('https://example.test')
    await wrapper.findAll('button').find(button => button.text() === 'SSE')!.trigger('click')
    const code = wrapper.get('code').text()
    expect(code).toContain('curl -N "$OPENAI_BASE_URL/responses"')
    expect(code).toContain('curl -N "$OPENAI_BASE_URL/chat/completions"')
    expect(code.match(/"stream":true/g)).toHaveLength(2)
    expect(code.match(/Accept: text\/event-stream/g)).toHaveLength(2)
    expect(code).not.toContain(apiKey)
  })

  it('explains when a key has no assigned group', () => {
    const wrapper = render('https://example.test', false)
    expect(wrapper.text()).toContain('keys.useKeyModal.noGroupTitle')
    expect(wrapper.find('code').exists()).toBe(false)
  })
})
