package bench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veypi/vsh"
	"github.com/veypi/vsh/commands"
)

const (
	stackBashPhysical = "bash_physical"
	stackVSHPhysical  = "vsh_physical"
	stackVSHVirtual   = "vsh_virtual"
	stackVSHMixed     = "vsh_mixed"
)

var stackPhysicalCommands = []string{"cat", "find", "grep", "sort", "uniq", "wc"}

type stackPipeline struct {
	name    string
	script  string
	want    string
	payload func(*stackFixture) int64
}

type stackFixture struct {
	root       string
	inputBytes int64
	treeBytes  int64
}

var stackPipelines = []stackPipeline{
	{
		name: "find_count", script: "find tree -type f -name '*.txt' | wc -l\n", want: "256",
		payload: func(fixture *stackFixture) int64 { return fixture.treeBytes },
	},
	{
		name: "grep_count", script: "grep -r -l needle tree | wc -l\n", want: "32",
		payload: func(fixture *stackFixture) int64 { return fixture.treeBytes },
	},
	{
		name: "sort_uniq_count", script: "sort input.txt | uniq | wc -l\n", want: "128",
		payload: func(fixture *stackFixture) int64 { return fixture.inputBytes },
	},
	{
		name: "cat_bytes", script: "cat input.txt | wc -c\n", want: "4096",
		payload: func(fixture *stackFixture) int64 { return fixture.inputBytes },
	},
}

func stackCases() []Case {
	var cases []Case
	for _, pipeline := range stackPipelines {
		for _, variant := range []string{stackBashPhysical, stackVSHPhysical, stackVSHVirtual, stackVSHMixed} {
			pipeline, variant := pipeline, variant
			requires := []Requirement{RequireTempDir, RequireHostDir}
			if variant != stackVSHVirtual {
				requires = append(requires, RequirePhysical)
			}
			if variant == stackBashPhysical {
				requires = append(requires, RequireBash)
			}
			backends := []string{"readwrite"}
			if variant == stackBashPhysical {
				backends = nil
			}
			cases = append(cases, Case{
				Group: "stack", Name: pipeline.name + "_" + variant, WorkloadVersion: 1,
				Workload: map[string]any{
					"script": pipeline.script, "expected_stdout": pipeline.want,
					"fixture": "physical_directory", "tree_text_files": 256,
					"tree_matching_files": 32, "input_lines": 512, "input_unique_lines": 128,
					"mixed_policy": "physical_except_virtual_wc",
				},
				Noise: Noisy, Family: pipeline.name, Variant: variant,
				Requires: requires, Backends: backends, Benchtime: "20x",
				Fn: func(b *testing.B) { benchmarkStack(b, pipeline, variant) },
			})
		}
	}
	return cases
}

func benchmarkStack(b *testing.B, pipeline stackPipeline, variant string) {
	fixture, err := newStackFixture(b)
	must(b, err, "create stack fixture")
	execute, err := stackExecutor(fixture, variant, pipeline.script)
	must(b, err, "create %s executor", variant)
	validate := func() {
		stdout, err := execute(context.Background())
		must(b, err, "execute %s", variant)
		require(b, strings.TrimSpace(stdout) == pipeline.want,
			"stdout = %q, want %q", stdout, pipeline.want)
	}
	validate()
	b.SetBytes(pipeline.payload(fixture))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		stdout, err := execute(context.Background())
		must(b, err, "execute %s", variant)
		require(b, strings.TrimSpace(stdout) == pipeline.want,
			"stdout = %q, want %q", stdout, pipeline.want)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func newStackFixture(b testing.TB) (*stackFixture, error) {
	b.Helper()
	root, err := os.MkdirTemp("", "vsh-bench-stack-*")
	if err != nil {
		return nil, err
	}
	b.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			b.Errorf("remove stack fixture: %v", err)
		}
	})
	fixture := &stackFixture{root: root}
	for i := range 256 {
		name := filepath.Join(root, "tree", fmt.Sprintf("dir-%02d", i%16), fmt.Sprintf("file-%03d.txt", i))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return nil, fmt.Errorf("create stack fixture directory: %w", err)
		}
		content := "plain text\n"
		if i%8 == 0 {
			content = "needle\nplain text\n"
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			return nil, fmt.Errorf("write stack fixture tree: %w", err)
		}
		fixture.treeBytes += int64(len(content))
	}
	var input strings.Builder
	for i := range 512 {
		fmt.Fprintf(&input, "key-%03d\n", (i*73)%128)
	}
	fixture.inputBytes = int64(input.Len())
	if fixture.inputBytes != 4096 {
		return nil, fmt.Errorf("stack input size = %d, want 4096", fixture.inputBytes)
	}
	if err := os.WriteFile(filepath.Join(root, "input.txt"), []byte(input.String()), 0o644); err != nil {
		return nil, fmt.Errorf("write stack fixture input: %w", err)
	}
	return fixture, nil
}

type stackExecuteFunc func(context.Context) (string, error)

func stackExecutor(fixture *stackFixture, variant, script string) (stackExecuteFunc, error) {
	if fixture == nil || fixture.root == "" {
		return nil, fmt.Errorf("stack fixture is required")
	}
	if variant == stackBashPhysical {
		return func(ctx context.Context) (string, error) {
			return executeStackBash(ctx, fixture.root, script)
		}, nil
	}
	if variant != stackVSHPhysical && variant != stackVSHVirtual && variant != stackVSHMixed {
		return nil, fmt.Errorf("unknown stack variant %q", variant)
	}
	registry := vsh.DefaultRegistry()
	for _, name := range stackPhysicalCommands {
		physical := variant == stackVSHPhysical || (variant == stackVSHMixed && name != "wc")
		if physical {
			if err := registry.Register(commands.DefineCommand(name, physicalStackCommand(fixture.root, name))); err != nil {
				return nil, err
			}
		}
	}
	runtime, err := vsh.New(
		vsh.WithFileSystem(vsh.ReadWriteDirectoryFileSystem(fixture.root, vsh.ReadWriteDirectoryOptions{})),
		vsh.WithRegistry(registry),
		vsh.WithBaseEnv(map[string]string{"HOME": "/", "PATH": "/bin", "LC_ALL": "C", "LANG": "C"}),
	)
	if err != nil {
		return nil, err
	}
	request := &vsh.ExecutionRequest{
		Script: script, WorkDir: "/", ReplaceEnv: true,
		Env: map[string]string{"HOME": "/", "PATH": "/bin", "LC_ALL": "C", "LANG": "C"},
	}
	return func(ctx context.Context) (string, error) {
		result, err := runtime.Run(ctx, request)
		if err != nil {
			return "", err
		}
		if result == nil {
			return "", fmt.Errorf("nil execution result")
		}
		if result.ExitCode != 0 || result.Stderr != "" || result.StdoutTruncated || result.StderrTruncated {
			return result.Stdout, fmt.Errorf("exit code = %d, stderr = %q, truncated = %t/%t",
				result.ExitCode, result.Stderr, result.StdoutTruncated, result.StderrTruncated)
		}
		return result.Stdout, nil
	}, nil
}

func executeStackBash(ctx context.Context, root, script string) (string, error) {
	command := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", script)
	command.Dir = root
	command.Env = physicalStackEnvironment(root)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return stdout.String(), fmt.Errorf("bash: %w, stderr = %q", err, stderr.String())
	}
	if stderr.Len() != 0 {
		return stdout.String(), fmt.Errorf("bash stderr = %q", stderr.String())
	}
	return stdout.String(), nil
}

func physicalStackCommand(root, name string) commands.CommandFunc {
	return func(ctx context.Context, inv *commands.Invocation) error {
		command := exec.CommandContext(ctx, name, inv.Args...)
		command.Dir = root
		command.Env = physicalStackEnvironment(root)
		command.Stdin = inv.Stdin
		command.Stdout = inv.Stdout
		command.Stderr = inv.Stderr
		err := command.Run()
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			return &commands.ExitError{Code: exitError.ExitCode(), Err: err}
		}
		return err
	}
}

func physicalStackEnvironment(root string) []string {
	return []string{
		"HOME=" + root,
		"PATH=" + os.Getenv("PATH"),
		"LC_ALL=C",
		"LANG=C",
	}
}

func stackBashVersion() string {
	if _, err := exec.LookPath("bash"); err != nil {
		return ""
	}
	return firstOutputLine(commandOutput("", "bash", "--version"))
}

func stackPhysicalToolVersions() map[string]string {
	versions := make(map[string]string, len(stackPhysicalCommands))
	for _, name := range stackPhysicalCommands {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		version := firstOutputLine(commandOutput("", name, "--version"))
		if version != "" {
			versions[name] = path + ": " + version
		} else {
			versions[name] = path
		}
	}
	return versions
}

func firstOutputLine(output string) string {
	line, _, _ := strings.Cut(output, "\n")
	return strings.TrimSpace(line)
}

func addStackRelativeResults(report *Report) {
	if report == nil {
		return
	}
	byID := make(map[string]*CaseResult, len(report.Cases))
	for i := range report.Cases {
		byID[report.Cases[i].ID()] = &report.Cases[i]
	}
	for i := range report.Cases {
		result := &report.Cases[i]
		if result.Group != "stack" {
			continue
		}
		referenceID := "stack/" + result.Family + "_" + stackBashPhysical
		result.Relative = &RelativeResult{ReferenceCase: referenceID, Status: "missing_reference"}
		reference, ok := byID[referenceID]
		if !ok {
			continue
		}
		if reference.Status != StatusOK || !reference.Validated || reference.MedianNSPerOp <= 0 {
			result.Relative.Status = "reference_unavailable"
			continue
		}
		if result.Status != StatusOK || !result.Validated || result.MedianNSPerOp <= 0 {
			result.Relative.Status = "not_comparable"
			continue
		}
		result.Relative.Status = StatusOK
		result.Relative.LatencyRatio = result.MedianNSPerOp / reference.MedianNSPerOp
		result.Relative.Speedup = reference.MedianNSPerOp / result.MedianNSPerOp
	}
}
