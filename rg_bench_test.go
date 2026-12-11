package vsh_test

// rg_bench_test.go 真实目录树基准（默认跳过）：
//   AIC_RG_BENCH_ROOT=/path go test . -run TestRgRealTreeBench -v
// 用 ReadWriteDirectoryFileSystem 直挂宿主目录（无 overlay），量的是 rg 内建
// 本身的走查/扫描成本，区别于 CLI 沙箱 overlay 的失真数字。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/veypi/vsh"
)

func TestRgRealTreeBench(t *testing.T) {
	root := os.Getenv("AIC_RG_BENCH_ROOT")
	if root == "" {
		t.Skip("set AIC_RG_BENCH_ROOT to run the real-tree benchmark")
	}
	pattern := os.Getenv("AIC_RG_BENCH_PATTERN")
	if pattern == "" {
		pattern = "Call deadline elapsed"
	}
	rt, err := vsh.New(vsh.WithFileSystem(vsh.ReadWriteDirectoryFileSystem(root, vsh.ReadWriteDirectoryOptions{
		MaxFileReadBytes: 512 << 20,
	})))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.NewSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	skipSequential := os.Getenv("AIC_RG_BENCH_PARALLEL_ONLY") != ""
	for _, script := range []string{
		"true",
		"rg --threads 1 --files . | wc -l",
		"rg --threads 8 --files . | wc -l",
		fmt.Sprintf("rg --threads 1 -l %q . | wc -l", pattern),
		fmt.Sprintf("rg --threads 8 -l %q . | wc -l", pattern),
	} {
		if skipSequential && strings.Contains(script, "--threads 1") {
			continue
		}
		start := time.Now()
		res, err := sess.Exec(context.Background(), &vsh.ExecutionRequest{
			Script:  script,
			WorkDir: "/",
			Stdin:   strings.NewReader(""),
			Timeout: 15 * time.Minute,
		})
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		errText := strings.TrimSpace(res.Stderr)
		fmt.Printf("BENCH script=%q elapsed=%s out=%q err=%q\n", script, time.Since(start).Round(time.Millisecond), strings.TrimSpace(res.Stdout), errText[:min(len(errText), 200)])
	}
}
