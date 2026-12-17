package bench

import (
	"fmt"
	"sync"
	"testing"
)

type runRecorder struct {
	mu         sync.Mutex
	skipReason string
	failure    string
	validated  bool
	failed     bool
	skipped    bool
}

var benchmarkRecorders sync.Map // map[*testing.B]*runRecorder

func recorderFor(b *testing.B) *runRecorder {
	if b == nil {
		return nil
	}
	recorder, _ := benchmarkRecorders.Load(b)
	if recorder == nil {
		return nil
	}
	return recorder.(*runRecorder)
}

func (r *runRecorder) begin() {
	r.mu.Lock()
	r.validated = false
	r.mu.Unlock()
}

func (r *runRecorder) finish(failed, skipped bool) {
	r.mu.Lock()
	r.failed = r.failed || failed
	r.skipped = r.skipped || skipped
	r.mu.Unlock()
}

func (r *runRecorder) setFailure(message string) {
	r.mu.Lock()
	if r.failure == "" {
		r.failure = message
	}
	r.failed = true
	r.validated = false
	r.mu.Unlock()
}

func (r *runRecorder) setSkip(reason string) {
	r.mu.Lock()
	if r.skipReason == "" {
		r.skipReason = reason
	}
	r.skipped = true
	r.validated = false
	r.mu.Unlock()
}

func (r *runRecorder) setValidated(value bool) {
	r.mu.Lock()
	r.validated = value
	r.mu.Unlock()
}

func fail(b *testing.B, format string, args ...any) {
	b.Helper()
	message := fmt.Sprintf(format, args...)
	if recorder := recorderFor(b); recorder != nil {
		recorder.setFailure(message)
	}
	b.Fatal(message)
}

func require(b *testing.B, condition bool, format string, args ...any) {
	if !condition {
		b.Helper()
		fail(b, format, args...)
	}
}

func must(b *testing.B, err error, operation string, args ...any) {
	if err != nil {
		b.Helper()
		fail(b, "%s: %v", fmt.Sprintf(operation, args...), err)
	}
}

func skip(b *testing.B, reason string) {
	b.Helper()
	if recorder := recorderFor(b); recorder != nil {
		recorder.setSkip(reason)
	}
	b.Skip(reason)
}

func markValidated(b *testing.B) {
	b.Helper()
	if recorder := recorderFor(b); recorder != nil {
		recorder.setValidated(!b.Failed() && !b.Skipped())
	}
}
