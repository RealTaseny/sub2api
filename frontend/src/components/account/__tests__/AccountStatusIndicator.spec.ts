import { beforeAll, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountStatusIndicator from '../AccountStatusIndicator.vue'
import type { Account } from '@/types'
import { loadLocaleMessages } from '@/i18n'

vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

beforeAll(() => loadLocaleMessages('en'))

function render(data: Partial<Account>) {
  const account = { status: 'active', schedulable: true, ...data } as Account
  return mount(AccountStatusIndicator, { props: { account } })
}

describe('runtime account status', () => {
  it.each([
    [{}, 'admin.accounts.status.active'],
    [{ status: 'disabled' }, 'siwc.state.retired'],
    [{ schedulable: false }, 'admin.accounts.status.paused'],
    [{ rate_limit_reset_at: '2099-01-01T00:00:00Z' }, 'admin.accounts.status.rateLimited'],
    [{ rate_limit_reset_at: '2000-01-01T00:00:00Z' }, 'admin.accounts.status.active'],
    [
      { extra: { codex_5h_used_percent: 100, codex_5h_reset_at: '2099-01-01T00:00:00Z' } },
      'admin.accounts.status.rateLimited'
    ],
    [
      { extra: { codex_5h_used_percent: 100, codex_5h_reset_at: '2000-01-01T00:00:00Z' } },
      'admin.accounts.status.active'
    ],
    [{ overload_until: '2099-01-01T00:00:00Z' }, 'admin.accounts.status.overloaded']
  ] as const)('renders %s', (data, expected) => {
    expect(render(data).text()).toContain(expected)
  })

  it('prioritizes error messages over temporary rate limits', () => {
    const wrapper = render({
      status: 'error',
      error_message: 'Cannot authenticate',
      rate_limit_reset_at: '2099-01-01T00:00:00Z'
    })
    expect(wrapper.text()).toContain('admin.accounts.status.error')
    expect(wrapper.text()).toContain('Cannot authenticate')
  })

  it('opens details for temporarily unschedulable accounts', async () => {
    const wrapper = render({ temp_unschedulable_until: '2099-01-01T00:00:00Z' })
    await wrapper.get('[title="admin.accounts.status.viewTempUnschedDetails"]').trigger('click')
    expect(wrapper.emitted('show-temp-unsched')).toHaveLength(1)
  })
})
