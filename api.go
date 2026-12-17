package vsh

import (
	"context"
	"fmt"

	"github.com/veypi/vsh/commands"
	"github.com/veypi/vsh/host"
	"github.com/veypi/vsh/internal/builtins"
	"github.com/veypi/vsh/limits"
	"github.com/veypi/vsh/network"
	"github.com/veypi/vsh/shell/analysis"
)

// Limits is an execution-resource budget, independent of authorization.
type Limits = limits.Limits

// Config describes the complete vsh runtime configuration.
//
// The zero value is useful: it creates the default in-memory filesystem rooted at
// /home/agent with the default command registry and the default resource limits.
//
// Most callers should prefer [New] with a small number of option helpers such
// as [WithWorkspace], [WithRegistry], [WithLimits], or [WithBaseEnv]. This
// struct is provided for callers that want to construct a configuration value
// explicitly before handing it to [WithConfig].
//
// vsh is a shell executor, not a sandbox: it holds no filesystem, command, or
// network authorization. What a script can reach is decided entirely by the
// filesystem instance and the commands the caller injects.
type Config struct {
	// FileSystem controls how each session gets its filesystem and what
	// working directory new sessions start in.
	FileSystem FileSystemConfig

	// Registry contains the commands that can be executed. When nil, the
	// default built-in registry is used. Unregistered commands are reported as
	// not found; vsh never falls through to host programs on its own.
	Registry commands.CommandRegistry

	// Limits bounds shell execution and command input materialization. It does
	// not authorize filesystem, command, or network access.
	Limits Limits

	// BaseEnv provides the base environment visible to each execution before any
	// per-request environment overrides are applied.
	BaseEnv map[string]string

	// Host controls the host-derived platform behavior, process metadata, and
	// base environment defaults visible to the runtime. When nil, vsh uses its
	// internal virtual host adapter.
	Host host.Adapter

	// Tracing controls structured execution events. Tracing is off by default.
	// When enabled, [ExecutionResult.Events] is populated for non-interactive
	// executions and OnEvent receives events for both non-interactive and
	// interactive runs.
	Tracing TraceConfig

	// Logger receives top-level execution lifecycle events. Logging is off by
	// default.
	Logger LogCallback

	// AnalysisObserver receives read-only shell semantic events from the
	// interpreter. The observer is installed at runtime construction time and
	// applies to both non-interactive and interactive shell execution.
	AnalysisObserver analysis.Observer

	// FileCommands constructs regular commands for resolved executable files.
	// Nil leaves executable files without a command implementation.
	FileCommands commands.FileCommandResolver

	// WalkPolicy optionally limits concurrent recursive walks (rg / grep -r /
	// find / du / chmod -R …). Nil applies no restriction.
	WalkPolicy *commands.WalkPolicy

	// PreserveANSI keeps ANSI escape sequences (colors, hyperlinks, cursor
	// control) in non-interactive stdout and stderr. By default vsh strips CSI
	// and OSC sequences so captured output is plain text; interactive sessions
	// are never stripped.
	PreserveANSI bool
}

// Option mutates a [Config] before [New] constructs the runtime.
//
// Options are applied in order, so later options can intentionally override
// earlier ones.
type Option func(*Config) error

// New constructs a runtime from the provided options.
//
// When called with no options, New returns the default runtime:
//
//   - an isolated in-memory filesystem rooted at /home/agent
//   - the built-in command registry
//   - the default in-tree shell core
//   - the default resource limits
//   - no network access (curl is not registered)
//
// Use [WithWorkspace] to mount a real host directory, [WithRegistry] to supply
// the command table (including a curl bound to a [network.Client] via
// [NewCurl]), and [WithFileSystem] when you need lower-level control.
func New(opts ...Option) (*Runtime, error) {
	cfg, err := resolveConfig(opts)
	if err != nil {
		return nil, err
	}
	cfg.FileSystem = cfg.FileSystem.resolved()
	if cfg.Registry == nil {
		cfg.Registry = builtins.DefaultRegistry()
	}
	defaultLimits := Limits{
		MaxCommandCount:      10000,
		MaxGlobOperations:    100000,
		MaxLoopIterations:    10000,
		MaxSubstitutionDepth: 50,
		MaxStdoutBytes:       1 << 20,
		MaxStderrBytes:       1 << 20,
		MaxFileBytes:         8 << 20,
	}
	cfg.Limits = mergeLimits(defaultLimits, cfg.Limits)
	if cfg.Host == nil {
		cfg.Host = newVirtualHost()
	}
	hostEnv, err := runtimeBaseEnv(context.Background(), cfg.Host)
	if err != nil {
		return nil, err
	}
	cfg.BaseEnv = mergeEnv(hostEnv, cfg.BaseEnv)

	return &Runtime{
		cfg:            cfg,
		sessionFactory: cfg.FileSystem.Factory,
	}, nil
}

func resolveConfig(opts []Option) (Config, error) {
	var cfg Config
	for i, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return Config{}, fmt.Errorf("vsh: apply option %d: %w", i, err)
		}
	}
	return cfg, nil
}

// DefaultRegistry returns a registry populated with vsh's built-in commands.
//
// Callers can register additional custom commands onto the returned registry
// before passing it to [WithRegistry]. Network access is opt-in: register
// [NewCurl] with the client that should carry the caller's network rules.
func DefaultRegistry() *commands.Registry {
	return builtins.DefaultRegistry()
}

// NewCurl returns the built-in curl command bound to client.
//
// The client is the single authority for what curl may reach; vsh itself holds
// no URL allowlist or network configuration.
func NewCurl(client network.Client) commands.Command {
	return builtins.NewCurl(client)
}
