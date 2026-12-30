package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/redis/go-redis/v9"
)

const browserPrefix = "openai:remote_browser:"
const browserSlots = browserPrefix + "slots"

func browserKey(id string) string     { return browserPrefix + "session:" + id }
func browserOwnerKey(id int64) string { return browserPrefix + "admin:" + strconv.FormatInt(id, 10) }

// Reserve the administrator and a global slot in one operation across API
// replicas. A worker crash cannot leave reservations past their hard deadline.
var reserveBrowser = redis.NewScript(`
redis.call("ZREMRANGEBYSCORE", KEYS[3], "-inf", ARGV[1])
if redis.call("EXISTS", KEYS[2]) == 1 or redis.call("ZCARD", KEYS[3]) >= tonumber(ARGV[2]) then return 0 end
redis.call("SET", KEYS[1], ARGV[3], "PX", ARGV[4])
redis.call("SET", KEYS[2], ARGV[5], "PX", ARGV[4])
redis.call("ZADD", KEYS[3], ARGV[6], ARGV[5])
redis.call("EXPIRE", KEYS[3], 901)
return 1`)

var changeBrowser = redis.NewScript(`
if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2], "KEEPTTL")
return 1`)

var releaseBrowser = redis.NewScript(`
if ARGV[2] ~= "" and redis.call("GET", KEYS[1]) ~= ARGV[2] then return 0 end
redis.call("DEL", KEYS[1])
if redis.call("GET", KEYS[2]) == ARGV[1] then redis.call("DEL", KEYS[2]) end
redis.call("ZREM", KEYS[3], ARGV[1])
return 1`)

func (r RemoteBrowserSessionRecord) keys() []string {
	return []string{browserKey(r.ID), browserOwnerKey(r.AdminUserID), browserSlots}
}

func (r RemoteBrowserSessionRecord) encoded() string {
	raw, _ := json.Marshal(r)
	return string(raw)
}

func (s *RemoteBrowserService) reserve(ctx context.Context, r *RemoteBrowserSessionRecord) error {
	for attempt := 0; attempt < 2; attempt++ {
		now := time.Now()
		ttl := time.Unix(r.ExpiresAt, 0).Sub(now).Milliseconds()
		if ttl <= 0 {
			return errBrowserSession
		}
		ok, err := reserveBrowser.Run(ctx, s.redis, r.keys(), now.Unix(), s.cfg.MaxSessions, r.encoded(), ttl, r.ID, r.ExpiresAt).Int()
		if err != nil {
			return errBrowserUnavailable
		}
		if ok == 1 {
			return nil
		}
		if attempt == 0 {
			s.reapMissing(ctx)
		}
	}
	return errBrowserBusy
}

// The worker can expire idle sessions without an open WS. Only reclaim a slot
// on an authenticated 404, never on a timeout or during startup.
func (s *RemoteBrowserService) reapMissing(ctx context.Context) {
	ids, err := s.redis.ZRange(ctx, browserSlots, 0, int64(s.cfg.MaxSessions-1)).Result()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			r, err := s.read(ctx, id)
			if err == nil && r.State != "starting" && errors.Is(s.call(ctx, http.MethodGet, rb.SessionsPath+"/"+id, nil, nil), errBrowserSession) {
				_ = s.release(ctx, *r, true)
			}
		})
	}
	wg.Wait()
}

func (s *RemoteBrowserService) read(ctx context.Context, id string) (*RemoteBrowserSessionRecord, error) {
	if !s.cfg.Enabled {
		return nil, errBrowserUnavailable
	}
	if len(id) != 43 {
		return nil, errBrowserSession
	}
	raw, err := s.redis.Get(ctx, browserKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, errBrowserSession
	}
	if err != nil {
		return nil, errBrowserUnavailable
	}
	var r RemoteBrowserSessionRecord
	if json.Unmarshal(raw, &r) != nil || r.ID != id || r.ExpiresAt <= time.Now().Unix() {
		return nil, errBrowserSession
	}
	return &r, nil
}

func (s *RemoteBrowserService) owned(ctx context.Context, adminID int64, id string) (*RemoteBrowserSessionRecord, error) {
	r, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	if adminID <= 0 || r.AdminUserID != adminID {
		return nil, errBrowserSession
	}
	return r, nil
}

func (s *RemoteBrowserService) replace(ctx context.Context, prev, next RemoteBrowserSessionRecord) error {
	ok, err := changeBrowser.Run(ctx, s.redis, []string{browserKey(prev.ID)}, prev.encoded(), next.encoded()).Int()
	if err != nil {
		return errBrowserUnavailable
	}
	if ok != 1 {
		return errBrowserTransition
	}
	return nil
}

func (s *RemoteBrowserService) release(ctx context.Context, r RemoteBrowserSessionRecord, conditional bool) error {
	expected := ""
	if conditional {
		expected = r.encoded()
	}
	ok, err := releaseBrowser.Run(ctx, s.redis, r.keys(), r.ID, expected).Int()
	if err != nil {
		return errBrowserUnavailable
	}
	if ok != 1 {
		return errBrowserTransition
	}
	s.mu.Lock()
	if timer := s.timers[r.ID]; timer != nil {
		timer.Stop()
		delete(s.timers, r.ID)
	}
	s.mu.Unlock()
	return nil
}

func (s *RemoteBrowserService) schedule(r RemoteBrowserSessionRecord, deadline int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false
	}
	if previous := s.timers[r.ID]; previous != nil {
		previous.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Until(time.Unix(deadline, 0)), func() {
		s.mu.Lock()
		if s.timers[r.ID] != timer {
			s.mu.Unlock()
			return
		}
		delete(s.timers, r.ID)
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if deadline < r.ExpiresAt {
			// An attach on another API node supersedes the old grace timer.
			current, err := s.read(ctx, r.ID)
			if err != nil || current.State != r.State || current.OAuthSessionID != r.OAuthSessionID {
				return
			}
			if s.release(ctx, *current, true) != nil {
				return
			}
		} else {
			_ = s.release(ctx, r, false)
		}
		_ = s.call(ctx, http.MethodDelete, rb.SessionsPath+"/"+r.ID, nil, nil)
	})
	s.timers[r.ID] = timer
	return true
}

func (s *RemoteBrowserService) discard(r RemoteBrowserSessionRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = s.release(ctx, r, false)
	_ = s.call(ctx, http.MethodDelete, rb.SessionsPath+"/"+r.ID, nil, nil)
}

// WorkerSessionEnded releases the reservation immediately on an authenticated
// worker shutdown signal. Unexpected socket loss alone never ends the session.
func (s *RemoteBrowserService) WorkerSessionEnded(ctx context.Context, adminID int64, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if r, err := s.owned(ctx, adminID, id); err == nil {
		_ = s.release(ctx, *r, false)
	}
}

func (s *RemoteBrowserService) CloseSession(ctx context.Context, adminID int64, id string) error {
	rec, err := s.owned(ctx, adminID, id)
	if err != nil {
		return err
	}
	// A page closing its WebSocket must not interrupt cleanup.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	if err = s.release(ctx, *rec, false); err != nil {
		return err
	}
	s.recordAudit(*rec, "close")
	return s.call(ctx, http.MethodDelete, rb.SessionsPath+"/"+id, nil, nil)
}

func (s *RemoteBrowserService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	timers := s.timers
	s.timers = make(map[string]*time.Timer)
	s.mu.Unlock()
	var wg sync.WaitGroup
	errs := make(chan error, len(timers))
	for id, timer := range timers {
		timer.Stop()
		wg.Go(func() {
			if rec, err := s.read(ctx, id); err == nil {
				_ = s.release(ctx, *rec, false)
			}
			if err := s.call(ctx, http.MethodDelete, rb.SessionsPath+"/"+id, nil, nil); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	s.client.CloseIdleConnections()
	close(errs)
	return <-errs
}
