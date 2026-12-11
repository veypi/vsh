package builtins_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type rgTestJSONMessage struct {
	Type string `json:"type"`
	Data struct {
		Path struct {
			Text string `json:"text"`
		} `json:"path"`
		Lines struct {
			Text string `json:"text"`
		} `json:"lines"`
		LineNumber int `json:"line_number"`
	} `json:"data"`
}

func decodeRGJSON(t *testing.T, out string) []rgTestJSONMessage {
	t.Helper()
	var messages []rgTestJSONMessage
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var m rgTestJSONMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		messages = append(messages, m)
	}
	return messages
}

func TestRGJSONEmitsMatchAndContextMessages(t *testing.T) {
	rt := newRuntime(t, &Config{})
	result, err := rt.Run(context.Background(), &ExecutionRequest{
		Script: "mkdir -p /tmp/w\n" +
			"printf 'a\\nneedle\\nb\\nc\\n' > /tmp/w/f.txt\n" +
			"cd /tmp/w\n" +
			"rg --json -C 1 needle .\n",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, stderr=%q", result.ExitCode, result.Stderr)
	}
	messages := decodeRGJSON(t, result.Stdout)
	if len(messages) != 5 {
		t.Fatalf("message count = %d, want 5: %q", len(messages), result.Stdout)
	}
	wantTypes := []string{"begin", "context", "match", "context", "end"}
	wantLines := []int{0, 1, 2, 3, 0}
	wantText := []string{"", "a\n", "needle\n", "b\n", ""}
	for i, m := range messages {
		if m.Type != wantTypes[i] {
			t.Errorf("message %d type = %s, want %s", i, m.Type, wantTypes[i])
		}
		if m.Data.Path.Text != "./f.txt" {
			t.Errorf("message %d path = %q, want ./f.txt", i, m.Data.Path.Text)
		}
		if m.Data.LineNumber != wantLines[i] {
			t.Errorf("message %d line_number = %d, want %d", i, m.Data.LineNumber, wantLines[i])
		}
		if m.Data.Lines.Text != wantText[i] {
			t.Errorf("message %d lines = %q, want %q", i, m.Data.Lines.Text, wantText[i])
		}
	}
}

func TestRGJSONNoMatchProducesNoMessagesAndExitOne(t *testing.T) {
	rt := newRuntime(t, &Config{})
	result, err := rt.Run(context.Background(), &ExecutionRequest{
		Script: "printf 'plain\\n' > /tmp/w/f.txt\ncd /tmp/w\nrg --json needle .\nprintf 'status=%d\\n' \"$?\"\n",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got, want := result.Stdout, "status=1\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestRGJSONRejectsUnsupportedOutputModes(t *testing.T) {
	rt := newRuntime(t, &Config{})
	result, err := rt.Run(context.Background(), &ExecutionRequest{
		Script: "rg --json -c needle /tmp/w/f.txt\nprintf 'status=%d\\n' \"$?\"\n",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.Contains(result.Stdout, "status=2") {
		t.Fatalf("Stdout = %q, want status=2", result.Stdout)
	}
	if !strings.Contains(result.Stderr, "--json") {
		t.Fatalf("Stderr = %q, want --json conflict error", result.Stderr)
	}
}

func TestRGJSONParallelMatchesSequential(t *testing.T) {
	setup := "mkdir -p /tmp/w/a /tmp/w/a.txt\n" +
		"printf 'x\\nneedle\\ny\\n' > /tmp/w/a/f.txt\n" +
		"printf 'needle\\n' > /tmp/w/a.txt/g.txt\n" +
		"cd /tmp/w\n"
	sequential := runRGWithThreads(t, setup, "rg --json -C 1 needle .", 1)
	parallel := runRGWithThreads(t, setup, "rg --json -C 1 needle .", 8)
	if sequential.Stdout != parallel.Stdout {
		t.Fatalf("stdout mismatch:\nsequential:\n%s\nparallel:\n%s", sequential.Stdout, parallel.Stdout)
	}
}
