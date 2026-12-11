package builtins_test

import (
	"strings"
	"testing"
)

// 多仓工作区：根本身不是 git 仓，子目录各自是仓。原生 rg 逐目录识别 git
// 边界，rg 也必须如此，否则工作区根下搜索会把各仓的依赖目录全扫一遍。
func TestRGAppliesGitIgnoreInNestedReposWithoutRootRepo(t *testing.T) {
	setup := "mkdir -p /tmp/w/repo/.git /tmp/w/repo/node_modules /tmp/w/other\n" +
		"printf 'node_modules/\\n' > /tmp/w/repo/.gitignore\n" +
		"printf 'needle\\n' > /tmp/w/repo/node_modules/ignored.txt\n" +
		"printf 'needle\\n' > /tmp/w/repo/kept.txt\n" +
		"printf 'needle\\n' > /tmp/w/other/also.txt\n" +
		"cd /tmp/w\n"
	for _, threads := range []int{1, 8} {
		result := runRGWithThreads(t, setup, "rg -l needle .", threads)
		if result.ExitCode != 0 {
			t.Fatalf("threads=%d exit=%d stderr=%q", threads, result.ExitCode, result.Stderr)
		}
		if strings.Contains(result.Stdout, "ignored.txt") {
			t.Fatalf("threads=%d: nested repo .gitignore not applied: %q", threads, result.Stdout)
		}
		for _, want := range []string{"kept.txt", "also.txt"} {
			if !strings.Contains(result.Stdout, want) {
				t.Fatalf("threads=%d: missing %s in %q", threads, want, result.Stdout)
			}
		}
	}
}

func TestRGSkipMinifiedAndMaxFileSize(t *testing.T) {
	setup := "mkdir -p /tmp/w\n" +
		"printf 'needle\\n' > /tmp/w/normal.txt\n" +
		"printf 'needle;' > /tmp/w/bundle.min.js\n" +
		"cd /tmp/w\n"
	result := runRGWithThreads(t, setup, "rg --json --skip-minified needle .", 8)
	for _, m := range decodeRGJSON(t, result.Stdout) {
		if m.Type == "match" && m.Data.Path.Text != "./normal.txt" {
			t.Fatalf("unexpected match in %s", m.Data.Path.Text)
		}
	}
	if !strings.Contains(result.Stdout, "\"type\":\"skip\"") || !strings.Contains(result.Stdout, "\"reason\":\"minified\"") {
		t.Fatalf("want minified skip message, got %q", result.Stdout)
	}
	if !strings.Contains(result.Stdout, "normal.txt") {
		t.Fatalf("normal file missing: %q", result.Stdout)
	}

	// 超大小上限：不读内容直接跳过并发 skip message。
	big := "mkdir -p /tmp/w\nprintf 'needle\\n' > /tmp/w/big.txt\nprintf 'needle\\n' > /tmp/w/small.txt\ncd /tmp/w\n"
	result = runRGWithThreads(t, big, "rg --json --max-filesize 1 needle .", 8)
	if !strings.Contains(result.Stdout, "\"reason\":\"too_large\"") {
		t.Fatalf("want too_large skip message, got %q", result.Stdout)
	}
	if result.ExitCode != 1 {
		t.Fatalf("all files skipped: exit = %d, want 1 (no match)", result.ExitCode)
	}
}
