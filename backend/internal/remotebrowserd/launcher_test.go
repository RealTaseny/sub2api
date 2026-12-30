package remotebrowserd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func TestBrowserIsolationArguments(t *testing.T) {
	t.Setenv("OPENAI_REMOTE_BROWSER_SHARED_SECRET", testSecret)
	t.Setenv("HTTPS_PROXY", "http://user:password@proxy.invalid")
	t.Setenv("NO_PROXY", "internal")
	env := strings.Join(browserEnvironment(":42", "/private/profile"), "\n")
	for _, forbidden := range []string{testSecret, "HTTPS_PROXY", "NO_PROXY", "password"} {
		require.NotContains(t, env, forbidden)
	}
	require.Contains(t, env, "DISPLAY=:42")
	require.Contains(t, env, "HOME=/private/profile")
	args := chromiumArgs("/private/profile", "http://127.0.0.1:23456", "ja-JP", 1280, 800, LauncherConfig{})
	for _, arg := range []string{
		"--user-data-dir=/private/profile", "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0",
		"--proxy-server=http://127.0.0.1:23456", "--proxy-bypass-list=<-loopback>",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--lang=ja-JP",
	} {
		require.Contains(t, args, arg)
	}
	for _, arg := range []string{"--headless", "--enable-automation", "--no-sandbox", testSecret, "user:password"} {
		require.NotContains(t, strings.Join(args, " "), arg)
	}
	require.Equal(t, "about:blank", args[len(args)-1])
}

func TestDevToolsEndpointRestrictedToLocalBrowser(t *testing.T) {
	require.Equal(t, "ws://127.0.0.1:1234/devtools/browser/abcd-1234", parseDevToolsEndpoint([]byte("1234\r\n/devtools/browser/abcd-1234\r\n")))
	for _, bad := range []string{
		"1234", "0\n/devtools/browser/f", "65536\n/devtools/browser/f",
		"1234\n/devtools/browser/../proxy", "1234\n/devtools/browser/f?query=true",
		"1234\nws://evil.example/devtools/browser/f", "1234\n/devtools/page/f",
	} {
		require.Empty(t, parseDevToolsEndpoint([]byte(bad)))
	}
}

func TestLauncherRequiresSecret(t *testing.T) {
	cfg := config.DefaultOpenAIRemoteBrowserConfig()
	for _, secret := range []string{"", "too short", strings.Repeat(" ", 40), testSecret + "\r\nbad"} {
		cfg.SharedSecret = secret
		_, err := NewSessionManager(t.Context(), cfg, LauncherConfig{})
		require.ErrorContains(t, err, "shared secret")
	}
}

func TestLauncherLinuxLifecycle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux display and profile locking")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("OPENAI_REMOTE_BROWSER_SHARED_SECRET", testSecret)
	t.Setenv("http_proxy", "http://user:pass@localhost")
	fake := func(name, script string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script), 0700))
		return path
	}
	lc := LauncherConfig{
		Xvfb: fake("Xvfb", `
test "$1" = -displayfd
test "$2" = 3
test "$8" = -auth
test -s "$9"
echo 123 >&3
exec sleep 60
`),
		Chromium: fake("chromium", `
test -z "${OPENAI_REMOTE_BROWSER_SHARED_SECRET:-}"
test -z "${http_proxy:-}"
if [ "$1" = "--version" ]; then
    echo "Mock Chromium 1"
    exit 0
fi
test "$DISPLAY" = ":123"
test "$XAUTHORITY" = "$HOME/.Xauthority"
test -s "$XAUTHORITY"
printf '9876\n/devtools/browser/ab-12\n' > "$HOME/DevToolsActivePort"
exec sleep 60
`),
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	l, err := newLauncher(ctx, lc)
	require.NoError(t, err)
	require.Equal(t, "Mock Chromium 1", l.version)
	require.NotEmpty(t, l.root)
	stale, err := os.MkdirTemp(l.root, "sub2api-rb-")
	require.NoError(t, err)
	other := filepath.Join(l.root, "keep")
	require.NoError(t, os.Mkdir(other, 0700))
	_, _, err = prepareProfileRoot()
	require.Error(t, err)
	require.DirExists(t, stale)
	require.NoError(t, l.unlock())
	l, err = newLauncher(ctx, lc)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.unlock() })
	require.NoDirExists(t, stale)
	require.DirExists(t, other)
	b, err := l.launch(ctx, "http://127.0.0.1:1111", "en-US", 1200, 800)
	require.NoError(t, err)
	t.Cleanup(b.close)
	require.Equal(t, "ws://127.0.0.1:9876/devtools/browser/ab-12", b.endpoint)
	info, err := os.Stat(b.profile)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0700), info.Mode().Perm())
	b.close()
	require.NoDirExists(t, b.profile)
	require.NotNil(t, b.chrome.cmd.ProcessState)
	require.NotNil(t, b.display.cmd.ProcessState)
}

func TestPrivateXAuthority(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Xvfb is used only on Linux")
	}
	first, second := t.TempDir(), t.TempDir()
	filename := filepath.Join(second, ".Xauthority")
	require.NoError(t, writeXAuthority(filename))
	fi, err := os.Stat(filename)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), fi.Mode().Perm())
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb unavailable")
	}
	probe, err := exec.LookPath("xdpyinfo")
	if err != nil {
		t.Skip("X11 client unavailable")
	}
	l := launcher{config: LauncherConfig{Xvfb: xvfb}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	display, process, err := l.startDisplay(ctx, first)
	require.NoError(t, err)
	defer process.stop()
	check := func(profile string) error {
		cmd := exec.CommandContext(ctx, probe)
		cmd.Env = browserEnvironment(display, profile)
		return cmd.Run()
	}
	require.NoError(t, check(first))
	require.Error(t, check(second), "another session must not read the display")
	require.Error(t, check(t.TempDir()), "unauthenticated clients must not read the display")
	require.NoError(t, check(first))
}
