package bench

import (
	"context"
	"io"
	"path"
	"testing"

	gbfs "github.com/veypi/vsh/fs"
)

func benchmarkFSOpenReadSmall(b *testing.B, backend string) {
	factory, target, size := smallFileFixture(backend)
	cleanupFSFactory(b, factory)
	filesystem, err := factory.New(context.Background())
	must(b, err, "create filesystem")
	ctx := context.Background()
	read := func() (int64, error) {
		file, err := filesystem.Open(ctx, target)
		if err != nil {
			return 0, err
		}
		read, readErr := io.Copy(io.Discard, file)
		closeErr := file.Close()
		if readErr != nil {
			return 0, readErr
		}
		return read, closeErr
	}
	validate := func() {
		read, err := read()
		must(b, err, "read small file")
		require(b, read == size, "read size = %d, want %d", read, size)
	}
	validate()
	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		read, err := read()
		must(b, err, "read small file")
		require(b, read == size, "read size = %d, want %d", read, size)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSReadDirWide(b *testing.B, backend string) {
	factory, directory, count := wideDirFixture(backend)
	benchmarkFSReadDir(b, factory, directory, count)
}

func benchmarkFSReadDirDeep(b *testing.B, backend string) {
	factory, directory, count := deepReadDirFixture(backend)
	benchmarkFSReadDir(b, factory, directory, count)
}

func benchmarkFSReadDir(b *testing.B, factory gbfs.Factory, directory string, count int) {
	cleanupFSFactory(b, factory)
	filesystem, err := factory.New(context.Background())
	must(b, err, "create filesystem")
	ctx := context.Background()
	validate := func() {
		entries, err := filesystem.ReadDir(ctx, directory)
		must(b, err, "read directory")
		require(b, len(entries) == count, "directory entries = %d, want %d", len(entries), count)
		seen := make(map[string]bool, len(entries))
		for _, entry := range entries {
			require(b, !entry.IsDir() && !seen[entry.Name()], "unexpected or duplicate entry %q", entry.Name())
			seen[entry.Name()] = true
		}
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		entries, err := filesystem.ReadDir(ctx, directory)
		must(b, err, "read directory")
		require(b, len(entries) == count, "directory entries = %d, want %d", len(entries), count)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSRealpathSymlink(b *testing.B, backend string) {
	factory, target, resolved := symlinkChainFixture(backend)
	cleanupFSFactory(b, factory)
	filesystem, err := factory.New(context.Background())
	must(b, err, "create filesystem")
	ctx := context.Background()
	validate := func() {
		actual, err := filesystem.Realpath(ctx, target)
		must(b, err, "resolve symlink chain")
		require(b, actual == resolved, "realpath = %q, want %q", actual, resolved)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		actual, err := filesystem.Realpath(ctx, target)
		must(b, err, "resolve symlink chain")
		require(b, actual == resolved, "realpath = %q, want %q", actual, resolved)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSParallelStat(b *testing.B, backend string) {
	factory, target, size := deepPathFixture(backend)
	cleanupFSFactory(b, factory)
	filesystem, err := factory.New(context.Background())
	must(b, err, "create filesystem")
	ctx := context.Background()
	validate := func() {
		info, err := filesystem.Stat(ctx, target)
		must(b, err, "stat deep path")
		require(b, info.Size() == size && info.Mode().IsRegular(), "unexpected deep file info")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			info, err := filesystem.Stat(ctx, target)
			must(b, err, "parallel stat deep path")
			require(b, info.Size() == size, "file size = %d, want %d", info.Size(), size)
		}
	})
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSRenameSubtree(b *testing.B, backend string) {
	factory := renameRemoveFixture(backend)
	cleanupFSFactory(b, factory)
	ctx := context.Background()
	validate := func() {
		filesystem, err := factory.New(ctx)
		must(b, err, "create rename fixture")
		must(b, filesystem.Rename(ctx, "/bench/rename/src", "/bench/rename/dst"), "rename subtree")
		count, err := countRegularFiles(ctx, filesystem, "/bench/rename/dst")
		must(b, err, "count renamed files")
		require(b, count == 160, "renamed file count = %d, want 160", count)
		_, err = filesystem.Stat(ctx, "/bench/rename/src")
		require(b, err != nil, "rename source still exists")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		filesystem, err := factory.New(ctx)
		must(b, err, "reset rename fixture")
		b.StartTimer()
		must(b, filesystem.Rename(ctx, "/bench/rename/src", "/bench/rename/dst"), "rename subtree")
		info, err := filesystem.Stat(ctx, "/bench/rename/dst/dir07/file007.txt")
		must(b, err, "stat renamed file")
		require(b, info.Mode().IsRegular(), "renamed target is not regular")
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSRemoveSubtree(b *testing.B, backend string) {
	factory := renameRemoveFixture(backend)
	cleanupFSFactory(b, factory)
	ctx := context.Background()
	validate := func() {
		filesystem, err := factory.New(ctx)
		must(b, err, "create remove fixture")
		must(b, filesystem.Remove(ctx, "/bench/rename/src", true), "remove subtree")
		_, err = filesystem.Stat(ctx, "/bench/rename/src")
		require(b, err != nil, "removed source still exists")
		_, err = filesystem.Stat(ctx, "/bench/rename")
		must(b, err, "stat remove parent")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		filesystem, err := factory.New(ctx)
		must(b, err, "reset remove fixture")
		b.StartTimer()
		must(b, filesystem.Remove(ctx, "/bench/rename/src", true), "remove subtree")
		_, err = filesystem.Stat(ctx, "/bench/rename/src")
		require(b, err != nil, "removed source still exists")
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSClone(b *testing.B, backend string) {
	factory, fileCount := cloneFixture(backend)
	base, err := factory.New(context.Background())
	must(b, err, "create clone fixture")
	ctx := context.Background()
	validate := func() {
		clone, err := cloneFileSystem(base)
		must(b, err, "clone filesystem")
		count, err := countRegularFiles(ctx, clone, "/bench/clone")
		must(b, err, "count cloned files")
		require(b, count == fileCount, "cloned file count = %d, want %d", count, fileCount)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		clone, err := cloneFileSystem(base)
		must(b, err, "clone filesystem")
		info, err := clone.Stat(ctx, "/bench/clone/dir03/file003.txt")
		must(b, err, "stat cloned file")
		require(b, info.Mode().IsRegular(), "cloned target is not regular")
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkFSSeededInit(b *testing.B, backend string) {
	const target = "/bench/seeded/target.txt"
	content := []byte("seeded target\n")
	initial := gbfs.InitialFiles{target: {Content: content, ModTime: fixtureModTime}}
	var factory gbfs.Factory
	if backend == "memory" {
		factory = gbfs.SeededMemory(initial)
	} else {
		factory = gbfs.SeededTrie(initial)
	}
	ctx := context.Background()
	validate := func() {
		filesystem, err := factory.New(ctx)
		must(b, err, "initialize seeded filesystem")
		info, err := filesystem.Stat(ctx, target)
		must(b, err, "stat seeded file")
		require(b, info.Size() == int64(len(content)) && info.ModTime().Equal(fixtureModTime), "unexpected seeded file info")
	}
	validate()
	b.SetBytes(int64(len(content)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		filesystem, err := factory.New(ctx)
		must(b, err, "initialize seeded filesystem")
		info, err := filesystem.Stat(ctx, target)
		must(b, err, "stat seeded file")
		require(b, info.Size() == int64(len(content)), "seeded file size = %d, want %d", info.Size(), len(content))
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func countRegularFiles(ctx context.Context, filesystem gbfs.FileSystem, root string) (int, error) {
	count := 0
	stack := []string{root}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := filesystem.ReadDir(ctx, current)
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			name := path.Join(current, entry.Name())
			if entry.IsDir() {
				stack = append(stack, name)
			} else {
				count++
			}
		}
	}
	return count, nil
}
