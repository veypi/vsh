package bench

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	gbfs "github.com/veypi/vsh/fs"
)

var fixtureModTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type fixtureFile struct {
	name       string
	content    string
	linkTarget string
}

type orderedFactory struct {
	backend string
	files   []fixtureFile
}

func newOrderedFactory(backend string, files []fixtureFile) orderedFactory {
	ordered := append([]fixtureFile(nil), files...)
	slices.SortFunc(ordered, func(a, b fixtureFile) int { return strings.Compare(a.name, b.name) })
	return orderedFactory{backend: backend, files: ordered}
}

// New deliberately writes an ordered slice instead of passing a map to a seeded
// factory: map iteration order is not a deterministic fixture property.
func (f orderedFactory) New(ctx context.Context) (gbfs.FileSystem, error) {
	var filesystem gbfs.FileSystem
	switch f.backend {
	case "memory":
		filesystem = gbfs.NewMemory()
	case "trie":
		filesystem = gbfs.NewTrie()
	case "mountable":
		filesystem = gbfs.NewMountable(gbfs.NewMemory())
	default:
		return nil, fmt.Errorf("unsupported ordered fixture backend %q", f.backend)
	}
	for _, dir := range []string{"/home/agent", "/tmp"} {
		if err := filesystem.MkdirAll(ctx, dir, 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", dir, err)
		}
	}
	for _, fixture := range f.files {
		if err := filesystem.MkdirAll(ctx, path.Dir(fixture.name), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", path.Dir(fixture.name), err)
		}
		if fixture.linkTarget != "" {
			if err := filesystem.Symlink(ctx, fixture.linkTarget, fixture.name); err != nil {
				return nil, fmt.Errorf("symlink %s: %w", fixture.name, err)
			}
			continue
		}
		file, err := filesystem.OpenFile(ctx, fixture.name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, fmt.Errorf("create %s: %w", fixture.name, err)
		}
		_, writeErr := io.WriteString(file, fixture.content)
		closeErr := file.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("write %s: %w", fixture.name, writeErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close %s: %w", fixture.name, closeErr)
		}
		if err := filesystem.Chtimes(ctx, fixture.name, fixtureModTime, fixtureModTime); err != nil {
			return nil, fmt.Errorf("chtimes %s: %w", fixture.name, err)
		}
	}
	return filesystem, nil
}

func deepPathFixture(backend string) (gbfs.Factory, string, int64) {
	parts := make([]string, 0, 25)
	parts = append(parts, "/bench/deep")
	for i := range 24 {
		parts = append(parts, fmt.Sprintf("seg%02d", i))
	}
	target := path.Join(append(parts, "target.txt")...)
	content := "deep target\n"
	return newBackendFactory(backend, []fixtureFile{{name: target, content: content}}), target, int64(len(content))
}

func parserFixture(lines int) string {
	var script strings.Builder
	for i := range lines {
		fmt.Fprintf(&script, "echo benchmark-%04d\n", i)
	}
	return script.String()
}
