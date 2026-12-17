package bench

import (
	"context"
	"fmt"
	stdfs "io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/veypi/vsh"
	gbfs "github.com/veypi/vsh/fs"
	"github.com/veypi/vsh/shell/expand"
	"github.com/veypi/vsh/shell/syntax"
)

var (
	parsedFileSink *syntax.File
	fieldsSink     []string
	sessionSink    *vsh.Session
	resultSink     *vsh.ExecutionResult
	fileInfoSink   stdfs.FileInfo
)

func registeredCases() []Case {
	cases := []Case{
		{
			Group: "parse", Name: "script_1k", WorkloadVersion: 1,
			Workload: map[string]any{"lines": 1000, "parser_reuse": true, "setup": "source_and_reader_prebuilt"},
			Noise:    Stable, Fn: benchmarkParseScript1K,
		},
		{
			Group: "expand", Name: "fields", WorkloadVersion: 1,
			Workload: map[string]any{"word": "${BENCH_VALUE}", "want_fields": 2, "config_reuse": true, "setup": "word_pre_parsed"},
			Noise:    Stable, Fn: benchmarkExpandFields,
		},
		{
			Group: "session", Name: "create_memory", WorkloadVersion: 1,
			Workload: map[string]any{"backend": "memory", "setup": "runtime_prebuilt", "validation": "stat_home_outside_timer"},
			Noise:    Stable, Backends: []string{"memory"}, Fn: benchmarkSessionCreateMemory,
		},
		{
			Group: "session", Name: "run_memory", WorkloadVersion: 1,
			Workload: map[string]any{"backend": "memory", "script": "echo hi; pwd", "fresh_session": true},
			Noise:    Stable, Backends: []string{"memory"}, Fn: benchmarkRuntimeRunMemory,
		},
		{
			Group: "session", Name: "exec_warm_memory", WorkloadVersion: 1,
			Workload: map[string]any{"backend": "memory", "script": "echo hi; pwd", "session_reuse": true},
			Noise:    Stable, Backends: []string{"memory"}, Fn: benchmarkSessionExecWarmMemory,
		},
		{
			Group: "command", Name: "find_memory", WorkloadVersion: 1, Benchtime: "20x",
			Workload: map[string]any{"backend": "memory", "files": 1000, "payload": "tree_path_bytes", "session_reuse": true},
			Noise:    Stable, Backends: []string{"memory"}, Fn: benchmarkCommandFindMemory,
		},
		{
			Group: "command", Name: "sort_uniq_memory", WorkloadVersion: 1, Benchtime: "20x",
			Workload: map[string]any{"backend": "memory", "input_lines": 20000, "unique_lines": 5000, "payload": "input_bytes", "session_reuse": true},
			Noise:    Stable, Backends: []string{"memory"}, Fn: benchmarkCommandSortUniqMemory,
		},
	}
	for _, backend := range []string{"memory", "trie"} {
		backend := backend
		cases = append(cases, Case{
			Group: "fs", Name: "stat_deep_" + backend, WorkloadVersion: 1,
			Workload: map[string]any{"backend": backend, "depth": 24, "setup": "ordered_fixture_prebuilt"},
			Noise:    Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSStatDeep(b, backend) },
		})
	}
	cases = append(cases, additionalP0Cases()...)
	cases = append(cases, additionalP1Cases()...)
	cases = append(cases, stackCases()...)
	return cases
}

func runtimeWithFactory(factory gbfs.Factory) (*vsh.Runtime, error) {
	return vsh.New(vsh.WithFileSystem(vsh.CustomFileSystem(factory, "/home/agent")))
}

func validateExecutionResult(result *vsh.ExecutionResult, err error, wantStdout string) error {
	if err != nil {
		return err
	}
	if result == nil {
		return fmt.Errorf("nil execution result")
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
	if result.Stderr != "" {
		return fmt.Errorf("stderr = %q, want empty", result.Stderr)
	}
	if result.Stdout != wantStdout {
		return fmt.Errorf("stdout = %q, want %q", result.Stdout, wantStdout)
	}
	if result.StdoutTruncated || result.StderrTruncated {
		return fmt.Errorf("unexpected truncated output")
	}
	return nil
}

func validateExecutionCall(call func(context.Context, *vsh.ExecutionRequest) (*vsh.ExecutionResult, error), ctx context.Context, request *vsh.ExecutionRequest, want string) error {
	result, err := call(ctx, request)
	return validateExecutionResult(result, err, want)
}

func requireExecutionSample(b *testing.B, result *vsh.ExecutionResult, err error, stdoutLength int) {
	must(b, err, "execute")
	require(b, result != nil, "nil execution result")
	require(b, result.ExitCode == 0, "exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	require(b, result.Stderr == "", "stderr = %q, want empty", result.Stderr)
	require(b, len(result.Stdout) == stdoutLength, "stdout length = %d, want %d", len(result.Stdout), stdoutLength)
	require(b, !result.StdoutTruncated && !result.StderrTruncated, "unexpected truncated output")
	resultSink = result
}

func benchmarkParseScript1K(b *testing.B) {
	benchmarkParseScript(b, 1000)
}

func validateParsedScript(file *syntax.File, lines int) error {
	if file == nil {
		return fmt.Errorf("nil parsed file")
	}
	if len(file.Stmts) != lines {
		return fmt.Errorf("statement count = %d, want %d", len(file.Stmts), lines)
	}
	for i, statement := range file.Stmts {
		call, ok := statement.Cmd.(*syntax.CallExpr)
		if !ok || len(call.Args) != 2 {
			return fmt.Errorf("statement %d has unexpected shape %T", i, statement.Cmd)
		}
		want := fmt.Sprintf("benchmark-%04d", i)
		if got := call.Args[1].UnquotedText(); got != want {
			return fmt.Errorf("statement %d argument = %q, want %q", i, got, want)
		}
	}
	return nil
}

func parseSecondWord(b *testing.B, source string) *syntax.Word {
	b.Helper()
	file, err := syntax.NewParser().Parse(strings.NewReader("x "+source+"\n"), "")
	must(b, err, "parse expansion word")
	require(b, len(file.Stmts) == 1, "parsed statement count = %d, want 1", len(file.Stmts))
	call, ok := file.Stmts[0].Cmd.(*syntax.CallExpr)
	require(b, ok && len(call.Args) == 2, "parsed expansion command has unexpected shape")
	return call.Args[1]
}

func benchmarkExpandFields(b *testing.B) {
	word := parseSecondWord(b, "${BENCH_VALUE}")
	config := &expand.Config{Env: expand.ListEnviron("BENCH_VALUE=alpha beta")}
	want := []string{"alpha", "beta"}
	validate := func() {
		fields, err := expand.Fields(config, word)
		must(b, err, "expand fields")
		require(b, reflect.DeepEqual(fields, want), "fields = %#v, want %#v", fields, want)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		fields, err := expand.Fields(config, word)
		must(b, err, "expand fields")
		require(b, len(fields) == len(want), "field count = %d, want %d", len(fields), len(want))
		fieldsSink = fields
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkSessionCreateMemory(b *testing.B) {
	benchmarkSessionCreate(b, "memory")
}

func benchmarkRuntimeRunMemory(b *testing.B) {
	benchmarkRuntimeRun(b, "memory")
}

func benchmarkSessionExecWarmMemory(b *testing.B) {
	benchmarkSessionExecWarm(b, "memory")
}

func benchmarkFSStatDeep(b *testing.B, backend string) {
	factory, target, size := deepPathFixture(backend)
	cleanupFSFactory(b, factory)
	filesystem, err := factory.New(context.Background())
	must(b, err, "create filesystem")
	ctx := context.Background()
	validate := func() {
		info, err := filesystem.Stat(ctx, target)
		must(b, err, "stat deep path")
		require(b, info.Mode().IsRegular() && info.Size() == size && info.ModTime().Equal(fixtureModTime), "unexpected deep file info")
	}
	validate()
	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		info, err := filesystem.Stat(ctx, target)
		must(b, err, "stat deep path")
		require(b, info.Size() == size, "file size = %d, want %d", info.Size(), size)
		fileInfoSink = info
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkCommandFindMemory(b *testing.B) {
	benchmarkCommandFind(b, "memory")
}

func benchmarkCommandSortUniqMemory(b *testing.B) {
	benchmarkCommandSortUniq(b, "memory")
}
