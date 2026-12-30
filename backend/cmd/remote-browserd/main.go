// Command remote-browserd runs the optional private OAuth browser worker.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	rb "github.com/Wei-Shaw/sub2api/internal/pkg/remotebrowser"
	"github.com/Wei-Shaw/sub2api/internal/remotebrowserd"
)

const prefix = "OPENAI_REMOTE_BROWSER_"

type options struct {
	listen string
	health bool
	cfg    config.OpenAIRemoteBrowserConfig
	launch remotebrowserd.LauncherConfig
}

func parseOptions(args []string) (options, error) {
	opt := options{cfg: config.DefaultOpenAIRemoteBrowserConfig()}
	opt.listen = env("LISTEN")
	if opt.listen == "" {
		opt.listen = "127.0.0.1:9229"
	}
	flags := flag.NewFlagSet("remote-browserd", flag.ContinueOnError)
	flags.StringVar(&opt.listen, "listen", opt.listen, "private HTTP listen address")
	// Never register an environment secret as a default: flag help prints defaults.
	flags.StringVar(&opt.cfg.SharedSecret, "secret", "", "worker shared secret (prefer "+prefix+"SHARED_SECRET)")
	flags.BoolVar(&opt.health, "healthcheck", false, "check the local worker and exit")
	if err := flags.Parse(args); err != nil {
		return opt, err
	}
	if flags.NArg() != 0 {
		return opt, errors.New("unexpected positional argument")
	}
	if opt.cfg.SharedSecret == "" {
		opt.cfg.SharedSecret = env("SHARED_SECRET")
	}
	opt.launch.Chromium = env("CHROMIUM")
	opt.launch.Xvfb = env("XVFB")
	if raw := env("HEADLESS"); raw != "" {
		val, err := strconv.ParseBool(raw)
		if err != nil {
			return opt, fmt.Errorf("invalid boolean for %sHEADLESS", prefix)
		}
		opt.launch.Headless = val
	}
	for name, dest := range map[string]*int{
		"MAX_SESSIONS":                 &opt.cfg.MaxSessions,
		"IDLE_TIMEOUT_SECONDS":         &opt.cfg.IdleTimeoutSeconds,
		"MAX_SESSION_DURATION_SECONDS": &opt.cfg.MaxSessionDurationSeconds,
		"CHAIN_GRACE_SECONDS":          &opt.cfg.ChainGraceSeconds,
		"VIEWPORT_WIDTH":               &opt.cfg.ViewportWidth,
		"VIEWPORT_HEIGHT":              &opt.cfg.ViewportHeight,
		"DIAL_TIMEOUT_SECONDS":         &opt.cfg.DialTimeoutSeconds,
	} {
		if raw := env(name); raw != "" {
			val, err := strconv.Atoi(raw)
			if err != nil {
				return opt, fmt.Errorf("invalid integer for %s%s", prefix, name)
			}
			*dest = val
		}
	}
	return opt, nil
}

func env(name string) string {
	return strings.TrimSpace(os.Getenv(prefix + name))
}

func healthcheck(ctx context.Context, opt options) error {
	host, port, err := net.SplitHostPort(opt.listen)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 || len(opt.cfg.SharedSecret) < 32 {
		return errors.New("invalid worker healthcheck settings")
	}
	// Do not send the shared secret to a proxy, a redirect, or a nonlocal
	// host, even if the daemon listens on all container interfaces.
	if host == "::" {
		host = "::1"
	} else if ip := net.ParseIP(host); !ip.IsLoopback() {
		host = "127.0.0.1"
	}
	client := http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return errors.New("invalid worker address")
	}
	req.Header.Set(rb.SecretHeader, opt.cfg.SharedSecret)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("worker not reachable")
	}
	defer func() { _ = resp.Body.Close() }()
	var status rb.HealthResponse
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&status) != nil || status.MaxSessions < 1 {
		return errors.New("worker is unhealthy")
	}
	return nil
}

func run(ctx context.Context, opt options) error {
	if opt.health {
		return healthcheck(ctx, opt)
	}
	manager, err := remotebrowserd.NewSessionManager(ctx, opt.cfg, opt.launch)
	if err != nil {
		return err
	}
	defer manager.Close()
	server := &http.Server{
		Addr: opt.listen, Handler: manager.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 75 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	finished := make(chan error, 1)
	go func() { finished <- server.ListenAndServe() }()
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		// Hijacked WS connections are outside HTTP shutdown. Abort pending
		// browser launches and tear down all session process groups concurrently.
		go manager.Close()
		return server.Shutdown(shutdown)
	}
}

func main() {
	opts, err := parseOptions(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, opts); err != nil {
		log.Fatal(err)
	}
}
