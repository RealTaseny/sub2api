package service

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const defaultSSEEventMaxLines = 4096

var errSSETransportLimit = errors.New("upstream SSE transport limit exceeded")

type sseEventLimits struct {
	maxBytes int64
	maxLines int
	bytes    int64
	lines    int
}

func newSSEEventLimits(cfg *config.Config, maxLineSize int) *sseEventLimits {
	if maxLineSize <= 0 {
		maxLineSize = defaultMaxLineSize
	}
	limits := &sseEventLimits{maxBytes: int64(maxLineSize), maxLines: defaultSSEEventMaxLines}
	if cfg != nil {
		if cfg.Gateway.SSEEventMaxBytes > 0 {
			limits.maxBytes = cfg.Gateway.SSEEventMaxBytes
		}
		if cfg.Gateway.SSEEventMaxLines > 0 {
			limits.maxLines = cfg.Gateway.SSEEventMaxLines
		}
	}
	return limits
}

func (l *sseEventLimits) observe(line []byte, wireBytes int) error {
	if len(bytes.TrimRight(line, "\r\n")) == 0 {
		l.bytes, l.lines = 0, 0
		return nil
	}
	if int64(wireBytes) > l.maxBytes-l.bytes || l.lines >= l.maxLines {
		return l.exceeded()
	}
	l.bytes += int64(wireBytes)
	l.lines++
	return nil
}

func (l *sseEventLimits) exceeded() error {
	// Preserve the existing upstream response_too_large error paths. This is
	// an SSE framing limit, independent of JSON/protocol translation.
	return fmt.Errorf("%w: %w: SSE event exceeds %d bytes or %d lines", errSSETransportLimit, bufio.ErrTooLong, l.maxBytes, l.maxLines)
}

// newBoundedSSESplit limits complete events as well as incomplete lines. Without
// this, an upstream can bypass a single-line cap by never sending a blank line.
// next may preserve line endings or enforce the OpenAI pre-output guard.
func newBoundedSSESplit(cfg *config.Config, maxLineSize int, next bufio.SplitFunc) bufio.SplitFunc {
	if next == nil {
		next = bufio.ScanLines
	}
	limits := newSSEEventLimits(cfg, maxLineSize)
	return func(data []byte, atEOF bool) (int, []byte, error) {
		advance, token, err := next(data, atEOF)
		if err != nil {
			return advance, token, err
		}
		if token != nil {
			if err := limits.observe(token, advance); err != nil {
				return 0, nil, err
			}
		} else if int64(len(data)) > limits.maxBytes-limits.bytes {
			return 0, nil, limits.exceeded()
		}
		return advance, token, nil
	}
}
