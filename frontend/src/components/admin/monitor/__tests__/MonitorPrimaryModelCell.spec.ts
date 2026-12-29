import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import type { ChannelMonitor } from '@/api/admin/channelMonitor'
import MonitorPrimaryModelCell from '../MonitorPrimaryModelCell.vue'


vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

function makeRow(overrides: Partial<ChannelMonitor> = {}): ChannelMonitor {
  return {
    id: 1,
    name: 'primary-chat',
    provider: 'openai',
    api_mode: 'chat_completions',
    endpoint: 'https://example.com/v1',
    api_key_masked: '',
    primary_model: 'gpt-5.5',
    extra_models: [],
    group_name: '',
    enabled: true,
    interval_seconds: 60,
    jitter_seconds: 0,
    last_checked_at: null,
    created_by: 1,
    created_at: '2026-08-18T00:00:00Z',
    updated_at: '2026-08-18T00:00:00Z',
    primary_status: 'operational',
    primary_latency_ms: null,
    availability_7d: 100,
    extra_models_status: [],
    template_id: null,
    extra_headers: {},
    body_override_mode: 'off',
    body_override: null,
    check_mode: 'probe',
    ...overrides,
  }
}

function mountCell(row: ChannelMonitor) {
  return mount(MonitorPrimaryModelCell, {
    props: { row },
    global: {
      stubs: { HelpTooltip: false },
    },
  })
}

describe('MonitorPrimaryModelCell', () => {
  it('renders the configured model and latest probe status', () => {
    const wrapper = mountCell(makeRow())
    expect(wrapper.text()).toContain('gpt-5.5')
    expect(wrapper.text()).toContain('monitorCommon.status.operational')
  })
})
