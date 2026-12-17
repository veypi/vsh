package bench

import (
	"context"
	goruntime "runtime"
	"testing"

	"github.com/veypi/vsh"
)

func requireParallelExecutionSample(b *testing.B, result *vsh.ExecutionResult, err error, stdoutLength int) {
	must(b, err, "parallel execute")
	require(b, result != nil, "nil parallel execution result")
	require(b, result.ExitCode == 0, "parallel exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	require(b, result.Stderr == "", "parallel stderr = %q, want empty", result.Stderr)
	require(b, len(result.Stdout) == stdoutLength, "parallel stdout length = %d, want %d", len(result.Stdout), stdoutLength)
	require(b, !result.StdoutTruncated && !result.StderrTruncated, "unexpected truncated parallel output")
}

func benchmarkParallelRuntimeRun(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	ctx := context.Background()
	request := &vsh.ExecutionRequest{Script: "echo hi\n"}
	const want = "hi\n"
	must(b, validateExecutionCall(runtime.Run, ctx, request, want), "validate parallel runtime run")
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			result, err := runtime.Run(ctx, request)
			requireParallelExecutionSample(b, result, err, len(want))
		}
	})
	b.StopTimer()
	must(b, validateExecutionCall(runtime.Run, ctx, request, want), "validate parallel runtime run")
	markValidated(b)
}

func benchmarkParallelIndependentSessions(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	ctx := context.Background()
	pool := make(chan *vsh.Session, goruntime.GOMAXPROCS(0))
	for range cap(pool) {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create independent session")
		pool <- session
	}
	request := &vsh.ExecutionRequest{Script: "echo hi\n"}
	const want = "hi\n"
	validate := func() {
		session := <-pool
		defer func() { pool <- session }()
		must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate independent sessions")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		session := <-pool
		defer func() { pool <- session }()
		for pb.Next() {
			result, err := session.Exec(ctx, request)
			requireParallelExecutionSample(b, result, err, len(want))
		}
	})
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkParallelSharedSession(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	session, err := runtime.NewSession(context.Background())
	must(b, err, "create shared session")
	ctx := context.Background()
	request := &vsh.ExecutionRequest{Script: "echo hi\n"}
	const want = "hi\n"
	must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate shared session")
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			result, err := session.Exec(ctx, request)
			requireParallelExecutionSample(b, result, err, len(want))
		}
	})
	b.StopTimer()
	must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate shared session")
	markValidated(b)
}
