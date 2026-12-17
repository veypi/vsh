package vsh

import (
	"fmt"
	"strings"

	"github.com/veypi/vsh/commands"
	"github.com/veypi/vsh/host"
	"github.com/veypi/vsh/shell/analysis"
)

// WithConfig overlays non-zero fields from cfg onto the runtime configuration.
//
// This is useful when configuration is assembled ahead of time and then applied
// as one option to [New].
func WithConfig(cfg *Config) Option {
	return func(target *Config) error {
		if cfg == nil {
			return nil
		}
		if cfg.FileSystem.Factory != nil || cfg.FileSystem.WorkingDir != "" {
			target.FileSystem = cfg.FileSystem
		}
		if cfg.Registry != nil {
			target.Registry = cfg.Registry
		}
		if cfg.Limits != (Limits{}) {
			target.Limits = mergeLimits(target.Limits, cfg.Limits)
			if updated, ok := overrideMaxFileReadBytes(target.FileSystem, cfg.Limits.MaxFileBytes); ok {
				target.FileSystem = updated
			}
		}
		if cfg.BaseEnv != nil {
			target.BaseEnv = copyStringMap(cfg.BaseEnv)
		}
		if cfg.Host != nil {
			target.Host = cfg.Host
		}
		if cfg.Tracing.Mode != TraceOff || cfg.Tracing.OnEvent != nil {
			target.Tracing = cfg.Tracing
		}
		if cfg.Logger != nil {
			target.Logger = cfg.Logger
		}
		if cfg.AnalysisObserver != nil {
			target.AnalysisObserver = cfg.AnalysisObserver
		}
		if cfg.FileCommands != nil {
			target.FileCommands = cfg.FileCommands
		}
		if cfg.WalkPolicy != nil {
			target.WalkPolicy = cfg.WalkPolicy
		}
		if cfg.PreserveANSI {
			target.PreserveANSI = true
		}
		return nil
	}
}

// WithWalkPolicy installs the recursive-walk concurrency gate for every session
// of the runtime.
func WithWalkPolicy(policy *commands.WalkPolicy) Option {
	return func(target *Config) error {
		target.WalkPolicy = policy
		return nil
	}
}

// WithFileSystem replaces the session filesystem configuration.
func WithFileSystem(cfg FileSystemConfig) Option {
	return func(target *Config) error {
		target.FileSystem = cfg
		return nil
	}
}

// WithWorkspace mounts dir into the sandbox under a writable in-memory overlay
// and starts new sessions in that mounted directory.
//
// This is the intended happy-path option for embedding vsh against a real
// codebase or workspace on disk.
func WithWorkspace(dir string) Option {
	return func(target *Config) error {
		if strings.TrimSpace(dir) == "" {
			return fmt.Errorf("workspace directory must not be empty")
		}
		target.FileSystem = HostDirectoryFileSystem(dir, HostDirectoryOptions{})
		return nil
	}
}

// WithWorkingDir overrides the initial working directory for new sessions.
//
// This option composes with both the default in-memory sandbox and any explicit
// filesystem option such as [WithWorkspace] or [WithFileSystem].
func WithWorkingDir(dir string) Option {
	return func(target *Config) error {
		if strings.TrimSpace(dir) == "" {
			return fmt.Errorf("working directory must not be empty")
		}
		target.FileSystem.WorkingDir = dir
		return nil
	}
}

// WithRegistry replaces the command registry visible inside the sandbox.
func WithRegistry(registry commands.CommandRegistry) Option {
	return func(target *Config) error {
		target.Registry = registry
		return nil
	}
}

// WithLimits sets execution-resource budgets without installing any
// filesystem, command, or network authorization.
func WithLimits(values Limits) Option {
	return func(target *Config) error {
		target.Limits = mergeLimits(target.Limits, values)
		if updated, ok := overrideMaxFileReadBytes(target.FileSystem, values.MaxFileBytes); ok {
			target.FileSystem = updated
		}
		return nil
	}
}

// WithBaseEnv replaces the base environment inherited by each execution.
func WithBaseEnv(env map[string]string) Option {
	return func(target *Config) error {
		target.BaseEnv = copyStringMap(env)
		return nil
	}
}

// WithFileCommandResolver installs the resolver for executable-file commands.
func WithFileCommandResolver(resolver commands.FileCommandResolver) Option {
	return func(target *Config) error { target.FileCommands = resolver; return nil }
}

// WithHost replaces the host adapter used by the runtime.
func WithHost(adapter host.Adapter) Option {
	return func(target *Config) error {
		target.Host = adapter
		return nil
	}
}

// WithTracing replaces the runtime tracing configuration.
func WithTracing(cfg TraceConfig) Option {
	return func(target *Config) error {
		target.Tracing = cfg
		return nil
	}
}

// WithLogger installs a top-level execution lifecycle log callback.
func WithLogger(callback LogCallback) Option {
	return func(target *Config) error {
		target.Logger = callback
		return nil
	}
}

// WithAnalysisObserver installs a read-only shell semantic observer.
func WithAnalysisObserver(observer analysis.Observer) Option {
	return func(target *Config) error {
		target.AnalysisObserver = observer
		return nil
	}
}

// WithPreserveANSI keeps ANSI escape sequences in non-interactive stdout and
// stderr. By default vsh strips CSI and OSC sequences so captured output is
// plain text.
func WithPreserveANSI(preserve bool) Option {
	return func(target *Config) error {
		target.PreserveANSI = preserve
		return nil
	}
}
