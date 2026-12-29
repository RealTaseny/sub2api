package service

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

// cachedBackendMode Backend Mode cache (in-process, 60s TTL)
type cachedBackendMode struct {
	value     bool
	expiresAt int64 // unix nano
}

var backendModeCache atomic.Value // *cachedBackendMode
var backendModeSF singleflight.Group

const backendModeCacheTTL = 60 * time.Second
const backendModeErrorTTL = 5 * time.Second
const backendModeDBTimeout = 5 * time.Second

func (s *SettingService) IsBackendModeEnabled(ctx context.Context) bool {
	if cached, ok := backendModeCache.Load().(*cachedBackendMode); ok && cached != nil {
		if time.Now().UnixNano() < cached.expiresAt {
			return cached.value
		}
	}
	result, _, _ := backendModeSF.Do("backend_mode", func() (any, error) {
		if cached, ok := backendModeCache.Load().(*cachedBackendMode); ok && cached != nil {
			if time.Now().UnixNano() < cached.expiresAt {
				return cached.value, nil
			}
		}
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backendModeDBTimeout)
		defer cancel()
		value, err := s.settingRepo.GetValue(dbCtx, SettingKeyBackendModeEnabled)
		if err != nil {
			if errors.Is(err, ErrSettingNotFound) {
				// Setting not yet created (fresh install) - default to disabled with full TTL
				backendModeCache.Store(&cachedBackendMode{
					value:     false,
					expiresAt: time.Now().Add(backendModeCacheTTL).UnixNano(),
				})
				return false, nil
			}
			slog.Warn("failed to get backend_mode_enabled setting", "error", err)
			backendModeCache.Store(&cachedBackendMode{
				value:     false,
				expiresAt: time.Now().Add(backendModeErrorTTL).UnixNano(),
			})
			return false, nil
		}
		enabled := value == "true"
		backendModeCache.Store(&cachedBackendMode{
			value:     enabled,
			expiresAt: time.Now().Add(backendModeCacheTTL).UnixNano(),
		})
		return enabled, nil
	})
	if val, ok := result.(bool); ok {
		return val
	}
	return false
}

// cachedCyberSessionBlockRuntime cyber 会话屏蔽开关、TTL 与用户白名单缓存（60s TTL）。
// GetCyberSessionBlockRuntime 在网关请求热路径上被调用，避免每次访问 DB。
type cachedCyberSessionBlockRuntime struct {
	allowlistedUsers map[int64]struct{}
	enabled          bool
	ttl              time.Duration
	expiresAt        int64 // unix nano
}

const cyberSessionBlockRuntimeCacheTTL = 60 * time.Second
const cyberSessionBlockRuntimeErrorTTL = 5 * time.Second
const cyberSessionBlockRuntimeDBTimeout = 5 * time.Second

// GetCyberSessionBlockRuntime 返回 (开关, TTL)，进程内缓存 ~60s，
// 供网关热路径读取时避免 DB 往返。
// 屏蔽设置与用户白名单在单次 singleflight 中一起读取。
// 默认值：开关 false，TTL 1h（与粘性会话对齐）。
func (s *SettingService) GetCyberSessionBlockRuntime(ctx context.Context) (bool, time.Duration) {
	if cached, ok := s.cyberSessionBlockRuntimeCache.Load().(*cachedCyberSessionBlockRuntime); ok && cached != nil {
		if time.Now().UnixNano() < cached.expiresAt {
			return cached.enabled, cached.ttl
		}
	}
	result, _, _ := s.cyberSessionBlockRuntimeSF.Do("cyber_session_block_runtime", func() (any, error) {
		s.cyberSessionBlockRuntimeMu.Lock()
		defer s.cyberSessionBlockRuntimeMu.Unlock()
		if cached, ok := s.cyberSessionBlockRuntimeCache.Load().(*cachedCyberSessionBlockRuntime); ok && cached != nil {
			if time.Now().UnixNano() < cached.expiresAt {
				return cached, nil
			}
		}
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cyberSessionBlockRuntimeDBTimeout)
		defer cancel()

		enabledVal, enabledErr := s.settingRepo.GetValue(dbCtx, SettingKeyCyberSessionBlockEnabled)
		ttlVal, ttlErr := s.settingRepo.GetValue(dbCtx, SettingKeyCyberSessionBlockTTLSeconds)

		previous, _ := s.cyberSessionBlockRuntimeCache.Load().(*cachedCyberSessionBlockRuntime)
		cacheTTL := cyberSessionBlockRuntimeCacheTTL
		if enabledErr != nil && !errors.Is(enabledErr, ErrSettingNotFound) {
			slog.Warn("failed to get cyber_session_block_enabled setting", "error", enabledErr)
			cacheTTL = cyberSessionBlockRuntimeErrorTTL
		}

		enabled := enabledErr == nil && strings.TrimSpace(enabledVal) == "true"

		ttl := time.Hour
		if ttlErr == nil {
			if n, perr := strconv.Atoi(strings.TrimSpace(ttlVal)); perr == nil && n > 0 {
				ttl = time.Duration(n) * time.Second
			}
		}

		allowlistVal, allowlistErr := s.settingRepo.GetValue(dbCtx, SettingKeyCyberPolicyUserAllowlist)
		var allowlistedUsers map[int64]struct{}
		if allowlistErr == nil {
			allowlistedUsers, allowlistErr = ParseCyberPolicyUserAllowlist(allowlistVal)
		}
		if allowlistErr != nil && !errors.Is(allowlistErr, ErrSettingNotFound) {
			slog.Warn("failed to load risk control user allowlist", "error", allowlistErr)
			cacheTTL = cyberSessionBlockRuntimeErrorTTL
			if previous != nil {
				allowlistedUsers = previous.allowlistedUsers
			}
		}
		entry := &cachedCyberSessionBlockRuntime{
			allowlistedUsers: allowlistedUsers,
			enabled:          enabled,
			ttl:              ttl,
			expiresAt:        time.Now().Add(cacheTTL).UnixNano(),
		}
		s.cyberSessionBlockRuntimeCache.Store(entry)
		return entry, nil
	})
	if entry, ok := result.(*cachedCyberSessionBlockRuntime); ok && entry != nil {
		return entry.enabled, entry.ttl
	}
	return false, time.Hour
}

const siwcAgentName = "Sub2API"

type siwcRuntimeSettings struct {
	strict        bool
	agentNameHint string
	ttftMode      string
	expiresAt     time.Time
}

func siwcAgentHint(value string) string {
	if name := strings.TrimSpace(value); name != "" {
		return name
	}
	return siwcAgentName
}

// getSIWCRuntime batches request-path settings and shares an immutable snapshot
// between readers. Settings writes publish under the same lock as cache fills.
func (s *SettingService) getSIWCRuntime(ctx context.Context) *siwcRuntimeSettings {
	if current := s.siwcRuntime.Load(); current != nil && time.Now().Before(current.expiresAt) {
		return current
	}
	s.siwcRuntimeMu.Lock()
	defer s.siwcRuntimeMu.Unlock()
	current := s.siwcRuntime.Load()
	if current != nil && time.Now().Before(current.expiresAt) {
		return current
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyOpenAISiwcStrict, SettingKeyOpenAISiwcAgentNameHint, SettingKeyOpenAITTFTMode})
	if err != nil && current != nil {
		return current
	}
	snapshot := &siwcRuntimeSettings{
		strict:        values[SettingKeyOpenAISiwcStrict] == "true",
		agentNameHint: siwcAgentHint(values[SettingKeyOpenAISiwcAgentNameHint]),
		ttftMode:      normalizeOpenAITTFTMode(values[SettingKeyOpenAITTFTMode]),
		expiresAt:     time.Now().Add(time.Minute),
	}
	if err == nil {
		s.siwcRuntime.Store(snapshot)
	}
	return snapshot
}

func (s *SettingService) GetOpenAISiwcStrict(ctx context.Context) bool {
	return s.getSIWCRuntime(ctx).strict
}

func (s *SettingService) GetOpenAISiwcAgentNameHint(ctx context.Context) string {
	return s.getSIWCRuntime(ctx).agentNameHint
}

func (s *SettingService) GetOpenAITTFTMode(ctx context.Context) string {
	return s.getSIWCRuntime(ctx).ttftMode
}
