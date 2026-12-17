package bench

import (
	"strings"
	"testing"
)

func syntheticCase(fn func(*testing.B)) Case {
	return Case{
		Group: "test", Name: "case", WorkloadVersion: 1,
		Workload: map[string]any{"fixture": "fixed"}, Noise: Stable,
		Benchtime: "1x", Fn: fn,
	}
}

func TestRunCaseSuccess(t *testing.T) {
	result := runCase(syntheticCase(func(b *testing.B) {
		b.ResetTimer()
		for range b.N {
			if 1+1 != 2 {
				fail(b, "arithmetic failed")
			}
		}
		b.StopTimer()
		markValidated(b)
	}), 1, "")
	if result.Status != StatusOK || !result.Validated {
		t.Fatalf("unexpected result: %#v", result)
	}
	if len(result.Samples) != 1 || result.Samples[0].N != 1 {
		t.Fatalf("unexpected samples: %#v", result.Samples)
	}
	if result.Samples[0].AllocBytesPerOp == nil || result.Samples[0].AllocsPerOp == nil {
		t.Fatal("allocation metrics are missing")
	}
}

func TestRunCaseForcedFailure(t *testing.T) {
	result := runCase(syntheticCase(func(b *testing.B) {
		fail(b, "forced validation failure")
	}), 1, "")
	if result.Status != StatusFailed || result.Validated {
		t.Fatalf("unexpected result: %#v", result)
	}
	if !strings.Contains(result.Error, "forced validation failure") {
		t.Fatalf("failure reason = %q", result.Error)
	}
	if len(result.Samples) != 0 {
		t.Fatalf("failed case retained samples: %#v", result.Samples)
	}
}

func TestRunCasePostValidationFailure(t *testing.T) {
	result := runCase(syntheticCase(func(b *testing.B) {
		b.ResetTimer()
		for range b.N {
		}
		b.StopTimer()
		fail(b, "post validation failed")
	}), 1, "")
	if result.Status != StatusFailed || !strings.Contains(result.Error, "post validation failed") {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestRunCaseSkipReason(t *testing.T) {
	result := runCase(syntheticCase(func(b *testing.B) {
		skip(b, "capability missing")
	}), 1, "")
	if result.Status != StatusSkipped || result.SkipReason != "capability missing" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if len(result.Samples) != 0 {
		t.Fatalf("skipped case retained samples: %#v", result.Samples)
	}
}

func TestRunGroupIntegration(t *testing.T) {
	report, err := Run(RunOptions{Group: "parse", Count: 1, Benchtime: "1x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Cases) != 4 {
		t.Fatalf("unexpected report: %#v", report.Cases)
	}
	for _, result := range report.Cases {
		if result.Status != StatusOK || !result.Validated {
			t.Fatalf("unexpected parse result: %#v", result)
		}
	}
	if report.Environment.GoVersion == "" || report.Environment.GOOS == "" || report.Environment.GitRev == "" {
		t.Fatalf("incomplete environment: %#v", report.Environment)
	}
}
