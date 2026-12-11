package vsh

import (
	"bytes"
	"sync"
)

type captureBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int64
	truncated bool
	stripANSI bool
	stripper  ansiStripper
}

func newCaptureBuffer(limit int64, stripANSI bool) *captureBuffer {
	return &captureBuffer{limit: limit, stripANSI: stripANSI}
}

// write stores p (with CSI and OSC escape sequences removed when enabled) and
// returns the bytes that were stored, so a passthrough writer can forward
// exactly the captured content. The returned slice is not truncated by the
// capture limit.
func (b *captureBuffer) write(p []byte) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.stripANSI {
		p = b.stripper.strip(p)
	}
	return p, b.store(p)
}

// finish ends the stream for the ANSI stripper and returns the bytes it held
// back, so a passthrough writer can forward them.
func (b *captureBuffer) finish() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.stripANSI {
		return nil
	}
	pending := b.stripper.finish()
	if len(pending) == 0 {
		return nil
	}
	_ = b.store(pending)
	return pending
}

func (b *captureBuffer) store(p []byte) error {
	if b.limit <= 0 {
		_, err := b.buf.Write(p)
		return err
	}

	remaining := int(b.limit) - b.buf.Len()
	if remaining <= 0 {
		b.truncated = true
		return nil
	}

	if len(p) <= remaining {
		_, err := b.buf.Write(p)
		return err
	}

	b.truncated = true
	_, _ = b.buf.Write(p[:remaining])
	return nil
}

func (b *captureBuffer) Write(p []byte) (int, error) {
	if _, err := b.write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (b *captureBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *captureBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}
