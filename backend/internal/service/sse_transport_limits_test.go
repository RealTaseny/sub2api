package service

import (
	"bufio"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestBoundedSSESplitRejectsUndelimitedEvents(t *testing.T) {
	for _, tc := range []struct {
		name    string
		gateway config.GatewayConfig
		wire    string
	}{
		{"lines", config.GatewayConfig{SSEEventMaxLines: 4}, strings.Repeat(": keepalive\n", 5)},
		{"bytes", config.GatewayConfig{SSEEventMaxBytes: 20}, strings.Repeat("data: abcd\n", 3)},
		{"incomplete_line", config.GatewayConfig{SSEEventMaxBytes: 20}, "data: " + strings.Repeat("a", 32)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scanner := bufio.NewScanner(strings.NewReader(tc.wire))
			scanner.Split(newBoundedSSESplit(&config.Config{Gateway: tc.gateway}, 1<<20, nil))
			for scanner.Scan() {
			}
			require.ErrorIs(t, scanner.Err(), errSSETransportLimit)
			require.ErrorIs(t, scanner.Err(), bufio.ErrTooLong)
		})
	}
}

func TestBoundedSSESplitResetsAtEventBoundaryAndPreservesEOF(t *testing.T) {
	cfg := &config.Config{Gateway: config.GatewayConfig{SSEEventMaxBytes: 11, SSEEventMaxLines: 1}}
	scanner := bufio.NewScanner(strings.NewReader("data: abcd\n\ndata: last"))
	scanner.Split(newBoundedSSESplit(cfg, 1<<20, nil))
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	require.NoError(t, scanner.Err())
	require.Equal(t, []string{"data: abcd", "", "data: last"}, lines)
}

func TestSIWCSSEFrameHonorsConfiguredSize(t *testing.T) {
	for _, tc := range []struct {
		limit int
		works bool
	}{{256 << 10, true}, {64 << 10, false}} {
		cfg := &config.Config{Gateway: config.GatewayConfig{MaxLineSize: tc.limit}}
		payload := "data: " + strings.Repeat("A", 128<<10) + "\r\n\r\n"
		frames := make(chan siwcFrame, 2)
		readSIWCFrames(t.Context(), strings.NewReader(payload), cfg, frames)
		got := <-frames
		if tc.works {
			require.NoError(t, got.err)
			require.Len(t, got.data, 128<<10)
		} else {
			require.Error(t, got.err)
			require.Empty(t, got.data)
		}
	}
}
