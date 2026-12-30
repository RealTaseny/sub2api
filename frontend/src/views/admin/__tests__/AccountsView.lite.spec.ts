import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
const { refresh, revoke, codexQuota, showWarning, showSuccess } = vi.hoisted(() => ({
  refresh: vi.fn(),
  codexQuota: vi.fn(),
  showSuccess: vi.fn(),
  revoke: vi.fn(),
  showWarning: vi.fn()
}))
vi.mock('@/api/admin/siwc', () => ({ siwcAPI: { refresh, revoke, codexQuota } }))

const {
  listAccounts,
  exportData,
  listWithEtag,
  getById,
  getBatchTodayStats,
  getAllProxies,
  getAllGroups,
  showError
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  exportData: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      exportData,
      getById,
      listWithEtag,
      getBatchTodayStats,
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn()
    },
    proxies: { getAllWithCount: getAllProxies },
    groups: { getAll: getAllGroups }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showWarning, showSuccess, showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const DataTableStub = defineComponent({
  props: { data: { type: Array, default: () => [] }, loading: Boolean },
  template: `
    <div>
      <template v-if="!loading"><div v-for="row in data" :key="row.id" :data-account-name="row.name">
        <slot name="cell-select" :row="row" />
        <slot name="cell-name" :row="row" :value="row.name" />
        <slot name="cell-platform_type" :row="row" />
        <slot name="cell-quota" :row="row" />
        <slot name="cell-fingerprint" :row="row" />
        <slot name="cell-schedulable" :row="row" />
        <slot name="cell-groups" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div></template>
    </div>
  `
})

const AccountGroupsCellStub = defineComponent({
  props: { groups: { type: Array, default: () => [] } },
  template: '<span data-test="account-groups">{{ groups.map(group => group.name).join(",") }}</span>'
})

const EditAccountModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null }, proxies: Array },
  template: '<div data-test="edit-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTestModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="test-account">{{ show ? account?.name : "" }}</div>'
})

const AccountStatsModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="stats-account">{{ show ? account?.name : "" }}</div>'
})

function mountView(stubActionMenu = true) {
  return mount(AccountsView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot name="actions" /><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: DataTableStub,
        AccountTableActions: {
          template: `<div><button data-test="export" @click="$emit('export')">export</button><button data-test="open-import" @click="$emit('import')">import</button><button data-test="open-create" @click="$emit('create')">create</button><slot name="after" /></div>`
        },
        AccountTableFilters: true,
        BatchFingerprintModal: true,
        Pagination: true,
        ConfirmDialog: {
          props: ['show', 'title'],
          template:
            '<div v-if="show" :data-confirm="title"><slot/><button @click="$emit(\'confirm\')">confirm</button></div>'
        },
        AccountActionMenu: stubActionMenu,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: AccountTestModalStub,
        AccountStatsModal: AccountStatsModalStub,
        ScheduledTestsPanel: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        CreateAccountModal: true,
        EditAccountModal: EditAccountModalStub,
        BulkEditAccountModal: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: AccountGroupsCellStub,
        HelpTooltip: true,
        Icon: true,
        Teleport: stubActionMenu
      }
    }
  })
}

const listRow = {
  id: 42,
  name: 'compact row',
  platform: 'openai',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  concurrency: 2,
  priority: 1,
  group_ids: [7],
  extra: {},
  credentials: { siwc_state: 'ready' }
}

const fullAccount = {
  ...listRow,
  groups: [{ id: 7, name: 'primary', platform: 'openai' }],
  account_groups: [{ account_id: 42, group_id: 7 }],
  credentials: { siwc_state: 'ready', model_mapping: { alias: 'gpt-5.5' } },
  extra: { detail_only: true }
}

describe('admin AccountsView lite account list', () => {
  beforeEach(() => {
    localStorage.clear()
    listAccounts
      .mockReset()
      .mockResolvedValue({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    listWithEtag.mockReset().mockResolvedValue({ notModified: true, etag: 'compact-etag', data: null })
    getById.mockReset().mockResolvedValue(fullAccount)
    getBatchTodayStats.mockReset().mockResolvedValue({ stats: {} })
    getAllProxies.mockReset().mockResolvedValue([])
    getAllGroups.mockReset().mockResolvedValue([{ id: 7, name: 'primary', platform: 'openai' }])
    showError.mockReset()
    exportData.mockReset()
    refresh.mockReset()
    codexQuota.mockReset()
    showSuccess.mockReset()
    revoke.mockReset()
    showWarning.mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('passes the complete cross-page selection to the fingerprint dialog and reloads once on save', async () => {
    listAccounts.mockResolvedValueOnce({ items: [listRow], total: 3, page: 1, pages: 2 })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.text()).not.toContain('fingerprint.batch.title')
    await wrapper.get('input[aria-label="compact row"]').setValue(true)
    const click = (label: string) => wrapper.findAll('button').find(button => button.text().includes(label))!.trigger('click')
    await click('fingerprint.batch.title')
    const dialog = () => wrapper.getComponent({ name: 'BatchFingerprintModal' })
    expect(dialog().props('targets')).toEqual([{ id: 42, name: 'compact row', ready: true }])
    dialog().vm.$emit('close')
    await flushPromises()
    listAccounts.mockResolvedValueOnce({ items: [listRow], total: 3, pages: 2 })
      .mockResolvedValueOnce({ items: [
        { ...listRow, id: 43, name: 'Codex', credentials: { siwc_state: 'codex_only', codex_state: 'ready' } },
        { ...listRow, id: 44, name: 'expired', credentials: { siwc_state: 'reauth_required' } }
      ], total: 3, pages: 2 })
    await click('admin.accounts.bulkActions.selectAllResults')
    await flushPromises()
    await click('fingerprint.batch.title')
    expect(dialog().props('targets')).toEqual([
      { id: 42, name: 'compact row', ready: true },
      { id: 43, name: 'Codex', ready: true },
      { id: 44, name: 'expired', ready: false }
    ])
    expect(getById).not.toHaveBeenCalled()
    listAccounts.mockClear()
    dialog().vm.$emit('saved')
    await flushPromises()
    expect(listAccounts).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('opens SIWC credentials from the toolbar and backs up through a distinct dialog', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-import"]').trigger('click')
    const create = wrapper.getComponent({ name: 'CreateAccountModal' })
    expect(create.props('initialMethod')).toBe('importFile')
    expect(create.props('show')).toBe(true)
    create.vm.$emit('backup')
    await flushPromises()
    expect(create.props('show')).toBe(false)
    const backup = wrapper.getComponent({ name: 'ImportDataModal' })
    expect(backup.props('show')).toBe(true)
    backup.vm.$emit('close')
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    expect(create.props('initialMethod')).toBe('signIn')
    wrapper.unmount()
  })

  it('loads proxies with account counts and passes them to create and edit modals', async () => {
    const proxies = [
      { id: 1, name: 'Unused proxy', account_count: 0 },
      { id: 2, name: 'Shared proxy', account_count: 7 }
    ]
    getAllProxies.mockResolvedValue(proxies)
    const wrapper = mountView()
    await flushPromises()

    expect(getAllProxies).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent({ name: 'CreateAccountModal' }).props('proxies')).toEqual(proxies)
    expect(wrapper.findComponent(EditAccountModalStub).props('proxies')).toEqual(proxies)
    wrapper.unmount()
  })

  it('reloads proxy account counts each time the create dialog opens and keeps them on failure', async () => {
    const initial = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const refreshed = [{ id: 2, name: 'Shared proxy', account_count: 8 }]
    getAllProxies
      .mockResolvedValueOnce(initial)
      .mockResolvedValueOnce(refreshed)
      .mockRejectedValueOnce(new Error('offline'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView()
    await flushPromises()
    const createModal = () => wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal().props('proxies')).toEqual(initial)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)
    expect(createModal().props('proxies')).toEqual(refreshed)

    createModal().vm.$emit('close')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal().props('proxies')).toEqual(refreshed)
    wrapper.unmount()
  })

  it('applies an older proxy response when a newer refresh fails, but never lets it overwrite a newer one', async () => {
    type ProxyList = Array<{ id: number; name: string; account_count: number }>
    const deferred = () => {
      let resolve!: (value: ProxyList) => void
      let reject!: (reason: Error) => void
      const promise = new Promise<ProxyList>((res, rej) => {
        resolve = res
        reject = rej
      })
      return { promise, resolve, reject }
    }
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const createModal = (wrapper: ReturnType<typeof mountView>) =>
      wrapper.findComponent({ name: 'CreateAccountModal' })

    // Mount request is slow; the dialog-open request fails first.
    const mountLoad = deferred()
    const openLoad = deferred()
    getAllProxies.mockReturnValueOnce(mountLoad.promise).mockReturnValueOnce(openLoad.promise)
    let wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    openLoad.reject(new Error('offline'))
    await flushPromises()
    mountLoad.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    wrapper.unmount()

    // Mount request is slow; the dialog-open request succeeds first with newer counts.
    const slowMount = deferred()
    const fastOpen = deferred()
    getAllProxies.mockReset().mockReturnValueOnce(slowMount.promise).mockReturnValueOnce(fastOpen.promise)
    wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    fastOpen.resolve([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    await flushPromises()
    slowMount.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    wrapper.unmount()
  })

  it('refreshes proxy account counts after accounts are created while the dialog stays open', async () => {
    const before = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const after = [{ id: 2, name: 'Shared proxy', account_count: 9 }]
    getAllProxies.mockResolvedValueOnce(before).mockResolvedValueOnce(before).mockResolvedValueOnce(after)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    const createModal = wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal.props('proxies')).toEqual(before)

    createModal.vm.$emit('created')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal.props('proxies')).toEqual(after)
    wrapper.unmount()
  })

  it.each([
    ['ready', {}, 'ready'],
    ['verifying', {}, 'verifying'],
    ['consent_required', {}, 'consent_required'],
    ['reauth_required', {}, 'reauth_required'],
    [undefined, { siwc_migration_state: 'legacy_codex_enrollment_required' }, 'legacy'],
    ['ready', { siwc_migration_state: 'retired_legacy_type' }, 'retired']
  ])('renders %s with migration metadata %j', async (state, extra, expected) => {
    const row = { ...listRow, credentials: { siwc_state: state }, extra }
    listAccounts.mockResolvedValueOnce({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.text()).toContain('siwc.state.' + expected)
    const test = wrapper.findAll('button').find((button) => button.attributes('aria-label') === 'fingerprint.title')!
    expect(test.attributes('disabled') !== undefined).toBe(expected !== 'ready')
    wrapper.unmount()
  })

  it('displays an explicit administrative pause without hiding the previous fingerprint', async () => {
    const row = {
      ...listRow,
      schedulable: false,
      extra: {
        admin_paused: true,
        fingerprint_last_check: {
          model: 'gpt-5.5',
          top_model: 'gpt-5.5',
          result: 'match',
          score: 93.75,
          checked_at: '2026-01-01T00:00:00Z'
        }
      }
    }
    listAccounts.mockResolvedValueOnce({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.text()).toContain('siwc.state.paused')
    expect(wrapper.text()).toContain('fingerprint.result.match')
    expect(wrapper.text()).toContain('93.8%')
    await wrapper
      .findAll('button')
      .find((button) => button.attributes('aria-label') === 'fingerprint.title')!
      .trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="test-account"]').text()).toBe(row.name)
    wrapper.unmount()
  })

  it('updates the affected account when SIWC refresh requires consent', async () => {
    refresh.mockResolvedValue({ ...fullAccount, credentials: { siwc_state: 'consent_required' } })
    const wrapper = mountView()
    await flushPromises()
    wrapper.findComponent(AccountActionMenu).vm.$emit('refresh-token', listRow)
    await flushPromises()
    expect(refresh).toHaveBeenCalledWith(42)
    expect(wrapper.text()).toContain('siwc.state.consent_required')
    wrapper.unmount()
  })

  it.each([
    {
      accounts: [{ name: 'Primary' }],
      skipped: 2,
      warning: 'admin.accounts.dataExportSkipped',
      downloads: 1
    },
    { accounts: [], skipped: 8, warning: 'admin.accounts.dataExportEmpty', downloads: 0 },
    { accounts: [{ name: 'Primary' }], skipped: 0, warning: null, downloads: 1 }
  ])(
    'reports skipped accounts and avoids empty downloads ($warning)',
    async ({ accounts, skipped, warning, downloads }) => {
      const download = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
      const create = vi.fn(() => 'blob:local-export')
      const release = vi.fn()
      vi.stubGlobal(
        'URL',
        class extends URL {
          static createObjectURL = create
          static revokeObjectURL = release
        }
      )
      exportData.mockResolvedValue({ accounts, skipped_accounts: skipped, proxies: [] })
      const wrapper = mountView()
      await flushPromises()
      await wrapper.get('[data-test="export"]').trigger('click')
      await wrapper.get('[data-confirm="admin.accounts.dataExport"] button').trigger('click')
      await flushPromises()
      expect(exportData).toHaveBeenCalledWith(expect.objectContaining({ includeProxies: true }))
      expect(download).toHaveBeenCalledTimes(downloads)
      expect(create).toHaveBeenCalledTimes(downloads)
      expect(release).toHaveBeenCalledTimes(downloads)
      if (warning) expect(showWarning).toHaveBeenCalledWith(warning)
      else expect(showWarning).not.toHaveBeenCalled()
      wrapper.unmount()
    }
  )

  it.each([true, false])('revokes the selected registration with forget=%s', async (forget) => {
    const wrapper = mountView()
    await flushPromises()
    revoke.mockResolvedValue({
      ...listRow,
      schedulable: false,
      credentials: { siwc_state: 'reauth_required' }
    })
    wrapper.findComponent(AccountActionMenu).vm.$emit('revoke', listRow)
    await flushPromises()
    const confirmation = wrapper.get('[data-confirm="siwc.revokeTitle"]')
    const checkbox = confirmation.get<HTMLInputElement>('input[type=checkbox]')
    expect(checkbox.element.checked).toBe(false)
    if (forget) await checkbox.setValue(true)
    await confirmation.get('button').trigger('click')
    await flushPromises()
    expect(revoke).toHaveBeenCalledWith(listRow.id, forget)
    expect(wrapper.text()).toContain('siwc.state.reauth_required')
    expect(wrapper.find('[data-confirm="siwc.revokeTitle"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('closes the dialog and reloads the account after local sign-out without remote confirmation', async () => {
    const wrapper = mountView()
    await flushPromises()
    revoke.mockRejectedValue({ reason: 'SIWC_REVOCATION_UNCONFIRMED', message: 'Local sign-out only' })
    wrapper.findComponent(AccountActionMenu).vm.$emit('revoke', listRow)
    await flushPromises()
    await wrapper.get('[data-confirm="siwc.revokeTitle"] button').trigger('click')
    await flushPromises()
    expect(showWarning).toHaveBeenCalledWith('Local sign-out only')
    expect(wrapper.find('[data-confirm="siwc.revokeTitle"]').exists()).toBe(false)
    expect(listAccounts).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('labels local requests separately and keeps a real remaining percentage when present', async () => {
    listAccounts.mockResolvedValueOnce({
      items: [{ ...listRow, extra: { codex_5h_used_percent: 25 } }],
      total: 1, page: 1, pages: 1, page_size: 20
    })
    getBatchTodayStats.mockResolvedValueOnce({
      stats: {},
      local_usage: {
        42: { five_hour_requests: 1, five_hour_tokens: 250, seven_day_requests: 4, seven_day_tokens: 500 }
      }
    })
    const wrapper = mountView()
    await flushPromises()
    expect(getBatchTodayStats).toHaveBeenCalledWith([42], true)
    expect(wrapper.findAll('meter').map(meter => meter.attributes('value'))).toEqual(['75'])
    expect(wrapper.findAll('[title="siwc.localUsageHint"]')).toHaveLength(1)
    expect(wrapper.text()).toContain('siwc.localRequests')
    wrapper.unmount()
  })

  describe('live Codex quotas', () => {
    const linked = (id: number, used = 20, date = '2026-01-01T00:00:00Z') => ({
      ...listRow, id, name: 'linked-' + id, credentials: { siwc_state: 'ready', codex_state: 'ready' },
      updated_at: date,
      extra: { codex_usage_updated_at: date, codex_5h_used_percent: used, codex_7d_used_percent: used }
    })
    const page = (items: unknown[], total = items.length, pages = 1) => ({
      items, total, page: 1, page_size: 20, pages
    })
    const manual = async (wrapper: ReturnType<typeof mountView>) => {
      await wrapper.get('[aria-label="common.refresh"]').trigger('click')
      await flushPromises()
    }
    const auto = () => {
      vi.useFakeTimers()
      vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
      localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    }

    it('refreshes all linked rows on demand and still loads local usage for unlinked accounts', async () => {
      listAccounts.mockResolvedValue(page([
        linked(1), linked(2), listRow,
        { ...listRow, id: 99, credentials: { codex_state: 'reauth_required' } }
      ]))
      codexQuota.mockImplementation(async id => ({ ...linked(id, id * 10), name: 'stale name' }))
      const wrapper = mountView()
      await flushPromises()
      expect(codexQuota).not.toHaveBeenCalled()
      await manual(wrapper)
      expect(codexQuota.mock.calls).toEqual([[1], [2]])
      expect(listAccounts).toHaveBeenCalledTimes(2)
      expect(getBatchTodayStats).toHaveBeenLastCalledWith([1, 2, 42, 99], true)
      expect(wrapper.findAll('meter').map(meter => meter.attributes('value'))).toEqual(['90', '90', '80', '80'])
      expect(wrapper.text()).toContain('linked-1')
      expect(showSuccess).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('queries upstream on each 304 and does not spam notifications for background failures', async () => {
      auto()
      listAccounts.mockResolvedValue(page([linked(1), linked(2)]))
      codexQuota.mockImplementation(async id => {
        if (id === 1) throw new Error('upstream unavailable')
        return linked(id, 65)
      })
      const wrapper = mountView()
      await flushPromises()
      await vi.advanceTimersByTimeAsync(12000)
      expect(listWithEtag.mock.calls[1][3].etag).toBe('compact-etag')
      expect(codexQuota.mock.calls).toEqual([[1], [2], [1], [2]])
      expect(wrapper.findAll('meter').map(meter => meter.attributes('value'))).toEqual(['80', '80', '35', '35'])
      expect(showError).not.toHaveBeenCalled()
      expect(showWarning).not.toHaveBeenCalled()
      expect(showSuccess).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it.each(['manual', 'automatic'])('includes hidden pages without applying list filters on %s refresh', async mode => {
      if (mode === 'automatic') auto()
      localStorage.setItem('account-filter-values', JSON.stringify({ status: 'active' }))
      listAccounts.mockImplementation(async (number, size, filters) => {
        if (size === 20) return page([linked(1)], 21, 2)
        if (filters.status) throw new Error('expected unfiltered request')
        return number === 1 ? page([linked(1), linked(2)], 4, 2) : page([linked(2), linked(3), listRow], 4, 2)
      })
      codexQuota.mockImplementation(async id => linked(id, 12))
      const wrapper = mountView()
      await flushPromises()
      if (mode === 'automatic') await vi.advanceTimersByTimeAsync(6000)
      else await manual(wrapper)
      expect(listAccounts).toHaveBeenLastCalledWith(
        2, 1000, expect.objectContaining({ lite: '1', sort_by: 'id' }), expect.anything()
      )
      expect(codexQuota.mock.calls).toEqual([[1], [2], [3]])
      expect(wrapper.findAll('meter').map(meter => meter.attributes('value'))).toEqual(['88', '88'])
      expect(wrapper.text()).not.toContain('linked-2')
      wrapper.unmount()
    })

    it('limits the batch to three requests and reports partial failure once without losing snapshots', async () => {
      listAccounts.mockResolvedValue(page([linked(1), linked(2), linked(3), linked(4), linked(5)]))
      const pending = new Map<number, (value: unknown) => void>()
      codexQuota.mockImplementation((id: number) => new Promise((resolve, reject) => {
        pending.set(id, value => value ? resolve(value) : reject(new Error('offline')))
      }))
      const wrapper = mountView()
      await flushPromises()
      await manual(wrapper)
      expect(codexQuota.mock.calls).toEqual([[1], [2], [3]])
      expect(wrapper.get('[aria-label="common.refresh"]').attributes('disabled')).toBeDefined()
      pending.get(1)!(null)
      pending.get(2)!(linked(2, 40))
      await flushPromises()
      expect(codexQuota).toHaveBeenCalledTimes(5)
      pending.get(3)!(null)
      pending.get(4)!(linked(4, 55))
      pending.get(5)!(linked(5, 30))
      await flushPromises()
      expect(showWarning).toHaveBeenCalledOnce()
      expect(showWarning).toHaveBeenCalledWith('siwc.quotaPartial')
      expect(showError).not.toHaveBeenCalled()
      expect(wrapper.get('[data-account-name="linked-1"] meter').attributes('value')).toBe('80')
      expect(wrapper.get('[data-account-name="linked-4"] meter').attributes('value')).toBe('45')
      wrapper.unmount()
    })

    it('does not duplicate a row request completed while an automatic ETag check was pending', async () => {
      auto()
      listAccounts.mockResolvedValue(page([linked(1), linked(2)]))
      let finish!: (value: unknown) => void
      listWithEtag.mockImplementationOnce(() => new Promise(done => { finish = done }))
      codexQuota.mockImplementation(async id => linked(id, 75, '2026-01-02T00:00:00Z'))
      const wrapper = mountView()
      await flushPromises()
      await vi.advanceTimersByTimeAsync(6000)
      await wrapper.get('[aria-label="siwc.codexQuota"]').trigger('click')
      await flushPromises()
      finish({ notModified: false, data: page([linked(1), linked(2)]) })
      await flushPromises()
      expect(codexQuota.mock.calls).toEqual([[1], [2]])
      expect(wrapper.get('[data-account-name="linked-1"] meter').attributes('value')).toBe('25')
      wrapper.unmount()
    })

    it('shares row work and rejects a late quota response after a newer list snapshot', async () => {
      listAccounts.mockResolvedValueOnce(page([linked(1)]))
        .mockResolvedValue(page([linked(1, 80, '2026-01-03T00:00:00Z'), linked(2)]))
      let resolve!: (value: unknown) => void
      codexQuota.mockImplementationOnce(() => new Promise(done => { resolve = done })).mockResolvedValue(linked(2, 60))
      const wrapper = mountView()
      await flushPromises()
      await wrapper.get('[aria-label="siwc.codexQuota"]').trigger('click')
      await manual(wrapper)
      expect(codexQuota.mock.calls).toEqual([[1], [2]])
      resolve(linked(1, 5, '2026-01-02T00:00:00Z'))
      await flushPromises()
      expect(wrapper.get('[data-account-name="linked-1"] meter').attributes('value')).toBe('20')
      expect(wrapper.get('[data-account-name="linked-2"] meter').attributes('value')).toBe('40')
      wrapper.unmount()
    })

    it.each([true, false])('keeps a fresh quota over a pending stale list (had snapshot: %s)', async hadSnapshot => {
      const initial = hadSnapshot ? linked(1) : { ...linked(1), extra: {} }
      listAccounts.mockResolvedValueOnce(page([initial]))
      let finishList!: (value: unknown) => void
      let finishRow!: (value: unknown) => void
      listAccounts.mockImplementationOnce(() => new Promise(done => { finishList = done }))
      codexQuota.mockImplementationOnce(() => new Promise(done => { finishRow = done }))
      const wrapper = mountView()
      await flushPromises()
      await wrapper.get('[aria-label="siwc.codexQuota"]').trigger('click')
      await manual(wrapper)
      finishRow(linked(1, 75, '2026-01-02T00:00:00Z'))
      await flushPromises()
      finishList(page([initial]))
      await flushPromises()
      expect(codexQuota).toHaveBeenCalledOnce()
      expect(wrapper.get('meter').attributes('value')).toBe('25')
      expect(showSuccess).toHaveBeenCalledWith('siwc.quotaRefreshed')
      wrapper.unmount()
    })

    it('does not query quotas on sorting, paging or filter changes', async () => {
      vi.useFakeTimers()
      listAccounts.mockResolvedValue(page([linked(1)], 30, 2))
      const wrapper = mountView()
      await flushPromises()
      wrapper.getComponent(DataTableStub).vm.$emit('sort', 'name', 'desc')
      await flushPromises()
      wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
      await flushPromises()
      wrapper.getComponent({ name: 'AccountTableFilters' }).vm.$emit('change')
      await vi.advanceTimersByTimeAsync(500)
      expect(listAccounts).toHaveBeenCalledTimes(4)
      expect(codexQuota).not.toHaveBeenCalled()
      wrapper.unmount()
    })
  })

  it('updates remaining quota even when only the usage snapshot changes', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const page = (extra: Record<string, unknown>) => ({
      items: [{ ...listRow, extra }], total: 1, page: 1, pages: 1, page_size: 20
    })
    listAccounts.mockResolvedValueOnce(page({ codex_5h_used_percent: 0, codex_7d_used_percent: 27.5 }))
    listWithEtag.mockResolvedValueOnce({
      notModified: false, etag: 'new',
      data: page({ codex_5h_used_percent: 110, codex_7d_used_percent: 27.5,
        codex_7d_reset_at: new Date(Date.now() + 10000).toISOString() })
    })
    const wrapper = mountView()
    await flushPromises()
    const quota = () => wrapper.findAll('meter').map(meter => meter.attributes('value'))
    expect(quota()).toEqual(['100', '72.5'])
    await vi.advanceTimersByTimeAsync(6000)
    expect(quota()).toEqual(['0', '72.5'])
    await vi.advanceTimersByTimeAsync(15000)
    expect(quota()).toEqual(['0'])
    expect(wrapper.text()).toContain('siwc.quotaExpired')
    wrapper.unmount()
  })

  it('keeps lite=1 on the initial list request', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(listAccounts).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
    wrapper.unmount()
  })

  it('keeps existing rows mounted and busy while a manual list refresh is pending', async () => {
    const wrapper = mountView()
    await flushPromises()
    const row = wrapper.get('[data-account-name="compact row"]').element
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        })
    )
    await wrapper.get('[aria-label="common.refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(false)
    expect(wrapper.get('[data-account-name="compact row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').attributes()).toHaveProperty('inert')
    finish({ items: [{ ...listRow, name: 'updated row' }], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    expect(wrapper.get('[data-account-name="updated row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('still shows initial loading when no rows are available', async () => {
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        })
    )
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(true)
    finish({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    wrapper.unmount()
  })

  it('maps group_ids through the group catalog for the table cell', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-groups"]').text()).toBe('primary')
    wrapper.unmount()
  })

  it('keeps the action menu open during internal scrolling but closes it on table scrolling', async () => {
    const wrapper = mountView(false)
    await flushPromises()

    const trigger = wrapper.get('[aria-label="common.more"]')
    await trigger.trigger('click')
    const menu = new DOMWrapper(document.body.querySelector('.action-menu-content')!)
    menu.element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    menu.get('button').element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    wrapper.getComponent(DataTableStub).element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('keeps lite=1 on automatic ETag refreshes', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const wrapper = mountView()
    await flushPromises()

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()

    expect(listWithEtag).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ etag: null })
    )
    wrapper.unmount()
  })

  it('does not apply stale ETag results after a manual refresh', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    let finish!: (data: unknown) => void
    listWithEtag.mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve
      })
    )
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(6000)
    const signal = listWithEtag.mock.calls[0][3].signal as AbortSignal
    await wrapper.get('[aria-label="common.refresh"]').trigger('click')
    await flushPromises()
    expect(signal.aborted).toBe(true)
    finish({ etag: 'stale', notModified: false, data: { items: [], total: 0, pages: 0 } })
    await flushPromises()
    expect(wrapper.find('[data-account-name="compact row"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('loads the full account by id before opening edit, test, and stats actions', async () => {
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.get('[aria-label="common.edit"]')
    expect(editButton).toBeTruthy()
    await editButton!.trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('compact row')

    const menu = wrapper.findComponent(AccountActionMenu)
    menu.vm.$emit('test', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-test="test-account"]').text()).toBe('compact row')

    menu.vm.$emit('stats', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="stats-account"]').text()).toBe('compact row')
    wrapper.unmount()
  })

  it('shows an error and keeps the modal closed when detail loading fails', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    getById.mockRejectedValueOnce(new Error('detail failed'))
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.get('[aria-label="common.edit"]')
    await editButton!.trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('detail failed')
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('')
    consoleError.mockRestore()
    wrapper.unmount()
  })
})
