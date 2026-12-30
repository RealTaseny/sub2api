package remotebrowserd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type LauncherConfig struct {
	Chromium string
	Xvfb     string
	Headless bool
}

type launcher struct {
	config  LauncherConfig
	version string
	root    string
	unlock  func() error
}

type launchedBrowser struct {
	endpoint string
	profile  string
	chrome   *managedProcess
	display  *managedProcess
}

func newLauncher(ctx context.Context, config LauncherConfig) (*launcher, error) {
	if config.Headless && runtime.GOOS == "linux" {
		return nil, errors.New("headless Chromium is unavailable on Linux")
	}
	var err error
	if config.Chromium == "" {
		config.Chromium, err = findExecutable("chromium", "chromium-browser", "google-chrome")
	} else {
		config.Chromium, err = exec.LookPath(config.Chromium)
	}
	if err != nil {
		return nil, errors.New("Chromium executable is unavailable")
	}
	if runtime.GOOS == "linux" {
		if config.Xvfb == "" {
			config.Xvfb = "Xvfb"
		}
		config.Xvfb, err = exec.LookPath(config.Xvfb)
		if err != nil {
			return nil, errors.New("Xvfb executable is unavailable")
		}
	}
	root, unlock, err := prepareProfileRoot()
	if err != nil {
		return nil, err
	}
	// Chrome on Windows launches a new browser instead of printing --version.
	if runtime.GOOS == "windows" {
		return &launcher{config: config, version: "Chromium", root: root, unlock: unlock}, nil
	}
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(versionCtx, config.Chromium, "--version")
	probe.Env = browserEnvironment("", root)
	version, err := probe.Output()
	if err != nil {
		_ = unlock()
		return nil, errors.New("Chromium version probe failed")
	}
	return &launcher{config: config, version: strings.TrimSpace(string(version)), root: root, unlock: unlock}, nil
}

func findExecutable(names ...string) (string, error) {
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", exec.ErrNotFound
}

func (l *launcher) launch(ctx context.Context, proxyURL, locale string, width, height int) (_ *launchedBrowser, err error) {
	profile, err := os.MkdirTemp(l.root, "sub2api-rb-*")
	if err != nil {
		return nil, errors.New("unable to create Chromium profile")
	}
	browser := &launchedBrowser{profile: profile}
	defer func() {
		if err != nil {
			browser.close()
		}
	}()

	var display string
	if runtime.GOOS == "linux" {
		display, browser.display, err = l.startDisplay(ctx, profile)
		if err != nil {
			return nil, err
		}
	}

	cmd := exec.Command(l.config.Chromium, chromiumArgs(profile, proxyURL, locale, width, height, l.config)...)
	// Keep the Sidecar secret and any server-side proxy settings out of Chromium.
	cmd.Env = browserEnvironment(display, profile)
	browser.chrome, err = startProcess(cmd)
	if err != nil {
		return nil, errors.New("unable to start Chromium")
	}
	browser.endpoint, err = waitDevTools(ctx, profile, browser.chrome)
	if err != nil {
		return nil, err
	}
	return browser, nil
}

// Xauthority entries are a family followed by four length-prefixed fields in
// network byte order. FamilyWild and an empty display number let Xvfb reserve
// its display with -displayfd. Only the two processes receive this private file.
func writeXAuthority(path string) error {
	cookie := make([]byte, 16)
	_, _ = rand.Read(cookie)
	record := binary.BigEndian.AppendUint16(nil, 0xffff)
	for _, field := range [][]byte{nil, nil, []byte("MIT-MAGIC-COOKIE-1"), cookie} {
		record = binary.BigEndian.AppendUint16(record, uint16(len(field)))
		record = append(record, field...)
	}
	return os.WriteFile(path, record, 0600)
}

func (l *launcher) startDisplay(ctx context.Context, profile string) (string, *managedProcess, error) {
	authority := filepath.Join(profile, ".Xauthority")
	if err := writeXAuthority(authority); err != nil {
		return "", nil, errors.New("unable to initialize X11 authorization")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return "", nil, errors.New("unable to initialize Xvfb display pipe")
	}
	defer func() { _ = reader.Close() }()

	// Xvfb atomically reserves an available number and reports it after the display is ready.
	// Allocate the largest supported screen so that resizing the viewport never exceeds it.
	cmd := exec.Command(l.config.Xvfb, "-displayfd", "3", "-screen", "0", "1600x1000x24", "-nolisten", "tcp", "-auth", authority)
	cmd.ExtraFiles = []*os.File{writer}
	cmd.Env = browserEnvironment("", "")
	process, startErr := startProcess(cmd)
	_ = writer.Close()
	if startErr != nil {
		return "", nil, errors.New("unable to start Xvfb")
	}

	ready := make(chan string, 1)
	go func() {
		line, err := bufio.NewReaderSize(reader, 64).ReadSlice('\n')
		ready <- parseDisplay(line, err)
	}()

	select {
	case display := <-ready:
		if display != "" {
			return display, process, nil
		}
	case <-ctx.Done():
	case <-process.done:
	}
	process.stop()
	return "", nil, errors.New("Xvfb display did not become ready")
}

func parseDisplay(line []byte, err error) string {
	number, parseErr := strconv.ParseUint(strings.TrimSpace(string(line)), 10, 16)
	if err != nil || parseErr != nil {
		return ""
	}
	return fmt.Sprintf(":%d", number)
}

func chromiumArgs(profile, proxyURL, locale string, width, height int, config LauncherConfig) []string {
	args := []string{
		"--user-data-dir=" + profile,
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=0",
		"--proxy-server=" + proxyURL,
		"--proxy-bypass-list=<-loopback>",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic",
		"--disable-features=AsyncDns,DnsOverHttps,UseDnsHttpsSvcbAlpn,MediaRouter",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--window-position=0,0",
		"--start-maximized",
		"--lang=" + locale,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-breakpad",
		"--disable-crash-reporter",
		"--disable-dev-shm-usage",
		"--disable-blink-features=AutomationControlled",
		"--password-store=basic",
	}
	if config.Headless {
		args = append(args, "--headless")
	}
	return append(args, "about:blank")
}

func browserEnvironment(display, profile string) []string {
	env := make([]string, 0, 9)
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR", "TEMP", "TMP", "SystemRoot", "WINDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	if display != "" {
		env = append(env, "DISPLAY="+display, "XAUTHORITY="+filepath.Join(profile, ".Xauthority"))
	}
	if profile != "" {
		env = append(env, "HOME="+profile, "USERPROFILE="+profile)
	}
	return env
}

func waitDevTools(ctx context.Context, profile string, process *managedProcess) (string, error) {
	timer := time.NewTicker(30 * time.Millisecond)
	defer timer.Stop()
	portFile := filepath.Join(profile, "DevToolsActivePort")
	for {
		if data, err := os.ReadFile(portFile); err == nil {
			if endpoint := parseDevToolsEndpoint(data); endpoint != "" {
				return endpoint, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", errors.New("Chromium debugging endpoint timed out")
		case <-process.done:
			return "", errors.New("Chromium exited before its debugging endpoint became ready")
		case <-timer.C:
		}
	}
}

func parseDevToolsEndpoint(data []byte) string {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		return ""
	}
	port, err := strconv.ParseUint(strings.TrimSpace(lines[0]), 10, 16)
	if err != nil || port == 0 {
		return ""
	}
	id, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), "/devtools/browser/")
	if !ok || len(id) == 0 || strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r == '-')
	}) {
		return ""
	}
	return "ws://" + net.JoinHostPort("127.0.0.1", strconv.FormatUint(port, 10)) + "/devtools/browser/" + id
}

func (b *launchedBrowser) close() {
	if b.chrome != nil {
		b.chrome.stop()
	}
	if b.display != nil {
		b.display.stop()
	}
	// A descendant may still be closing its last file handle after the
	// process group exits. Retry briefly before relying on startup cleanup.
	for attempt := range 4 {
		if os.RemoveAll(b.profile) == nil {
			return
		}
		if attempt < 3 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	log.Print("could not remove a temporary Chromium profile")
}
