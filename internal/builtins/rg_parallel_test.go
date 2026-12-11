package builtins_test

// rg_parallel_test.go：并行走查/扫描与顺序实现的输出等价性。
// 目录名特意混入 a / a.txt / a-b 这类「字符串序与路径段序不一致」的形态，
// 防止并行重排把目录子树排到兄弟文件后面。

import (
	"context"
	"fmt"
	"testing"
)

func TestRGParallelMatchesSequentialOutput(t *testing.T) {
	setup := "mkdir -p /tmp/w/a/sub /tmp/w/a.txt /tmp/w/a-b /tmp/w/z\n" +
		"printf 'needle top\\n' > /tmp/w/top.txt\n" +
		"printf 'x\\nneedle a\\n' > /tmp/w/a/x.txt\n" +
		"printf 'needle deep\\n' > /tmp/w/a/sub/deep.txt\n" +
		"printf 'y\\nneedle dotfile\\n' > /tmp/w/a.txt/y.txt\n" +
		"printf 'needle dash\\n' > /tmp/w/a-b/q.txt\n" +
		"printf 'plain\\n' > /tmp/w/z/plain.txt\n" +
		"cd /tmp/w\n"
	for _, script := range []string{
		"rg --files .",
		"rg -n needle .",
		"rg -C 1 needle .",
		"rg -l needle .",
		"rg -c needle .",
		"rg --files-without-match needle .",
	} {
		t.Run(script, func(t *testing.T) {
			sequential := runRGWithThreads(t, setup, script, 1)
			parallel := runRGWithThreads(t, setup, script, 8)
			if sequential.ExitCode != parallel.ExitCode {
				t.Fatalf("exit code: sequential=%d parallel=%d", sequential.ExitCode, parallel.ExitCode)
			}
			if sequential.Stdout != parallel.Stdout {
				t.Fatalf("stdout mismatch:\nsequential:\n%s\nparallel:\n%s", sequential.Stdout, parallel.Stdout)
			}
			if sequential.Stderr != parallel.Stderr {
				t.Fatalf("stderr mismatch:\nsequential: %q\nparallel: %q", sequential.Stderr, parallel.Stderr)
			}
		})
	}
}

func runRGWithThreads(t *testing.T, setup, script string, threads int) *ExecutionResult {
	t.Helper()
	rt := newRuntime(t, &Config{})
	result, err := rt.Run(context.Background(), &ExecutionRequest{
		Script: setup + fmt.Sprintf("rg --threads %d %s\n", threads, script[len("rg "):]),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return result
}
