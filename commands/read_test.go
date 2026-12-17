package commands

import (
	"context"
	"errors"
	stdfs "io/fs"
	"os"
	"strings"
	"testing"

	gbfs "github.com/veypi/vsh/fs"
	"github.com/veypi/vsh/limits"
)

func TestReadAllEnforcesMaxFileBytes(t *testing.T) {
	t.Parallel()
	inv := &Invocation{
		Limits: limits.Limits{MaxFileBytes: 3},
	}

	_, err := ReadAll(context.Background(), inv, strings.NewReader("abcd"))
	if err == nil {
		t.Fatal("ReadAll() error = nil, want max-file-bytes failure")
	}
	if code, ok := ExitCode(err); !ok || code != 1 {
		t.Fatalf("ExitCode(err) = (%d, %v), want (1, true)", code, ok)
	}
	if got, ok := DiagnosticMessage(err); !ok || got != "input exceeds maximum file size of 3 bytes" {
		t.Fatalf("DiagnosticMessage(err) = (%q, %v), want (%q, true)", got, ok, "input exceeds maximum file size of 3 bytes")
	}
}

func TestReadAllStdinUsesInvocationStdin(t *testing.T) {
	t.Parallel()
	inv := &Invocation{
		Stdin:  strings.NewReader("abc"),
		Limits: limits.Limits{MaxFileBytes: 3},
	}

	data, err := ReadAllStdin(context.Background(), inv)
	if err != nil {
		t.Fatalf("ReadAllStdin() error = %v", err)
	}
	if got := string(data); got != "abc" {
		t.Fatalf("ReadAllStdin() = %q, want %q", got, "abc")
	}
}

func TestCommandFSReadFileEnforcesMaxFileBytes(t *testing.T) {
	t.Parallel()
	mem := gbfs.NewMemory()
	file, err := mem.OpenFile(context.Background(), "/input.txt", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile() error = %v", err)
	}
	if _, err := file.Write([]byte("abcd")); err != nil {
		_ = file.Close()
		t.Fatalf("Write() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	inv := NewInvocation(&InvocationOptions{
		FileSystem: mem,
	})
	inv.Limits.MaxFileBytes = 3
	inv.FS.limits = inv.Limits

	_, err = inv.FS.ReadFile(context.Background(), "/input.txt")
	if err == nil {
		t.Fatal("ReadFile() error = nil, want max-file-bytes failure")
	}
	if code, ok := ExitCode(err); !ok || code != 1 {
		t.Fatalf("ExitCode(err) = (%d, %v), want (1, true)", code, ok)
	}
	if got, ok := DiagnosticMessage(err); !ok || got != "input exceeds maximum file size of 3 bytes" {
		t.Fatalf("DiagnosticMessage(err) = (%q, %v), want (%q, true)", got, ok, "input exceeds maximum file size of 3 bytes")
	}
}

// denyCreateFS 模拟注入的文件系统拒绝带写意图的创建：授权只由 FS 决定，
// CommandFS 只透传错误。
type denyCreateFS struct {
	gbfs.FileSystem
	denied string
}

func (f denyCreateFS) OpenFile(ctx context.Context, name string, flag int, perm stdfs.FileMode) (gbfs.File, error) {
	if name == f.denied && flag&(os.O_CREATE|os.O_WRONLY|os.O_RDWR) != 0 {
		return nil, &os.PathError{Op: "open", Path: name, Err: stdfs.ErrPermission}
	}
	return f.FileSystem.OpenFile(ctx, name, flag, perm)
}

func TestCommandFSOpenFileCreatePropagatesFilesystemPermission(t *testing.T) {
	t.Parallel()

	mem := gbfs.NewMemory()
	inv := NewInvocation(&InvocationOptions{
		FileSystem: denyCreateFS{FileSystem: mem, denied: "/escape.txt"},
	})

	_, err := inv.FS.OpenFile(context.Background(), "/escape.txt", os.O_CREATE|os.O_RDONLY, 0o644)
	if err == nil {
		t.Fatal("OpenFile() error = nil, want filesystem permission denial")
	}
	if !errors.Is(err, stdfs.ErrPermission) {
		t.Fatalf("OpenFile() error = %v, want fs.ErrPermission", err)
	}
	if code, ok := ExitCode(err); !ok || code != 126 {
		t.Fatalf("ExitCode(err) = (%d, %v), want (126, true)", code, ok)
	}
	if _, statErr := mem.Stat(context.Background(), "/escape.txt"); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Stat(/escape.txt) error = %v, want not-exist", statErr)
	}
}
