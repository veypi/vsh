package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEnvironment() Environment {
	return Environment{
		GoVersion: "go-test", GOOS: "testos", GOARCH: "testarch", OSVersion: "test-os",
		NumCPU: 8, GOMAXPROCS: 8, CPUModel: "test-cpu", BuildSettings: map[string]string{"-compiler": "gc"},
		VSHVersion: "test", GitRev: "base",
	}
}

func testCaseResult(median, spread float64) CaseResult {
	return CaseResult{
		Group: "session", Name: "warm", WorkloadVersion: 1,
		Workload: map[string]any{"backend": "memory", "script": "true"},
		Noise:    Stable, Status: StatusOK, Validated: true,
		Samples: []Sample{{N: 10, NSPerOp: median}}, MedianNSPerOp: median, Spread: spread,
	}
}

func testReport(base, current CaseResult) (*Report, *Report) {
	baseline := &Report{SchemaVersion: 1, Environment: testEnvironment(), Cases: []CaseResult{base}}
	currentEnvironment := testEnvironment()
	currentEnvironment.GitRev = "current"
	currentReport := &Report{SchemaVersion: 1, Environment: currentEnvironment, Cases: []CaseResult{current}}
	return baseline, currentReport
}

func compareOne(t *testing.T, baseline, current *Report) CaseDifference {
	t.Helper()
	comparison, err := Compare(baseline, current)
	if err != nil {
		t.Fatal(err)
	}
	if len(comparison.Cases) != 1 {
		t.Fatalf("comparison case count = %d, want 1", len(comparison.Cases))
	}
	return comparison.Cases[0]
}

func TestCompareRegression(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	difference := compareOne(t, baseline, current)
	if difference.Status != CompareRegression || difference.DeltaRatio == nil || *difference.DeltaRatio != 0.25 {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestCompareUnstable(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.21), testCaseResult(125, 0.1))
	if difference := compareOne(t, baseline, current); difference.Status != CompareUnstable {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestCompareDifferentEnvironmentHasAbsoluteValuesButNoDelta(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	current.Environment.CPUModel = "other-cpu"
	difference := compareOne(t, baseline, current)
	if difference.Status != CompareDifferentEnvironment || difference.DeltaRatio != nil {
		t.Fatalf("unexpected difference: %#v", difference)
	}
	if difference.BaselineNSPerOp == nil || difference.CurrentNSPerOp == nil {
		t.Fatalf("absolute values are missing: %#v", difference)
	}
}

func TestCompareUnknownEnvironmentHasNoDelta(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	current.Environment.OSVersion = "unknown"
	difference := compareOne(t, baseline, current)
	if difference.Status != CompareDifferentEnvironment || difference.DeltaRatio != nil {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestCompareChangedWorkloadHasNoDelta(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	current.Cases[0].Workload["script"] = "echo changed"
	difference := compareOne(t, baseline, current)
	if difference.Status != CompareChangedWorkload || difference.DeltaRatio != nil {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestCompareIncompatibleSchema(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	current.SchemaVersion = 2
	if difference := compareOne(t, baseline, current); difference.Status != CompareIncompatibleSchema {
		t.Fatalf("unexpected difference: %#v", difference)
	}
	baseline.SchemaVersion = 2
	if difference := compareOne(t, baseline, current); difference.Status != CompareIncompatibleSchema {
		t.Fatalf("unknown future schemas must not compare: %#v", difference)
	}
}

func TestCompareNoisyDoesNotJudgeRegression(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(150, 0.1))
	current.Cases[0].Noise = Noisy
	difference := compareOne(t, baseline, current)
	if difference.Status != CompareNoisy || difference.DeltaRatio == nil {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestCompareFailedCaseDoesNotCompare(t *testing.T) {
	baseline, current := testReport(testCaseResult(100, 0.1), testCaseResult(125, 0.1))
	current.Cases[0].Status = StatusFailed
	current.Cases[0].Validated = false
	if difference := compareOne(t, baseline, current); difference.Status != CompareNotComparable || difference.DeltaRatio != nil {
		t.Fatalf("unexpected difference: %#v", difference)
	}
}

func TestReportRoundTrip(t *testing.T) {
	result := testCaseResult(100, 0.1)
	report := &Report{
		SchemaVersion: 1, CreatedAt: time.Date(2026, 2, 3, 4, 5, 6, 7, time.UTC),
		Environment: testEnvironment(), Cases: []CaseResult{result},
	}
	directory := t.TempDir()
	paths, err := WriteReports(report, directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{paths.JSON, paths.Markdown, filepath.Join(directory, "latest.json"), filepath.Join(directory, "latest.md")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := LoadReport(filepath.Join(directory, "latest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SchemaVersion != 1 || len(loaded.Cases) != 1 || loaded.Cases[0].MedianNSPerOp != 100 {
		t.Fatalf("unexpected loaded report: %#v", loaded)
	}
	markdown, err := os.ReadFile(paths.Markdown)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markdown), "session/warm") || !strings.Contains(string(markdown), "test-cpu") {
		t.Fatalf("unexpected markdown:\n%s", markdown)
	}
}
