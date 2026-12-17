package nodejs

import (
	"context"
	stdfs "io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	gbruntime "github.com/veypi/vsh"
	gbfs "github.com/veypi/vsh/fs"
	"github.com/veypi/vsh/trace"
)

func TestRegisterAddsNodeJSCommand(t *testing.T) {
	t.Parallel()

	registry := newNodeRegistry(t)
	if !slices.Contains(registry.Names(), "nodejs") {
		t.Fatalf("Names() missing %q: %v", "nodejs", registry.Names())
	}
	if slices.Contains(gbruntime.DefaultRegistry().Names(), "nodejs") {
		t.Fatalf("DefaultRegistry() should not include nodejs")
	}
}

func TestNodeJSEvalSupportsGlobalsAndArgs(t *testing.T) {
	t.Parallel()

	result, err := newNodeGBRuntime(t).Run(context.Background(), &gbruntime.ExecutionRequest{
		Script: `nodejs -e "console.log(Buffer.from('hi').toString()); console.log(process.argv.join(','))" -- one two` + "\n",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if got, want := result.Stdout, "hi\nnodejs,one,two\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestNodeJSFileExecutionSupportsCommonJSGlobals(t *testing.T) {
	t.Parallel()

	session := newNodeSession(t)
	writeSessionFile(t, session, "/home/agent/lib/dep.js", []byte("exports.value = 'ok';\n"))
	writeSessionFile(t, session, "/home/agent/main.js", []byte(""+
		"const dep = require('./lib/dep');\n"+
		"console.log(__filename);\n"+
		"console.log(__dirname);\n"+
		"console.log(dep.value);\n"))

	result := mustExecNodeSession(t, session, "nodejs ./main.js\n")
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if got, want := result.Stdout, "/home/agent/main.js\n/home/agent\nok\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestNodeJSReadsFromStdin(t *testing.T) {
	t.Parallel()

	result, err := newNodeGBRuntime(t).Run(context.Background(), &gbruntime.ExecutionRequest{
		Script: "printf \"console.log('stdin')\\n\" | nodejs\n",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if got, want := result.Stdout, "stdin\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestNodeJSOverridesSandboxSensitiveBuiltins(t *testing.T) {
	t.Parallel()

	script := "" +
		`nodejs -e "console.log(require('process') === require('node:process'));` +
		`console.log(require('console') === require('node:console'));` +
		`console.log(require('fs') === require('node:fs'));` +
		`console.log(require('path') === require('node:path'))"` + "\n"

	result, err := newNodeGBRuntime(t).Run(context.Background(), &gbruntime.ExecutionRequest{Script: script})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if got, want := result.Stdout, "true\ntrue\ntrue\ntrue\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func TestNodeJSRuntimeIsolationAcrossExecs(t *testing.T) {
	t.Parallel()

	session := newNodeSession(t)

	first := mustExecNodeSession(t, session, "nodejs -e \"globalThis.marker = 1; process.env.EXTRA = 'x'; console.log(globalThis.marker); console.log(process.env.EXTRA)\"\n")
	if first.ExitCode != 0 {
		t.Fatalf("first ExitCode = %d, want 0; stderr=%q", first.ExitCode, first.Stderr)
	}
	if got, want := first.Stdout, "1\nx\n"; got != want {
		t.Fatalf("first Stdout = %q, want %q", got, want)
	}

	second := mustExecNodeSession(t, session, "nodejs -e \"console.log(globalThis.marker === undefined); console.log(process.env.EXTRA === undefined)\"\n")
	if second.ExitCode != 0 {
		t.Fatalf("second ExitCode = %d, want 0; stderr=%q", second.ExitCode, second.Stderr)
	}
	if got, want := second.Stdout, "true\ntrue\n"; got != want {
		t.Fatalf("second Stdout = %q, want %q", got, want)
	}
}

func TestNodeJSRejectsUnsupportedModulesAndNodeModulesLookup(t *testing.T) {
	t.Parallel()

	session := newNodeSession(t)
	writeSessionFile(t, session, "/home/agent/node_modules/pkg/index.js", []byte("exports.value = 'bad';\n"))

	unsupported := mustExecNodeSession(t, session, "nodejs -e \"require('http')\"\n")
	if unsupported.ExitCode == 0 {
		t.Fatalf("unsupported ExitCode = %d, want non-zero", unsupported.ExitCode)
	}
	if !strings.Contains(unsupported.Stderr, `unsupported module "http"`) {
		t.Fatalf("unsupported stderr = %q, want unsupported module message", unsupported.Stderr)
	}

	nodeModules := mustExecNodeSession(t, session, "nodejs -e \"require('pkg')\"\n")
	if nodeModules.ExitCode == 0 {
		t.Fatalf("node_modules ExitCode = %d, want non-zero", nodeModules.ExitCode)
	}
	if !strings.Contains(nodeModules.Stderr, `unsupported module "pkg"`) {
		t.Fatalf("node_modules stderr = %q, want unsupported module message", nodeModules.Stderr)
	}
}

func TestNodeJSRejectsDirectoryModules(t *testing.T) {
	t.Parallel()

	session := newNodeSession(t)
	writeSessionFile(t, session, "/home/agent/lib/index.js", []byte("exports.value = 'bad';\n"))
	writeSessionFile(t, session, "/home/agent/main.js", []byte("require('./lib');\n"))

	result := mustExecNodeSession(t, session, "nodejs ./main.js\n")
	if result.ExitCode == 0 {
		t.Fatalf("ExitCode = %d, want non-zero", result.ExitCode)
	}
	if !strings.Contains(result.Stderr, "directory modules are not supported") {
		t.Fatalf("Stderr = %q, want directory-module rejection", result.Stderr)
	}
}

// denyReadFileSystem is a controlled filesystem used to drive the "denied"
// branch of the nodejs fs module without relying on any vsh-level
// authorization: reads of deniedPath fail with fs.ErrPermission.
type denyReadFileSystem struct {
	gbfs.FileSystem
	deniedPath string
}

func (f *denyReadFileSystem) Open(ctx context.Context, name string) (gbfs.File, error) {
	if gbfs.Clean(name) == f.deniedPath {
		return nil, &os.PathError{Op: "open", Path: name, Err: stdfs.ErrPermission}
	}
	return f.FileSystem.Open(ctx, name)
}

func (f *denyReadFileSystem) OpenFile(ctx context.Context, name string, flag int, perm stdfs.FileMode) (gbfs.File, error) {
	if gbfs.Clean(name) == f.deniedPath && flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return nil, &os.PathError{Op: "open", Path: name, Err: stdfs.ErrPermission}
	}
	return f.FileSystem.OpenFile(ctx, name, flag, perm)
}

func TestNodeJSFileSystemUsesInjectedFilesystemAndTraces(t *testing.T) {
	t.Parallel()

	registry := newNodeRegistry(t)
	rt, err := gbruntime.New(gbruntime.WithConfig(&gbruntime.Config{
		Registry: registry,
		Tracing:  gbruntime.TraceConfig{Mode: gbruntime.TraceRaw},
		Limits: gbruntime.Limits{
			MaxStdoutBytes: 1 << 20,
			MaxStderrBytes: 1 << 20,
			MaxFileBytes:   8 << 20,
		},
		FileSystem: gbruntime.FileSystemConfig{
			Factory: gbfs.FactoryFunc(func(context.Context) (gbfs.FileSystem, error) {
				return &denyReadFileSystem{
					FileSystem: gbfs.NewMemory(),
					deniedPath: "/denied.txt",
				}, nil
			}),
		},
	}))
	if err != nil {
		t.Fatalf("runtime.New() error = %v", err)
	}

	session, err := rt.NewSession(context.Background())
	if err != nil {
		t.Fatalf("Runtime.NewSession() error = %v", err)
	}

	writeSessionFile(t, session, "/allowed/input.txt", []byte("ok\n"))
	writeSessionFile(t, session, "/denied.txt", []byte("secret\n"))

	// 会话默认工作目录（/home/agent）在注入的内存 FS 里不存在，先建出来，否则 Exec 在 chdir 阶段就失败。
	if err := session.FileSystem().MkdirAll(context.Background(), "/home/agent", 0o755); err != nil {
		t.Fatalf("MkdirAll(/home/agent) error = %v", err)
	}

	allowed := mustExecNodeSession(t, session, ""+
		"nodejs -e \"const fs = require('fs'); fs.writeFileSync('/tmp/out.txt', fs.readFileSync('/allowed/input.txt', 'utf8')); console.log(fs.readFileSync('/tmp/out.txt', 'utf8'))\"\n")
	if allowed.ExitCode != 0 {
		t.Fatalf("allowed ExitCode = %d, want 0; stderr=%q", allowed.ExitCode, allowed.Stderr)
	}
	if got, want := allowed.Stdout, "ok\n\n"; got != want {
		t.Fatalf("allowed Stdout = %q, want %q", got, want)
	}
	if !hasFileAccess(allowed.Events, "read", "/allowed/input.txt") {
		t.Fatalf("allowed events missing read access: %#v", allowed.Events)
	}
	if !hasFileAccess(allowed.Events, "write", "/tmp/out.txt") {
		t.Fatalf("allowed events missing write access: %#v", allowed.Events)
	}

	denied := mustExecNodeSession(t, session, "nodejs -e \"require('fs').readFileSync('/denied.txt', 'utf8')\"\n")
	if denied.ExitCode == 0 {
		t.Fatalf("denied ExitCode = %d, want non-zero", denied.ExitCode)
	}
	if !strings.Contains(denied.Stderr, "permission denied") {
		t.Fatalf("denied stderr = %q, want permission denial", denied.Stderr)
	}
}

func TestNodeJSTimesOut(t *testing.T) {
	t.Parallel()

	result, err := newNodeGBRuntime(t).Run(context.Background(), &gbruntime.ExecutionRequest{
		Script:  "nodejs -e \"while (true) {}\"\n",
		Timeout: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ExitCode != 124 {
		t.Fatalf("ExitCode = %d, want 124; stderr=%q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stderr, "execution timed out") {
		t.Fatalf("Stderr = %q, want timeout marker", result.Stderr)
	}
}

func TestNodeJSShebangViaEnvWorks(t *testing.T) {
	t.Parallel()

	session := newNodeSession(t)
	writeSessionFile(t, session, "/home/agent/tool.js", []byte(""+
		"#!/usr/bin/env nodejs\n"+
		"console.log('shebang');\n"))

	result := mustExecNodeSession(t, session, "/home/agent/tool.js\n")
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if got, want := result.Stdout, "shebang\n"; got != want {
		t.Fatalf("Stdout = %q, want %q", got, want)
	}
}

func hasFileAccess(events []trace.Event, action, name string) bool {
	for i := range events {
		event := &events[i]
		if event.Kind != trace.EventFileAccess || event.File == nil {
			continue
		}
		if event.File.Action == action && event.File.Path == name {
			return true
		}
	}
	return false
}
