package bench

import (
	"strings"
	"testing"
)

func additionalP1Cases() []Case {
	cases := []Case{
		{Group: "output", Name: "stdout_1mib", WorkloadVersion: 1, Workload: map[string]any{"bytes": 1048576, "max_stdout_bytes": 2097152, "backend": "memory"}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: benchmarkOutputStdout1MiB},
		{Group: "output", Name: "ansi_strip", WorkloadVersion: 1, Workload: map[string]any{"lines": 10000, "preserve_ansi": false, "backend": "memory"}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: benchmarkOutputANSIStrip},
		{Group: "output", Name: "interactive_exec", WorkloadVersion: 1, Workload: map[string]any{"interactive": true, "script": "echo hi"}, Noise: Stable, Benchtime: "20x", Fn: benchmarkOutputInteractiveExec},
		{Group: "output", Name: "interact", WorkloadVersion: 1, Workload: map[string]any{"input": "echo hi; exit", "output": "writer_per_op", "prompt": "default"}, Noise: Stable, Benchtime: "20x", Fn: benchmarkOutputInteract},
		{Group: "output", Name: "server_exec_unix", WorkloadVersion: 1, Workload: map[string]any{"transport": "unix", "persistent_client": true, "persistent_session": true}, Noise: Noisy, Requires: []Requirement{RequireUnixSocket}, Benchtime: "20x", Fn: benchmarkOutputServerExec},
		{Group: "network", Name: "stub_fixed_small", WorkloadVersion: 1, Workload: map[string]any{"transport": "injected", "response": "body", "bytes": 15}, Noise: Stable, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkNetworkStub(b, "fixed") }},
		{Group: "network", Name: "stub_stream_small", WorkloadVersion: 1, Workload: map[string]any{"transport": "injected", "response": "stream", "bytes": 15}, Noise: Stable, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkNetworkStub(b, "small") }},
		{Group: "network", Name: "stub_stream_1mib", WorkloadVersion: 1, Workload: map[string]any{"transport": "injected", "response": "stream", "bytes": 1048576, "chunk_bytes": 32768}, Noise: Stable, Benchtime: "10x", Fn: func(b *testing.B) { benchmarkNetworkStub(b, "large") }},
		{Group: "network", Name: "loopback_small", WorkloadVersion: 1, Workload: map[string]any{"transport": "loopback_http", "response": "buffered_or_streamed_by_curl", "use_proxy": false}, Noise: Noisy, Requires: []Requirement{RequireLoopback}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkNetworkLoopback(b, "small") }},
		{Group: "network", Name: "loopback_1mib", WorkloadVersion: 1, Workload: map[string]any{"transport": "loopback_http", "response": "stream", "bytes": 1048576, "use_proxy": false}, Noise: Noisy, Requires: []Requirement{RequireLoopback}, Benchtime: "10x", Fn: func(b *testing.B) { benchmarkNetworkLoopback(b, "large") }},
		{Group: "network", Name: "loopback_deny", WorkloadVersion: 1, Workload: map[string]any{"transport": "none_before_dial", "expect": "network_access_denied"}, Noise: Stable, Requires: []Requirement{RequireLoopback}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkNetworkLoopback(b, "deny") }},
		{Group: "session", Name: "parallel_runtime_run", WorkloadVersion: 1, Workload: map[string]any{"parallelism": "GOMAXPROCS", "fresh_session": true, "backend": "memory"}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: benchmarkParallelRuntimeRun},
		{Group: "session", Name: "parallel_independent_exec", WorkloadVersion: 1, Workload: map[string]any{"parallelism": "GOMAXPROCS", "shared_session": false, "backend": "memory"}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: benchmarkParallelIndependentSessions},
		{Group: "session", Name: "parallel_shared_exec", WorkloadVersion: 1, Workload: map[string]any{"parallelism": "GOMAXPROCS", "shared_session": true, "backend": "memory"}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: benchmarkParallelSharedSession},
	}
	for _, backend := range []string{"host-backed", "overlay", "readwrite"} {
		backend := backend
		for _, operation := range []string{"stat", "open", "wide", "deep", "realpath", "parallel"} {
			operation := operation
			requires := []Requirement{RequireHostDir}
			if operation == "realpath" {
				requires = append(requires, RequireSymlink)
			}
			var name string
			var fn func(*testing.B)
			switch operation {
			case "stat":
				name = "stat_deep_"
				fn = func(b *testing.B) { benchmarkFSStatDeep(b, backend) }
			case "open":
				name = "open_read_small_"
				fn = func(b *testing.B) { benchmarkFSOpenReadSmall(b, backend) }
			case "wide":
				name = "readdir_wide_"
				fn = func(b *testing.B) { benchmarkFSReadDirWide(b, backend) }
			case "deep":
				name = "readdir_deep_"
				fn = func(b *testing.B) { benchmarkFSReadDirDeep(b, backend) }
			case "realpath":
				name = "realpath_symlink_"
				fn = func(b *testing.B) { benchmarkFSRealpathSymlink(b, backend) }
			case "parallel":
				name = "parallel_stat_"
				fn = func(b *testing.B) { benchmarkFSParallelStat(b, backend) }
			}
			cases = append(cases, Case{
				Group: "fs", Name: name + strings.ReplaceAll(backend, "-", "_"), WorkloadVersion: 1,
				Workload: map[string]any{"backend": backend, "operation": operation, "fixture": "temporary_host_tree"},
				Noise:    Noisy, Requires: requires, Backends: []string{backend}, Benchtime: "20x", Fn: fn,
			})
		}
	}
	for _, backend := range []string{"overlay", "readwrite"} {
		backend := backend
		for _, operation := range []string{"rename", "remove"} {
			operation := operation
			name := operation + "_subtree_" + strings.ReplaceAll(backend, "-", "_")
			fn := func(b *testing.B) { benchmarkFSRenameSubtree(b, backend) }
			if operation == "remove" {
				fn = func(b *testing.B) { benchmarkFSRemoveSubtree(b, backend) }
			}
			cases = append(cases, Case{
				Group: "fs", Name: name, WorkloadVersion: 1,
				Workload: map[string]any{"backend": backend, "operation": operation, "files": 160, "reset": "fresh_host_tree_outside_timer"},
				Noise:    Noisy, Requires: []Requirement{RequireHostDir}, Backends: []string{backend}, Benchtime: "20x", Fn: fn,
			})
		}
	}
	return cases
}
