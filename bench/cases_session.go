package bench

import (
	"context"
	"strings"
	"testing"

	"github.com/veypi/vsh"
)

func benchmarkSessionCreate(b *testing.B, backend string) {
	runtime, err := runtimeWithCloneFixture(backend, nil)
	must(b, err, "create runtime")
	ctx := context.Background()
	validate := func() {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create session")
		info, err := session.FileSystem().Stat(ctx, "/home/agent")
		must(b, err, "stat session home")
		require(b, info.IsDir(), "session home is not a directory")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create session")
		require(b, session != nil && session.FileSystem() != nil, "invalid new session")
		sessionSink = session
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkRuntimeRun(b *testing.B, backend string) {
	runtime, err := runtimeWithCloneFixture(backend, nil)
	must(b, err, "create runtime")
	ctx := context.Background()
	request := &vsh.ExecutionRequest{Script: "echo hi\npwd\n"}
	const want = "hi\n/home/agent\n"
	must(b, validateExecutionCall(runtime.Run, ctx, request, want), "validate runtime run")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		result, err := runtime.Run(ctx, request)
		requireExecutionSample(b, result, err, len(want))
	}
	b.StopTimer()
	must(b, validateExecutionCall(runtime.Run, ctx, request, want), "validate runtime run")
	markValidated(b)
}

func benchmarkSessionExecWarm(b *testing.B, backend string) {
	runtime, err := runtimeWithCloneFixture(backend, nil)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "echo hi\npwd\n", "hi\n/home/agent\n", 0)
}

func benchmarkWarmSessionScript(b *testing.B, runtime *vsh.Runtime, script, want string, payloadBytes int64) {
	benchmarkWarmSessionExecution(b, runtime, &vsh.ExecutionRequest{Script: script}, want, payloadBytes)
}

func benchmarkWarmSessionExecution(b *testing.B, runtime *vsh.Runtime, request *vsh.ExecutionRequest, want string, payloadBytes int64) {
	session, err := runtime.NewSession(context.Background())
	must(b, err, "create session")
	ctx := context.Background()
	must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate session exec")
	if payloadBytes > 0 {
		b.SetBytes(payloadBytes)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		result, err := session.Exec(ctx, request)
		requireExecutionSample(b, result, err, len(want))
	}
	b.StopTimer()
	must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate session exec")
	markValidated(b)
}

func benchmarkFreshSessionScript(b *testing.B, runtime *vsh.Runtime, script, want string, payloadBytes int64) {
	ctx := context.Background()
	request := &vsh.ExecutionRequest{Script: script}
	validate := func() {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create session")
		must(b, validateExecutionCall(session.Exec, ctx, request, want), "validate fresh session exec")
	}
	validate()
	if payloadBytes > 0 {
		b.SetBytes(payloadBytes)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create session")
		result, err := session.Exec(ctx, request)
		requireExecutionSample(b, result, err, len(want))
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkSessionEmptyTrue(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "true\n", "", 0)
}

func benchmarkSessionSubshellSnapshot(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	script := "(export BENCH_SNAPSHOT=changed; cd /tmp; pwd); pwd; printf '%s\\n' \"${BENCH_SNAPSHOT:-unset}\"\n"
	benchmarkWarmSessionScript(b, runtime, script, "/tmp\n/home/agent\nunset\n", 0)
}

func benchmarkSessionPipeSmall(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "printf 'abc' | cat | wc -c\n", "3\n", 3)
}

func benchmarkSessionPipe64MiB(b *testing.B) {
	const size = 64 << 20
	files := []fixtureFile{{name: "/bench/pipe/input.bin", content: strings.Repeat("x", size)}}
	runtime, err := vsh.New(
		vsh.WithFileSystem(vsh.CustomFileSystem(newOrderedFactory("memory", files), "/home/agent")),
		vsh.WithLimits(vsh.Limits{MaxFileBytes: 2 * size}),
	)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "cat /bench/pipe/input.bin | wc -c\n", "67108864\n", size)
}
