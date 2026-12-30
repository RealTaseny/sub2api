<template>
  <AppLayout show-mobile-description>
    <template #actions>
      <AccountTableActions
        :exporting="exportingData"
        :selected="selIds.length"
        @export="openExportDataDialog"
        @import="openCreation('importFile')"
        @create="openCreation('signIn')"
      />
    </template>
    <TablePageLayout class="account-pool">
      <template #filters>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <AccountTableFilters
            v-model:searchQuery="params.search"
            :filters="params"
            :simple="authStore.isSimpleMode"
            :groups="groups"
            @update:filters="(newFilters) => Object.assign(params, newFilters)"
            @change="debouncedReload"
            @update:searchQuery="debouncedReload"
          />
          <div class="ml-auto flex items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary"
              :aria-label="t('common.refresh')"
              :disabled="loading || refreshingQuotas"
              @click="manualRefresh"
            >
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading || refreshingQuotas }" />
              {{ t('common.refresh') }}
            </button>
            <!-- Auto Refresh Dropdown -->
            <div class="relative" ref="autoRefreshDropdownRef">
              <button
                @click="toggleAutoRefreshMenu"
                class="btn btn-ghost px-2.5"
                :title="t('admin.accounts.autoRefresh')"
                :aria-label="t('admin.accounts.autoRefresh')"
                :aria-expanded="showAutoRefreshDropdown"
              >
                <Icon name="clock" size="sm" :class="{ 'text-primary-600': autoRefreshEnabled }" />
                <span v-if="autoRefreshEnabled" class="tabular-nums">{{ autoRefreshCountdown }}s</span>
              </button>
              <div
                v-if="showAutoRefreshDropdown"
                class="absolute right-0 z-50 mt-2 w-56 origin-top-right rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-700 dark:bg-dark-800"
              >
                <div class="p-2">
                  <button
                    @click="setAutoRefreshEnabled(!autoRefreshEnabled)"
                    class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
                  >
                    <span>{{ t('admin.accounts.enableAutoRefresh') }}</span>
                    <Icon v-if="autoRefreshEnabled" name="check" size="sm" class="text-primary-500" />
                  </button>
                  <div class="my-1 border-t border-gray-100 dark:border-dark-700"></div>
                  <button
                    v-for="sec in autoRefreshIntervals"
                    :key="sec"
                    @click="setAutoRefreshInterval(sec)"
                    class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
                  >
                    <span>{{ autoRefreshIntervalLabel(sec) }}</span>
                    <Icon
                      v-if="autoRefreshIntervalSeconds === sec"
                      name="check"
                      size="sm"
                      class="text-primary-500"
                    />
                  </button>
                </div>
              </div>
            </div>

            <!-- More Tools Dropdown -->
            <div class="relative" ref="accountToolsDropdownRef">
              <button
                ref="accountToolsTriggerRef"
                @click="toggleAccountToolsDropdown"
                class="btn btn-ghost px-2.5"
                :title="t('admin.accounts.moreActions')"
                :aria-label="t('admin.accounts.moreActions')"
                :aria-expanded="showAccountToolsDropdown"
              >
                <Icon name="more" size="md" />
              </button>
              <Teleport to="body">
                <div
                  v-if="showAccountToolsDropdown"
                  class="fixed z-[9999] origin-top-right overflow-hidden rounded-lg border border-gray-200 bg-white shadow-xl dark:border-dark-700 dark:bg-dark-800"
                  :style="accountToolsDropdownStyle"
                  @click.stop
                >
                  <div
                    class="overflow-y-auto p-2"
                    :style="{ maxHeight: `${accountToolsDropdownPosition.maxHeight}px` }"
                  >
                    <div class="px-2 py-2">
                      <div
                        class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500"
                      >
                        {{ t('admin.accounts.dataActions') }}
                      </div>
                    </div>
                    <button class="account-tools-menu-item" type="button" @click="openImportData">
                      <Icon name="upload" size="sm" />
                      {{ t('siwc.importBackup') }}
                    </button>
                    <button
                      class="account-tools-menu-item"
                      :disabled="!pagination.total || loading || previewingBulk"
                      @click="openBulkEditFiltered"
                    >
                      {{ t('admin.accounts.bulkEdit.title') }}
                    </button>
                    <button
                      v-if="pagination.total"
                      class="account-tools-menu-item"
                      :disabled="selectingAllResults"
                      @click="handleSelectAllResults"
                    >
                      {{ t('admin.accounts.bulkActions.selectAllResults', { count: pagination.total }) }}
                    </button>
                    <div class="my-2 border-t border-gray-100 dark:border-dark-700"></div>
                    <div class="px-2 py-2">
                      <div
                        class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500"
                      >
                        {{ t('admin.accounts.toolActions') }}
                      </div>
                    </div>
                    <button class="account-tools-menu-item" @click="openErrorPassthrough">
                      <span
                        class="account-tools-menu-icon bg-amber-50 text-amber-600 dark:bg-amber-900/30 dark:text-amber-300"
                      >
                        <Icon name="shield" size="sm" />
                      </span>
                      <span class="flex-1 text-left">{{ t('admin.errorPassthrough.title') }}</span>
                    </button>
                    <div class="my-2 border-t border-gray-100 dark:border-dark-700"></div>
                    <div class="px-2 py-2">
                      <div class="flex items-center justify-between gap-3">
                        <span
                          class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500"
                        >
                          {{ t('admin.accounts.viewColumns') }}
                        </span>
                        <Icon name="grid" size="sm" class="text-gray-400" />
                      </div>
                    </div>
                    <div class="grid grid-cols-1 gap-1">
                      <button
                        v-for="col in toggleableColumns"
                        :key="col.key"
                        @click="toggleColumn(col.key)"
                        class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
                      >
                        <span class="truncate">{{ col.label }}</span>
                        <Icon
                          v-if="isColumnVisible(col.key)"
                          name="check"
                          size="sm"
                          class="text-primary-500"
                        />
                      </button>
                    </div>
                  </div>
                </div>
              </Teleport>
            </div>
          </div>
        </div>
        <div
          v-if="hasPendingListSync"
          class="mt-2 flex items-center justify-between rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:border-amber-700/40 dark:bg-amber-900/20 dark:text-amber-200"
        >
          <span>{{ t('admin.accounts.listPendingSyncHint') }}</span>
          <button class="btn btn-secondary px-2 py-1 text-xs" @click="syncPendingListChanges">
            {{ t('admin.accounts.listPendingSyncAction') }}
          </button>
        </div>
      </template>
      <template #table>
        <AccountBulkActionsBar
          v-if="selIds.length"
          :selected-ids="selIds"
          :total-results="pagination.total"
          :selecting-all="selectingAllResults"
          :all-results-selected="allResultsSelected"
          @delete="handleBulkDelete"
          @reset-status="handleBulkResetStatus"
          @refresh-token="handleBulkRefreshToken"
          @fingerprint="openBatchFingerprint"
          @edit-selected="openBulkEditSelected"
          @edit-filtered="openBulkEditFiltered"
          @clear="clearSelection"
          @select-page="selectPage"
          @select-all-results="handleSelectAllResults"
          @toggle-schedulable="handleBulkToggleSchedulable"
        />
        <div
          ref="accountTableRef"
          class="flex min-h-0 flex-1 flex-col overflow-hidden"
          :aria-busy="loading"
          :inert="loading && accounts.length > 0"
        >
          <DataTable
            ref="dataTableRef"
            :columns="cols"
            :data="accounts"
            :loading="loading && accounts.length === 0"
            row-key="id"
            :server-side-sort="true"
            @sort="handleSort"
            default-sort-key="name"
            default-sort-order="asc"
            :sort-storage-key="ACCOUNT_SORT_STORAGE_KEY"
            :estimate-row-height="70"
            :overscan="5"
            :virtualize-threshold="50"
          >
            <template #header-select>
              <input
                type="checkbox"
                class="h-4 w-4 cursor-pointer rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                :aria-label="t('admin.accounts.bulkActions.selectCurrentPage')"
                :checked="allVisibleSelected"
                @click.stop
                @change="toggleSelectAllVisible($event)"
              />
            </template>
            <template #cell-select="{ row }">
              <input
                type="checkbox"
                :aria-label="row.name"
                :checked="isSelected(row.id)"
                @change="toggleSel(row.id)"
                class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              />
            </template>
            <template #cell-id="{ value }">
              <span class="font-mono text-xs text-gray-500 dark:text-gray-400">#{{ value }}</span>
            </template>
            <template #cell-name="{ row, value, index }">
              <div class="flex min-w-0 items-center gap-2.5 text-left">
                <GlyphIcon :index="index" :size="32" aria-hidden="true">{{ accountInitial(row) }}</GlyphIcon>
                <div class="flex min-w-0 max-w-[174px] flex-col gap-0.5">
                  <span class="truncate text-sm font-semibold text-gray-900 dark:text-white" :title="value">
                    {{ value }}
                  </span>
                  <span
                    v-if="row.credentials?.email"
                    class="truncate text-xs text-gray-500 dark:text-gray-400"
                    :title="row.credentials.email"
                  >
                    {{ row.credentials.email }}
                  </span>
                </div>
              </div>
            </template>
            <template #cell-quota="{ row }">
              <div class="flex items-center gap-2">
                <AccountQuotaCell :extra="row.extra" :now="quotaNow" :local="localUsageByAccountId[row.id]" />
                <button
                  v-if="row.credentials?.codex_state === 'ready'"
                  type="button"
                  class="p-1 text-gray-500 hover:text-primary-600"
                  :disabled="codexLoading.has(row.id)"
                  :aria-label="t('siwc.codexQuota')"
                  :title="row.extra?.codex_usage_updated_at ? t('siwc.codexUpdated', { time: formatDateTime(row.extra.codex_usage_updated_at) }) : t('siwc.codexQuota')"
                  @click.stop="refreshCodex(row.id)"
                >
                  <Icon name="refresh" size="sm" :class="{ 'animate-spin': codexLoading.has(row.id) }" />
                </button>
              </div>
            </template>
            <template #cell-fingerprint="{ row }">
              <div
                v-if="hasFingerprint(row)"
                class="inline-flex max-w-full flex-col gap-1.5 text-[13px] tabular-nums md:w-[160px]"
                :class="fingerprintBadge(row.extra.fingerprint_last_check)"
                :title="fingerprintTitle(row.extra.fingerprint_last_check)"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="whitespace-normal text-left font-medium leading-4">
                    {{ t('fingerprint.result.' + row.extra.fingerprint_last_check.result) }}
                  </span>
                  <span
                    v-if="row.extra.fingerprint_last_check.result !== 'invalid'"
                    class="font-semibold text-gray-900 dark:text-white"
                  >
                    {{ row.extra.fingerprint_last_check.score.toFixed(1) }}%
                  </span>
                </div>
                <div
                  v-if="row.extra.fingerprint_last_check.result !== 'invalid'"
                  aria-hidden="true"
                  class="hidden h-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700 lg:block"
                >
                  <div
                    class="h-full rounded-full"
                    :class="row.extra.fingerprint_last_check.result === 'drift' ? 'bg-amber-700 dark:bg-amber-400' : 'bg-primary-600'"
                    :style="{ width: Math.min(100, Math.max(0, row.extra.fingerprint_last_check.score)) + '%' }"
                  ></div>
                </div>
                <span
                  v-if="row.extra.fingerprint_last_check.checked_at"
                  class="truncate text-[11px] font-normal leading-tight text-gray-400 dark:text-dark-400"
                  :title="formatDateTime(row.extra.fingerprint_last_check.checked_at)"
                >
                  {{ formatDateTimeToMinute(row.extra.fingerprint_last_check.checked_at) }}
                </span>
              </div>
              <span v-else class="text-[13px] text-gray-500 dark:text-gray-400">{{
                t('siwc.notChecked')
              }}</span>
            </template>
            <template #cell-notes="{ value }">
              <span
                v-if="value"
                :title="value"
                class="block max-w-xs truncate text-sm text-gray-600 dark:text-gray-300"
                >{{ value }}</span
              >
              <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
            </template>
            <template #cell-platform_type="{ row }">
              <div class="flex flex-col items-start gap-1">
                <span
                  class="badge h-6 gap-1.5 px-2.5 text-xs"
                  :class="stateClass(row)"
                  :title="row.error_message || undefined"
                >
                  <span class="h-1.5 w-1.5 rounded-full bg-current"></span>
                  {{ stateOf(row) === 'codex_only' ? 'Codex' : 'SIWC' }} · {{ t('siwc.state.' + stateOf(row)) }}
                </span>
                <div v-if="stateOf(row) === 'ready' || stateOf(row) === 'codex_only' || row.credentials?.codex_state" class="flex items-center gap-2 text-xs">
                  <button
                    type="button"
                    class="whitespace-nowrap hover:underline"
                    :class="row.credentials?.codex_state === 'ready' ? 'text-emerald-600 dark:text-emerald-400' : 'text-primary-600 dark:text-primary-400'"
                    :title="row.credentials?.codex_state ? t('siwc.reconnectCodex') : t('siwc.connectCodex')"
                    :disabled="(stateOf(row) !== 'ready' && stateOf(row) !== 'codex_only') || codexLoading.has(row.id)"
                    @click.stop="handleReAuth(row, true)"
                  >
                    {{ t(row.credentials?.codex_state === 'ready' ? 'siwc.codexReady' : row.credentials?.codex_state ? 'siwc.reconnectCodex' : 'siwc.connectCodex') }}
                  </button>
                  <button
                    v-if="row.credentials?.codex_state"
                    type="button"
                    class="text-gray-500 hover:text-red-600"
                    :title="t('siwc.unlinkCodex')"
                    :aria-label="t('siwc.unlinkCodex')"
                    :disabled="codexLoading.has(row.id)"
                    @click.stop="unlinkTarget = row"
                  >
                    <Icon name="x" size="sm" />
                  </button>
                </div>
                <AccountStatusIndicator
                  v-if="!isColumnVisible('status') && showRuntimeStatus(row)"
                  :account="row"
                  @show-temp-unsched="handleShowTempUnsched"
                />
              </div>
            </template>
            <template #cell-capacity="{ row }">
              <AccountCapacityCell :account="row" />
            </template>
            <template #cell-status="{ row }">
              <div class="flex items-center gap-1.5">
                <AccountStatusIndicator :account="row" @show-temp-unsched="handleShowTempUnsched" />
              </div>
            </template>
            <template #cell-schedulable="{ row }">
              <div class="inline-flex min-w-[34px] flex-col items-center gap-1.5 align-middle">
                <Toggle
                  :model-value="row.schedulable"
                  :aria-label="t('admin.accounts.columns.schedulable') + ' ' + row.name"
                  :title="row.schedulable ? t('admin.accounts.schedulableEnabled') : t('admin.accounts.schedulableDisabled')"
                  :disabled="togglingSchedulable.has(row.id) || !canScheduleAccount(row)"
                  @update:model-value="handleToggleSchedulable(row)"
                />
                <span v-if="row.extra?.admin_paused" class="text-[11px] text-gray-500 dark:text-gray-400">{{
                  t('siwc.state.paused')
                }}</span>
                <span
                  v-else-if="row.schedulable && rowRateLimitResetAt(row)"
                  class="whitespace-nowrap text-[11px] text-amber-600 dark:text-amber-400"
                  :title="t('admin.accounts.status.rateLimitedUntil', { time: formatDateTime(rowRateLimitResetAt(row)) })"
                >
                  {{ t('admin.accounts.status.rateLimited') }}<template v-if="formatCountdown(rowRateLimitResetAt(row))">
                    · {{ formatCountdown(rowRateLimitResetAt(row)) }}
                  </template>
                </span>
              </div>
            </template>
            <template #cell-today_stats="{ row }">
              <AccountTodayStatsCell
                :stats="todayStatsByAccountId[String(row.id)] ?? null"
                :loading="todayStatsLoading"
                :error="todayStatsError"
              />
            </template>
            <template #cell-groups="{ row }">
              <AccountGroupsCell :groups="accountGroupsForRow(row)" />
            </template>
            <template #cell-proxy="{ row }">
              <div class="flex flex-col gap-1">
                <div v-if="row.proxy" class="flex items-center gap-2">
                  <span class="text-sm text-gray-700 dark:text-gray-300">{{ row.proxy.name }}</span>
                  <span v-if="row.proxy.country_code" class="text-xs text-gray-500 dark:text-gray-400">
                    ({{ row.proxy.country_code }})
                  </span>
                </div>
                <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
                <div v-if="row.proxy && row.proxy.expires_at" class="flex items-center gap-2 text-xs">
                  <span class="text-gray-600 dark:text-gray-300">{{
                    formatDateTime(row.proxy.expires_at)
                  }}</span>
                  <span :class="proxyExpiryBadge(row.proxy)">{{ proxyExpiryText(row.proxy) }}</span>
                </div>
                <div v-if="row.proxy_fallback_origin_id" class="flex items-center gap-1">
                  <span
                    class="inline-flex items-center px-1.5 py-0.5 rounded text-xs font-medium bg-yellow-100 text-yellow-800 dark:bg-yellow-900 dark:text-yellow-200"
                    :title="t('admin.accounts.fallbackActiveTip', { origin: row.proxy_fallback_origin_name })"
                  >
                    {{ t('admin.accounts.fallbackActive') }}
                  </span>
                  <button
                    class="text-xs px-1.5 py-0.5 rounded border border-gray-300 dark:border-dark-600 text-gray-600 dark:text-gray-300 hover:bg-gray-100 dark:hover:bg-dark-700"
                    @click="onRevertFallback(row)"
                  >
                    {{ t('admin.accounts.revertProxy') }}
                  </button>
                </div>
              </div>
            </template>
            <template #cell-rate_multiplier="{ row }">
              <span class="inline-flex items-center gap-1 text-sm font-mono text-gray-700 dark:text-gray-300">
                <span>{{ formatMultiplier(row.rate_multiplier ?? 1) }}x</span>
              </span>
            </template>
            <template #cell-priority="{ row }">
              <AccountPriorityCell
                :account="row"
                @updated="handleAccountUpdated"
                @error="(message: string) => appStore.showError(message)"
              />
            </template>
            <template #cell-last_used_at="{ value }">
              <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatRelativeTime(value) }}</span>
            </template>
            <template #cell-created_at="{ value }">
              <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(value) }}</span>
            </template>
            <template #cell-expires_at="{ row, value }">
              <div class="flex flex-col items-start gap-1">
                <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatExpiresAt(value) }}</span>
                <div
                  v-if="isExpired(value) || (row.auto_pause_on_expired && value)"
                  class="flex items-center gap-1"
                >
                  <span
                    v-if="isExpired(value)"
                    class="inline-flex items-center rounded-md bg-amber-100 px-2 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                  >
                    {{ t('admin.accounts.expired') }}
                  </span>
                  <span
                    v-if="row.auto_pause_on_expired && value"
                    class="inline-flex items-center rounded-md bg-emerald-100 px-2 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                  >
                    {{ t('admin.accounts.autoPauseOnExpired') }}
                  </span>
                </div>
              </div>
            </template>
            <template #cell-actions="{ row }">
              <div class="flex items-center justify-end gap-1.5 lg:justify-start">
                <button
                  type="button"
                  class="fingerprint-action inline-flex h-8 min-w-[96px] whitespace-nowrap md:max-xl:w-8 md:max-xl:min-w-8 md:max-xl:px-0 items-center justify-center gap-[5px] rounded-lg bg-primary-50 px-2 text-[13px] font-medium text-primary-700 transition-colors hover:bg-primary-100 disabled:cursor-not-allowed disabled:opacity-[0.45] dark:bg-primary-900/40 dark:text-primary-300 dark:hover:bg-primary-900"
                  :disabled="!canScheduleAccount(row)"
                  :aria-label="t('fingerprint.title')"
                  :title="t('fingerprint.title')"
                  @click="handleTest(row)"
                >
                  <Icon name="chartBar" size="sm" />
                  <span class="md:max-xl:hidden">{{ t('siwc.testModel') }}</span>
                </button>
                <button
                  type="button"
                  class="row-action disabled:cursor-not-allowed disabled:opacity-40"
                  :disabled="stateOf(row) === 'retired'"
                  :aria-label="t('common.edit')"
                  :title="t('common.edit')"
                  @click="handleEdit(row)"
                >
                  <Icon name="edit" size="sm" />
                </button>
                <button
                  type="button"
                  class="row-action"
                  :aria-label="t('common.more')"
                  :title="t('common.more')"
                  @click="openMenu(row, $event)"
                >
                  <Icon name="more" size="md" />
                </button>
              </div>
            </template>
          </DataTable>
        </div>
      </template>
      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          :show-page-size-selector="pagination.total > 10"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        >
          <template #summary>
            <span class="text-[13px] text-gray-500 dark:text-gray-400">{{
              t('siwc.total', { count: pagination.total })
            }}</span>
          </template>
        </Pagination>
      </template>
    </TablePageLayout>
    <CreateAccountModal
      :show="showCreate"
      :initial-method="creationMethod"
      @backup="openImportData"
      :proxies="proxies"
      :groups="groups"
      @close="showCreate = false"
      @created="handleAccountsCreated"
    />
    <EditAccountModal
      :show="showEdit"
      :account="edAcc"
      :proxies="proxies"
      :groups="groups"
      @close="showEdit = false"
      @updated="handleAccountUpdated"
    />
    <ReAuthAccountModal
      :show="showReAuth"
      :account="reAuthAcc"
      @close="closeReAuthModal"
      :codex="reauthCodex"
      @reauthorized="afterAuthorization"
    />
    <ConfirmDialog
      :show="!!unlinkTarget"
      :busy="unlinkBusy"
      :title="t('siwc.unlinkCodex')"
      :message="t('siwc.unlinkHint', { name: unlinkTarget?.name })"
      :confirm-text="t('siwc.unlinkCodex')"
      danger
      @confirm="unlinkCodex"
      @cancel="unlinkTarget = null"
    />
    <AccountTestModal :show="showTest" :account="testingAcc" @close="closeTestModal" @saved="load()" />
    <BatchFingerprintModal
      v-if="fingerprintTargets"
      :targets="fingerprintTargets"
      @close="fingerprintTargets = null"
      @saved="load()"
    />
    <AccountStatsModal :show="showStats" :account="statsAcc" @close="closeStatsModal" />
    <ScheduledTestsPanel
      :show="showSchedulePanel"
      :account-id="scheduleAcc?.id ?? null"
      :model-options="scheduleModelOptions"
      @close="closeSchedulePanel"
    />
    <AccountActionMenu
      :show="menu.show"
      :account="menu.acc"
      :anchor-rect="menu.anchorRect"
      @close="menu.show = false"
      @test="handleTest"
      @delete="handleDelete"
      @stats="handleViewStats"
      @schedule="handleSchedule"
      @revoke="openRevoke"
      @reauth="handleReAuth"
      @refresh-token="handleRefresh"
      @recover-state="handleRecoverState"
    />
    <ImportDataModal :show="showImportData" @close="showImportData = false" @imported="handleDataImported" />
    <BulkEditAccountModal
      :show="showBulkEdit"
      :target="bulkEditTarget ?? undefined"
      :proxies="proxies"
      :groups="groups"
      @close="showBulkEdit = false"
      @updated="handleBulkUpdated"
    />
    <TempUnschedStatusModal
      :show="showTempUnsched"
      :account="tempUnschedAcc"
      @close="showTempUnsched = false"
      @reset="handleTempUnschedReset"
    />
    <ConfirmDialog
      :show="showDeleteDialog"
      :busy="deleting"
      :title="t('admin.accounts.deleteAccount')"
      :message="t('admin.accounts.deleteConfirm', { name: deletingAcc?.name })"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />
    <ConfirmDialog
      :show="!!revokeAccount"
      width="account"
      danger
      :busy="revoking"
      :title="t('siwc.revokeTitle')"
      :message="t('siwc.revokeHint', { name: revokeAccount?.name })"
      :confirm-text="t('siwc.revoke')"
      @confirm="revoke"
      @cancel="revokeAccount = null"
    >
      <label class="flex items-start gap-2 text-sm">
        <input v-model="forget" type="checkbox" class="mt-1 rounded text-primary-500" />
        {{ t('siwc.forget') }}
      </label>
    </ConfirmDialog>
    <ConfirmDialog
      :show="showExportDataDialog"
      :busy="exportingData"
      :title="t('admin.accounts.dataExport')"
      :message="t('admin.accounts.dataExportConfirmMessage')"
      :confirm-text="t('admin.accounts.dataExportConfirm')"
      :cancel-text="t('common.cancel')"
      @confirm="handleExportData"
      @cancel="showExportDataDialog = false"
    >
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          type="checkbox"
          class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
          v-model="includeProxyOnExport"
        />
        <span>{{ t('admin.accounts.dataExportIncludeProxies') }}</span>
      </label>
    </ConfirmDialog>
    <ErrorPassthroughRulesModal :show="showErrorPassthrough" @close="showErrorPassthrough = false" />
    <TotpStepUpDialog :controller="accountExportStepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted, watch } from 'vue'
import { useIntervalFn, useTimestamp } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { siwcAPI } from '@/api/admin/siwc'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { adminAPI } from '@/api/admin'
import { useCodexQuotaRefresh } from '@/composables/useCodexQuotaRefresh'
import { useTableLoader } from '@/composables/useTableLoader'
import { useSwipeSelect, type SwipeSelectVirtualContext } from '@/composables/useSwipeSelect'
import { useTableSelection } from '@/composables/useTableSelection'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import {
  CreateAccountModal,
  EditAccountModal,
  BulkEditAccountModal,
  TempUnschedStatusModal
} from '@/components/account'
import AccountTableActions from '@/components/admin/account/AccountTableActions.vue'
import AccountTableFilters from '@/components/admin/account/AccountTableFilters.vue'
import AccountBulkActionsBar from '@/components/admin/account/AccountBulkActionsBar.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import ImportDataModal from '@/components/admin/account/ImportDataModal.vue'
import ReAuthAccountModal from '@/components/admin/account/ReAuthAccountModal.vue'
import AccountTestModal from '@/components/admin/account/AccountTestModal.vue'
import BatchFingerprintModal, { type FingerprintTarget } from '@/components/admin/account/BatchFingerprintModal.vue'
import AccountStatsModal from '@/components/admin/account/AccountStatsModal.vue'
import ScheduledTestsPanel from '@/components/admin/account/ScheduledTestsPanel.vue'
import type { SelectOption } from '@/components/common/Select.vue'
import AccountQuotaCell from '@/components/account/AccountQuotaCell.vue'
import AccountStatusIndicator from '@/components/account/AccountStatusIndicator.vue'
import AccountTodayStatsCell from '@/components/account/AccountTodayStatsCell.vue'
import AccountGroupsCell from '@/components/account/AccountGroupsCell.vue'
import AccountCapacityCell from '@/components/account/AccountCapacityCell.vue'
import AccountPriorityCell from '@/components/account/AccountPriorityCell.vue'
import Icon from '@/components/icons/Icon.vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import Toggle from '@/components/common/Toggle.vue'
import ErrorPassthroughRulesModal from '@/components/admin/ErrorPassthroughRulesModal.vue'
import type { AccountBulkEditTarget } from '@/api/admin/accounts'
import { fetchAllAccountIds } from '@/utils/accountSelection'
import { getEffectiveRateLimitResetAt } from '@/utils/accountRateLimit'
import { formatCountdown, formatDateTime, formatDateTimeToMinute, formatRelativeTime } from '@/utils/format'
import { proxyExpiryBadgeClass, proxyExpiryLabelKey } from '@/utils/proxyExpiry'
import { extractApiErrorCode, extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'
import { formatMultiplier } from '@/utils/formatters'
import type {
  Account,
  AccountListItem,
  Proxy as AccountProxy,
  AdminGroup,
  WindowStats,
  AccountRollingUsage,
  OpenAIModel,
  FingerprintCheck
} from '@/types'

const { t } = useI18n()
const quotaNow = useTimestamp({ interval: 15000 })
const appStore = useAppStore()
const authStore = useAuthStore()

const proxies = ref<AccountProxy[]>([])
const groups = ref<AdminGroup[]>([])
const groupsByID = computed(() => new Map(groups.value.map((group) => [group.id, group])))
const accountGroupsForRow = (account: Pick<AccountListItem, 'group_ids'>): AdminGroup[] => {
  const groupIDs = account.group_ids ?? []
  if (groupIDs.length === 0) return []
  return groupIDs.map((id) => groupsByID.value.get(id)).filter((group): group is AdminGroup => Boolean(group))
}
const accountTableRef = ref<HTMLElement | null>(null)
const dataTableRef = ref<InstanceType<typeof DataTable> | null>(null)
const showCreate = ref(false)
const creationMethod = ref<'signIn' | 'importFile'>('signIn')
function openCreation(method: 'signIn' | 'importFile') {
  creationMethod.value = method
  showCreate.value = true
}
const showEdit = ref(false)
const showImportData = ref(false)
const showExportDataDialog = ref(false)
const includeProxyOnExport = ref(true)
const showBulkEdit = ref(false)
const bulkEditTarget = ref<AccountBulkEditTarget | null>(null)
const showTempUnsched = ref(false)
const showDeleteDialog = ref(false)
const showReAuth = ref(false)
const showTest = ref(false)
const showStats = ref(false)
const showErrorPassthrough = ref(false)

// Proxy account counts change whenever accounts are created, deleted, imported
// or rebound, so reload them each time a proxy-picking dialog opens. Only a
// response newer than the last applied one is used, so a slow older response
// never overwrites fresher counts, while a failed newer request does not
// discard an older success; a failed refresh keeps the previous list.
let proxiesLoadSeq = 0
let proxiesAppliedSeq = 0
const loadProxies = async (): Promise<void> => {
  const seq = ++proxiesLoadSeq
  try {
    const list: AccountProxy[] = await adminAPI.proxies.getAllWithCount()
    if (seq > proxiesAppliedSeq) {
      proxiesAppliedSeq = seq
      proxies.value = list
    }
  } catch (error: unknown) {
    console.error('Failed to load proxies:', error)
  }
}
watch([showCreate, showEdit, showBulkEdit], (open: boolean[], wasOpen: boolean[] | undefined) => {
  if (open.some((isOpen: boolean, i: number) => isOpen && !wasOpen?.[i])) void loadProxies()
})
const handleAccountsCreated = async (account?: Account) => {
  void loadProxies()
  await reload()
  if (account?.credentials?.codex_state === 'ready') void refreshCodex(account.id)
}

const edAcc = ref<Account | null>(null)
const tempUnschedAcc = ref<Account | null>(null)
const deletingAcc = ref<Account | null>(null)
const reAuthAcc = ref<Account | null>(null)
const testingAcc = ref<Account | null>(null)
const statsAcc = ref<Account | null>(null)
const showSchedulePanel = ref(false)
const scheduleAcc = ref<Account | null>(null)
const scheduleModelOptions = ref<SelectOption[]>([])
const togglingSchedulable = reactive(new Set<number>())
const menu = reactive<{ show: boolean; acc: Account | null; anchorRect: DOMRect | null }>({
  show: false,
  acc: null,
  anchorRect: null
})
const exportingData = ref(false)

// Account tools dropdown
const showAccountToolsDropdown = ref(false)
const accountToolsDropdownRef = ref<HTMLElement | null>(null)
const accountToolsTriggerRef = ref<HTMLElement | null>(null)
const accountToolsDropdownPosition = reactive({
  top: null as number | null,
  bottom: null as number | null,
  left: 16,
  width: 320,
  maxHeight: 0
})
const accountToolsDropdownStyle = computed(() => ({
  top: accountToolsDropdownPosition.top == null ? 'auto' : `${accountToolsDropdownPosition.top}px`,
  bottom: accountToolsDropdownPosition.bottom == null ? 'auto' : `${accountToolsDropdownPosition.bottom}px`,
  left: `${accountToolsDropdownPosition.left}px`,
  width: `${accountToolsDropdownPosition.width}px`
}))
const hiddenColumns = reactive<Set<string>>(new Set())
const DEFAULT_HIDDEN_COLUMNS = [
  'id',
  'today_stats',
  'proxy',
  'notes',
  'priority',
  'rate_multiplier',
  'last_used_at',
  'created_at',
  'expires_at'
]
const HIDDEN_COLUMNS_KEY = 'siwc-account-hidden-columns'
const HIDDEN_COLUMNS_VERSION_KEY = 'siwc-account-hidden-columns-version'
const HIDDEN_COLUMNS_CURRENT_VERSION = 'show-status-v1'

// Account filter settings
const ACCOUNT_FILTER_STORAGE_KEY = 'account-filter-values'
type AccountFilterValues = {
  status: string
}
const loadInitialAccountFilterValues = (): AccountFilterValues => {
  const fallback: AccountFilterValues = { status: '' }
  try {
    const raw = localStorage.getItem(ACCOUNT_FILTER_STORAGE_KEY)
    if (!raw) return fallback
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return fallback
    const values = parsed as Record<string, unknown>
    return {
      status:
        typeof values.status === 'string' &&
        [
          'active',
          'inactive',
          'disabled',
          'error',
          'rate_limited',
          'temp_unschedulable',
          'unschedulable'
        ].includes(values.status)
          ? values.status
          : ''
    }
  } catch {
    return fallback
  }
}

// Sorting settings
const ACCOUNT_SORT_STORAGE_KEY = 'account-table-sort'
type AccountSortOrder = 'asc' | 'desc'
type AccountSortState = {
  sort_by: string
  sort_order: AccountSortOrder
}
const ACCOUNT_SORTABLE_KEYS = new Set([
  'id',
  'name',
  'status',
  'schedulable',
  'priority',
  'rate_multiplier',
  'last_used_at',
  'created_at',
  'expires_at'
])
const loadInitialAccountSortState = (): AccountSortState => {
  const fallback: AccountSortState = { sort_by: 'name', sort_order: 'asc' }
  try {
    const raw = localStorage.getItem(ACCOUNT_SORT_STORAGE_KEY)
    if (!raw) return fallback
    const parsed = JSON.parse(raw) as { key?: string; order?: string }
    const key = typeof parsed.key === 'string' ? parsed.key : ''
    if (!ACCOUNT_SORTABLE_KEYS.has(key)) return fallback
    return {
      sort_by: key,
      sort_order: parsed.order === 'desc' ? 'desc' : 'asc'
    }
  } catch {
    return fallback
  }
}
const sortState = reactive<AccountSortState>(loadInitialAccountSortState())

// Auto refresh settings
const showAutoRefreshDropdown = ref(false)
const autoRefreshDropdownRef = ref<HTMLElement | null>(null)
const AUTO_REFRESH_STORAGE_KEY = 'account-auto-refresh'
const autoRefreshIntervals = [5, 10, 15, 30] as const
const autoRefreshEnabled = ref(false)
const autoRefreshIntervalSeconds = ref<(typeof autoRefreshIntervals)[number]>(30)
const autoRefreshCountdown = ref(0)
const autoRefreshETag = ref<string | null>(null)
const autoRefreshFetching = ref(false)
const AUTO_REFRESH_SILENT_WINDOW_MS = 15000
const autoRefreshSilentUntil = ref(0)
const hasPendingListSync = ref(false)
const localUsageByAccountId = ref<Record<string, AccountRollingUsage>>({})
const todayStatsByAccountId = ref<Record<string, WindowStats>>({})
const todayStatsLoading = ref(false)
const todayStatsError = ref<string | null>(null)
const todayStatsReqSeq = ref(0)
const pendingTodayStatsRefresh = ref(false)
const buildDefaultTodayStats = (): WindowStats => ({
  requests: 0,
  tokens: 0,
  cost: 0,
  standard_cost: 0,
  user_cost: 0
})

const refreshTodayStatsBatch = async () => {
  const includeRolling = !hiddenColumns.has('quota') && accounts.value.some(({ extra }) =>
    extra?.codex_5h_used_percent == null || extra?.codex_7d_used_percent == null
  )
  const reqSeq = ++todayStatsReqSeq.value
  if (!includeRolling) localUsageByAccountId.value = {}
  if (hiddenColumns.has('today_stats') && !includeRolling) {
    todayStatsLoading.value = false
    todayStatsError.value = null
    return
  }

  const accountIDs = accounts.value.map((account) => account.id)
  if (accountIDs.length === 0) {
    todayStatsByAccountId.value = {}
    todayStatsError.value = null
    todayStatsLoading.value = false
    return
  }

  todayStatsLoading.value = true
  todayStatsError.value = null

  try {
    const result = await adminAPI.accounts.getBatchTodayStats(accountIDs, includeRolling)
    if (reqSeq !== todayStatsReqSeq.value) return
    localUsageByAccountId.value = result.local_usage ?? {}
    const serverStats = result.stats ?? {}
    const nextStats: Record<string, WindowStats> = {}
    for (const accountID of accountIDs) {
      const key = String(accountID)
      nextStats[key] = serverStats[key] ?? buildDefaultTodayStats()
    }
    todayStatsByAccountId.value = nextStats
  } catch (error) {
    if (reqSeq !== todayStatsReqSeq.value) return
    localUsageByAccountId.value = {}
    todayStatsError.value = 'Failed'
    console.error('Failed to load account today stats:', error)
  } finally {
    if (reqSeq === todayStatsReqSeq.value) {
      todayStatsLoading.value = false
    }
  }
}

const autoRefreshIntervalLabel = (sec: number) => {
  if (sec === 5) return t('admin.accounts.refreshInterval5s')
  if (sec === 10) return t('admin.accounts.refreshInterval10s')
  if (sec === 15) return t('admin.accounts.refreshInterval15s')
  if (sec === 30) return t('admin.accounts.refreshInterval30s')
  return `${sec}s`
}

const loadSavedColumns = () => {
  try {
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    const savedVersion = localStorage.getItem(HIDDEN_COLUMNS_VERSION_KEY)
    if (saved) {
      const parsed = JSON.parse(saved) as string[]
      parsed.forEach((key) => {
        hiddenColumns.add(key)
      })
      if (savedVersion !== HIDDEN_COLUMNS_CURRENT_VERSION) {
        hiddenColumns.delete('status')
        localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
        localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
      }
    } else {
      DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
        hiddenColumns.add(key)
      })
      localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
    }
  } catch (e) {
    console.error('Failed to load saved columns:', e)
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
      hiddenColumns.add(key)
    })
  }
}

const saveColumnsToStorage = () => {
  try {
    localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
  } catch (e) {
    console.error('Failed to save columns:', e)
  }
}

const loadSavedAutoRefresh = () => {
  try {
    const saved = localStorage.getItem(AUTO_REFRESH_STORAGE_KEY)
    if (!saved) return
    const parsed = JSON.parse(saved) as { enabled?: boolean; interval_seconds?: number }
    autoRefreshEnabled.value = parsed.enabled === true
    const interval = Number(parsed.interval_seconds)
    const configured = autoRefreshIntervals.find((option) => option === interval)
    if (configured) autoRefreshIntervalSeconds.value = configured
  } catch (e) {
    console.error('Failed to load saved auto refresh settings:', e)
  }
}

const saveAutoRefreshToStorage = () => {
  try {
    localStorage.setItem(
      AUTO_REFRESH_STORAGE_KEY,
      JSON.stringify({
        enabled: autoRefreshEnabled.value,
        interval_seconds: autoRefreshIntervalSeconds.value
      })
    )
  } catch (e) {
    console.error('Failed to save auto refresh settings:', e)
  }
}

if (typeof window !== 'undefined') {
  loadSavedColumns()
  loadSavedAutoRefresh()
}

const setAutoRefreshEnabled = (enabled: boolean) => {
  autoRefreshEnabled.value = enabled
  saveAutoRefreshToStorage()
  if (enabled) {
    autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
    resumeAutoRefresh()
  } else {
    pauseAutoRefresh()
    autoRefreshCountdown.value = 0
  }
}

const setAutoRefreshInterval = (seconds: (typeof autoRefreshIntervals)[number]) => {
  autoRefreshIntervalSeconds.value = seconds
  saveAutoRefreshToStorage()
  if (autoRefreshEnabled.value) {
    autoRefreshCountdown.value = seconds
  }
}

const toggleColumn = (key: string) => {
  const wasHidden = hiddenColumns.has(key)
  if (hiddenColumns.has(key)) {
    hiddenColumns.delete(key)
  } else {
    hiddenColumns.add(key)
  }
  saveColumnsToStorage()
  if ((key === 'today_stats' || key === 'quota') && wasHidden) {
    refreshTodayStatsBatch().catch((error) => {
      console.error('Failed to load account today stats after showing column:', error)
    })
  }
}

const isColumnVisible = (key: string) => !hiddenColumns.has(key)
const {
  items: accounts,
  loading,
  params,
  pagination,
  load: baseLoad,
  reload: baseReload,
  debouncedReload: baseDebouncedReload,
  handlePageChange: baseHandlePageChange,
  handlePageSizeChange: baseHandlePageSizeChange
} = useTableLoader<
  AccountListItem,
  {
    status: string
    group: string
    search: string
    lite: '1'
    sort_by: string
    sort_order: AccountSortOrder
  }
>({
  fetchFn: async (...args) => {
    const result = await adminAPI.accounts.list(...args)
    return { ...result, items: preserveNewerQuotas(result.items ?? []) }
  },
  initialParams: {
    ...loadInitialAccountFilterValues(),
    group: '',
    search: '',
    lite: '1',
    sort_by: sortState.sort_by,
    sort_order: sortState.sort_order
  }
})

const {
  loading: codexLoading,
  running: refreshingQuotas,
  beginRefresh: beginQuotaRefresh,
  refreshOne: refreshCodexQuota,
  refreshAll: refreshAllQuotas,
  preserveNewerQuotas
} = useCodexQuotaRefresh(accounts)

const {
  selectedSet,
  selectedIds: selIds,
  allVisibleSelected,
  isSelected,
  setSelectedIds,
  select,
  deselect,
  toggle: toggleSel,
  clear: clearSelectedIds,
  removeMany: removeSelectedAccounts,
  toggleVisible,
  selectVisible: selectCurrentPage,
  batchUpdate
} = useTableSelection<AccountListItem>({
  rows: accounts,
  getId: (account) => account.id
})

const selectingAllResults = ref(false)
const fingerprintTargets = ref<FingerprintTarget[] | null>(null)
// Selections can outlive the current page. Keep only the fields the dialog needs.
let selectedTargets = new Map<number, FingerprintTarget>()
function fingerprintTarget(account: AccountListItem): FingerprintTarget {
  return { id: account.id, name: account.name, ready: canScheduleAccount(account) }
}
watch([selectedSet, accounts], ([selection, page]) => {
  for (const id of selectedTargets.keys()) {
    if (!selection.has(id)) selectedTargets.delete(id)
  }
  for (const row of page) {
    if (selection.has(row.id)) selectedTargets.set(row.id, fingerprintTarget(row))
  }
})
function openBatchFingerprint() {
  fingerprintTargets.value = selIds.value.map(id => selectedTargets.get(id) ?? { id, name: '', ready: false })
}
const selectedAllResultIDs = ref<Set<number> | null>(null)
const selectionRequestVersion = ref(0)
const allResultsSelected = computed(() => {
  const snapshot = selectedAllResultIDs.value
  if (!snapshot || snapshot.size === 0 || snapshot.size !== selectedSet.value.size) return false
  return Array.from(snapshot).every((id) => selectedSet.value.has(id))
})

const clearSelection = () => {
  selectionRequestVersion.value++
  selectingAllResults.value = false
  selectedAllResultIDs.value = null
  clearSelectedIds()
}

const selectPage = () => {
  selectCurrentPage()
}

const swipeVirtualContext: SwipeSelectVirtualContext = {
  getVirtualizer: () => dataTableRef.value?.virtualizer ?? null,
  getSortedData: () => dataTableRef.value?.sortedData ?? accounts.value,
  getRowId: (row: AccountListItem) => row.id
}

useSwipeSelect(
  accountTableRef,
  {
    isSelected,
    select,
    deselect,
    batchUpdate
  },
  swipeVirtualContext
)

let autoRefreshRequest: AbortController | null = null
const resetAutoRefreshCache = () => {
  autoRefreshRequest?.abort()
  autoRefreshETag.value = null
}

type AccountLoadOptions = {
  refreshTodayStats?: boolean
}

const load = async (options: AccountLoadOptions = {}) => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = false
  await baseLoad()
  if (options.refreshTodayStats !== false) await refreshTodayStatsBatch()
}

const allAccountsVisible = () =>
  !loading.value && !params.status && !params.group && !params.search && pagination.page === 1 &&
  pagination.pages <= 1 && pagination.total === accounts.value.length

async function manualRefresh() {
  if (loading.value || refreshingQuotas.value) return
  beginQuotaRefresh()
  try {
    await load({ refreshTodayStats: false })
    const [incomplete] = await Promise.all([
      refreshAllQuotas(allAccountsVisible()),
      refreshTodayStatsBatch()
    ])
    if (incomplete) appStore.showWarning(t('siwc.quotaPartial'))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  }
}

const reload = async () => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = false
  await baseReload()
  await refreshTodayStatsBatch()
}

const saveAccountFilterValues = () => {
  try {
    localStorage.setItem(
      ACCOUNT_FILTER_STORAGE_KEY,
      JSON.stringify({
        status: params.status
      })
    )
  } catch {
    // Filtering must remain available when browser storage is unavailable.
  }
}

const debouncedReload = () => {
  saveAccountFilterValues()
  clearSelection()
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseDebouncedReload()
}

const handlePageChange = (page: number) => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseHandlePageChange(page)
}

const handlePageSizeChange = (size: number) => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseHandlePageSizeChange(size)
}

const handleSort = (key: string, order: AccountSortOrder) => {
  sortState.sort_by = key
  sortState.sort_order = order
  params.sort_by = key
  params.sort_order = order
  pagination.page = 1
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  load()
}

watch(loading, (isLoading, wasLoading) => {
  if (wasLoading && !isLoading && pendingTodayStatsRefresh.value) {
    pendingTodayStatsRefresh.value = false
    refreshTodayStatsBatch().catch((error) => {
      console.error('Failed to refresh account today stats after table load:', error)
    })
  }
})

const isAnyModalOpen = computed(() => {
  return (
    showCreate.value ||
    showEdit.value ||
    showImportData.value ||
    showExportDataDialog.value ||
    showBulkEdit.value ||
    showTempUnsched.value ||
    showDeleteDialog.value ||
    showReAuth.value || !!unlinkTarget.value ||
    showTest.value ||
    !!fingerprintTargets.value ||
    showStats.value ||
    showSchedulePanel.value ||
    showErrorPassthrough.value ||
    Boolean(revokeAccount.value)
  )
})

const enterAutoRefreshSilentWindow = () => {
  resetAutoRefreshCache()
  autoRefreshSilentUntil.value = Date.now() + AUTO_REFRESH_SILENT_WINDOW_MS
  autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
}

const inAutoRefreshSilentWindow = () => {
  return Date.now() < autoRefreshSilentUntil.value
}

const shouldReplaceAutoRefreshRow = (current: Account, next: Account) => {
  return (
    current.updated_at !== next.updated_at ||
    current.current_concurrency !== next.current_concurrency ||
    current.schedulable !== next.schedulable ||
    current.status !== next.status ||
    current.rate_limit_reset_at !== next.rate_limit_reset_at ||
    current.overload_until !== next.overload_until ||
    current.temp_unschedulable_until !== next.temp_unschedulable_until ||
    stateOf(current) !== stateOf(next) ||
    current.credentials?.codex_state !== next.credentials?.codex_state ||
    current.extra?.codex_usage_updated_at !== next.extra?.codex_usage_updated_at ||
    current.extra?.codex_5h_used_percent !== next.extra?.codex_5h_used_percent ||
    current.extra?.codex_5h_reset_at !== next.extra?.codex_5h_reset_at ||
    current.extra?.codex_7d_used_percent !== next.extra?.codex_7d_used_percent ||
    current.extra?.codex_7d_reset_at !== next.extra?.codex_7d_reset_at ||
    current.extra?.admin_paused !== next.extra?.admin_paused ||
    current.extra?.fingerprint_last_check?.checked_at !== next.extra?.fingerprint_last_check?.checked_at
  )
}

const syncAccountRefs = (nextAccount: Account) => {
  if (edAcc.value?.id === nextAccount.id) edAcc.value = nextAccount
  if (reAuthAcc.value?.id === nextAccount.id) reAuthAcc.value = nextAccount
  if (tempUnschedAcc.value?.id === nextAccount.id) tempUnschedAcc.value = nextAccount
  if (deletingAcc.value?.id === nextAccount.id) deletingAcc.value = nextAccount
  if (menu.acc?.id === nextAccount.id) menu.acc = nextAccount
}

const mergeAccountsIncrementally = (nextRows: Account[]) => {
  const currentRows = accounts.value
  const currentByID = new Map(currentRows.map((row) => [row.id, row]))
  let changed = nextRows.length !== currentRows.length
  const mergedRows = nextRows.map((nextRow) => {
    const currentRow = currentByID.get(nextRow.id)
    if (!currentRow) {
      changed = true
      return nextRow
    }
    if (shouldReplaceAutoRefreshRow(currentRow, nextRow)) {
      changed = true
      syncAccountRefs(nextRow)
      return nextRow
    }
    return currentRow
  })
  if (!changed) {
    for (let i = 0; i < mergedRows.length; i += 1) {
      if (mergedRows[i].id !== currentRows[i]?.id) {
        changed = true
        break
      }
    }
  }
  if (changed) {
    accounts.value = mergedRows
  }
}

const refreshAccountsIncrementally = async () => {
  if (autoRefreshFetching.value || refreshingQuotas.value) return
  beginQuotaRefresh()
  autoRefreshFetching.value = true
  const request = new AbortController()
  autoRefreshRequest = request
  try {
    const result = await adminAPI.accounts.listWithEtag(
      pagination.page,
      pagination.page_size,
      { ...params },
      { etag: autoRefreshETag.value, signal: request.signal }
    )
    if (request.signal.aborted) return
    if (result.etag) {
      autoRefreshETag.value = result.etag
    }
    if (!result.notModified && result.data) {
      pagination.total = result.data.total || 0
      pagination.pages = result.data.pages || 0
      mergeAccountsIncrementally(preserveNewerQuotas(result.data.items || []))
      hasPendingListSync.value = false
    }

    // A 304 covers stored account data only, never the provider’s live quota.
    await Promise.all([
      refreshAllQuotas(allAccountsVisible()),
      refreshTodayStatsBatch()
    ])
  } catch (error) {
    if (!request.signal.aborted) console.error('Auto refresh failed:', error)
  } finally {
    autoRefreshRequest = null
    autoRefreshFetching.value = false
  }
}

const closeAccountToolsDropdown = () => {
  showAccountToolsDropdown.value = false
}

const updateAccountToolsDropdownPosition = () => {
  const trigger = accountToolsTriggerRef.value
  if (!trigger) return

  const position = getFloatingPanelPosition(
    trigger.getBoundingClientRect(),
    document.documentElement.clientWidth || window.innerWidth,
    window.innerHeight
  )
  Object.assign(accountToolsDropdownPosition, position)
}

const toggleAutoRefreshMenu = () => {
  showAutoRefreshDropdown.value = !showAutoRefreshDropdown.value
  closeAccountToolsDropdown()
}

const toggleAccountToolsDropdown = () => {
  const nextVisible = !showAccountToolsDropdown.value
  showAutoRefreshDropdown.value = false
  if (nextVisible) updateAccountToolsDropdownPosition()
  showAccountToolsDropdown.value = nextVisible
}

const openImportData = () => {
  closeAccountToolsDropdown()
  showCreate.value = false
  showImportData.value = true
}

const openErrorPassthrough = () => {
  closeAccountToolsDropdown()
  showErrorPassthrough.value = true
}

const syncPendingListChanges = async () => {
  hasPendingListSync.value = false
  await load()
}

const { pause: pauseAutoRefresh, resume: resumeAutoRefresh } = useIntervalFn(
  async () => {
    if (!autoRefreshEnabled.value) return
    if (document.hidden) return
    if (loading.value || autoRefreshFetching.value || refreshingQuotas.value) return
    if (isAnyModalOpen.value) return
    if (menu.show || showAccountToolsDropdown.value || showAutoRefreshDropdown.value) return
    if (inAutoRefreshSilentWindow()) {
      autoRefreshCountdown.value = Math.max(0, Math.ceil((autoRefreshSilentUntil.value - Date.now()) / 1000))
      return
    }

    if (autoRefreshCountdown.value <= 0) {
      autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
      await refreshAccountsIncrementally()
      return
    }

    autoRefreshCountdown.value -= 1
  },
  1000,
  { immediate: false }
)

function accountInitial(account: Account) {
  const email = account.credentials?.email
  const source = typeof email === 'string' && email.trim() ? email : account.name
  return Array.from(source.trim())[0]?.toUpperCase()
}

function stateOf(account: Account) {
  const migration = account.extra?.siwc_migration_state
  if (migration === 'retired_legacy_type' || account.status === 'disabled') return 'retired'
  const state = account.credentials?.siwc_state
  if (state === 'codex_only' || (!state && account.credentials?.codex_state === 'ready')) return 'codex_only'
  if (migration === 'legacy_codex_enrollment_required' && (!state || state === 'reauth_required'))
    return 'legacy'
  return state ?? 'reauth_required'
}
function stateClass(account: Account) {
  return {
    ready: 'badge-success',
    codex_only: 'badge-info',
    verifying: 'badge-info',
    consent_required: 'badge-warning',
    reauth_required: 'badge-danger',
    legacy: 'badge-info',
    retired: 'badge-gray'
  }[stateOf(account)]
}
function rowRateLimitResetAt(account: Account) {
  return getEffectiveRateLimitResetAt(account, quotaNow.value)
}
function canScheduleAccount(account: Account) {
  const state = stateOf(account)
  return state === 'ready' || (state === 'codex_only' && account.credentials?.codex_state === 'ready')
}
function showRuntimeStatus(account: Account) {
  const now = quotaNow.value
  return (
    canScheduleAccount(account) &&
    (account.status !== 'active' ||
      Boolean(rowRateLimitResetAt(account)) ||
      [account.overload_until, account.temp_unschedulable_until].some(
        (value) => value && Date.parse(value) > now
      ))
  )
}
function hasFingerprint(account: Account) {
  const check = account.extra?.fingerprint_last_check
  return (
    check &&
    ['match', 'close', 'drift', 'invalid'].includes(check.result) &&
    (check.result === 'invalid' || Number.isFinite(check.score))
  )
}
function fingerprintBadge(check: FingerprintCheck) {
  return {
    match: 'text-primary-700 dark:text-primary-300',
    close: 'text-primary-700 dark:text-primary-300',
    drift: 'text-[#a05b15] dark:text-amber-300',
    invalid: 'text-gray-500 dark:text-gray-400'
  }[check.result]
}
function fingerprintTitle(check: FingerprintCheck) {
  return [check.model, check.top_model, formatDateTime(check.checked_at)].filter(Boolean).join(' · ')
}

const allColumns = computed(() => {
  const c = [
    { key: 'select', label: '', class: 'account-selection', sortable: false },
    { key: 'name', label: t('siwc.account'), class: 'account-name', sortable: true },
    { key: 'id', label: t('admin.accounts.columns.id'), sortable: true }
  ]
  if (!authStore.isSimpleMode) {
    c.push({ key: 'groups', label: t('admin.accounts.columns.groups'), sortable: false })
  }
  c.push(
    { key: 'platform_type', label: t('siwc.authorization'), sortable: false },
    { key: 'status', label: t('admin.accounts.columns.status'), sortable: true },
    { key: 'schedulable', label: t('siwc.scheduling'), sortable: true },
    { key: 'capacity', label: t('siwc.capacity'), sortable: false },
    { key: 'quota', label: t('siwc.quotaOrUsage'), sortable: false },
    { key: 'fingerprint', label: t('siwc.lastCheck'), sortable: false },
    { key: 'today_stats', label: t('admin.accounts.columns.todayStats'), sortable: false },
    { key: 'proxy', label: t('admin.accounts.columns.proxy'), sortable: false },
    { key: 'priority', label: t('admin.accounts.columns.priority'), sortable: true },
    { key: 'rate_multiplier', label: t('admin.accounts.columns.billingRateMultiplier'), sortable: true },
    { key: 'last_used_at', label: t('admin.accounts.columns.lastUsed'), sortable: true },
    { key: 'created_at', label: t('admin.accounts.columns.createdAt'), sortable: true },
    { key: 'expires_at', label: t('admin.accounts.columns.expiresAt'), sortable: true },
    { key: 'notes', label: t('admin.accounts.columns.notes'), sortable: false },
    { key: 'actions', label: t('admin.accounts.columns.actions'), class: 'account-actions', sortable: false }
  )
  return c
})

// Columns that can be toggled (exclude select, name, and actions)
const toggleableColumns = computed(() =>
  allColumns.value.filter((col) => col.key !== 'select' && col.key !== 'name' && col.key !== 'actions')
)

// Filtered columns based on visibility
const cols = computed(() =>
  allColumns.value.filter(
    (col) =>
      col.key === 'select' || col.key === 'name' || col.key === 'actions' || !hiddenColumns.has(col.key)
  )
)

const accountDetailLoading = new Set<number>()
const loadAccountDetails = async (account: Pick<AccountListItem, 'id'>): Promise<Account | null> => {
  if (accountDetailLoading.has(account.id)) return null
  accountDetailLoading.add(account.id)
  try {
    return await adminAPI.accounts.getById(account.id)
  } catch (error) {
    console.error('Failed to load account details:', error)
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
    return null
  } finally {
    accountDetailLoading.delete(account.id)
  }
}

const handleEdit = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  edAcc.value = account
  showEdit.value = true
}
const openMenu = (a: Account, e: MouseEvent) => {
  menu.acc = a
  const target = e.currentTarget as HTMLElement
  menu.anchorRect = target.getBoundingClientRect()
  menu.show = true
}
const toggleSelectAllVisible = (event: Event) => {
  const target = event.target as HTMLInputElement
  toggleVisible(target.checked)
}
const handleBulkDelete = async () => {
  const accountIds = [...selIds.value]
  if (!confirm(t('admin.accounts.bulkActions.confirmDelete', { count: accountIds.length }))) return
  try {
    const result = await adminAPI.accounts.batchDelete(accountIds)
    if (result.failed > 0) {
      appStore.showError(
        t('admin.accounts.bulkActions.partialSuccess', {
          success: result.success,
          failed: result.failed
        })
      )
      setSelectedIds(result.failed_ids?.length ? result.failed_ids : accountIds)
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.deleteSuccess', { count: result.success }))
      clearSelection()
    }
    await reload()
  } catch (error) {
    console.error('Failed to bulk delete accounts:', error)
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  }
}
const handleBulkResetStatus = async () => {
  if (!confirm(t('common.confirm'))) return
  try {
    const result = await adminAPI.accounts.batchClearError(selIds.value)
    if (result.failed > 0) {
      appStore.showError(
        t('admin.accounts.bulkActions.partialSuccess', { success: result.success, failed: result.failed })
      )
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.resetStatusSuccess', { count: result.success }))
      clearSelection()
    }
    reload()
  } catch (error) {
    console.error('Failed to bulk reset status:', error)
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  }
}
const handleBulkRefreshToken = async () => {
  if (!confirm(t('common.confirm'))) return
  const accountIds = [...selIds.value]
  try {
    const result = await adminAPI.accounts.batchRefresh(accountIds)
    if (result.failed > 0) {
      appStore.showError(
        t('admin.accounts.bulkActions.partialSuccess', { success: result.success, failed: result.failed })
      )
      const failedIds = result.errors?.map((error) => error.account_id) ?? []
      setSelectedIds(failedIds.length > 0 ? failedIds : accountIds)
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.refreshTokenSuccess', { count: result.success }))
      clearSelection()
    }
    reload()
  } catch (error) {
    console.error('Failed to bulk refresh token:', error)
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  }
}
const updateSchedulableInList = (accountIds: number[], schedulable: boolean) => {
  if (accountIds.length === 0) return
  const idSet = new Set(accountIds)
  accounts.value = accounts.value.map((account) =>
    idSet.has(account.id)
      ? { ...account, schedulable, extra: { ...account.extra, admin_paused: !schedulable } }
      : account
  )
}
const normalizeBulkSchedulableResult = (
  result: {
    success?: number
    failed?: number
    success_ids?: number[]
    failed_ids?: number[]
    results?: Array<{ account_id: number; success: boolean }>
  },
  accountIds: number[]
) => {
  const responseSuccessIds = Array.isArray(result.success_ids) ? result.success_ids : []
  const responseFailedIds = Array.isArray(result.failed_ids) ? result.failed_ids : []
  if (responseSuccessIds.length > 0 || responseFailedIds.length > 0) {
    return {
      successIds: responseSuccessIds,
      failedIds: responseFailedIds,
      successCount: typeof result.success === 'number' ? result.success : responseSuccessIds.length,
      failedCount: typeof result.failed === 'number' ? result.failed : responseFailedIds.length,
      hasIds: true,
      hasCounts: true
    }
  }

  const results = Array.isArray(result.results) ? result.results : []
  if (results.length > 0) {
    const successIds = results.filter((item) => item.success).map((item) => item.account_id)
    const failedIds = results.filter((item) => !item.success).map((item) => item.account_id)
    return {
      successIds,
      failedIds,
      successCount: typeof result.success === 'number' ? result.success : successIds.length,
      failedCount: typeof result.failed === 'number' ? result.failed : failedIds.length,
      hasIds: true,
      hasCounts: true
    }
  }

  const hasExplicitCounts = typeof result.success === 'number' || typeof result.failed === 'number'
  const successCount = typeof result.success === 'number' ? result.success : 0
  const failedCount = typeof result.failed === 'number' ? result.failed : 0
  if (hasExplicitCounts && failedCount === 0 && successCount === accountIds.length && accountIds.length > 0) {
    return {
      successIds: accountIds,
      failedIds: [],
      successCount,
      failedCount,
      hasIds: true,
      hasCounts: true
    }
  }

  return {
    successIds: [],
    failedIds: [],
    successCount,
    failedCount,
    hasIds: false,
    hasCounts: hasExplicitCounts
  }
}
const handleBulkToggleSchedulable = async (schedulable: boolean) => {
  const accountIds = [...selIds.value]
  try {
    const result = await adminAPI.accounts.bulkUpdate(accountIds, { schedulable })
    const { successIds, failedIds, successCount, failedCount, hasIds, hasCounts } =
      normalizeBulkSchedulableResult(result, accountIds)
    if (!hasIds && !hasCounts) {
      appStore.showError(t('admin.accounts.bulkSchedulableResultUnknown'))
      setSelectedIds(accountIds)
      load().catch((error) => {
        console.error('Failed to refresh accounts:', error)
      })
      return
    }
    if (successIds.length > 0) {
      updateSchedulableInList(successIds, schedulable)
      enterAutoRefreshSilentWindow()
    }
    if (params.status || !hasIds) await load()
    if (successCount > 0 && failedCount === 0) {
      const message = schedulable
        ? t('admin.accounts.bulkSchedulableEnabled', { count: successCount })
        : t('admin.accounts.bulkSchedulableDisabled', { count: successCount })
      appStore.showSuccess(message)
    }
    if (failedCount > 0) {
      const message =
        hasCounts || hasIds
          ? t('admin.accounts.bulkSchedulablePartial', { success: successCount, failed: failedCount })
          : t('admin.accounts.bulkSchedulableResultUnknown')
      appStore.showError(message)
      setSelectedIds(failedIds.length > 0 ? failedIds : accountIds)
    } else {
      if (hasIds) clearSelection()
      else setSelectedIds(accountIds)
    }
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  }
}
const handleSelectAllResults = async () => {
  closeAccountToolsDropdown()
  if (selectingAllResults.value || pagination.total === 0) return

  const requestVersion = ++selectionRequestVersion.value
  const filters = buildAccountQueryFilters()
  selectingAllResults.value = true
  try {
    const targets = new Map<number, FingerprintTarget>()
    const ids = await fetchAllAccountIds(
      async (page, pageSize, requestFilters) => {
        const result = await adminAPI.accounts.list(page, pageSize, requestFilters)
        for (const row of result.items) targets.set(row.id, fingerprintTarget(row))
        return result
      },
      filters
    )
    if (requestVersion !== selectionRequestVersion.value) return

    selectedTargets = targets
    setSelectedIds(ids)
    selectedAllResultIDs.value = new Set(ids)
  } catch (error) {
    if (requestVersion !== selectionRequestVersion.value) return
    console.error('Failed to select all account results:', error)
    appStore.showError(t('admin.accounts.bulkActions.selectAllFailed'))
  } finally {
    if (requestVersion === selectionRequestVersion.value) {
      selectingAllResults.value = false
    }
  }
}

const openBulkEditSelected = () => {
  bulkEditTarget.value = {
    mode: 'selected',
    accountIds: [...selIds.value]
  }
  showBulkEdit.value = true
}

const previewingBulk = ref(false)
const openBulkEditFiltered = async () => {
  closeAccountToolsDropdown()
  if (previewingBulk.value) return
  const filters = { status: params.status, group: params.group, search: params.search }
  const version = selectionRequestVersion.value
  previewingBulk.value = true
  try {
    const { total } = await adminAPI.accounts.list(1, 1, { ...filters, lite: '1' })
    if (version !== selectionRequestVersion.value) return
    bulkEditTarget.value = { mode: 'filtered', filters, previewCount: total }
    showBulkEdit.value = true
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    previewingBulk.value = false
  }
}

const handleBulkUpdated = () => {
  showBulkEdit.value = false
  bulkEditTarget.value = null
  clearSelection()
  reload()
}
const handleDataImported = () => {
  showImportData.value = false
  reload()
}
const ACCOUNT_UNGROUPED_GROUP_QUERY_VALUE = 'ungrouped'
const buildAccountQueryFilters = () => ({
  status: params.status || '',
  group: params.group || '',
  search: params.search || '',
  sort_by: sortState.sort_by,
  sort_order: sortState.sort_order
})
const accountMatchesCurrentFilters = (account: Account) => {
  const filters = buildAccountQueryFilters()
  if (filters.status) {
    const now = Date.now()
    const rateLimitResetAt = account.rate_limit_reset_at
      ? new Date(account.rate_limit_reset_at).getTime()
      : Number.NaN
    const isRateLimited = Number.isFinite(rateLimitResetAt) && rateLimitResetAt > now
    const tempUnschedUntil = account.temp_unschedulable_until
      ? new Date(account.temp_unschedulable_until).getTime()
      : Number.NaN
    const isTempUnschedulable = Number.isFinite(tempUnschedUntil) && tempUnschedUntil > now

    if (filters.status === 'active') {
      if (account.status !== 'active' || isRateLimited || isTempUnschedulable || !account.schedulable)
        return false
    } else if (filters.status === 'rate_limited') {
      if (account.status !== 'active' || !isRateLimited || isTempUnschedulable) return false
    } else if (filters.status === 'temp_unschedulable') {
      if (account.status !== 'active' || !isTempUnschedulable) return false
    } else if (filters.status === 'unschedulable') {
      if (account.status !== 'active' || account.schedulable || isRateLimited || isTempUnschedulable)
        return false
    } else if (account.status !== filters.status) {
      return false
    }
  }
  if (filters.group) {
    const groupIds = account.group_ids ?? account.groups?.map((group) => group.id) ?? []
    if (filters.group === ACCOUNT_UNGROUPED_GROUP_QUERY_VALUE) {
      if (groupIds.length > 0) return false
    } else if (!groupIds.includes(Number(filters.group))) {
      return false
    }
  }
  const search = String(filters.search || '')
    .trim()
    .toLowerCase()
  if (
    search &&
    !account.name.toLowerCase().includes(search) &&
    !account.credentials?.email?.toLowerCase().includes(search)
  )
    return false
  return true
}
const mergeRuntimeFields = (oldAccount: Account, updatedAccount: Account): Account => ({
  ...updatedAccount,
  current_concurrency: updatedAccount.current_concurrency ?? oldAccount.current_concurrency
})

const syncPaginationAfterLocalRemoval = () => {
  const nextTotal = Math.max(0, pagination.total - 1)
  pagination.total = nextTotal
  pagination.pages = nextTotal > 0 ? Math.ceil(nextTotal / pagination.page_size) : 0

  const maxPage = Math.max(1, pagination.pages || 1)

  if (pagination.page > maxPage) {
    pagination.page = maxPage
  }
  // 行被本地移除后不立刻全量补页，改为提示用户手动同步。
  hasPendingListSync.value = nextTotal > 0
}

const patchAccountInList = (updatedAccount: Account) => {
  const index = accounts.value.findIndex((account) => account.id === updatedAccount.id)
  if (index === -1) return
  const mergedAccount = mergeRuntimeFields(accounts.value[index], updatedAccount)
  if (!accountMatchesCurrentFilters(mergedAccount)) {
    accounts.value = accounts.value.filter((account) => account.id !== mergedAccount.id)
    syncPaginationAfterLocalRemoval()
    removeSelectedAccounts([mergedAccount.id])
    if (menu.acc?.id === mergedAccount.id) {
      menu.show = false
      menu.acc = null
    }
    return
  }
  const nextAccounts = [...accounts.value]
  nextAccounts[index] = mergedAccount
  accounts.value = nextAccounts
  syncAccountRefs(mergedAccount)
}
const handleAccountUpdated = (updatedAccount: Account) => {
  patchAccountInList(updatedAccount)
  enterAutoRefreshSilentWindow()
}
const formatExportTimestamp = () => {
  const now = new Date()
  const pad2 = (value: number) => String(value).padStart(2, '0')
  return `${now.getFullYear()}${pad2(now.getMonth() + 1)}${pad2(now.getDate())}${pad2(now.getHours())}${pad2(now.getMinutes())}${pad2(now.getSeconds())}`
}
const openExportDataDialog = () => {
  includeProxyOnExport.value = true
  showExportDataDialog.value = true
}
const handleExportData = async () => {
  if (exportingData.value) return
  exportingData.value = true
  try {
    const dataPayload = await accountExportStepUp.run(() =>
      adminAPI.accounts.exportData(
        selIds.value.length > 0
          ? { ids: selIds.value, includeProxies: includeProxyOnExport.value }
          : {
              includeProxies: includeProxyOnExport.value,
              filters: buildAccountQueryFilters()
            }
      )
    )
    const skipped = dataPayload.skipped_accounts ?? 0
    const exported = dataPayload.accounts.length
    if (exported === 0) {
      appStore.showWarning(t('admin.accounts.dataExportEmpty', { skipped }))
      return
    }
    const timestamp = formatExportTimestamp()
    const filename = `sub2api-account-${timestamp}.json`
    const blob = new Blob([JSON.stringify(dataPayload, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    link.click()
    URL.revokeObjectURL(url)
    if (skipped > 0) {
      appStore.showWarning(t('admin.accounts.dataExportSkipped', { exported, skipped }))
    } else {
      appStore.showSuccess(t('admin.accounts.dataExported'))
    }
  } catch (error) {
    if (isStepUpCancelled(error)) {
      // 用户主动取消 step-up 验证，静默返回，不弹错误提示。
    } else if (isStepUpBlocked(error)) {
      appStore.showError(
        stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
          ? t('stepUp.adminApiKeyForbidden')
          : t('stepUp.notEnabled')
      )
    } else {
      appStore.showError(extractApiErrorMessage(error, t('admin.accounts.dataExportFailed')))
    }
  } finally {
    exportingData.value = false
    showExportDataDialog.value = false
  }
}
const accountExportStepUp = useStepUp()
const closeTestModal = () => {
  showTest.value = false
  testingAcc.value = null
}
const closeStatsModal = () => {
  showStats.value = false
  statsAcc.value = null
}
const closeReAuthModal = () => {
  showReAuth.value = false
  reAuthAcc.value = null
}
const handleTest = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  testingAcc.value = account
  showTest.value = true
}
const handleViewStats = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  statsAcc.value = account
  showStats.value = true
}
const handleSchedule = async (a: Account) => {
  scheduleAcc.value = a
  scheduleModelOptions.value = []
  showSchedulePanel.value = true
  try {
    const models = await adminAPI.accounts.getAvailableModels(a.id)
    scheduleModelOptions.value = models.map((m: OpenAIModel) => ({
      value: m.id,
      label: m.display_name || m.id
    }))
  } catch {
    scheduleModelOptions.value = []
  }
}
const closeSchedulePanel = () => {
  showSchedulePanel.value = false
  scheduleAcc.value = null
  scheduleModelOptions.value = []
}
const reauthCodex = ref(false)
const unlinkTarget = ref<Account | null>(null)
const unlinkBusy = ref(false)

async function refreshCodex(id: number) {
  if (codexLoading.has(id)) return
  try {
    await refreshCodexQuota(id)
    appStore.showSuccess(t('siwc.quotaRefreshed'))
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'siwc.errors', t('siwc.codexFailed')))
    if (extractApiErrorCode(err) === 'CODEX_LOGIN_REQUIRED') await load()
  }
}

async function unlinkCodex() {
  const account = unlinkTarget.value
  if (!account || unlinkBusy.value) return
  unlinkBusy.value = true
  try {
    handleAccountUpdated(await siwcAPI.disconnectCodex(account.id))
    unlinkTarget.value = null
    appStore.showSuccess(t('siwc.disconnected'))
    await refreshTodayStatsBatch()
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'siwc.errors', t('siwc.codexFailed')))
  } finally {
    unlinkBusy.value = false
  }
}

function afterAuthorization(account: Account) {
  handleAccountUpdated(account)
  if (reauthCodex.value || (account.credentials?.codex_state === 'ready' && !account.extra?.codex_usage_updated_at)) {
    void refreshCodex(account.id)
  }
}

const handleReAuth = (a: Account, codex = false) => {
  reauthCodex.value = codex
  reAuthAcc.value = a
  showReAuth.value = true
}
const revokeAccount = ref<Account | null>(null)
const forget = ref(false)
const revoking = ref(false)
function openRevoke(account: Account) {
  revokeAccount.value = account
  forget.value = false
}
async function revoke() {
  if (!revokeAccount.value || revoking.value) return
  revoking.value = true
  try {
    handleAccountUpdated(await siwcAPI.revoke(revokeAccount.value.id, forget.value))
    revokeAccount.value = null
    appStore.showSuccess(t('siwc.revoked'))
  } catch (err) {
    const message = extractI18nErrorMessage(err, t, 'siwc.errors', t('siwc.failed'))
    if (extractApiErrorCode(err) === 'SIWC_REVOCATION_UNCONFIRMED') {
      revokeAccount.value = null
      appStore.showWarning(message)
    } else {
      appStore.showError(message)
    }
    await load()
  } finally {
    revoking.value = false
  }
}
const refreshing = new Set<number>()
const handleRefresh = async (a: Account) => {
  if (refreshing.has(a.id)) return
  refreshing.add(a.id)
  try {
    patchAccountInList(await siwcAPI.refresh(a.id))
    enterAutoRefreshSilentWindow()
    appStore.showSuccess(t('admin.accounts.accountUpdated'))
  } catch (error) {
    appStore.showError(extractI18nErrorMessage(error, t, 'siwc.errors', t('siwc.failed')))
    await load()
  } finally {
    refreshing.delete(a.id)
  }
}
const handleRecoverState = async (a: Account) => {
  try {
    const updated = await adminAPI.accounts.recoverState(a.id)
    patchAccountInList(updated)
    enterAutoRefreshSilentWindow()
    appStore.showSuccess(t('admin.accounts.recoverStateSuccess'))
  } catch (error) {
    console.error('Failed to recover account state:', error)
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.recoverStateFailed')))
  }
}
const onRevertFallback = async (a: Account) => {
  try {
    await adminAPI.accounts.revertProxyFallback(a.id)
    appStore.showSuccess(t('admin.accounts.revertProxySuccess'))
    reload()
  } catch (error) {
    console.error('Failed to revert proxy fallback:', error)
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.revertProxyFailed')))
  }
}
const handleDelete = (a: Account) => {
  deletingAcc.value = a
  showDeleteDialog.value = true
}
const deleting = ref(false)
const confirmDelete = async () => {
  if (!deletingAcc.value || deleting.value) return
  deleting.value = true
  try {
    const id = deletingAcc.value.id
    await adminAPI.accounts.delete(id)
    removeSelectedAccounts([id])
    showDeleteDialog.value = false
    deletingAcc.value = null
    appStore.showSuccess(t('common.deleted'))
    await reload()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    deleting.value = false
  }
}
const handleToggleSchedulable = async (a: Account) => {
  if (togglingSchedulable.has(a.id)) return
  const nextSchedulable = !a.schedulable
  togglingSchedulable.add(a.id)
  try {
    const updated = await adminAPI.accounts.setSchedulable(a.id, nextSchedulable)
    patchAccountInList(updated)
    enterAutoRefreshSilentWindow()
  } catch (error) {
    console.error('Failed to toggle schedulable:', error)
    appStore.showError(
      extractI18nErrorMessage(error, t, 'siwc.errors', t('admin.accounts.failedToToggleSchedulable'))
    )
  } finally {
    togglingSchedulable.delete(a.id)
  }
}
const handleShowTempUnsched = (a: Account) => {
  tempUnschedAcc.value = a
  showTempUnsched.value = true
}
const handleTempUnschedReset = async (updated: Account) => {
  showTempUnsched.value = false
  tempUnschedAcc.value = null
  patchAccountInList(updated)
  enterAutoRefreshSilentWindow()
}
const formatExpiresAt = (value: number | null) => {
  if (!value) return '-'
  return formatDateTime(
    new Date(value * 1000),
    {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false
    },
    'sv-SE'
  )
}
const isExpired = (value: number | null) => {
  if (!value) return false
  return value * 1000 <= Date.now()
}
// 所绑定代理的有效期(逻辑同 /admin/proxies,见 utils/proxyExpiry)
const proxyExpiryBadge = (p: AccountProxy): string => proxyExpiryBadgeClass(p.expires_at, p.status)
const proxyExpiryText = (p: AccountProxy): string => {
  const { key, params } = proxyExpiryLabelKey(p.expires_at, p.status)
  return params ? t(key, params) : t(key)
}

// 表格滚动时关闭行操作菜单，并让顶部工具菜单继续贴紧触发按钮。
const handleScroll = (event: Event) => {
  if (event.target instanceof Element && event.target.closest('.action-menu-content')) return
  menu.show = false
  if (showAccountToolsDropdown.value) updateAccountToolsDropdownPosition()
}

const handleViewportResize = () => {
  if (showAccountToolsDropdown.value) updateAccountToolsDropdownPosition()
}

// 点击外部关闭顶部下拉菜单
const handleClickOutside = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  if (accountToolsDropdownRef.value && !accountToolsDropdownRef.value.contains(target)) {
    showAccountToolsDropdown.value = false
  }
  if (autoRefreshDropdownRef.value && !autoRefreshDropdownRef.value.contains(target)) {
    showAutoRefreshDropdown.value = false
  }
}

onMounted(() => {
  void load().catch((error) => appStore.showError(extractApiErrorMessage(error, t('common.error'))))
  void loadProxies()
  void adminAPI.groups
    .getAll('openai')
    .then((result) => {
      groups.value = result
    })
    .catch((error) => appStore.showError(extractApiErrorMessage(error, t('common.error'))))
  window.addEventListener('scroll', handleScroll, true)
  window.addEventListener('resize', handleViewportResize)
  document.addEventListener('click', handleClickOutside)

  if (autoRefreshEnabled.value) {
    autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
    resumeAutoRefresh()
  } else {
    pauseAutoRefresh()
  }
})

onUnmounted(() => {
  resetAutoRefreshCache()
  selectionRequestVersion.value++
  window.removeEventListener('scroll', handleScroll, true)
  window.removeEventListener('resize', handleViewportResize)
  document.removeEventListener('click', handleClickOutside)
})
</script>

<style scoped>
@media (min-width: 768px) {
  .account-pool :deep(.table-wrapper) {
    --select-col-width: 44px;
  }
}
@media (min-width: 1280px) {
  .account-pool :deep(.table-wrapper .account-name:lang(zh)) {
    width: 20%;
  }
}
@media (max-width: 767px) {
  .account-pool :deep(:has(> [data-field="name"])) {
    position: relative;
  }
  .account-pool :deep([data-field="select"]) {
    @apply absolute right-0 top-2;
  }
  .account-pool :deep([data-field]:not([data-field="select"], [data-field="name"])) {
    @apply min-h-6 !items-center;
  }
  .account-pool :deep([data-field="name"]) {
    @apply !mt-0 min-h-11 !items-center pr-8;
  }
  .account-pool .fingerprint-action {
    @apply h-[38px] gap-2 rounded-[10px] border border-gray-200 bg-white px-3 text-gray-700 shadow-sm hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-dark-700;
  }
  .account-pool :deep([data-field="name"] > span:first-child) {
    @apply sr-only;
  }
}
.account-pool :deep(.table-wrapper tr[data-row-id] > td) {
  @apply h-[70px] border-gray-100 px-3.5 py-2 text-[13px] text-gray-700 dark:border-dark-700 dark:text-gray-200;
}
.account-pool :deep(.table-wrapper .account-selection) {
  @apply w-[44px] px-0 pl-4 text-left;
}
.account-pool :deep(input[type='checkbox']) {
  @apply h-4 w-4 cursor-pointer appearance-none rounded border border-gray-200 bg-white align-middle text-primary-500 checked:border-primary-500 checked:bg-primary-500 focus-visible:ring-2 focus-visible:ring-primary-500 focus-visible:ring-offset-1 dark:border-dark-500 dark:bg-dark-700 dark:checked:bg-primary-500;
}
.account-pool :deep(input[type='checkbox']:checked) {
  background-image: url("data:image/svg+xml,%3Csvg viewBox='0 0 16 16' xmlns='http://www.w3.org/2000/svg'%3E%3Cpath d='M3 8l3 3 7-7' stroke='white' fill='none' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E");
}
.account-pool :deep(.table-wrapper .account-actions) {
  @apply w-[144px] min-w-[144px] text-left xl:w-[206px] xl:min-w-[206px];
}
.account-pool :deep(.table-wrapper .account-actions > div) {
  @apply min-w-max justify-start;
}
@media (min-width: 768px) and (max-width: 1279px) {
  .account-pool :deep(.table-wrapper tr[data-row-id] > td:not(.account-selection)),
  .account-pool :deep(.table-wrapper th:not(.account-selection)) {
    @apply px-1.5;
  }
}
.row-action {
  @apply inline-flex h-[38px] w-[38px] items-center justify-center rounded-lg text-gray-500 md:h-8 md:w-8 transition-colors hover:bg-gray-50 hover:text-primary-600 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-primary-300;
}

.account-tools-menu-item {
  @apply flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700;
}

.account-tools-menu-icon {
  @apply inline-flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-md;
}
</style>
