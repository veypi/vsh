package bench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	gbfs "github.com/veypi/vsh/fs"
)

func newBackendFactory(backend string, files []fixtureFile) gbfs.Factory {
	switch backend {
	case "host-backed", "overlay", "readwrite":
		ordered := newOrderedFactory("memory", files).files
		return &hostFixtureFactory{backend: backend, files: ordered}
	default:
		return newOrderedFactory(backend, files)
	}
}

// hostFixtureFactory replaces the previous temporary tree on every New. This
// gives write benchmarks a clean fixture without accumulating per-iteration dirs.
type hostFixtureFactory struct {
	mu      sync.Mutex
	backend string
	files   []fixtureFile
	root    string
}

func (f *hostFixtureFactory) New(context.Context) (gbfs.FileSystem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.root != "" {
		if err := os.RemoveAll(f.root); err != nil {
			return nil, fmt.Errorf("remove previous host fixture: %w", err)
		}
		f.root = ""
	}
	root, err := os.MkdirTemp("", "vsh-bench-host-*")
	if err != nil {
		return nil, err
	}
	f.root = root
	for _, fixture := range f.files {
		name := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(fixture.name, "/")))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir host fixture: %w", err)
		}
		if fixture.linkTarget != "" {
			if err := os.Symlink(fixture.linkTarget, name); err != nil {
				return nil, fmt.Errorf("create host symlink %s: %w", fixture.name, err)
			}
			continue
		}
		if err := os.WriteFile(name, []byte(fixture.content), 0o644); err != nil {
			return nil, fmt.Errorf("write host fixture %s: %w", fixture.name, err)
		}
		if err := os.Chtimes(name, fixtureModTime, fixtureModTime); err != nil {
			return nil, fmt.Errorf("chtimes host fixture %s: %w", fixture.name, err)
		}
	}
	switch f.backend {
	case "host-backed":
		return gbfs.NewHost(gbfs.HostOptions{Root: root, VirtualRoot: "/"})
	case "overlay":
		lower, err := gbfs.NewHost(gbfs.HostOptions{Root: root, VirtualRoot: "/"})
		if err != nil {
			return nil, err
		}
		return gbfs.NewOverlay(lower), nil
	case "readwrite":
		return gbfs.NewReadWrite(gbfs.ReadWriteOptions{Root: root})
	default:
		return nil, fmt.Errorf("unsupported host fixture backend %q", f.backend)
	}
}

func (f *hostFixtureFactory) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.root == "" {
		return nil
	}
	err := os.RemoveAll(f.root)
	f.root = ""
	return err
}

func cleanupFSFactory(b *testing.B, factory gbfs.Factory) {
	b.Helper()
	if closer, ok := factory.(interface{ Close() error }); ok {
		b.Cleanup(func() {
			if err := closer.Close(); err != nil {
				b.Errorf("cleanup host fixture: %v", err)
			}
		})
	}
}
