package bench

import "testing"

func TestMigratedPublicBenchmarkCoverage(t *testing.T) {
	cases := Cases()
	byID := make(map[string]bool, len(cases))
	for _, c := range cases {
		byID[c.ID()] = true
	}
	for _, backend := range []string{"memory", "trie"} {
		for _, id := range []string{
			"session/create_", "session/run_", "session/exec_warm_",
			"command/find_", "command/grep_recursive_", "command/sort_uniq_", "command/tar_roundtrip_",
			"command/workflow_codebase_", "command/workflow_refactor_",
			"fs/stat_deep_", "fs/open_read_small_", "fs/readdir_wide_", "fs/realpath_symlink_",
			"fs/parallel_stat_", "fs/rename_subtree_", "fs/remove_subtree_", "fs/clone_",
		} {
			if !byID[id+backend] {
				t.Errorf("migrated benchmark %s is missing", id+backend)
			}
		}
	}
}
