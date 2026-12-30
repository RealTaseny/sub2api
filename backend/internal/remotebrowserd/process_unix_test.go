//go:build linux || darwin

package remotebrowserd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManagedProcessStopsEntireGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("sh", "-c", `
trap 'wait "$child"; exit 0' TERM
sleep 30 &
child=$!
echo "$child" > "$1"
wait "$child"
`, "process-test", pidFile)
	proc, err := startProcess(cmd)
	require.NoError(t, err)
	t.Cleanup(proc.stop)
	var child int
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		child, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil && child > 0
	}, 2*time.Second, 10*time.Millisecond)
	group, err := syscall.Getpgid(child)
	require.NoError(t, err)
	require.Equal(t, cmd.Process.Pid, group)
	proc.stop()
	require.ErrorIs(t, syscall.Kill(child, 0), syscall.ESRCH)
	require.ErrorIs(t, syscall.Kill(-group, 0), syscall.ESRCH)
}
