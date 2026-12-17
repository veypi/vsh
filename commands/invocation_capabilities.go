package commands

import (
	"context"
	"errors"
	"io"
	stdfs "io/fs"
	"maps"
	"os"
	"time"

	gbfs "github.com/veypi/vsh/fs"
	"github.com/veypi/vsh/limits"
	"github.com/veypi/vsh/trace"
)

// File access actions recorded in trace events. They describe what a command
// attempted and carry no authorization meaning: whether an operation is
// permitted is decided solely by the injected filesystem.
const (
	fileActionRead     = "read"
	fileActionWrite    = "write"
	fileActionStat     = "stat"
	fileActionLstat    = "lstat"
	fileActionReadlink = "readlink"
	fileActionReadDir  = "readdir"
	fileActionMkdir    = "mkdir"
	fileActionRemove   = "remove"
	fileActionRename   = "rename"
)

// InvocationOptions describes the capability set used to build an [Invocation].
//
// Most embedders will not construct these directly in production code; they are
// mainly useful for tests, integration helpers, and custom runtime wiring.
type InvocationOptions struct {
	// Argv0 is an optional presentation override, never a command identity.
	Argv0                 *string
	Args                  []string
	Env                   map[string]string
	Cwd                   string
	Stdin                 io.Reader
	Stdout                io.Writer
	Stderr                io.Writer
	Now                   func() time.Time
	SetTime               func(time.Time) error
	FileSystem            gbfs.FileSystem
	Limits                limits.Limits
	Trace                 trace.Recorder
	Exec                  func(context.Context, *ExecutionRequest) (*ExecutionResult, error)
	Interact              func(context.Context, *InteractiveRequest) (*InteractiveResult, error)
	WalkPolicy            *WalkPolicy
	LookupCommand         LookupCommandFunc
	GetRegisteredCommands func() []string
	ResultAttrs           *ResultAttrs
}

// CommandFS resolves command paths against the invocation's working directory,
// forwards every operation to the injected filesystem, and records file access
// tracing. It performs no authorization of its own.
type CommandFS struct {
	cwd    string
	fsys   gbfs.FileSystem
	trace  trace.Recorder
	limits limits.Limits
}

// NewInvocation constructs an [Invocation] from explicit capabilities.
func NewInvocation(opts *InvocationOptions) *Invocation {
	if opts == nil {
		opts = &InvocationOptions{}
	}
	getCommands := opts.GetRegisteredCommands
	if getCommands == nil {
		getCommands = func() []string { return nil }
	}

	resultAttrs := opts.ResultAttrs
	if resultAttrs == nil {
		resultAttrs = NewResultAttrs()
	}
	inv := &Invocation{
		Argv0:                 opts.Argv0,
		Args:                  append([]string(nil), opts.Args...),
		Env:                   cloneEnv(opts.Env),
		Cwd:                   gbfs.Resolve("/", opts.Cwd),
		Stdin:                 opts.Stdin,
		Stdout:                opts.Stdout,
		Stderr:                opts.Stderr,
		now:                   opts.Now,
		setTime:               opts.SetTime,
		Exec:                  opts.Exec,
		Interact:              opts.Interact,
		LookupCommand:         opts.LookupCommand,
		GetRegisteredCommands: getCommands,
		WalkPolicy:            opts.WalkPolicy,
		Limits:                opts.Limits,
		resultAttrs:           resultAttrs,
		trace:                 opts.Trace,
	}
	inv.FS = &CommandFS{
		cwd:    inv.Cwd,
		fsys:   opts.FileSystem,
		trace:  opts.Trace,
		limits: opts.Limits,
	}
	return inv
}

// Resolve resolves name against the invocation's virtual working directory.
func (fs *CommandFS) Resolve(name string) string {
	if fs == nil {
		return gbfs.Clean(name)
	}
	return gbfs.Resolve(fs.cwd, name)
}

// Open opens name for reading.
func (fs *CommandFS) Open(ctx context.Context, name string) (gbfs.File, error) {
	abs, err := fs.prepare(fileActionRead, name)
	if err != nil {
		return nil, err
	}
	file, err := fs.raw().Open(ctx, abs)
	if err != nil {
		return nil, wrapCommandError(err)
	}
	return file, nil
}

// ReadFile reads the entire file contents of name while enforcing MaxFileBytes.
func (fs *CommandFS) ReadFile(ctx context.Context, name string) ([]byte, error) {
	file, err := fs.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	return readAllWithLimit(ctx, file, fs.maxFileBytes())
}

// OpenFile opens name with the supplied flags.
func (fs *CommandFS) OpenFile(ctx context.Context, name string, flag int, perm stdfs.FileMode) (gbfs.File, error) {
	abs := fs.Resolve(name)
	if canRead := flag&(os.O_WRONLY|os.O_RDWR) != os.O_WRONLY; canRead {
		if err := fs.check(fileActionRead, abs); err != nil {
			return nil, err
		}
	}
	if openFileHasWriteIntent(flag) {
		if err := fs.check(fileActionWrite, abs); err != nil {
			return nil, err
		}
	}
	file, err := fs.raw().OpenFile(ctx, abs, flag, perm)
	if err != nil {
		return nil, wrapCommandError(err)
	}
	return file, nil
}

func openFileHasWriteIntent(flag int) bool {
	if flag&(os.O_WRONLY|os.O_RDWR) != 0 {
		return true
	}
	return flag&(os.O_APPEND|os.O_CREATE|os.O_TRUNC) != 0
}

// Stat returns file info for name.
func (fs *CommandFS) Stat(ctx context.Context, name string) (stdfs.FileInfo, error) {
	abs, err := fs.prepare(fileActionStat, name)
	if err != nil {
		return nil, err
	}
	info, err := fs.raw().Stat(ctx, abs)
	if err != nil {
		return nil, wrapCommandError(err)
	}
	return info, nil
}

// Lstat returns file info for name without following the final path element.
func (fs *CommandFS) Lstat(ctx context.Context, name string) (stdfs.FileInfo, error) {
	abs, err := fs.prepare(fileActionLstat, name)
	if err != nil {
		return nil, err
	}
	info, err := fs.raw().Lstat(ctx, abs)
	if err != nil {
		return nil, wrapCommandError(err)
	}
	return info, nil
}

// ReadDir reads directory entries for name.
func (fs *CommandFS) ReadDir(ctx context.Context, name string) ([]stdfs.DirEntry, error) {
	abs, err := fs.prepare(fileActionReadDir, name)
	if err != nil {
		return nil, err
	}
	entries, err := fs.raw().ReadDir(ctx, abs)
	if err != nil {
		return nil, wrapCommandError(err)
	}
	return entries, nil
}

// Readlink reads the target of the symlink at name.
func (fs *CommandFS) Readlink(ctx context.Context, name string) (string, error) {
	abs, err := fs.prepare(fileActionReadlink, name)
	if err != nil {
		return "", err
	}
	target, err := fs.raw().Readlink(ctx, abs)
	if err != nil {
		return "", wrapCommandError(err)
	}
	return target, nil
}

// Realpath resolves name to its canonical path as reported by the filesystem.
func (fs *CommandFS) Realpath(ctx context.Context, name string) (string, error) {
	abs, err := fs.prepare(fileActionStat, name)
	if err != nil {
		return "", err
	}
	resolved, err := fs.raw().Realpath(ctx, abs)
	if err != nil {
		return "", wrapCommandError(err)
	}
	return resolved, nil
}

// Symlink creates linkName pointing at target.
func (fs *CommandFS) Symlink(ctx context.Context, target, linkName string) error {
	linkAbs, err := fs.prepare(fileActionWrite, linkName)
	if err != nil {
		return err
	}
	if err := fs.raw().Symlink(ctx, target, linkAbs); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "symlink", linkAbs, target, linkAbs)
	return nil
}

// Link creates a hard link from oldName to newName.
func (fs *CommandFS) Link(ctx context.Context, oldName, newName string) error {
	oldAbs, err := fs.prepare(fileActionRead, oldName)
	if err != nil {
		return err
	}
	newAbs, err := fs.prepare(fileActionWrite, newName)
	if err != nil {
		return err
	}
	if err := fs.raw().Link(ctx, oldAbs, newAbs); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "link", newAbs, oldAbs, newAbs)
	return nil
}

// Chown changes file ownership.
func (fs *CommandFS) Chown(ctx context.Context, name string, uid, gid uint32, follow bool) error {
	abs, err := fs.prepare(fileActionWrite, name)
	if err != nil {
		return err
	}
	if err := fs.raw().Chown(ctx, abs, uid, gid, follow); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "chown", abs, abs, abs)
	return nil
}

// Chmod changes file mode bits.
func (fs *CommandFS) Chmod(ctx context.Context, name string, mode stdfs.FileMode) error {
	abs, err := fs.prepare(fileActionWrite, name)
	if err != nil {
		return err
	}
	if err := fs.raw().Chmod(ctx, abs, mode); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "chmod", abs, abs, abs)
	return nil
}

type lchtimesCapable interface {
	Lchtimes(context.Context, string, time.Time, time.Time) error
}

// Chtimes updates file timestamps.
func (fs *CommandFS) Chtimes(ctx context.Context, name string, atime, mtime time.Time) error {
	abs, err := fs.prepare(fileActionWrite, name)
	if err != nil {
		return err
	}
	if err := fs.raw().Chtimes(ctx, abs, atime, mtime); err != nil {
		return wrapCommandError(err)
	}
	return nil
}

// Lchtimes updates file timestamps without following the final symlink.
func (fs *CommandFS) Lchtimes(ctx context.Context, name string, atime, mtime time.Time) error {
	abs, err := fs.prepare(fileActionWrite, name)
	if err != nil {
		return err
	}
	raw, ok := fs.raw().(lchtimesCapable)
	if !ok {
		return fs.Chtimes(ctx, abs, atime, mtime)
	}
	if err := raw.Lchtimes(ctx, abs, atime, mtime); err != nil {
		return wrapCommandError(err)
	}
	return nil
}

// MkdirAll creates name and any missing parents.
func (fs *CommandFS) MkdirAll(ctx context.Context, name string, perm stdfs.FileMode) error {
	abs, err := fs.prepare(fileActionMkdir, name)
	if err != nil {
		return err
	}
	if err := fs.raw().MkdirAll(ctx, abs, perm); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "mkdir", abs, "", "")
	return nil
}

// Mkfifo creates a named pipe.
func (fs *CommandFS) Mkfifo(ctx context.Context, name string, perm stdfs.FileMode) error {
	abs, err := fs.prepare(fileActionWrite, name)
	if err != nil {
		return err
	}
	fifoFS, ok := fs.raw().(gbfs.FIFOFileSystem)
	if !ok {
		return wrapCommandError(&os.PathError{Op: "mkfifo", Path: abs, Err: stdfs.ErrPermission})
	}
	if err := fifoFS.Mkfifo(ctx, abs, perm); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "mkfifo", abs, "", "")
	return nil
}

// Remove removes name.
func (fs *CommandFS) Remove(ctx context.Context, name string, recursive bool) error {
	abs, err := fs.prepare(fileActionRemove, name)
	if err != nil {
		return err
	}
	if err := fs.raw().Remove(ctx, abs, recursive); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "remove", abs, abs, "")
	return nil
}

// Rename renames oldName to newName.
func (fs *CommandFS) Rename(ctx context.Context, oldName, newName string) error {
	oldAbs, err := fs.prepare(fileActionRename, oldName)
	if err != nil {
		return err
	}
	newAbs, err := fs.prepare(fileActionRename, newName)
	if err != nil {
		return err
	}
	if err := fs.raw().Rename(ctx, oldAbs, newAbs); err != nil {
		return wrapCommandError(err)
	}
	recordFileMutation(fs.trace, "rename", newAbs, oldAbs, newAbs)
	return nil
}

// Getwd returns the invocation's virtual working directory.
func (fs *CommandFS) Getwd() string {
	if fs == nil {
		return "/"
	}
	return fs.cwd
}

// Chdir updates the invocation's virtual working directory.
func (fs *CommandFS) Chdir(name string) error {
	fs.cwd = fs.Resolve(name)
	return nil
}

func (fs *CommandFS) raw() gbfs.FileSystem {
	return fs.fsys
}

func (fs *CommandFS) maxFileBytes() int64 {
	if fs == nil {
		return 0
	}
	return fs.limits.MaxFileBytes
}

func (fs *CommandFS) prepare(action, name string) (string, error) {
	abs := fs.Resolve(name)
	if err := fs.check(action, abs); err != nil {
		return "", err
	}
	return abs, nil
}

func (fs *CommandFS) check(action, abs string) error {
	if fs == nil || fs.fsys == nil {
		return &ExitError{Code: 1, Err: errors.New("command filesystem not available")}
	}
	if fs.trace != nil {
		fs.trace.Record(&trace.Event{
			Kind: trace.EventFileAccess,
			File: &trace.FileEvent{
				Action: action,
				Path:   abs,
			},
		})
	}
	return nil
}

// fsDiagnostic 让解释器把注入 FS 的错误打印到 stderr（拒绝与失败不静默），
// 同时保留原始错误链，供命令用 errors.Is 自行判定。
type fsDiagnostic struct{ err error }

func (e *fsDiagnostic) Error() string            { return e.err.Error() }
func (e *fsDiagnostic) Unwrap() error            { return e.err }
func (e *fsDiagnostic) StderrDiagnostic() string { return e.err.Error() }

func wrapCommandError(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return err
	}
	return &ExitError{Code: exitCodeForError(err), Err: &fsDiagnostic{err: err}}
}

func cloneEnv(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	maps.Copy(dst, src)
	return dst
}
