import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import BatchFingerprintModal from '../BatchFingerprintModal.vue'

const { get, put, detect, loadReferences } = vi.hoisted(() => ({
  get: vi.fn(), put: vi.fn(), detect: vi.fn(), loadReferences: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient: { get, put } }))
vi.mock('@/fingerprint/detect', () => ({ detect }))
vi.mock('@/fingerprint/referenceCache', () => ({ loadReferences }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string, args?: object) => [key, ...Object.values(args ?? {})].join(' ') })
}))

const match = {
  decision: 'ranked', mappedModel: 'upstream', ranking: [{ model: 'upstream', score: 95.2 }]
}
function render(ids = [1, 2]) {
  return mount(BatchFingerprintModal, {
    props: { targets: ids.map(id => ({ id, name: 'account-' + id, ready: id !== 0 })) },
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' },
        Select: { props: ['options', 'modelValue'], template: '<select @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="o in options" :value="o.value">{{o.label}}</option></select>' }
      }
    }
  })
}
beforeEach(() => {
  vi.resetAllMocks()
  get.mockResolvedValue({ data: [{ id: 'alias' }] })
  put.mockResolvedValue({})
  loadReferences.mockResolvedValue({ bank: new ArrayBuffer(2), detector: new ArrayBuffer(3) })
  detect.mockResolvedValue(match)
})

describe('Batch fingerprint checks', () => {
  it('previews model coverage and sends probes only to ready accounts with the chosen model', async () => {
    get.mockResolvedValueOnce({ data: [{ id: 'alias' }, { id: 'other' }] })
      .mockRejectedValueOnce(new Error('offline'))
    const wrapper = render([0, 1, 2, 3])
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(3)
    expect(wrapper.text()).toContain('alias (2/4)')
    expect(wrapper.text()).toContain('fingerprint.batch.notReady')
    expect(wrapper.text()).toContain('fingerprint.modelFailed')
    expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.get('select').setValue('other')
    expect(wrapper.text()).toContain('fingerprint.batch.preview 1 4 3')
    expect(wrapper.text()).toContain('fingerprint.batch.unsupported')
    expect(detect).not.toHaveBeenCalled()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(detect).toHaveBeenCalledOnce()
    expect(detect.mock.calls[0].slice(0, 2)).toEqual([1, 'other'])
    expect(detect.mock.calls[0][2]).toHaveLength(3)
    expect(put).toHaveBeenCalledWith('/admin/accounts/1/fingerprint-result',
      { model: 'other', top_model: 'upstream', result: 'match', score: 95.2 }, expect.anything())
    expect(wrapper.text()).toContain('95.2%')
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it('runs one account at a time, isolates probe and save failures and never persists unranked targets', async () => {
    let reject!: (error: Error) => void
    detect.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
      .mockResolvedValueOnce({ ...match, mappedModel: 'unknown' })
      .mockResolvedValueOnce({ decision: 'insufficient', mappedModel: 'test', ranking: [] })
    put.mockRejectedValueOnce(new Error('save'))
    const wrapper = render([1, 2, 3, 4, 5])
    await flushPromises()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(detect).toHaveBeenCalledOnce()
    reject(new Error('HTTP 429'))
    await flushPromises()
    expect(detect.mock.calls.map(call => call[0])).toEqual([1, 2, 3, 4, 5])
    expect(detect.mock.calls[0][3].aborted).toBe(true)
    expect(detect.mock.calls[1][3].aborted).toBe(false)
    expect(loadReferences).toHaveBeenCalledOnce()
    expect(put.mock.calls.map(call => call[0])).toEqual(['/admin/accounts/4/fingerprint-result', '/admin/accounts/5/fingerprint-result'])
    for (const message of ['HTTP 429', 'fingerprint.unlisted', 'fingerprint.short', 'fingerprint.saveFailed', 'fingerprint.batch.summary 1 4 0']) {
      expect(wrapper.text()).toContain(message)
    }
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it('stops on cancellation without overwriting completed results or starting the next account', async () => {
    let resolve!: (value: typeof match) => void
    detect.mockResolvedValueOnce(match).mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const wrapper = render([1, 2, 3])
    await flushPromises()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    await wrapper.get('.btn-secondary').trigger('click')
    expect(detect.mock.calls[1][3].aborted).toBe(true)
    resolve(match)
    await flushPromises()
    expect(detect).toHaveBeenCalledTimes(2)
    expect(put).toHaveBeenCalledOnce()
    expect(wrapper.text()).toContain('fingerprint.batch.cancelled')
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it('finishes a pending save on cancellation and skips the next account', async () => {
    let finish!: () => void
    put.mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve }))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    await wrapper.get('.btn-secondary').trigger('click')
    expect(put.mock.calls[0][2].signal.aborted).toBe(false)
    expect(wrapper.text()).toContain('fingerprint.batch.saving')
    expect(wrapper.emitted('saved')).toBeUndefined()
    finish()
    await flushPromises()
    expect(detect).toHaveBeenCalledOnce()
    expect(wrapper.emitted('saved')).toHaveLength(1)
    expect(wrapper.text()).toContain('fingerprint.batch.summary 1 0 0')
    expect(wrapper.text()).toContain('fingerprint.batch.cancelled')
    wrapper.unmount()
  })

  it('requires verified references before spending any probe quota', async () => {
    loadReferences.mockRejectedValue(new Error('INVALID_REFERENCE_CHECKSUM'))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('fingerprint.checksumFailed')
    expect(detect).not.toHaveBeenCalled()
    expect(put).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('bounds model discovery and aborts the queue on close', async () => {
    get.mockImplementation(() => new Promise(() => {}))
    const wrapper = render([1, 2, 3, 4, 5])
    expect(get).toHaveBeenCalledTimes(3)
    await wrapper.get('.btn-secondary').trigger('click')
    expect(get.mock.calls.every(call => call[1].signal.aborted)).toBe(true)
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })
})
