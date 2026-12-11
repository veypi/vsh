package vsh

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCaptureBufferStripsANSI(t *testing.T) {
	t.Parallel()

	longOSC := "a\x1b]" + strings.Repeat("x", ansiOSCMax+10) + "b"

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "plain text\n", "plain text\n"},
		{"sgr", "\x1b[31;1mred\x1b[0m", "red"},
		{"csi-cursor", "a\x1b[2J\x1b[Hb", "ab"},
		{"osc-bel", "a\x1b]8;;http://x\x07link\x1b]8;;\x07b", "alinkb"},
		{"osc-st", "a\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\b", "alinkb"},
		{"osc-st-after-double-esc", "a\x1b]8;;x\x1b\x1b\\b", "ab"},
		{"osc-unterminated", "a\x1b]8;;x", "a"},
		{"osc-too-long", longOSC, longOSC},
		{"nf-untouched", "a\x1b(Bb", "a\x1b(Bb"},
		{"bare-esc-untouched", "a\x1bb", "a\x1bb"},
		{"trailing-esc", "a\x1b", "a\x1b"},
		{"trailing-csi", "a\x1b[31", "a"},
		{"malformed-csi", "a\x1b[31\nkeep", "a\nkeep"},
		{"c1-untouched", "a\x9bb", "a\x9bb"},
		{"utf8", "中文\x1b[0m", "中文"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			whole := newCaptureBuffer(0, true)
			if _, err := whole.Write([]byte(tc.in)); err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			whole.finish()
			if got := whole.String(); got != tc.want {
				t.Fatalf("whole write = %q, want %q", got, tc.want)
			}

			split := newCaptureBuffer(0, true)
			for i := 0; i < len(tc.in); i++ {
				if _, err := split.Write([]byte{tc.in[i]}); err != nil {
					t.Fatalf("Write(%d) error = %v", i, err)
				}
			}
			split.finish()
			if got := split.String(); got != tc.want {
				t.Fatalf("byte-wise write = %q, want %q", got, tc.want)
			}

			raw := newCaptureBuffer(0, false)
			if _, err := raw.Write([]byte(tc.in)); err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			raw.finish()
			if got := raw.String(); got != tc.in {
				t.Fatalf("raw capture = %q, want %q", got, tc.in)
			}
		})
	}
}

func TestCaptureBufferStripsANSIWithLimit(t *testing.T) {
	t.Parallel()

	buf := newCaptureBuffer(3, true)
	if _, err := buf.Write([]byte("ab\x1b[31mcd")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if got, want := buf.String(), "abc"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if !buf.Truncated() {
		t.Fatal("Truncated() = false, want true")
	}
}

func TestExecStripsANSIByDefault(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{})

	result, err := session.Exec(context.Background(), &ExecutionRequest{
		Script: "printf '\\033[31;1mred\\033[0m plain\\n'\nprintf '\\033[36msession_id=\\033[0mabc\\n' >&2\n",
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", result.ExitCode)
	}
	if got, want := result.Stdout, "red plain\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
	if got, want := result.Stderr, "session_id=abc\n"; got != want {
		t.Fatalf("Stderr = %q, want %q", got, want)
	}
}

func TestExecStripsANSIPassthrough(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{})

	var out bytes.Buffer
	result, err := session.Exec(context.Background(), &ExecutionRequest{
		Script: "printf '\\033[31mred\\033[0m\\n'\n",
		Stdout: &out,
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if got, want := result.Stdout, "red\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
	if got, want := out.String(), "red\n"; got != want {
		t.Fatalf("passthrough = %q, want %q", got, want)
	}
}

func TestExecKeepsTwoByteEscapeSequences(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{})

	result := mustExecSession(t, session, "printf 'a\\033(Bb\\n'\n")
	if got, want := result.Stdout, "a\x1b(Bb\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestExecKeepsTrailingESC(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{})

	var out bytes.Buffer
	result, err := session.Exec(context.Background(), &ExecutionRequest{
		Script: "printf 'a\\033'\n",
		Stdout: &out,
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if got, want := result.Stdout, "a\x1b"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
	if got, want := out.String(), "a\x1b"; got != want {
		t.Fatalf("passthrough = %q, want %q", got, want)
	}
}

func TestExecPreservesANSIWhenConfigured(t *testing.T) {
	t.Parallel()

	const script = "printf '\\033[31;1mred\\033[0m\\n'\n"
	const want = "\x1b[31;1mred\x1b[0m\n"

	configured := newSession(t, &Config{PreserveANSI: true})
	if got := mustExecSession(t, configured, script).Stdout; got != want {
		t.Fatalf("PreserveANSI config Stdout = %q, want %q", got, want)
	}

	rt, err := New(WithPreserveANSI(true))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, err := rt.NewSession(context.Background())
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	if got := mustExecSession(t, session, script).Stdout; got != want {
		t.Fatalf("WithPreserveANSI Stdout = %q, want %q", got, want)
	}
}
