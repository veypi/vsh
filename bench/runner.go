package bench

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	gbfs "github.com/veypi/vsh/fs"
)

// RunOptions selects and repeats cases. Benchtime overrides every case default
// when non-empty; Count defaults to five.
type RunOptions struct {
	Group     string
	Case      string
	Count     int
	Benchtime string
}

var runnerMu sync.Mutex

// Run executes the selected suite. Benchmark failures are represented in the
// returned report so callers can still persist them; configuration errors are
// returned directly.
func Run(options RunOptions) (*Report, error) {
	runnerMu.Lock()
	defer runnerMu.Unlock()
	if options.Count < 0 {
		return nil, fmt.Errorf("count must be positive")
	}
	if options.Count == 0 {
		options.Count = 5
	}
	cases := Cases()
	if err := validateCases(cases); err != nil {
		return nil, err
	}
	selected := slices.DeleteFunc(cases, func(c Case) bool {
		if options.Group != "" && c.Group != options.Group {
			return true
		}
		return options.Case != "" && c.ID() != options.Case
	})
	if len(selected) == 0 {
		return nil, fmt.Errorf("no benchmark cases selected")
	}
	report := &Report{
		SchemaVersion: currentSchemaVersion,
		CreatedAt:     time.Now().UTC(),
		Environment:   CaptureEnvironment(),
		Cases:         make([]CaseResult, 0, len(selected)),
	}
	for _, c := range selected {
		report.Cases = append(report.Cases, runCase(c, options.Count, options.Benchtime))
	}
	addStackRelativeResults(report)
	return report, nil
}

func runCase(c Case, count int, benchtimeOverride string) CaseResult {
	result := newCaseResult(c)
	if count <= 0 {
		result.Status = StatusFailed
		result.Error = "count must be positive"
		return result
	}
	if reason := preflight(c); reason != "" {
		result.Status = StatusSkipped
		result.SkipReason = reason
		return result
	}
	for range count {
		benchmarkResult, recorder, err := runBenchmarkSample(c, benchtimeOverride)
		if err != nil {
			result.Status = StatusFailed
			result.Error = err.Error()
			result.Samples = nil
			return result
		}
		if recorder.skipped {
			result.Status = StatusSkipped
			result.SkipReason = recorder.skipReason
			if result.SkipReason == "" {
				result.SkipReason = "benchmark skipped without a reason"
			}
			result.Samples = nil
			return result
		}
		if recorder.failed || !recorder.validated {
			result.Status = StatusFailed
			result.Error = recorder.failure
			if result.Error == "" && !recorder.validated {
				result.Error = "benchmark returned without complete validation"
			}
			if result.Error == "" {
				result.Error = "benchmark failed"
			}
			result.Samples = nil
			return result
		}
		if benchmarkResult.N <= 0 {
			result.Status = StatusFailed
			result.Error = "benchmark returned no measured iterations"
			result.Samples = nil
			return result
		}
		result.Samples = append(result.Samples, sampleFromBenchmarkResult(benchmarkResult))
	}
	result.Status = StatusOK
	result.Validated = true
	result.summarize()
	return result
}

func runBenchmarkSample(c Case, override string) (result testing.BenchmarkResult, recorder *runRecorder, err error) {
	recorder = &runRecorder{}
	defer func() {
		if recovered := recover(); recovered != nil {
			recorder.setFailure(fmt.Sprintf("benchmark panic: %v", recovered))
			result = testing.BenchmarkResult{}
			err = nil
		}
	}()
	testing.Init()
	benchtimeFlag := flag.Lookup("test.benchtime")
	if benchtimeFlag == nil {
		return result, recorder, fmt.Errorf("testing benchtime flag is unavailable")
	}
	previous := benchtimeFlag.Value.String()
	benchtime := c.Benchtime
	if override != "" {
		benchtime = override
	}
	if benchtime != "" {
		if err := flag.Set("test.benchtime", benchtime); err != nil {
			return result, recorder, fmt.Errorf("set benchtime %q: %w", benchtime, err)
		}
		defer func() { _ = flag.Set("test.benchtime", previous) }()
	}
	result = testing.Benchmark(func(b *testing.B) {
		recorder.begin()
		benchmarkRecorders.Store(b, recorder)
		defer func() {
			recorder.finish(b.Failed(), b.Skipped())
			benchmarkRecorders.Delete(b)
		}()
		b.ReportAllocs()
		c.Fn(b)
	})
	return result, recorder, nil
}

func preflight(c Case) string {
	for _, requirement := range c.Requires {
		switch requirement {
		case RequireTempDir:
			if reason := probeTempDir(false); reason != "" {
				return reason
			}
		case RequireHostDir:
			if reason := probeTempDir(true); reason != "" {
				return reason
			}
		case RequireSymlink:
			if reason := probeSymlink(); reason != "" {
				return reason
			}
		case RequireUnixSocket:
			if reason := probeUnixSocket(); reason != "" {
				return reason
			}
		case RequireLoopback:
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return fmt.Sprintf("loopback unavailable: %v", err)
			}
			_ = listener.Close()
		case RequireBash:
			if _, err := exec.LookPath("bash"); err != nil {
				return fmt.Sprintf("bash unavailable: %v", err)
			}
		case RequirePhysical:
			for _, name := range stackPhysicalCommands {
				if _, err := exec.LookPath(name); err != nil {
					return fmt.Sprintf("physical command %s unavailable: %v", name, err)
				}
			}
		}
	}
	for _, backend := range c.Backends {
		switch backend {
		case "host-backed", "overlay", "readwrite":
			if reason := probeHostBackend(backend); reason != "" {
				return reason
			}
		}
	}
	return ""
}

func probeTempDir(write bool) string {
	directory, err := os.MkdirTemp("", "vsh-bench-probe-*")
	if err != nil {
		return fmt.Sprintf("tempdir unavailable: %v", err)
	}
	defer os.RemoveAll(directory)
	if write {
		if err := os.WriteFile(filepath.Join(directory, "probe"), []byte("probe"), 0o600); err != nil {
			return fmt.Sprintf("hostdir unavailable: %v", err)
		}
	}
	return ""
}

func probeHostBackend(backend string) string {
	if reason := probeTempDir(true); reason != "" {
		return reason
	}
	directory, err := os.MkdirTemp("", "vsh-bench-backend-*")
	if err != nil {
		return backend + " unavailable: " + err.Error()
	}
	defer os.RemoveAll(directory)
	switch backend {
	case "host-backed":
		_, err = gbfs.NewHost(gbfs.HostOptions{Root: directory, VirtualRoot: "/"})
	case "overlay":
		var lower gbfs.FileSystem
		lower, err = gbfs.NewHost(gbfs.HostOptions{Root: directory, VirtualRoot: "/"})
		if err == nil {
			_ = gbfs.NewOverlay(lower)
		}
	case "readwrite":
		_, err = gbfs.NewReadWrite(gbfs.ReadWriteOptions{Root: directory})
	}
	if err != nil {
		return backend + " unavailable: " + err.Error()
	}
	return ""
}

func probeSymlink() string {
	directory, err := os.MkdirTemp("", "vsh-bench-symlink-*")
	if err != nil {
		return fmt.Sprintf("symlink unavailable: %v", err)
	}
	defer os.RemoveAll(directory)
	if err := os.WriteFile(filepath.Join(directory, "target"), []byte("target"), 0o600); err != nil {
		return fmt.Sprintf("symlink unavailable: %v", err)
	}
	if err := os.Symlink("target", filepath.Join(directory, "link")); err != nil {
		return fmt.Sprintf("symlink unavailable: %v", err)
	}
	return ""
}

func probeUnixSocket() string {
	directory, err := os.MkdirTemp("", "vsh-bench-unix-*")
	if err != nil {
		return fmt.Sprintf("unixsocket unavailable: %v", err)
	}
	defer os.RemoveAll(directory)
	listener, err := net.Listen("unix", filepath.Join(directory, "probe.sock"))
	if err != nil {
		return fmt.Sprintf("unixsocket unavailable: %v", err)
	}
	_ = listener.Close()
	return ""
}
