.PHONY: build build-backend build-frontend test test-backend test-frontend test-frontend-critical

FRONTEND_CRITICAL_VITEST := \
	src/i18n/__tests__/localeKeyCompleteness.spec.ts \
	src/api/__tests__/client.spec.ts \
	src/api/__tests__/tokenRefresh.spec.ts \
	src/api/__tests__/keys.bulkUpdate.spec.ts \
	src/api/__tests__/siwc.spec.ts \
	src/composables/__tests__/useOpenAIOAuth.spec.ts \
	src/components/account/__tests__/BulkEditAccountModal.spec.ts \
	src/views/admin/__tests__/AccountsView.lite.spec.ts \
	src/components/keys/__tests__/UseKeyModal.spec.ts \
	src/fingerprint/scorer.spec.ts \
	src/components/admin/account/__tests__/ReAuthAccountModal.spec.ts \
	src/components/admin/account/__tests__/AccountTestModal.spec.ts \
	src/composables/__tests__/useModelWhitelist.spec.ts \
	src/constants/__tests__/platforms.spec.ts \
	src/components/account/__tests__/CreateAccountModal.spec.ts \
	src/components/account/__tests__/EditAccountModal.spec.ts \
	src/components/keys/__tests__/BulkEditKeysModal.spec.ts \
	src/components/admin/user/__tests__/UserPlatformQuotaModal.spec.ts \
	src/views/user/__tests__/KeysView.spec.ts \
	src/components/admin/monitor/__tests__/MonitorFormDialog.spec.ts \
	src/api/__tests__/channelMonitorV2.spec.ts \
	src/views/auth/__tests__/LinuxDoCallbackView.spec.ts \
	src/views/auth/__tests__/WechatCallbackView.spec.ts \
	src/views/user/__tests__/PaymentView.spec.ts \
	src/views/user/__tests__/PaymentResultView.spec.ts \
	src/views/user/__tests__/ChannelStatusView.mode.spec.ts \
	src/components/user/profile/__tests__/ProfileInfoCard.spec.ts \
	src/components/user/profile/__tests__/ProfileIdentityBindingsSection.spec.ts \
	src/views/admin/__tests__/SettingsView.spec.ts \
	src/features/channel-monitor-v2/__tests__/designSystem.structure.spec.ts \
	src/features/channel-monitor-v2/__tests__/monitorFormat.spec.ts \
	src/features/channel-monitor-v2/__tests__/monitorZoom.spec.ts \
	src/components/admin/channel/__tests__/PricingEntryCard.modelDefaultPrice.spec.ts

# 一键编译前后端
build: build-backend build-frontend

# 编译后端（复用 backend/Makefile）
build-backend:
	@$(MAKE) -C backend build

# 编译前端（需要已安装依赖）
build-frontend:
	@pnpm --dir frontend run build

# 运行测试（后端 + 前端）
test: test-backend test-frontend

test-backend:
	@$(MAKE) -C backend test

test-frontend:
	@pnpm --dir frontend run lint:check
	@pnpm --dir frontend run typecheck
	@$(MAKE) test-frontend-critical

test-frontend-critical:
	@pnpm --dir frontend exec vitest run $(FRONTEND_CRITICAL_VITEST)

.PHONY: build-remote-browser test-remote-browser test-remote-browser-login

build-remote-browser:
	@cd backend && CGO_ENABLED=0 go build -trimpath -o bin/remote-browserd ./cmd/remote-browserd

test-remote-browser:
	@cd backend && go test -race ./cmd/remote-browserd ./internal/pkg/remotebrowser/... ./internal/remotebrowserd/... ./internal/pkg/openai ./internal/service/... ./internal/handler/admin/... ./internal/config/...

# Linux, non-root. Uses local Xvfb/Chromium and mock proxies only.
test-remote-browser-login:
	@cd backend && go test -race -tags browser_integration -count=1 -v ./internal/remotebrowserd -run '^TestRemoteBrowserProxyLogin$$'
