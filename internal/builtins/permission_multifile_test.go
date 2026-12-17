package builtins_test

import (
	"context"
	stdfs "io/fs"
	"os"
	"strings"
	"testing"

	gbfs "github.com/veypi/vsh/fs"
)

type permissionDeniedInputFS struct {
	gbfs.FileSystem
}

func (f *permissionDeniedInputFS) Open(ctx context.Context, name string) (gbfs.File, error) {
	if gbfs.Clean(name) == "/denied.txt" {
		return nil, &stdfs.PathError{Op: "open", Path: name, Err: stdfs.ErrPermission}
	}
	return f.FileSystem.Open(ctx, name)
}

func (f *permissionDeniedInputFS) OpenFile(ctx context.Context, name string, flag int, perm stdfs.FileMode) (gbfs.File, error) {
	if gbfs.Clean(name) == "/denied.txt" && flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return nil, &stdfs.PathError{Op: "open", Path: name, Err: stdfs.ErrPermission}
	}
	return f.FileSystem.OpenFile(ctx, name, flag, perm)
}

func TestPermissionDeniedInputIsNotCommandAdmission(t *testing.T) {
	factory := gbfs.FactoryFunc(func(ctx context.Context) (gbfs.FileSystem, error) {
		memory := gbfs.NewMemory()
		for name, body := range map[string]string{"/denied.txt": "secret\n", "/good.txt": "good\n"} {
			file, err := memory.OpenFile(ctx, name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return nil, err
			}
			if _, err := file.Write([]byte(body)); err != nil {
				return nil, err
			}
			if err := file.Close(); err != nil {
				return nil, err
			}
		}
		return &permissionDeniedInputFS{FileSystem: memory}, nil
	})
	session := newSession(t, &Config{FileSystem: CustomFileSystem(factory, "/")})

	cat := mustExecSession(t, session, "cat /denied.txt /good.txt\n")
	if cat.ExitCode != 1 || cat.Stdout != "good\n" || !strings.Contains(cat.Stderr, "permission denied") {
		t.Fatalf("cat exit=%d stdout=%q stderr=%q", cat.ExitCode, cat.Stdout, cat.Stderr)
	}

	// comm cannot compare without both inputs, but a file read denial is an
	// ordinary input failure (1), not whole-command admission denial (126).
	comm := mustExecSession(t, session, "comm /denied.txt /good.txt\n")
	if comm.ExitCode != 1 || comm.Stdout != "" || !strings.Contains(comm.Stderr, "permission denied") {
		t.Fatalf("comm exit=%d stdout=%q stderr=%q", comm.ExitCode, comm.Stdout, comm.Stderr)
	}
}
