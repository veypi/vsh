// Package commands provides the stable command authoring and registry API for
// vsh.
//
// Most embedders should construct and run sandboxes through the root
// `github.com/veypi/vsh` package and only import commands when they need
// to:
//
//   - implement custom commands
//   - customize a command registry
//   - reuse vsh's command-spec parsing, bounded-read helpers, and
//     invocation helpers
//
// vsh's shipped command implementations live under internal/ and are not part
// of this package's public API.
//
// The usual extension flow is:
//
//   - define a command with [DefineCommand] or a type that implements [Command]
//   - read stdin or files with [ReadAll], [ReadAllStdin], or [CommandFS.ReadFile]
//   - access the sandboxed filesystem through [Invocation.FS]
//   - use [Invocation.Exec] instead of subprocess APIs; network access belongs
//     to a command instance that closes over the caller's client
//   - register commands with [NewRegistry] and pass that registry to the root
//     vsh runtime
//
// A minimal custom command looks like:
//
//	registry := commands.NewRegistry(
//		commands.DefineCommand("upper", func(ctx context.Context, inv *commands.Invocation) error {
//			data, err := commands.ReadAllStdin(ctx, inv)
//			if err != nil {
//				return err
//			}
//			_, err = inv.Stdout.Write(bytes.ToUpper(data))
//			return err
//		}),
//	)
//
// The package is intentionally capability-oriented. Custom commands should
// prefer [Invocation], [CommandFS], and the shared helpers in this package over
// direct use of host APIs so tracing and size limits stay consistent with
// built-in commands. Authorization is not part of this package: what a command
// may reach is decided by the filesystem and the command instances the caller
// injects.
package commands
