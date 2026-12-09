package builtins_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/veypi/vsh/commands"
)

func walkTestFiles() map[string]string {
	files := map[string]string{}
	for i := 0; i < 40; i++ {
		files[fmt.Sprintf("/work/d%02d/file.txt", i)] = "needle\n"
	}
	return files
}

func walkTestConfig(policy *commands.WalkPolicy) *Config {
	return &Config{
		FileSystem: CustomFileSystem(seededFSFactory{files: walkTestFiles()}, "/"),
		WalkPolicy: policy,
	}
}

var walkTestScripts = []struct {
	name   string
	script string
	match  string
}{
	{name: "rg", script: "rg needle /work\n", match: "needle"},
	{name: "grep", script: "grep -r needle /work\n", match: "needle"},
	{name: "find", script: "find /work -name '*.txt'\n", match: "file.txt"},
	{name: "du", script: "du /work\n", match: "/work"},
	{name: "chmod", script: "chmod -R 0644 /work\n", match: ""},
}

// 走查必须响应取消：进程内命令不查 ctx，cancel / 超时 / 断连对大目录就完全
// 失效（2026-12-08 实测：整家目录 rg 在 bg kill 之后仍占满约 10 核）。
// Gate 在走查开始的那一刻取消 ctx，走查器自己必须停下。
func TestRecursiveWalkStopsWhenContextIsCanceled(t *testing.T) {
	t.Parallel()

	for _, tc := range walkTestScripts {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var cancel context.CancelFunc
			rt := newRuntime(t, walkTestConfig(&commands.WalkPolicy{
				Gate: func(ctx context.Context) (func(), error) {
					cancel()
					return func() {}, nil
				},
			}))
			ctx, cancelCtx := context.WithCancel(context.Background())
			cancel = cancelCtx

			result, err := rt.Run(ctx, &ExecutionRequest{Script: tc.script})
			if err == nil && result == nil {
				t.Fatal("Run() returned no result and no error")
			}
			if result != nil && tc.match != "" && strings.Contains(result.Stdout, tc.match) {
				t.Fatalf("walk kept running after cancel: stdout=%q", result.Stdout)
			}
		})
	}
}

func TestRecursiveWalkRunsWithoutPolicy(t *testing.T) {
	t.Parallel()

	rt := newRuntime(t, walkTestConfig(nil))
	result, err := rt.Run(context.Background(), &ExecutionRequest{Script: "rg needle /work\n"})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "needle") {
		t.Fatalf("Stdout = %q, want matches", result.Stdout)
	}
}

func TestWalkPolicyDeniesBroadRoot(t *testing.T) {
	t.Parallel()

	for _, tc := range walkTestScripts {
		if tc.name == "chmod" {
			continue // chmod 的输出不含路径，单独断言
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rt := newRuntime(t, walkTestConfig(&commands.WalkPolicy{DeniedRoots: []string{"/work"}}))
			result, err := rt.Run(context.Background(), &ExecutionRequest{Script: tc.script})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if result.ExitCode == 0 {
				t.Fatalf("ExitCode = 0, want refusal; stdout=%q", result.Stdout)
			}
			if !strings.Contains(result.Stderr, "refusing to walk /work") {
				t.Fatalf("Stderr = %q, want refusal for /work", result.Stderr)
			}
		})
	}
}

func TestWalkPolicyAllowsNarrowerRoot(t *testing.T) {
	t.Parallel()

	rt := newRuntime(t, walkTestConfig(&commands.WalkPolicy{DeniedRoots: []string{"/work"}}))
	result, err := rt.Run(context.Background(), &ExecutionRequest{Script: "rg needle /work/d00\n"})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "needle") {
		t.Fatalf("Stdout = %q, want matches", result.Stdout)
	}
}

func TestWalkPolicyGateFailureStopsWalk(t *testing.T) {
	t.Parallel()

	rt := newRuntime(t, walkTestConfig(&commands.WalkPolicy{
		Gate: func(ctx context.Context) (func(), error) {
			return nil, fmt.Errorf("too many concurrent walks")
		},
	}))
	result, err := rt.Run(context.Background(), &ExecutionRequest{Script: "rg needle /work\n"})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode == 0 {
		t.Fatalf("ExitCode = 0, want failure; stdout=%q", result.Stdout)
	}
	if !strings.Contains(result.Stderr, "too many concurrent walks") {
		t.Fatalf("Stderr = %q, want gate error", result.Stderr)
	}
	if strings.Contains(result.Stdout, "needle") {
		t.Fatalf("walk ran despite gate failure: stdout=%q", result.Stdout)
	}
}

func TestWalkPolicyGateIsAcquiredAndReleasedOnce(t *testing.T) {
	t.Parallel()

	acquired, released := 0, 0
	rt := newRuntime(t, walkTestConfig(&commands.WalkPolicy{
		Gate: func(ctx context.Context) (func(), error) {
			acquired++
			return func() { released++ }, nil
		},
	}))
	result, err := rt.Run(context.Background(), &ExecutionRequest{Script: "rg needle /work\n"})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if acquired != 1 || released != 1 {
		t.Fatalf("gate acquired=%d released=%d, want 1/1", acquired, released)
	}
}
