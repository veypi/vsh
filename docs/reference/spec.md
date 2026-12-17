# vsh

Status: 现行架构契约，2026-12-17 修订（vsh 去沙箱化：删除 policy 包，授权全部交给注入的能力）；后续工作见 [TODO](../development/todo.md)。
平台支持：darwin / linux / windows（支持面与其余平台的处理见 README 「平台支持」）。

> vsh 是虚拟 shell：负责脚本语义、命令解析执行和自身执行预算。
> 它不做文件、命令或网络授权，也不提供 OS/原生进程沙箱：授权由调用方注入的文件系统、网络客户端和命令实现承担。
> 外部程序能力只能由调用方显式注入，默认关闭；未知名字永不直接交给宿主 OS。

## 1. Purpose

`vsh` is a deterministic virtual-shell, bash-like runtime for AI agents.

It preserves the product idea behind Vercel's `just-bash` while making different implementation choices:

- shell semantics are owned in-tree, with public parser/AST and expansion packages under `shell/`
- filesystem access is virtualized by default
- commands are implemented in Go and resolved through an explicit registry
- unknown commands never fall through to the host OS
- authorization is not part of the runtime: it lives in the injected filesystem, network client and command implementations

The target is not "Bash in Go". The target is a practical shell-shaped runtime for agentic coding and data workflows that must be deterministic, inspectable, and safe by default.

## 2. Product Definition

`vsh` is a shell runtime with the following product contract:

- it accepts shell-like scripts and command snippets
- it evaluates a pragmatic subset of shell semantics
- it runs inside the configured virtual FS; external-program capability, when explicitly injected, is just another command implementation behind the same command contract
- it can expose structured traces and lifecycle logs for agent debugging and orchestration when the embedder opts in
- it uses a virtual filesystem unless a caller explicitly installs another virtualized backend
- it never delegates unresolved names to the host
- it does not claim or implement an OS/native-process sandbox

The runtime is optimized for LLM and agent workloads:

- file inspection and transformation
- grep-like and ripgrep-style content search
- CSV inspection and reshaping via registry-backed tooling such as `xan`
- directory traversal
- data reshaping pipelines
- persistent multi-step agent sessions
- deterministic replay in tests
- budget-bounded execution in long-running agent systems

## 3. Goals

1. Port the `just-bash` concept to a Go-native runtime named `vsh`.
2. Keep shell semantics, control flow, and interpreter behavior inside the project-owned shell core while exposing only the small public packages we intentionally support.
3. Keep all execution inside explicit virtual-shell capabilities, with no implicit host fallback.
4. Resolve every invocation to one command instance and run it through one command interface; unregistered names fail with `127` and vsh never admits or denies a command on its own.
5. Default to an in-memory or otherwise virtualized filesystem.
6. Expose deterministic observability hooks and execution results suitable for agent frameworks.
7. Keep the implementation small, explicit, and easy to reason about.
8. Leave OS/process isolation to caller-provided command implementations rather than claiming it as a vsh feature.

## 4. Non-Goals

`vsh` will not:

- implement full GNU Bash behavior
- provide job control, readline-style history navigation/editing, or host TTY emulation
- provide implicit host subprocess passthrough
- provide an OS sandbox or determine how an external-program command implementation isolates host processes
- support a user-facing compatibility mode as part of the default runtime contract
- default to the host filesystem
- silently emulate missing commands with host binaries
- optimize for human shell convenience over agent determinism

## 5. Design Principles

### 5.1 Virtual-shell-only is a product decision

There is no runtime mode where unresolved command execution falls back to `exec.Command`, `/bin/sh`, or `/bin/bash`. Unknown commands return a clear shell-style failure, typically exit status `127`. A caller may explicitly provide an external-program command implementation, but vsh treats it exactly like any other command instance and makes no process-isolation claim.

### 5.2 The shell core owns shell semantics

We do not reimplement parsing, quoting, command substitution, loops, or shell AST traversal from scratch during execution. Those responsibilities stay inside the in-tree shell packages under `internal/shell`.

The supported public shell semantics packages are `shell/syntax`, `shell/syntax/typedjson`, `shell/expand`, and `shell/analysis`. The interpreter remains internal as `internal/shell/interp`, and the root `vsh` package only calls the concrete `internal/shell` entrypoints.

`shell/syntax` and `shell/expand` are supported for external consumers that need the parser, AST, typed JSON encoding, expansion rules, and expansion-visible value types. `shell/syntax` preserves here-document delimiter metadata together with the final closer-candidate metadata needed to inspect matched closers, EOF termination, `<<-` tab-stripping results, and non-prefix closer candidates such as indented, later-in-line, or quote-mismatched raw tokens. The public heredoc metadata includes both full closer-line capture and token-level candidate details when a final candidate token is recognized. The public pattern AST includes wildcard nodes, extglob alternation, and grouped alternation via `PatternGroup` so `case` arms and `[[ == ]]` consumers can inspect shell pattern structure without reparsing raw text. `IfClause` nodes also expose explicit branch-kind metadata for `if`, `elif`, and `else` tokens so analyzers do not need to rescan source text at `Position` to distinguish nested branches. `shell/syntax.ParseError` remains the public parser diagnostic surface: text formatting via `Error()` and `BashError()` is preserved, and typed metadata such as `Kind`, `Construct`, `Unexpected`, `Expected`, and `IsRecoverable` is exposed so callers do not need to parse diagnostic strings; pattern-context failures use `Construct=pattern` so analyzers can distinguish them from generic token errors. `shell/syntax` also includes parse-fidelity helpers on AST nodes such as `Word`, `Pattern`, and `CallExpr` for exact raw source, unquoted text, quote-presence checks, and simple-command operand separator metadata; exact raw text and operand-separator fidelity are only guaranteed on nodes built directly by `Parse`, while synthetic or typedjson-decoded trees fall back to AST-derived behavior without preserving original source bytes. For surface forms that downstream analyzers must match exactly, `shell/syntax` also exposes stable structured trivia such as leading command-word backslash escapes, assignment operator/value boundaries, backquote-closing backslash runs, and optional command-substitution diagnostic-end metadata so callers do not need to rescan `RawText()` for those spellings. `shell/analysis` is the supported read-only analysis hook surface for external analysis and static-tooling consumers. It delivers immutable semantic events for run/file boundaries, statements, commands, scope changes, variable reads and writes, unsets, and selected option changes.
`shell/syntax` and `shell/expand` are supported for external consumers that need the parser, AST, typed JSON encoding, expansion rules, and expansion-visible value types. `shell/syntax` preserves here-document delimiter metadata together with the final closer-candidate metadata needed to inspect matched closers, EOF termination, `<<-` tab-stripping results, and non-prefix closer candidates such as indented, later-in-line, or quote-mismatched raw tokens. The public heredoc metadata includes both full closer-line capture and token-level candidate details when a final candidate token is recognized. The public pattern AST includes wildcard nodes, extglob alternation, and grouped alternation via `PatternGroup` so `case` arms and `[[ == ]]` consumers can inspect shell pattern structure without reparsing raw text. `IfClause` nodes also expose explicit branch-kind metadata for `if`, `elif`, and `else` tokens so analyzers do not need to rescan source text at `Position` to distinguish nested branches. `shell/syntax.ParseError` remains the public parser diagnostic surface: text formatting via `Error()` and `BashError()` is preserved, and typed metadata such as `Kind`, `Construct`, `Unexpected`, `Expected`, and `IsRecoverable` is exposed so callers do not need to parse diagnostic strings; pattern-context failures use `Construct=pattern` so analyzers can distinguish them from generic token errors. `shell/syntax` also includes parse-fidelity helpers on AST nodes such as `Word`, `Pattern`, and `CallExpr` for exact raw source, unquoted text, quote-presence checks, simple-command operand separator metadata, and glued comparison recovery via `Word.TestLikeSplit()`; exact raw text and operand-separator fidelity are only guaranteed on nodes built directly by `Parse`, while synthetic or typedjson-decoded trees fall back to AST-derived behavior without preserving original source bytes. For surface forms that downstream analyzers must match exactly, `shell/syntax` also exposes stable structured trivia such as leading command-word backslash escapes, assignment operator/value boundaries, backquote-closing backslash runs, and optional command-substitution diagnostic-end metadata so callers do not need to rescan `RawText()` for those spellings. `shell/analysis` is the supported read-only analysis hook surface for external analysis and static-tooling consumers. It delivers immutable semantic events for run/file boundaries, statements, commands, scope changes, variable reads and writes, unsets, and selected option changes.

The public `shell/syntax` parse-diagnostic surface includes structured metadata for variant-gated syntax rejections. `syntax.LangError.FeatureID`, `FeatureSubtype`, `FeatureDetail`, `FeatureID.Category()`, and the `Pos`/optional exclusive `End` trigger span are the stable machine-readable surface for analyzers and lint tools; the legacy free-form `Feature` text remains for compatibility and should not be used as the primary matching key. `FeatureSubtype` refines exact surface forms within a feature family, and `FeatureDetail` carries any associated stable operator, flag text, or delimiter detail when the parser can expose it without changing legacy error text. Variant-gated parameter-expansion prefix families should report dedicated feature IDs when the parser can identify them, including zsh `${~name}` glob-substitution prefixes.

`shell/analysis` is intentionally read-only. It does not expose interpreter mutation primitives, completion backends, host execution internals, or other unrelated runtime concerns. Helper packages such as `shell/internal/pattern`, the interpreter, and shell file utilities remain internal implementation detail rather than supported public API.

The shell core also owns shell-variant-aware stack introspection state. Bash namespaced state such as `BASH_SOURCE`, `BASH_LINENO`, `BASH_EXECUTION_STRING`, `FUNCNAME`, `caller`, sourced-file provenance, and top-level file-backed `$0` semantics are tracked inside the in-tree interpreter rather than synthesized in a shell prelude. That namespace is part of the resolved shell profile: it is exposed for `bash` and `bats`, and stays unset for `sh`, `mksh`, and `zsh`.

The shell core also owns trap and signal semantics. `trap`, pseudo-signals such as `EXIT`, `ERR`, `DEBUG`, and `RETURN`, real-signal registration and printing, subshell trap inheritance rules, and shell-visible signal routing for `kill $$`, `kill $BASHPID`, and background-job targets are implemented in the in-tree interpreter rather than delegated to host process behavior. Catchable host signals such as Ctrl-C are bridged into the active foreground shell family through runtime-owned signal handlers, while non-catchable signals and job control remain outside the product contract. Failed pipelines are part of that contract: `ERR` is evaluated once per failed pipeline after the final pipeline status and `PIPESTATUS` array have been established, rather than once per failing component.

The shell core compiles user input as a sequence of complete parsed chunks before execution. In non-interactive `Run`, the core incrementally reparses the growing script buffer so parse-time state such as aliases and `shopt` flags can affect later commands in the same execution. Each complete chunk then goes through the same validation, budget checks, pipeline rewriting, and loop instrumentation before the runner sees that chunk's AST.

The shell core may also apply small AST normalizations when the in-tree parser or interpreter behavior diverges from the Bash semantics we intend to preserve. One example is wrapping the right-hand side of pipelines in synthetic subshells so default parent-shell state matches Bash's `lastpipe=off` behavior while still allowing the interpreter to unwrap those specific synthetic wrappers when `shopt -s lastpipe` is enabled.

Process substitution is supported as a sandbox-native shell feature. The shell core must provision runtime-owned opaque pipe paths under the sandbox namespace and must not rely on host FIFOs, host-visible `TMPDIR` paths, or host path semantics to implement `<(...)` and `>(...)`.

Shell selection is also owned by the shell core. `ExecutionRequest.ShellVariant`, `InteractiveRequest.ShellVariant`, nested `Invocation.Exec` / `Invocation.Interact` requests, and server `session.exec.shell_variant` all feed one resolved shell variant for parse, expand, and interpret behavior. Resolution precedence is: explicit `ShellVariant` when it is not `auto`, then `Interpreter` basename when it names a supported shell, then the top-level script shebang, then default `bash`. `Interpreter` remains the presentation and argv0 field; it does not by itself define parser behavior once a concrete `ShellVariant` is present.

Supported resolved variants are `bash`, `sh`, `mksh`, `zsh`, and `bats`. The shell core resolves one internal shell profile from that variant and uses it as the single source of truth for parser language, parse-diagnostic style, legacy parser compatibility switches, default POSIX mode, default brace expansion, Bash-namespaced special-variable exposure, and audited builtin-family availability.

Current resolved runtime profiles are:

- `bash`: Bash parsing and Bash-style diagnostics, POSIX mode off by default, brace expansion on, Bash namespace exposed.
- `sh`: POSIX parsing and POSIX-style diagnostics, POSIX mode on by default, brace expansion off, Bash namespace hidden.
- `mksh`: mksh parsing and mksh-style diagnostics, current non-POSIX runtime defaults for unaudited switches, Bash namespace hidden.
- `zsh`: zsh parsing and zsh-style diagnostics, current non-POSIX runtime defaults for unaudited switches, Bash namespace hidden.
- `bats`: Bats parsing with the same runtime surface as `bash`, including the Bash namespace, but `@test` execution and `#!/bin/bats` dispatch must still fail explicitly with a clear bats-runner-not-implemented error rather than silently falling back to Bash semantics.

Audited builtin families are also part of that shell profile. `caller`, `compgen`, `complete`, `compopt`, `mapfile`, `readarray`, and `shopt` are only supported in `bash` and `bats`. `dirs`, `pushd`, and `popd` are only supported in `bash` and `zsh`. `declare`, `local`, `typeset`, `source`, `enable`, and `type` remain shared in this phase. Variant-inactive builtins are unsupported rather than merely disabled: command lookup, `type`, programmable completion, `help`, and `enable -a` must not present them as active for a shell that does not support them.

The shell builtin `printf` remains a Bash compatibility boundary: numeric conversions must accept quoted character constants such as `"'A"` and `"\"B"`, `%q` and `${var@Q}` must emit Bash-compatible shell-escaped strings, `%b` and bare format-string escapes must honor Bash's escape decoding rules, `%(... )T` must consult only exported `TZ`, and write failures must still surface shell status `1` after any partial output or diagnostics.

The registry-backed `printf` command (reachable with `env printf`) is a GNU/coreutils compatibility boundary instead. It must follow GNU operand parsing and diagnostics, use GNU `%q` shell quoting and escape handling, reject Bash-only `%(... )T`, and not implement the shell builtin's `-v` assignment mode. `--help` and `--version` remain outside this compatibility scope for now.

Shell builtins that remain implemented inside the in-tree interpreter should preserve the Bash-facing option contracts we depend on for conformance. Current requirements include Bash-compatible `type` resolution and reporting for `-a`, `-f`, `-p`, `-P`, and `-t` across aliases, functions, builtins, keywords, and PATH files; Bash-compatible `enable` support for the real in-tree runner builtins, including `-n`, `-p`, `-a`, `-s`, and disabled-builtin effects on lookup and `builtin` dispatch; `ulimit -a` reporting that writes through the shell's redirected stdout and fails the command when that write fails; plus Bash-compatible `set -C` / `set +C`, `set -o noclobber` / `set +o noclobber`, and `set -o posix` / `set +o posix` handling. Disabled builtins must disappear from `compgen -A command` unless a PATH command of the same name exists, while `compgen -A builtin`, `compgen -A helptopic`, and default `help` output must continue to advertise them as disabled rather than absent. In POSIX mode, direct POSIX special builtins must outrank shell functions during command lookup, report as builtins via `type`, and keep prefix assignments in the current shell rather than treating them as temporary exported command variables; disabling one with `enable -n` must remove that special-builtin behavior until it is re-enabled.

### 5.3 Project-owned boundaries

The runtime owns:

- filesystem abstraction
- host platform identity, process metadata, and pipe semantics
- command registry
- execution budgets (`limits`)
- output limiting
- ANSI escape-sequence stripping for non-interactive output (opt out with `PreserveANSI`)
- tracing
- execution result normalization

### 5.4 Determinism over compatibility

When Bash compatibility conflicts with deterministic, inspectable behavior for agents, we choose the deterministic option.

### 5.5 Small explicit surfaces

Every major subsystem should have a narrow interface. Callers should be able to replace the filesystem backend, registry, or observability callbacks without understanding shell implementation internals.

## 6. Runtime Architecture

The runtime is composed of five layers:

1. public `shell/syntax` parser/AST and `shell/expand` semantics packages
2. project-owned shell core and internal interpreter orchestration
3. sandboxed project-owned filesystem abstraction
4. Go command registry
5. limits and trace layers

Execution flow:

1. Parse the script with `syntax.Parser`, incrementally when shell state like aliases must affect later complete commands in the same execution.
2. Construct an execution context from the current session with:
   - session-owned virtual filesystem
   - configured host adapter for platform identity, process metadata, and pipes
   - command registry
   - limits
   - optional read-only `shell/analysis` observer
   - optional trace recorder and logging callbacks
   - bounded stdout/stderr capture
3. Configure `interp.Runner` with project handlers for:
   - file open
   - stat
   - readdir
   - simple-call interception
   - command execution
4. Run each compiled chunk in order on one `interp.Runner`, preserving shell state across chunks.
5. Normalize shell/interpreter errors into an `ExecutionResult`.
6. Return stdout, stderr, exit code, and structured trace events when tracing is enabled.

The CLI also provides a minimal interactive shell mode. That mode is a front-end over the same runtime, not a second execution engine:

- it keeps one `Session` alive for the duration of the interactive shell
- it uses `syntax.Parser.InteractiveSeq` to gather complete interactive statements and continuation prompts
- it executes each completed entry via `Session.Exec`, using the same runner-backed parser construction that feeds live alias state into parse-time expansion
- it carries forward the virtual cwd and shell-visible variable state between entries at the CLI layer
- it may expose session-local command history via the `history` command, with entries stored in `BASH_HISTORY`
- it supports programmable completion state via the `complete`, `compgen`, and `compopt` shell builtins; bare calls plus `builtin ...` and `command ...` dispatch resolve to those shell builtins, there are no registered wrappers or synthetic files for these stateful builtins; the shipped CLI still does not provide a readline/tab-completion frontend

The normal CLI entrypoint also accepts filesystem selection flags before the shell arguments:

- `vsh --root <dir> ...` mounts `<dir>` read-only at `/home/agent/project` with an in-memory writable overlay
- `vsh --cwd <dir> ...` sets the initial sandbox working directory
- `vsh --readwrite-root <dir> ...` mounts `<dir>` as sandbox `/` so writes persist back to the host, but only when `<dir>` is inside the system temp directory
- `vsh --inherit-env <vars> ...` copies the named host environment variables into the runtime base environment without otherwise widening the default environment surface; the value is a comma-separated list of shell variable names
- `vsh --copy-script ...` stages the positional host regular file into the sandbox before execution instead of requiring it to already exist in the sandbox namespace
- `vsh --json ...` emits one JSON object for a non-interactive execution with `stdout`, `stderr`, `exitCode`, truncation flags, timing metadata, and optional trace metadata when tracing is enabled
- `vsh --dump-ast ...` parses the selected non-interactive input and writes the typed JSON `shell/syntax` AST to stdout without executing the script
- `vsh --dump-ast --detect ...` chooses the AST parser variant from a leading shebang first, then a positional file extension for file-backed inputs, and otherwise falls back to `bash`; `--detect` is not a standalone reporting mode
- `vsh --server --socket <path>` serves a long-lived JSON-RPC protocol over a Unix domain socket instead of executing a script
- `vsh --server --listen <host:port>` serves the same protocol over an explicit loopback TCP listener instead of executing a script
- `vsh --session-ttl <duration>` controls how long idle server sessions survive without active work
- when `--cwd` is omitted, `--root` starts at `/home/agent/project` and `--readwrite-root` starts at `/`
- when a positional script path is supplied, the CLI resolves and reads it from the configured sandbox filesystem relative to the sandbox working directory, preserving the argv path exactly as provided
- when that positional script path is an absolute host path underneath `--root` or `--readwrite-root`, the CLI rewrites it to the corresponding sandbox path before execution instead of reading the host file directly
- otherwise, the CLI does not read host files directly by positional path unless the caller explicitly opts into staging with `--copy-script`

External test harnesses should use the normal CLI entrypoint together with the filesystem selection flags above. In particular, GNU-style wrapper scripts may invoke `vsh --readwrite-root <tempdir> --cwd <dir> --inherit-env LC_ALL,LC_CTYPE,LANG,LANGUAGE -c 'exec "$@"' _ <utility> ...` so the harness exercises the same shell and runtime path as normal `vsh` execution while still opting into the locale variables those suites require.

That frontend is also exposed as a public `cli` package so shipped binaries can reuse the same flag parsing, version rendering, interactive behavior, JSON result rendering, and runtime setup:

- `cmd/vsh` is a thin wrapper over `github.com/veypi/vsh/cli`
- `contrib/extras/cmd/vsh-extras` is a thin wrapper over the same package with `contrib/extras` pre-registered into the runtime
- `github.com/veypi/vsh/server` is the shared public server surface used by both wrapper binaries to host the same session protocol over Unix sockets or caller-provided listeners

### 6.1 Session model

`vsh` should expose a long-lived session abstraction.

- `Runtime` is a factory for configured sessions
- `Runtime.Run` is a one-shot convenience that creates a fresh session and discards it after execution
- `Session` owns the filesystem instance, command registry, limits, base environment, and default working directory
- `Session` also owns a runtime-managed virtual wall clock used for user-visible timekeeping inside the sandbox
- each `Exec` call creates a fresh `interp.Runner`
- shell-local variables, shell functions, and option state are per-execution by default
- programmable completion specs created by `complete` and modified by `compopt` are runner-local shell state shared by the shell builtins and the `/bin/complete` and `/bin/compopt` wrappers: they persist within one `Exec` call and within an interactive shell session, but not across separate `Session.Exec` calls
- filesystem state persists across executions within the same session
- the virtual wall clock persists across executions within the same session and is observable by time-based builtins such as `date`, `touch`, `uptime`, `who`, `ls`, and shell `printf %(... )T`
- `date --set` and the legacy `date MMDDhhmm[[CC]YY][.ss]` form mutate only that session-local virtual wall clock; they never modify the host clock
- integrations may inspect the session's effective limits when they need to align frontend staging or preflight behavior with runtime-enforced caps such as `MaxFileBytes`

This matches the agent workflow we care about: a sequence of shell calls operating on a shared sandboxed workspace, without requiring shell-local state to leak between calls unless we explicitly add that feature later.

### 6.2 Server mode

`vsh` should also expose a local-first server mode for hosts that want a long-lived control endpoint instead of direct in-process method calls.

- the server protocol is JSON-RPC 2.0 over either a Unix domain socket or a caller-provided listener such as loopback TCP
- the protocol is JSON-RPC 2.0 request/response, not a custom streaming transport
- the shared CLI requires exactly one transport flag: `--socket` or `--listen`
- the shared CLI restricts `--listen` to loopback hosts because v1 has no authentication layer
- the Unix socket helper must chmod the socket to `0600`, reject an already-active socket path, and only replace stale socket files
- `session_id` maps 1:1 to a persistent `Session`
- filesystem shape is configured once at server startup through the normal runtime options and is not part of the wire protocol
- the primary remote operation is `session.exec`, which runs one non-interactive `Session.Exec` call and returns the full execution result in one response
- multiple sessions may be active concurrently across multiple client connections
- a single session permits at most one active `session.exec` call at a time because `Session.Exec` is serialized
- clients are expected to reconnect or open a second socket when they need concurrent requests; v1 does not require multiplexed event streams on one connection

Recommended v1 methods:

- `system.hello`, `system.ping`
- `session.create`, `session.get`, `session.list`, `session.destroy`
- `session.exec`

Recommended v1 result shape for `session.exec`:

- `exit_code`, `stdout`, `stderr`
- `stdout_truncated`, `stderr_truncated`
- `final_env`, `shell_exited`, `control_stderr`
- timing metadata such as `started_at`, `finished_at`, and `duration_ms`
- the updated session summary

Recommended v1 `session.exec` params include:

- `session_id`
- `script`
- optional `shell_variant` with values `auto`, `bash`, `sh`, `mksh`, `zsh`, or `bats`
- optional argv/env/working-directory fields matching `ExecutionRequest`

Recommended v1 non-goals:

- interactive shell streaming over the protocol
- attach/detach and replay buffers
- filesystem RPC
- PTY resize and host TTY emulation
- signal forwarding and job control
- restart-persistent sessions

### 6.3 Filesystem initialization

The FS factory owns initial directories. The default memory factory prepares `/home/agent` and sticky `/tmp`. Custom factories must provide their own cwd; Session validates it and never creates directories based on HOME, PATH or Registry changes. Device/proc views and actual temporary IO retain their dedicated implementations.

Commands are registry entries, never files. There is no LayoutFS, BuiltinCommandDir, layout reconciliation, stub marker or filesystem rewrite for registered commands. `/bin/ls` always refers to a real file in the supplied FS. Changes to Registry or PATH cannot create, remove or chmod files.

Ownership name resolution for commands such as `ls`, `chown`, and `chgrp` must come from those runtime identity defaults plus sandbox-visible `/etc/passwd` and `/etc/group` data when present. The runtime must not consult host account databases outside the sandbox contract.

Programmable user completion follows the same boundary: `compgen -A user` may use `USER` plus sandbox-visible `/etc/passwd`, but it must not read host account databases outside the sandbox contract.

The runtime owns the reserved `/dev` entries rather than relying on each filesystem backend to create backend-specific stand-ins. Additional `/dev/*` paths may exist when tests or callers seed them, but only runtime-defined entries such as `/dev/null`, `/dev/urandom`, and `/dev/zero` are guaranteed by default.

The shell initializes shell-owned startup state rather than inheriting host defaults. When callers omit them, the runner must synthesize `PATH=/usr/bin:/bin`, exported `PWD` matching the virtual working directory, `PS4="+ "`, the default `IFS`, readonly `SHELLOPTS`, and `SHELL=/bin/sh`; `HISTFILE` is only initialized for interactive shells. `HOME` is not synthesized by the shell, so an execution with a cleared environment still observes `HOME` as unset unless the caller explicitly provides it.

The runtime treats the runner's virtual directory plus shell-visible `PWD` as the authoritative working-directory state. Shell variable assignments, shell-owned startup state, `BASH_HISTORY`, variant-exposed `BASH_EXECUTION_STRING`, and `VSH_UMASK` are synchronized by direct runner mutation APIs rather than by prepending trusted shell code, so syntax errors, traces, and variant-exposed stack variables always use real user line numbers.

Sandbox-facing machine metadata is also runtime-owned: `HOSTNAME`, `hostname`, `OSTYPE`, variant-exposed `BASHPID`, and `PPID` must resolve from sandbox metadata and runner state rather than from host uname or host process inspection.

That metadata now has a supported public adapter boundary. `vsh.Config.Host` and `vsh.WithHost(host.Adapter)` select the logical host implementation, while the public `host` package owns typed platform identity, per-execution PID/PPID/process-group seeds, and the pipe primitive used for pipelines and process substitution. The default adapter remains internal and virtual so zero-config sandbox behavior stays unchanged.

Signal identity is part of that runtime-owned metadata. Stable `$$` values, per-shell `BASHPID`, shell-family `PPID`, virtual background job IDs, and internal signal delivery for shell-managed `kill` targets must be derived from runner state rather than host PIDs.

## 7. Package Layout

```text
host/                  public host adapter boundary for platform/process behavior
cli/                   reusable CLI frontend shared by shipped binaries
cmd/vsh/             CLI entrypoint for local execution
server/                public JSON-RPC server surface shared by wrapper binaries
shell/analysis/        public read-only shell semantic observer API
shell/expand/          public shell expansion semantics
shell/syntax/          public shell parser/AST surface plus typedjson
*.go (root package)   public Runtime/Session embedding API and execution orchestration
internal/shell/        project-owned shell core and internal interpreter integration
fs/                   project-owned filesystem interfaces and virtual backends
network/              virtual HTTP client implementation (allowlists, redirect checks)
commands/             command registry, invocation context, core Go commands
contrib/<name>/       separate Go modules for optional commands
limits/               execution-resource budgets (no authorization)
trace/                structured event model and recorder implementations
examples/             separate Go module for SDK demos and integration examples
internal/conformance/ vendored shell/curl conformance corpus and harness
```

（上游的 `packages/`（JS/TS 包与 `@ewhauser/vsh-wasm`）与 `tests/` 目录不在本仓：js/wasm 只保证库本体可编译；一致性测试位于 `internal/conformance/`。）

Package responsibilities:

- `host/`: public adapter contract for host-derived defaults, logical platform semantics, per-execution process metadata, and pipe provisioning
- `cli/`: reusable CLI frontend that parses shell flags, renders help/version output, handles interactive mode, and provisions runtimes for thin wrapper binaries
- `server/`: public shared server implementation that owns JSON-RPC framing and session registries for both shipped CLIs and external hosts, plus Unix-socket listener helpers
- `shell/analysis/`: supported public read-only semantic observer surface for external analysis and static tooling; no mutation primitives or host execution details are exposed here
- `shell/expand/`: supported public shell expansion semantics, public environment/value interfaces, and expansion error types
- `shell/syntax/`: supported public shell parser, AST, and typed JSON tree encoding under `shell/syntax/typedjson`
- root package (`api.go`, `runtime.go`, `session.go`, ...): public embedding API plus runtime/session creation, run configuration, result collection, output capture
- `internal/shell/`: concrete shell core entrypoints plus the internal interpreter integration; no product policy lives here
- `fs/`: POSIX-like path normalization, memory filesystem, host-backed lower layers, overlay, and snapshot backends
- `network/`: virtual HTTP client implementation with origin- and path-boundary-aware allowlists, method controls, redirect revalidation, and response-size limits; callers build a `network.Client` and register `vsh.NewCurl(client)` when they want `curl`
- `commands/`: registry and Go-native command implementations such as `clear`, `compadjust`, `complete`, `compgen`, `compopt`, `echo`, `egrep`, `fgrep`, `grep`, `history`, `ls`, `mkfifo`, `pwd`, `rg`, `strings`, and `xan`
- `contrib/`: opt-in command modules that stay outside the root module dependency graph so heavyweight helpers do not inflate the core runtime. The repository may also expose umbrella contrib helpers such as `contrib/extras` to register the stable official contrib command set without changing the default runtime surface, and may ship official opt-in binaries such as `contrib/extras/cmd/vsh-extras` from the corresponding contrib module. Current command examples include `awk`, `html-to-markdown`, `jq`, `nodejs`, `sqlite3`, and `yq`. Each contrib module carries its own version and tag (`contrib/<name>/vX.Y.Z`); the root module never imports them.
- `limits/`: per-execution budgets (command count, glob operations, loop iterations, substitution depth, stdout/stderr bytes, file materialization bytes) and `Merge`; no authorization and no filesystem or host dependency
- `trace/`: event schema, recorder interfaces, and in-memory buffering
- `examples/`: runnable demos that can depend on external SDKs without affecting the root module build list. Example-specific helpers stay scoped to that example module rather than silently becoming supported runtime surface.

（一致性测试（黑盒运行时/语料驱动）位于 `internal/conformance/`，不另设 `tests/` 目录。）

We intentionally do not create a `compat/` package because external harness support should ride on the normal CLI and runtime surfaces, not a second execution API.

The repository keeps a single committed Go module at the root plus independent modules under `contrib/` and `examples/`（无 pnpm/JS 工作区，上游的 packages/、website/ 已剪枝）。The root module stays focused on the runtime, CLI, and core commands, while direct children under `contrib/` are separate modules for optional heavyweight commands, and `examples/` is a separate module used for demos that may need external SDK dependencies or looser version pinning. Example-specific helpers stay scoped to that example module rather than silently becoming supported runtime surface.

Top-level repository directories such as `cmd/`, `contrib/`, and `examples/`
may also carry doc-only package comments so pkg.go.dev can render repository
layout pages and directory synopses. Those overview packages are for navigation
and documentation only; supported Go APIs remain the concrete runtime packages
and documented nested modules.

Optional language runtimes in `contrib/` must preserve the same sandbox contract as core commands. The current `contrib/nodejs` design is experimental and intentionally excluded from `contrib/extras` until its surface stabilizes. It uses `goja` plus a curated `goja_nodejs` allowlist, with vsh-owned replacements for host-sensitive modules such as `process`, `console`, `fs`, and `path`. It does not expose host subprocesses, host filesystem access, or unrestricted network APIs, and any supported file access must flow through `Invocation.FS`.

The former `contrib/python` module — which registered `python`/`python3` through `gomonty` and a bundled native Monty runtime — was removed in 0.2.0: `vsh` no longer depends on any upstream `github.com/ewhauser/*` module. Embedders that need Python inside the sandbox should wire an official runtime through the embedding surface instead of relying on a bundled interpreter.

The opt-in `contrib/awk` module must preserve the same sandbox boundary while matching GNU awk behavior inside that boundary. Its GNU-style source loading (`-f`, `-e`, `-E`, `-i`), `getline`/redirection file access, and `system()` plus pipe operators must all route through runtime-owned capabilities: file reads and writes through `Invocation.FS`, and shell execution through nested `Invocation.Exec` requests using `sh` semantics in the same session, cwd and environment. The contrib awk adapter and its vendored interpreter fork may expose hook points for sandbox-owned file writers and shell runners, but they must not bypass the runtime by calling host `os.OpenFile`, `exec.Command`, or equivalent host-global process APIs directly for awk program I/O or command execution.

## 8. Core Interfaces

The initial API should stay small and stable.

```go
type Runtime struct {
    cfg Config
}

type Option func(*Config) error

type Config struct {
    FileSystem       FileSystemConfig
    Registry         commands.CommandRegistry
    Limits           Limits
    BaseEnv          map[string]string
    Host             host.Adapter
    Tracing          TraceConfig
    Logger           LogCallback
    AnalysisObserver analysis.Observer
}

func New(options ...Option) (*Runtime, error)

type FileSystemConfig struct {
    Factory    fs.Factory
    WorkingDir string
}

type Session struct {
    cfg Config
}

type ShellVariant string

const (
    ShellVariantAuto ShellVariant = "auto"
    ShellVariantBash ShellVariant = "bash"
    ShellVariantSH   ShellVariant = "sh"
    ShellVariantMksh ShellVariant = "mksh"
    ShellVariantZsh  ShellVariant = "zsh"
    ShellVariantBats ShellVariant = "bats"
)

type ExecutionRequest struct {
    Name            string
    ScriptPath      string
    Script          string
    Command         []string
    Interpreter     string
    ShellVariant    ShellVariant
    PassthroughArgs []string
    Args            []string
    StartupOptions []string
    Env             map[string]string
    WorkDir         string
    Timeout         time.Duration
    ReplaceEnv      bool
    Interactive     bool
    Stdin           io.Reader
    Stdout          io.Writer
    Stderr          io.Writer
}

type ExecutionResult struct {
    ExitCode        int
    ShellExited     bool
    Stdout          string
    Stderr          string
    FinalEnv        map[string]string
    StartedAt       time.Time
    FinishedAt      time.Time
    Duration        time.Duration
    Events          []trace.Event
    StdoutTruncated bool
    StderrTruncated bool
    Attrs           map[string]string
}

type TraceMode uint8

const (
    TraceOff TraceMode = iota
    TraceRedacted
    TraceRaw
)

type TraceConfig struct {
    Mode    TraceMode
    OnEvent func(context.Context, trace.Event)
}

type LogKind string

type LogEvent struct {
    Kind        LogKind
    SessionID   string
    ExecutionID string
    Name        string
    WorkDir     string
    ExitCode    int
    Duration    time.Duration
    Output      string
    Truncated   bool
    ShellExited bool
    Error       string
}

type LogCallback func(context.Context, LogEvent)

type FileSystem interface {
    Open(ctx context.Context, name string) (File, error)
    OpenFile(ctx context.Context, name string, flag int, perm fs.FileMode) (File, error)
    Stat(ctx context.Context, name string) (fs.FileInfo, error)
    ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error)
    MkdirAll(ctx context.Context, name string, perm fs.FileMode) error
    Mkfifo(ctx context.Context, name string, perm fs.FileMode) error
    Remove(ctx context.Context, name string, recursive bool) error
    Rename(ctx context.Context, oldName, newName string) error
    Getwd() string
    Chdir(name string) error
}

type Command interface {
    Name() string
    Run(ctx context.Context, inv *Invocation) error
}

type CommandFunc func(ctx context.Context, inv *Invocation) error

func DefineCommand(name string, fn CommandFunc) Command

type ResultAttrs struct { /* concurrency-safe command result metadata */ }
func NewResultAttrs() *ResultAttrs
func (*ResultAttrs) Set(key, value string)
func (*ResultAttrs) Snapshot() map[string]string

type Invocation struct {
    Argv0                 *string
    Args                  []string
    Env                   map[string]string
    Cwd                   string
    Stdin                 io.Reader
    Stdout                io.Writer
    Stderr                io.Writer
    FS                    *CommandFS
    Exec                  func(context.Context, *ExecutionRequest) (*ExecutionResult, error)
    Interact              func(context.Context, *InteractiveRequest) (*InteractiveResult, error)
    Limits                Limits
    LookupCommand         LookupCommandFunc
    GetRegisteredCommands func() []string
    WalkPolicy            *WalkPolicy
}

func (*Invocation) SetResultAttr(key, value string) error

// WalkPolicy 是嵌入方对递归走查（rg / grep -r / find / du / chmod -R …）的并发闸。
// 走查能读到什么由注入的文件系统决定，WalkPolicy 不做路径授权。
type WalkPolicy struct {
    Gate func(ctx context.Context) (release func(), err error)
}

type CommandFS struct {
    // runtime-owned filesystem facade for commands (path resolution + tracing, no authorization)
}

func ReadAll(ctx context.Context, inv *Invocation, reader io.Reader) ([]byte, error)
func ReadAllStdin(ctx context.Context, inv *Invocation) ([]byte, error)
func (*CommandFS) Mkfifo(ctx context.Context, name string, perm fs.FileMode) error
func (*CommandFS) ReadFile(ctx context.Context, name string) ([]byte, error)

type LazyCommandLoader func() (Command, error)

type CommandRegistry interface {
    Register(cmd Command) error
    RegisterLazy(name string, loader LazyCommandLoader) error
    Lookup(name string) (Command, bool)
    Names() []string
}

type Event struct {
    Schema      string
    SessionID   string
    ExecutionID string
    Kind        trace.Kind
    At          time.Time
    Redacted    bool
    Command     *CommandEvent
    File        *FileEvent
    Message     string
    Error       string
}

type CommandEvent struct {
    Name             string
    Argv             []string
    Dir              string
    ExitCode         int
    Builtin          bool
    Position         string
    Duration         time.Duration
    ResolvedName     string
    ResolvedPath     string
    ResolutionSource string
}

type FileEvent struct {
    Action   string
    Path     string
    FromPath string
    ToPath   string
}

```

The command-facing `Invocation` is capability-only. Custom commands get the filesystem facade plus nested execution and limits metadata, but they do not receive a policy object, the raw trace recorder, a raw network client, or raw host tty handles. `Invocation.FS` resolves paths against the invocation cwd, forwards every operation to the injected filesystem and records file-access tracing; it performs no authorization of its own, and a denial from the injected filesystem surfaces as an ordinary FS error. There is no `Invocation.Fetch`: `curl` exists only when the caller registers `vsh.NewCurl(client)`, and that client is the single authority for what `curl` may reach. Interactive terminal reopening is mediated by the runtime-owned `/dev/tty` device inside the sandbox namespace.

The command-facing `Invocation` also exposes runtime-owned wall-clock helpers. `Invocation.Now()` returns the current session clock and `Invocation.SetTime(time.Time)` updates it when the runtime supports mutation. The default runtime wires these helpers to the session-local virtual wall clock described above, so time-sensitive builtins stay deterministic and sandbox-scoped without exposing host clock mutation.

Commands attach non-stdio result metadata with `Invocation.SetResultAttr`. One concurrency-safe `ResultAttrs` collector is shared by all command invocations in a script, and its independent snapshot is returned as `ExecutionResult.Attrs`. This channel is intended for structured execution metadata such as image attachments; stdout and stderr remain the command's byte streams. A manually constructed invocation without a collector rejects metadata writes explicitly.

Registry semantics are override-friendly: later registrations replace earlier ones so embedders can swap in custom implementations for built-ins, and `RegisterLazy` defers expensive command setup until first execution while still participating in `PATH` resolution and `Names()`.

Key design decisions:

- `Runtime` is a concrete type. Callers should not need to mock it.
- `New` should accept composable runtime options, with helpers such as `WithRegistry`, `WithFileSystem`, `WithWorkspace`, `WithWorkingDir`, `WithLimits`, `WithWalkPolicy`, `WithBaseEnv`, `WithFileCommandResolver`, `WithHost`, `WithTracing`, `WithLogger`, `WithAnalysisObserver`, `WithPreserveANSI`, and `WithConfig` for callers that prefer either direct options or an existing `Config` value.
- `Session` is the primary unit of agent interaction.
- `FileSystem` is narrow and POSIX-shaped.
- filesystem state persists at the session level; shell-local state does not persist across executions by default
- `ReplaceEnv` starts from an empty per-execution environment instead of the session base environment
- `FinalEnv` reports the shell-visible variable state at the end of one execution and does not mutate the session base environment
- `ShellExited` reports that the execution invoked shell termination, such as the `exit` builtin; interactive front-ends should stop when it is true
- command implementations receive project context through `Invocation`, not through globals
- commands that need sub-execution should use the injected `Invocation.Exec` callback rather than reaching around the runtime
- `Invocation.Exec` inherits the current command environment and virtual working directory by default while staying inside the same session
- `Invocation.Exec` supports two non-interactive modes: `Script` for nested shell execution and `Command` for already-tokenized argv execution without shell parsing
- `Script` and `Command` are mutually exclusive; `Args` applies to script mode positional parameters
- direct filesystem and text-processing commands should prefer `Invocation.FS` over nested shell execution
- commands that need whole-input reads should use `commands.ReadAll`, `commands.ReadAllStdin`, or `Invocation.FS.ReadFile` so `MaxFileBytes` and diagnostic behavior stay consistent
- orchestration-style commands such as `xargs`, `find -exec`, and shell-wrapper helpers should use `Invocation.Exec`
- vsh holds no authorization state: the injected filesystem, network client and command implementations are the only authorities, and vsh neither pre-checks a path nor caches a copy of their decisions

## 9. Shell Core Integration Plan

### 9.1 Compile pipeline

`internal/shell` owns one compile pipeline shared by interactive and non-interactive execution.

For script execution, that pipeline:

1. parses the request text into a `*syntax.File`
2. validates unsupported constructs such as descriptor-dup redirections that would otherwise panic the interpreter
3. checks command-substitution depth and accumulates glob-operation budgets as parsed chunks enter the compile pipeline
4. rewrites pipeline right-hand sides into synthetic subshells where needed to preserve default `lastpipe=off` behavior
5. instruments loop guards for `MaxLoopIterations`

The runtime request boundary carries only script text or tokenized command input. Parsing is a private shell-core concern.

### 9.2 Runner construction

For each execution, build a fresh `interp.Runner` through one shell-owned constructor path rather than ad hoc option hooks or split config layers.

That runner construction path carries:

- explicit environment and virtual directory
- stdio, startup options, positional parameters, and interactive mode
- the configured read-only `shell/analysis` observer, if any
- call and exec handlers
- file, stat, readdir, realpath, and process-substitution handlers

Per-run metadata such as the top-level script path for file-backed `$0`/`main` stack frames and synthetic pipeline metadata for `lastpipe` is applied through one shell-owned run-preparation path.

The runtime never inherits the host process environment by default, and the command execution path never falls through to host subprocess execution.

The supported analysis integration point is `shell/analysis` plus `vsh.WithAnalysisObserver` / `vsh.Config.AnalysisObserver`. The observer surface is runtime-level only, read-only, and durable by design. Interpreter internals, `internal/shell/interp`, and unrelated helpers such as `internal/shell/fileutil` remain internal.

Implementation detail for the current runtime:

- the runner's virtual directory is authoritative for filesystem behavior
- shell-visible `PWD` may differ from the cleaned virtual directory when a visible logical path is still valid
- the runner reset path initializes shell-owned startup variables (`PATH`, exported `PWD`, `PS4`, `IFS`, `SHELLOPTS`, `SHELL`, and interactive `HISTFILE`) while preserving an unset `HOME` when the execution environment omits it
- `let` is handled natively by the in-tree `syntax.LetClause` AST node
- all project path handlers resolve relative paths from virtual `PWD`, not from host cwd
- the in-tree runner keeps an execution-frame stack for `main`, `source`, and shell-function calls and derives Bash namespaced state such as `BASH_SOURCE`, `BASH_LINENO`, `BASH_EXECUTION_STRING`, `FUNCNAME`, and `caller` from that stack only for variants that expose the Bash namespace
- shell vars, `BASH_HISTORY`, and `VSH_UMASK` are synchronized through direct runner mutation APIs rather than bootstrap `eval` calls
- redirect compatibility work must not implicitly expand the product contract for background execution: job control remains unsupported, and this runtime does not promise separate asynchronous redirect-restoration semantics for `cmd &`

### 9.3 Stdio

Runner stdio is wired to bounded buffers owned by the root `vsh` package. This gives us:

- deterministic capture for agent frameworks
- budget-controlled output limits
- no direct dependency on host terminal behavior

### 9.4 File handlers

The shell-core file handlers bridge the in-tree parser and interpreter into the project filesystem.

Responsibilities:

- resolve shell-relative paths against virtual `PWD`
- normalize paths using POSIX semantics
- call the injected backend and propagate its errors unchanged (a denial is an ordinary FS error)
- emit file access trace events when tracing is enabled
- call the selected `fs.FileSystem` backend

### 9.5 Call interception

The runner call handler observes simple commands before dispatch. We use it for:

- recording expanded argv after shell expansion
- enforcing the per-execution command-count budget before dispatch
- optionally canonicalizing argv in future features

The call handler does not execute commands. It dispatches shell builtins, including wrapped builtin invocations, because they do not enter the resolved-command dispatch in §9.6. These are two dispatch seams over one command interface; neither performs authorization, and each command invocation is dispatched exactly once.

Implementation detail for the current runtime:

- the default `MaxCommandCount` is `10000` per execution
- the counter resets on each `Session.Exec` or `Runtime.Run`
- commands inside subshells and pipelines count toward the same execution budget
- loop iteration limits are enforced by AST instrumentation that prepends an internal guard command to loop bodies before execution
- command substitution depth and glob-operation budgets are enforced from the shell-core compile pipeline, and glob-operation counts accumulate across all parsed chunks in one execution
- request-level timeouts and caller cancellation are enforced via execution contexts and normalized into shell-style exit codes
- long-running in-process work must poll the execution context: recursive walks (`rg` / `grep -r` / `find` / `du` / `chmod -R`) check `ctx` in traversal and read loops, so cancellation, timeouts and disconnects stop the walk instead of leaving it running

### 9.6 Command resolution and execution

The current command contract has one implementation abstraction. Builtins use the dispatch seam in §9.5; registry, lazy, file, shebang and caller-provided commands use the resolved-command seam below. A command's internal implementation does not change the contract, and there is no vsh-side admission gate.

Flow:

1. receive expanded argv from the shell interpreter
2. resolve the invocation to one command instance through the configured shell and command resolvers
3. if no command can be resolved, write a shell-style error to stderr and return exit status `127`
4. invoke the command through the shared command interface
5. convert command errors into shell exit status errors and emit start/finish trace events when tracing is enabled

This contract applies identically to shell builtins exposed as commands, registry commands, lazy commands and caller-provided external-program command implementations. There is no separate native-command path: whether an external program may run, and under which rules, is decided by the command implementation the caller registered.

User-visible command lookup:

- Interpreter semantics choose alias/function/builtin; stateful builtins exist only in the interpreter. Every resolved command implementation runs through the same command interface.
- External bare names check Registry first, then caller-enabled real PATH resolvers. An explicit path first checks the identical Registry key, then caller-enabled file resolvers. None of these resolvers silently executes a host file.
- Windows command operands normalize to the Unix-shaped FS namespace; PATH remains a colon-separated list of normalized directories, while PATHEXT controls suffix search.
- One resolver surface serves execution, type, command -v, which, hash and nested calls. Registry hits do not need PATH, never enter the file hash and never fall through after rejection or failure.
- `command -v` and `which` report registered names without a fake path; `type -t` reports `registered`; `type -P` searches only real files. Completion includes actual shell builtins, Registry and real files.
- Real file hashes store resolved absolute paths; PATH assignment/unset and hash -r invalidate them. Relative PATH candidates are resolved against cwd before storage.
- Executable text uses the supported shell shebang or default shell; non-shell explicit interpreters must resolve as real files. env shebangs preserve their options and use normal nested command resolution. Bats execution still reports unsupported.
- External-program capability is supplied only by an explicit caller-provided command implementation or resolver. The resolved absolute path remains authoritative inside that implementation; vsh neither performs a second host lookup nor provides process isolation. No such capability is installed by default.
- Invocation.Exec accepts tokenized Command plus separate SearchEnv and Env. Argv0 changes presentation only, including the empty string; resolution still uses Command[0]/resolved identity. `env`, `xargs`, `find -exec` and `timeout` share this entry point and re-enter the same dispatch path.
- VSH_COMPAT_ROOT and VSH_COMPAT_PHYSICAL_PWD no longer remap runtime paths or override filesystem facts.

`Config.FileCommands` and `WithFileCommandResolver` install the optional file-command resolver. It constructs a regular `commands.Command` from `FileCommandRequest{Path, InvokedName}`; returning nil means no implementation is available. Resolver errors and missing implementations fail explicitly, and command failures never trigger another resolution path.

## 10. Filesystem Model

The filesystem abstraction is deliberately smaller than `os`:

- file open
- stat
- lstat
- readdir
- readlink
- realpath
- mkdir
- mkfifo
- remove
- rename
- working directory state

Important properties:

- paths use POSIX semantics internally
- the default backend is in-memory
- the default backend exposes a Unix-like virtual layout rooted at `/`
- the runtime may reserve a small synthetic namespace such as `/dev/null`, `/dev/urandom`, and `/dev/zero` above any backend so shell-visible device behavior stays consistent across in-memory and host-backed filesystems
- host-backed filesystems carry their own authorization (the injected filesystem is the single authority) and must never imply host command execution
- a read-write host-backed filesystem may be enabled explicitly for external test harnesses or advanced embedding, but it is not the default runtime backend
- host-backed filesystem mutations that create entries, including named pipes, must perform the final host operation relative to a resolved sandbox-confined directory handle rather than reusing a post-check absolute host path
- shell redirects and command file access share the same filesystem view
- symlink semantics are decided by the injected filesystem; vsh does not pre-resolve, follow or re-check paths
- for backends without symlink creation/traversal support, `Lstat` behaves like `Stat`, `Readlink` fails for non-symlinks, and `Realpath` resolves only existing virtual paths; unsupported operations must fail explicitly instead of pretending to succeed

The abstraction should remain narrow, but it must be allowed to grow where agent workflows clearly require it.

Implementation detail for the current runtime:

- `Lstat`, `Readlink`, and `Realpath` are now part of the core interface because path introspection is needed for future agent commands and safer path handling
- command-facing copy semantics stay in `commands/`, where shell-facing errors already live
- `mkfifo` is a shipped registry command, so the filesystem interface exposes named-pipe creation directly and `MemoryFS` can persist FIFO entries alongside regular files and symlinks
- `fs/` may use private clone helpers internally for backend composition, but that is not the same as moving user-visible `cp` semantics into the filesystem layer
- the runtime wraps the configured backend with a tiny virtual-device layer; today that layer reserves `/dev`, `/dev/null`, `/dev/urandom`, and `/dev/zero`, while non-reserved `/dev/*` entries still come from the underlying sandbox filesystem when present
- `MemoryFS` stores symlink entries directly for testing; the runtime has no symlink mode of its own
- `MemoryFS.Stat`, `Open`, `ReadDir`, `Chdir`, and `Realpath` follow symlinks; `Lstat`, `Readlink`, `Remove`, and `Rename` operate on the symlink entry itself
- `MemoryFS` may also hold lazy regular-file providers that materialize on first content-sensitive access such as `Open`, `Stat`, `Lstat`, or `DirEntry.Info`

Current and planned backends:

- `MemoryFS`: default mutable sandbox
- `SeededMemory`: in-memory factory seeded with eager or lazy per-path files for a fresh session
- `TrieFS`: experimental read-optimized in-memory backend that stores a path-segment trie with separate dentries and inodes; intended for static or read-mostly trees, mounted datasets, and shared lower layers
- `HostFS`: read-only host-backed directory view mounted at a configurable virtual root with sanitized errors and a backend-local regular-file read cap
- `ReadWriteFS`: mutable host-backed directory view rooted at `/` with sanitized errors and a backend-local regular-file read cap for opt-in host-backed workflows
- `OverlayFS`: copy-on-write backend with a read-only lower layer, writable in-memory upper layer, merged `readdir`, and tombstones for deletions
- `MountableFS`: multi-mount namespace over a base filesystem plus sibling mount points, with synthetic parent directories and path routing handled inside the backend
- `SnapshotFS`: deterministic read-only clone of another filesystem for tests and replay fixtures

Backend boundary for the current implementation:

- `vsh.Config.FileSystem` is the public setup boundary for session storage and starting directory; callers should not have to coordinate separate runtime knobs to mount a backend and choose the initial working directory
- `SeededMemory` and `vsh.SeededInMemoryFileSystem(...)` are the productized seed path for eager or lazy per-file session bootstrap
- `TrieFS` is an opt-in experimental backend exposed through `gbfs.Trie()` and `gbfs.SeededTrie(...)`
- the preferred shared-lower composition for read-mostly trie data is `gbfs.Reusable(gbfs.SeededTrie(...))`
- `TrieFS` is intended for static or read-mostly in-memory data and mounted datasets; it is not the default `runtime` session backend and is not the recommended path for `WithWorkspace`, `HostDirectoryFileSystem(...)`, or other live host-backed filesystem flows
- `HostFS` is an opt-in lower-layer backend exposed through `gbfs.Host(...)`; it is intended to sit underneath `gbfs.Overlay(...)`, not to replace the default in-memory runtime path
- `ReadWriteFS` is an opt-in mutable backend exposed through `gbfs.ReadWrite(...)`; it is intended for developer tooling, external test harnesses, and embedders that explicitly want host mutations
- `OverlayFS` is intended for internal session use and is exposed through `gbfs.Overlay(...)`
- `MountableFS` is an opt-in namespace backend exposed through `gbfs.Mountable(...)` and `vsh.MountableFileSystem(...)`; live `mount` and `unmount` behavior remains a concrete-backend capability rather than part of the core filesystem interface
- `SnapshotFS` is a read-only backend for deterministic fixtures and direct tests
- `SnapshotFS` is not the default `runtime` session backend because the default runtime requires a mutable filesystem for ordinary shell writes
- the common host-project workflow should be represented as a high-level runtime helper that mounts a read-only host tree under an in-memory overlay and starts the session in that mounted directory
- 最早基线的 `@ewhauser/vsh-wasm` 桥接（随机内存模型的 JS 入口）不在本仓；js/wasm 目标只保证库本体可编译。

## 12. Capability and Budget Model

vsh has no authorization layer. It is not an OS/process sandbox, and since 2026-12-17 it is not an in-process policy engine either: the `policy` package is gone, `Runtime` holds no policy or network configuration, and vsh neither admits commands nor checks paths.

### 12.1 Authorization belongs to injected capabilities

Each capability instance the caller injects is the single authority for its own domain:

- filesystem: the injected `fs.FileSystem` decides every read, write, metadata and traversal question, including symlink semantics; `CommandFS` only resolves paths against the invocation cwd, forwards the call and records tracing
- network: `curl` exists only when the caller registers `vsh.NewCurl(client)`; that `network.Client` decides what may be reached (allowlists, methods, redirect revalidation, private ranges, response size); vsh holds no URL allowlist and no ambient network access
- external programs: a caller-provided command implementation decides whether and how a physical program runs; vsh never runs a host program itself and never falls through to one
- command registry: unregistered names fail with `127`; vsh does not search the host `PATH`

Consequences the embedder can rely on:

- one access has exactly one authority: vsh does not pre-check a path, resolve it a second time, or keep a cached copy of a decision
- denials are ordinary errors from the injected capability; vsh does not swallow them and does not downgrade them into silent success
- changing a rule means changing the injected instance (or the snapshot it reads); nothing in vsh needs to be reconfigured or reloaded

### 12.2 Execution budgets

What remains inside vsh are shell-implementation resource budgets, defined in the `limits` package and configured with `WithLimits` / `Config.Limits`:

- maximum commands per execution
- maximum loop iterations
- maximum command substitution depth
- maximum glob operations
- stdout/stderr byte limits
- maximum file size a command may materialize (`MaxFileBytes`; a memory bound, not a storage quota)
- cancellation and timeout handling
- optional walk concurrency gate (`WithWalkPolicy`, `WalkPolicy.Gate`)

These budgets answer "how much work may one shell execution do", never "may this user touch that target". File size, storage quota, recursive directory authorization and network authorization belong to the injected filesystem, network client or platform, and must not be reintroduced as a second permission semantics through budgets.

Existing default budgets remain unless separately revised:

- maximum command count defaults to `10000` per execution
- maximum loop iterations default to `10000` per loop
- maximum command substitution depth defaults to `50` per execution
- maximum glob operations default to `100000` per execution
- stdout and stderr capture default to `1 MiB` each; file materialization defaults to `8 MiB`
- request-level timeout is opt-in, but when it fires the execution must stop with exit code `124`
- caller-driven cancellation must stop the execution with exit code `130`
- no ambient network access; `curl` is absent unless the caller registers it with a client
- no external-program capability and no host fallback by default

The `network/` package still provides the virtual HTTP client implementation: it must not inherit host proxy environment variables, and private-range blocking must be enforced during the actual dial using the same resolver surface used by the preflight URL check. Those controls govern only that client; they are not a sandbox claim for external processes, and vsh does not configure them.

### 12.3 Capability errors

Errors returned by an injected capability are propagated to the shell as command failures:

- `fs.ErrPermission` (and equivalents) map to exit status `126`; other capability errors map to `1`
- the original error text is written to stderr as a diagnostic (`ExitError` plus `StderrDiagnostic`), so a denial is visible instead of being silently dropped
- vsh does not retry, fall back to another path, or substitute a host resource after a denial

## 13. Trace Model

Tracing is opt-in at the runtime boundary.

When enabled, each execution should emit structured events such as:

- command argv after expansion
- command start and finish
- command resolution source
- file read/open/stat/readdir
- file write/create/remove/rename
- capability errors returned by the injected filesystem or network client
- working directory
- timestamps and durations
- exit code
- session identifier and execution identifier

Tracing should be useful both for debugging and for building higher-level agent tooling. The event model should favor stable, structured fields over log-style strings.

The root runtime also exposes top-level logging callbacks for `exec.start`, `stdout`, `stderr`, `exec.finish`, and `exec.error`. Logging is callback-only and does not add new fields to `ExecutionResult`.

Implementation detail for the current runtime:

- the schema is project-owned and versioned as `vsh.trace.v1`
- the core runtime does not adopt OpenTelemetry as its event schema or transport contract
- tracing is disabled by default; `ExecutionResult.Events` is empty unless the embedder enables tracing
- `TraceRedacted` is the recommended default and redacts secret-bearing argv values before events are returned or emitted
- `TraceRaw` preserves full argv and path metadata and is unsafe unless the embedder controls sinks and retention
- interactive executions only emit trace callbacks; they do not return events
- every event carries `session_id` and `execution_id`
- redacted events set `redacted=true`
- command events carry `resolved_name`, `resolved_path`, and `resolution_source`
- vsh emits no policy events; a denial surfaces as a command failure with an stderr diagnostic, plus the file-access events above when tracing is on
- file mutations emit `file.mutation` events alongside lower-level file access events when useful
- the trace schema should grow by additive fields and new event kinds rather than by overloading free-form messages

## 14. Error Handling

Errors fall into four categories:

1. parse errors
2. capability errors returned by injected implementations (filesystem denials, network denials, external-program failures)
3. command-level execution failures
4. internal runtime errors
