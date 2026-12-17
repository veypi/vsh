// Package limits defines execution-resource budgets. It contains no
// authorization policy and has no dependency on a filesystem or host.
package limits

// Limits bounds work performed by one shell execution. MaxFileBytes limits
// memory materialization by commands; it is not a storage quota.
type Limits struct {
	MaxCommandCount      int64
	MaxGlobOperations    int64
	MaxLoopIterations    int64
	MaxSubstitutionDepth int64
	MaxStdoutBytes       int64
	MaxStderrBytes       int64
	MaxFileBytes         int64
}

// Merge returns base with every non-zero field from overrides applied.
func Merge(base, overrides Limits) Limits {
	if overrides.MaxCommandCount != 0 {
		base.MaxCommandCount = overrides.MaxCommandCount
	}
	if overrides.MaxGlobOperations != 0 {
		base.MaxGlobOperations = overrides.MaxGlobOperations
	}
	if overrides.MaxLoopIterations != 0 {
		base.MaxLoopIterations = overrides.MaxLoopIterations
	}
	if overrides.MaxSubstitutionDepth != 0 {
		base.MaxSubstitutionDepth = overrides.MaxSubstitutionDepth
	}
	if overrides.MaxStdoutBytes != 0 {
		base.MaxStdoutBytes = overrides.MaxStdoutBytes
	}
	if overrides.MaxStderrBytes != 0 {
		base.MaxStderrBytes = overrides.MaxStderrBytes
	}
	if overrides.MaxFileBytes != 0 {
		base.MaxFileBytes = overrides.MaxFileBytes
	}
	return base
}
