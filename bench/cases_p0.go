package bench

import (
	"strconv"
	"testing"
)

func additionalP0Cases() []Case {
	cases := []Case{
		{Group: "parse", Name: "script_10k", WorkloadVersion: 1, Workload: map[string]any{"lines": 10000, "parser_reuse": true}, Noise: Stable, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkParseScript(b, 10000) }},
		{Group: "parse", Name: "deep_nested", WorkloadVersion: 1, Workload: map[string]any{"constructs": "function,loops,if,while,heredoc,command_substitution"}, Noise: Stable, Fn: benchmarkParseDeepNested},
		{Group: "parse", Name: "print_1k", WorkloadVersion: 1, Workload: map[string]any{"lines": 1000, "setup": "ast_pre_parsed", "printer_reuse": true}, Noise: Stable, Fn: benchmarkPrintScript1K},
		{Group: "expand", Name: "glob_wide", WorkloadVersion: 1, Workload: map[string]any{"entries": 1000, "backend": "memory", "config_reuse": true}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkExpandGlob(b, "wide") }},
		{Group: "expand", Name: "glob_deep", WorkloadVersion: 1, Workload: map[string]any{"depth": 32, "backend": "memory", "globstar": true}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkExpandGlob(b, "deep") }},
		{Group: "expand", Name: "glob_no_match", WorkloadVersion: 1, Workload: map[string]any{"entries": 1000, "backend": "memory", "null_glob": false}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkExpandGlob(b, "no_match") }},
		{Group: "expand", Name: "environ_each", WorkloadVersion: 1, Workload: map[string]any{"variables": 200, "ordered": true}, Noise: Stable, Fn: benchmarkExpandEnvironEach},
		{Group: "expand", Name: "arithm", WorkloadVersion: 1, Workload: map[string]any{"expression": "3+4*5", "setup": "ast_pre_parsed", "config_reuse": true}, Noise: Stable, Fn: benchmarkExpandArithm},
		{Group: "session", Name: "create_trie", WorkloadVersion: 1, Workload: map[string]any{"backend": "trie", "setup": "preseeded_clone_factory"}, Noise: Stable, Backends: []string{"trie"}, Fn: func(b *testing.B) { benchmarkSessionCreate(b, "trie") }},
		{Group: "session", Name: "run_trie", WorkloadVersion: 1, Workload: map[string]any{"backend": "trie", "script": "echo hi; pwd", "fresh_session": true}, Noise: Stable, Backends: []string{"trie"}, Fn: func(b *testing.B) { benchmarkRuntimeRun(b, "trie") }},
		{Group: "session", Name: "exec_warm_trie", WorkloadVersion: 1, Workload: map[string]any{"backend": "trie", "script": "echo hi; pwd", "session_reuse": true}, Noise: Stable, Backends: []string{"trie"}, Fn: func(b *testing.B) { benchmarkSessionExecWarm(b, "trie") }},
		{Group: "session", Name: "empty_true", WorkloadVersion: 1, Workload: map[string]any{"backend": "memory", "script": "true", "session_reuse": true}, Noise: Stable, Backends: []string{"memory"}, Fn: benchmarkSessionEmptyTrue},
		{Group: "session", Name: "subshell_snapshot", WorkloadVersion: 1, Workload: map[string]any{"backend": "memory", "checks": "cwd_and_env_isolation"}, Noise: Stable, Backends: []string{"memory"}, Fn: benchmarkSessionSubshellSnapshot},
		{Group: "session", Name: "pipe_small", WorkloadVersion: 1, Workload: map[string]any{"backend": "memory", "payload_bytes": 3, "session_reuse": true}, Noise: Stable, Backends: []string{"memory"}, Fn: benchmarkSessionPipeSmall},
		{Group: "session", Name: "pipe_64mib", WorkloadVersion: 1, Workload: map[string]any{"backend": "memory", "payload_bytes": 67108864, "max_file_bytes": 134217728, "session_reuse": true}, Noise: Stable, Backends: []string{"memory"}, Benchtime: "10x", Fn: benchmarkSessionPipe64MiB},
	}
	for _, mode := range []string{"files", "match"} {
		mode := mode
		for _, threads := range []int{1, 8} {
			threads := threads
			name := "rg_matches"
			if mode == "files" {
				name = "rg_files"
			}
			cases = append(cases, Case{
				Group: "command", Name: name + "_j" + strconv.Itoa(threads), WorkloadVersion: 1,
				Workload: map[string]any{"backend": "memory", "files": 200, "lines_per_file": 250, "threads": threads, "mode": mode},
				Noise:    Stable, Backends: []string{"memory"}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkCommandRG(b, mode, threads) },
			})
		}
	}
	for _, backend := range []string{"memory", "trie"} {
		backend := backend
		if backend == "trie" {
			cases = append(cases,
				Case{Group: "command", Name: "find_trie", WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 1000, "payload": "tree_path_bytes"}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkCommandFind(b, backend) }},
				Case{Group: "command", Name: "sort_uniq_trie", WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "input_lines": 20000, "unique_lines": 5000}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkCommandSortUniq(b, backend) }},
			)
		}
		cases = append(cases,
			Case{Group: "command", Name: "grep_recursive_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 200, "lines_per_file": 250, "matches": 40}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkCommandGrepRecursive(b, backend) }},
			Case{Group: "command", Name: "tar_roundtrip_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 200, "bytes_per_file": 20480, "fresh_session": true}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkCommandTarRoundTrip(b, backend) }},
			Case{Group: "command", Name: "workflow_codebase_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "go_files": 300, "todo_files": 30, "fresh_session": true}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkWorkflowCodebase(b, backend) }},
			Case{Group: "command", Name: "workflow_refactor_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "source_files": 400, "doc_files": 40, "fresh_session": true}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkWorkflowRefactor(b, backend) }},
			Case{Group: "fs", Name: "clone_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 200}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSClone(b, backend) }},
			Case{Group: "fs", Name: "seeded_init_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 1, "factory": "seeded_public"}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSSeededInit(b, backend) }},
		)
	}
	for _, backend := range []string{"memory", "trie", "mountable"} {
		backend := backend
		if backend == "mountable" {
			cases = append(cases, Case{Group: "fs", Name: "stat_deep_mountable", WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "depth": 24}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSStatDeep(b, backend) }})
		}
		cases = append(cases,
			Case{Group: "fs", Name: "open_read_small_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "bytes": 304, "close_per_op": true}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSOpenReadSmall(b, backend) }},
			Case{Group: "fs", Name: "readdir_wide_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "entries": 4096}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkFSReadDirWide(b, backend) }},
			Case{Group: "fs", Name: "readdir_deep_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "depth": 24, "entries": 32}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSReadDirDeep(b, backend) }},
			Case{Group: "fs", Name: "realpath_symlink_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "links": 16}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSRealpathSymlink(b, backend) }},
			Case{Group: "fs", Name: "parallel_stat_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "depth": 24, "parallelism": "GOMAXPROCS"}, Noise: Stable, Backends: []string{backend}, Fn: func(b *testing.B) { benchmarkFSParallelStat(b, backend) }},
			Case{Group: "fs", Name: "rename_subtree_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 160, "reset": "outside_timer"}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkFSRenameSubtree(b, backend) }},
			Case{Group: "fs", Name: "remove_subtree_" + backend, WorkloadVersion: 1, Workload: map[string]any{"backend": backend, "files": 160, "reset": "outside_timer"}, Noise: Stable, Backends: []string{backend}, Benchtime: "20x", Fn: func(b *testing.B) { benchmarkFSRemoveSubtree(b, backend) }},
		)
	}
	return cases
}
