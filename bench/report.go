package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const currentSchemaVersion = 1

const (
	StatusOK      = "ok"
	StatusSkipped = "skipped"
	StatusFailed  = "failed"
)

// Environment is the comparability fingerprint. Git revision and dirty state
// identify the source but intentionally do not participate in environment matching.
type Environment struct {
	GoVersion     string            `json:"go_version"`
	GOOS          string            `json:"goos"`
	GOARCH        string            `json:"goarch"`
	OSVersion     string            `json:"os_version"`
	NumCPU        int               `json:"num_cpu"`
	GOMAXPROCS    int               `json:"gomaxprocs"`
	CPUModel      string            `json:"cpu_model"`
	BuildSettings map[string]string `json:"build_settings,omitempty"`
	BashVersion   string            `json:"bash_version"`
	PhysicalTools map[string]string `json:"physical_tools,omitempty"`
	VSHVersion    string            `json:"vsh_version"`
	GitRev        string            `json:"git_rev"`
	Dirty         bool              `json:"dirty"`
}

// Sample is one testing.Benchmark result. Pointer fields distinguish an absent
// metric from a measured zero.
type Sample struct {
	N                 int                `json:"n"`
	NSPerOp           float64            `json:"ns_per_op"`
	PayloadBytesPerOp *int64             `json:"payload_bytes_per_op,omitempty"`
	AllocBytesPerOp   *int64             `json:"alloc_bytes_per_op,omitempty"`
	AllocsPerOp       *int64             `json:"allocs_per_op,omitempty"`
	BytesPerSecond    *float64           `json:"bytes_per_second,omitempty"`
	Extra             map[string]float64 `json:"extra,omitempty"`
}

// CaseResult contains raw samples plus derived statistics.
type CaseResult struct {
	Group           string          `json:"group"`
	Name            string          `json:"name"`
	WorkloadVersion int             `json:"workload_version"`
	Workload        map[string]any  `json:"workload"`
	Noise           Noise           `json:"noise"`
	Family          string          `json:"family,omitempty"`
	Variant         string          `json:"variant,omitempty"`
	Requires        []Requirement   `json:"requires,omitempty"`
	Status          string          `json:"status"`
	SkipReason      string          `json:"skip_reason,omitempty"`
	Error           string          `json:"error,omitempty"`
	Validated       bool            `json:"validated"`
	Samples         []Sample        `json:"samples,omitempty"`
	MedianNSPerOp   float64         `json:"median_ns_per_op,omitempty"`
	Spread          float64         `json:"spread,omitempty"`
	Relative        *RelativeResult `json:"relative,omitempty"`
}

// RelativeResult compares one stack variant with its same-run Bash+physical reference.
type RelativeResult struct {
	ReferenceCase string  `json:"reference_case"`
	LatencyRatio  float64 `json:"latency_ratio"`
	Speedup       float64 `json:"speedup"`
	Status        string  `json:"status"`
}

func (r *CaseResult) ID() string { return r.Group + "/" + r.Name }

// Report is the versioned machine-readable benchmark document.
type Report struct {
	SchemaVersion int          `json:"schema_version"`
	CreatedAt     time.Time    `json:"created_at"`
	Environment   Environment  `json:"environment"`
	Cases         []CaseResult `json:"cases"`
}

// ReportPaths identifies the timestamped report pair.
type ReportPaths struct {
	JSON     string
	Markdown string
}

func newCaseResult(c Case) CaseResult {
	return CaseResult{
		Group: c.Group, Name: c.Name, WorkloadVersion: c.WorkloadVersion,
		Workload: maps.Clone(c.Workload), Noise: c.Noise,
		Family: c.Family, Variant: c.Variant, Requires: append([]Requirement(nil), c.Requires...),
	}
}

func (r *CaseResult) summarize() {
	if len(r.Samples) == 0 {
		r.MedianNSPerOp = 0
		r.Spread = 0
		return
	}
	values := make([]float64, len(r.Samples))
	for i, sample := range r.Samples {
		values[i] = sample.NSPerOp
	}
	slices.Sort(values)
	r.MedianNSPerOp = quantile(values, 0.5)
	if r.MedianNSPerOp == 0 {
		r.Spread = 0
		return
	}
	r.Spread = (quantile(values, 0.75) - quantile(values, 0.25)) / r.MedianNSPerOp
}

// quantile uses linear interpolation between closest ranks.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	position := float64(len(sorted)-1) * q
	lower := int(position)
	upper := min(lower+1, len(sorted)-1)
	fraction := position - float64(lower)
	return sorted[lower] + (sorted[upper]-sorted[lower])*fraction
}

func sampleFromBenchmarkResult(result testing.BenchmarkResult) Sample {
	sample := Sample{N: result.N, Extra: map[string]float64{}}
	if result.N <= 0 {
		return sample
	}
	if override, ok := result.Extra["ns/op"]; ok {
		sample.NSPerOp = override
	} else {
		sample.NSPerOp = float64(result.T.Nanoseconds()) / float64(result.N)
	}
	allocBytes := result.AllocedBytesPerOp()
	allocs := result.AllocsPerOp()
	sample.AllocBytesPerOp = &allocBytes
	sample.AllocsPerOp = &allocs
	if result.Bytes > 0 {
		payload := result.Bytes
		sample.PayloadBytesPerOp = &payload
	}
	var bytesPerSecond float64
	if mbPerSecond, ok := result.Extra["MB/s"]; ok {
		bytesPerSecond = mbPerSecond * 1e6
	} else if result.Bytes > 0 && result.T > 0 {
		bytesPerSecond = float64(result.Bytes) * float64(result.N) / result.T.Seconds()
	}
	if bytesPerSecond > 0 {
		sample.BytesPerSecond = &bytesPerSecond
	}
	for unit, value := range result.Extra {
		switch unit {
		case "ns/op", "MB/s", "B/op", "allocs/op":
			continue
		default:
			sample.Extra[unit] = value
		}
	}
	if len(sample.Extra) == 0 {
		sample.Extra = nil
	}
	return sample
}

// CaptureEnvironment collects the reference fingerprint without accessing the
// external network.
func CaptureEnvironment() Environment {
	environment := Environment{
		GoVersion: runtime.Version(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		OSVersion: osVersion(), NumCPU: runtime.NumCPU(), GOMAXPROCS: runtime.GOMAXPROCS(0),
		CPUModel: cpuModel(), BuildSettings: buildSettings(), VSHVersion: "unknown",
		BashVersion: stackBashVersion(), PhysicalTools: stackPhysicalToolVersions(),
		GitRev: "unknown",
	}
	root := repositoryRoot()
	if contents, err := os.ReadFile(filepath.Join(root, "VERSION")); err == nil {
		environment.VSHVersion = strings.TrimSpace(string(contents))
	}
	if revision := commandOutput(root, "git", "rev-parse", "HEAD"); revision != "" {
		environment.GitRev = revision
	}
	environment.Dirty = commandOutput(root, "git", "status", "--porcelain") != ""
	return environment
}

func buildSettings() map[string]string {
	settings := map[string]string{}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return settings
	}
	allowed := map[string]bool{
		"-compiler": true, "-buildmode": true, "-trimpath": true,
		"CGO_ENABLED": true, "GOAMD64": true, "GOARM64": true,
	}
	for _, setting := range info.Settings {
		if allowed[setting.Key] {
			settings[setting.Key] = setting.Value
		}
	}
	return settings
}

func repositoryRoot() string {
	if configured := strings.TrimSpace(os.Getenv("VSH_BENCH_REPO_ROOT")); configured != "" {
		return configured
	}
	if _, filename, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(filepath.Dir(filename))
		if _, err := os.Stat(filepath.Join(root, "VERSION")); err == nil {
			return root
		}
	}
	workingDir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return filepath.Dir(workingDir)
}

func commandOutput(dir, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	output, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func osVersion() string {
	var version string
	switch runtime.GOOS {
	case "darwin":
		version = "macOS " + commandOutput("", "sw_vers", "-productVersion")
	case "linux":
		version = osReleasePrettyName()
	case "windows":
		version = commandOutput("", "cmd", "/c", "ver")
	}
	if kernel := commandOutput("", "uname", "-r"); kernel != "" {
		version = strings.TrimSpace(version + " kernel=" + kernel)
	}
	if version == "" {
		return "unknown"
	}
	return version
}

func osReleasePrettyName() string {
	contents, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(contents)) {
		if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

func cpuModel() string {
	var model string
	switch runtime.GOOS {
	case "darwin":
		model = commandOutput("", "sysctl", "-n", "machdep.cpu.brand_string")
	case "linux":
		model = linuxCPUModel()
	case "windows":
		model = strings.TrimSpace(os.Getenv("PROCESSOR_IDENTIFIER"))
	}
	if model == "" {
		return "unknown"
	}
	return model
}

func linuxCPUModel() string {
	contents, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, key := range []string{"model name", "Hardware", "Model"} {
		for line := range strings.Lines(string(contents)) {
			name, value, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(name) == key {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

// WriteReports writes timestamped JSON/Markdown files and refreshes latest.*.
func WriteReports(report *Report, directory string) (ReportPaths, error) {
	if report == nil {
		return ReportPaths{}, fmt.Errorf("nil report")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return ReportPaths{}, err
	}
	createdAt := report.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	base := createdAt.UTC().Format("20060102T150405.000000000Z") + "-" + report.Environment.GOOS + "-" + report.Environment.GOARCH
	paths := ReportPaths{
		JSON:     filepath.Join(directory, base+".json"),
		Markdown: filepath.Join(directory, base+".md"),
	}
	jsonData, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return ReportPaths{}, err
	}
	jsonData = append(jsonData, '\n')
	markdownData := []byte(RenderMarkdown(report))
	for path, data := range map[string][]byte{
		paths.JSON: jsonData, paths.Markdown: markdownData,
		filepath.Join(directory, "latest.json"): jsonData,
		filepath.Join(directory, "latest.md"):   markdownData,
	} {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return ReportPaths{}, err
		}
	}
	return paths, nil
}

func LoadReport(path string) (*Report, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report Report
	decoder := json.NewDecoder(bytes.NewReader(contents))
	if err := decoder.Decode(&report); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &report, nil
}

func RenderMarkdown(report *Report) string {
	var output strings.Builder
	output.WriteString("# vsh capability benchmark\n\n")
	fmt.Fprintf(&output, "- Created: `%s`\n", report.CreatedAt.UTC().Format(time.RFC3339Nano))
	fmt.Fprintf(&output, "- Source: `%s` (version `%s`, dirty `%t`)\n", report.Environment.GitRev, report.Environment.VSHVersion, report.Environment.Dirty)
	fmt.Fprintf(&output, "- Runtime: `%s`, `%s/%s`, GOMAXPROCS `%d`\n", report.Environment.GoVersion, report.Environment.GOOS, report.Environment.GOARCH, report.Environment.GOMAXPROCS)
	fmt.Fprintf(&output, "- OS: `%s`\n- CPU: `%s` (logical CPUs `%d`)\n\n", report.Environment.OSVersion, report.Environment.CPUModel, report.Environment.NumCPU)
	output.WriteString("| Case | Status | Validated | Median ns/op | Spread | B/op | allocs/op | bytes/s | vs Bash | Note |\n")
	output.WriteString("| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |\n")
	for _, result := range report.Cases {
		benchop, allocs, bytesPerSecond := "—", "—", "—"
		if len(result.Samples) > 0 {
			sample := medianSampleByNS(result.Samples)
			if sample.AllocBytesPerOp != nil {
				benchop = strconv.FormatInt(*sample.AllocBytesPerOp, 10)
			}
			if sample.AllocsPerOp != nil {
				allocs = strconv.FormatInt(*sample.AllocsPerOp, 10)
			}
			if sample.BytesPerSecond != nil {
				bytesPerSecond = formatNumber(*sample.BytesPerSecond)
			}
		}
		note := result.SkipReason + result.Error
		relative := "—"
		if result.Relative != nil {
			relative = result.Relative.Status
			if result.Relative.Status == StatusOK {
				relative = strconv.FormatFloat(result.Relative.LatencyRatio, 'f', 2, 64) + "x"
			}
		}
		fmt.Fprintf(&output, "| %s | %s | %t | %s | %s | %s | %s | %s | %s | %s |\n",
			markdownCell(result.ID()), result.Status, result.Validated,
			formatNumber(result.MedianNSPerOp), formatPercent(result.Spread), benchop, allocs, bytesPerSecond, relative, markdownCell(note))
	}
	return output.String()
}

func medianSampleByNS(samples []Sample) Sample {
	ordered := append([]Sample(nil), samples...)
	slices.SortFunc(ordered, func(a, b Sample) int {
		switch {
		case a.NSPerOp < b.NSPerOp:
			return -1
		case a.NSPerOp > b.NSPerOp:
			return 1
		default:
			return 0
		}
	})
	return ordered[len(ordered)/2]
}

func formatNumber(value float64) string {
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(value, 'g', 6, 64)
}

func formatPercent(value float64) string {
	return strconv.FormatFloat(value*100, 'f', 1, 64) + "%"
}

func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "|", `\|`)
	value = strings.ReplaceAll(value, "\n", "<br>")
	if value == "" {
		return "—"
	}
	return value
}

func FailedCases(report *Report) int {
	count := 0
	for _, result := range report.Cases {
		if result.Status == StatusFailed {
			count++
		}
	}
	return count
}
