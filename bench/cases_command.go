package bench

import (
	"context"
	"fmt"
	"testing"

	"github.com/veypi/vsh"
)

func benchmarkCommandFind(b *testing.B, backend string) {
	factory, payloadBytes := findTreeFixtureBackend(backend)
	runtime, err := runtimeWithCloneFixture(backend, factory.files)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "find /bench/tree -name '*.txt' -type f | grep -c '^'\n", "1000\n", payloadBytes)
}

func benchmarkCommandSortUniq(b *testing.B, backend string) {
	factory, payloadBytes := sortUniqFixtureBackend(backend)
	runtime, err := runtimeWithCloneFixture(backend, factory.files)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "sort /bench/sort/input.txt | uniq | grep -c '^'\n", "5000\n", payloadBytes)
}

func benchmarkCommandGrepRecursive(b *testing.B, backend string) {
	files, contentBytes, _ := grepSearchFixture()
	runtime, err := runtimeWithCloneFixture(backend, files)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "grep -rl needle /bench/search | grep -c '^'\n", "40\n", contentBytes)
}

func benchmarkCommandRG(b *testing.B, mode string, threads int) {
	files, contentBytes, pathBytes := grepSearchFixture()
	runtime, err := runtimeWithCloneFixture("memory", files)
	must(b, err, "create runtime")
	var script, want string
	var payload int64
	if mode == "files" {
		script = fmt.Sprintf("rg --threads %d --files /bench/search | wc -l\n", threads)
		want = "200\n"
		payload = pathBytes
	} else {
		script = fmt.Sprintf("rg --threads %d -l needle /bench/search | wc -l\n", threads)
		want = "40\n"
		payload = contentBytes
	}
	benchmarkWarmSessionScript(b, runtime, script, want, payload)
}

func benchmarkCommandTarRoundTrip(b *testing.B, backend string) {
	files, totalBytes := archiveFixture()
	runtime, err := runtimeWithCloneFixture(backend, files)
	must(b, err, "create runtime")
	script := "tar -czf /tmp/archive.tar.gz /workspace/archive\n" +
		"mkdir -p /tmp/out\n" +
		"tar -xzf /tmp/archive.tar.gz -C /tmp/out\n" +
		"find /tmp/out/workspace/archive -type f | grep -c '^'\n"
	benchmarkFreshSessionScript(b, runtime, script, "200\n", totalBytes)
}

type workflowStep struct {
	script string
	want   string
}

func benchmarkWorkflowCodebase(b *testing.B, backend string) {
	files, totalBytes := codebaseExplorationFixture()
	runtime, err := runtimeWithCloneFixture(backend, files)
	must(b, err, "create runtime")
	benchmarkWorkflow(b, runtime, totalBytes, []workflowStep{
		{script: "find src -type f > inventory.txt\ngrep -r \"TODO\" src > todos.txt\n", want: ""},
		{script: "grep -c \"\\\\.go\" inventory.txt\ngrep -c \"TODO\" todos.txt\n", want: "300\n30\n"},
	})
}

func benchmarkWorkflowRefactor(b *testing.B, backend string) {
	files, totalBytes := refactorPreparationFixture()
	runtime, err := runtimeWithCloneFixture(backend, files)
	must(b, err, "create runtime")
	benchmarkWorkflow(b, runtime, totalBytes, []workflowStep{
		{script: "cp -r src snapshot\nmv docs notes\nfind snapshot -name '*.txt' -type f > snapshot.files\ngrep -r \"TODO\" notes > notes.todo\n", want: ""},
		{script: "grep -c '^' snapshot.files\ngrep -c 'TODO' notes.todo\n", want: "400\n40\n"},
	})
}

func benchmarkWorkflow(b *testing.B, runtime *vsh.Runtime, totalBytes int64, steps []workflowStep) {
	ctx := context.Background()
	requests := make([]*vsh.ExecutionRequest, len(steps))
	for i := range steps {
		requests[i] = &vsh.ExecutionRequest{WorkDir: "/home/agent/project", Script: steps[i].script}
	}
	validate := func() {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create workflow session")
		for i, step := range steps {
			must(b, validateExecutionCall(session.Exec, ctx, requests[i], step.want), "validate workflow step %d", i)
		}
	}
	validate()
	b.SetBytes(totalBytes)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		session, err := runtime.NewSession(ctx)
		must(b, err, "create workflow session")
		for i, step := range steps {
			result, err := session.Exec(ctx, requests[i])
			requireExecutionSample(b, result, err, len(step.want))
		}
	}
	b.StopTimer()
	validate()
	markValidated(b)
}
