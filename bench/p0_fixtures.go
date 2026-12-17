package bench

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/veypi/vsh"
	gbfs "github.com/veypi/vsh/fs"
)

type cloneFactory struct{ base gbfs.FileSystem }

func (f cloneFactory) New(context.Context) (gbfs.FileSystem, error) {
	return cloneFileSystem(f.base)
}

func cloneFileSystem(filesystem gbfs.FileSystem) (gbfs.FileSystem, error) {
	switch base := filesystem.(type) {
	case *gbfs.MemoryFS:
		return base.Clone(), nil
	case *gbfs.TrieFS:
		return base.Clone(), nil
	default:
		return nil, fmt.Errorf("backend %T does not expose Clone", filesystem)
	}
}

func runtimeWithCloneFixture(backend string, files []fixtureFile) (*vsh.Runtime, error) {
	base, err := newOrderedFactory(backend, files).New(context.Background())
	if err != nil {
		return nil, err
	}
	return runtimeWithFactory(cloneFactory{base: base})
}

func smallFileFixture(backend string) (gbfs.Factory, string, int64) {
	content := strings.Repeat("small file payload\n", 16)
	return newBackendFactory(backend, []fixtureFile{{name: "/bench/small/file.txt", content: content}}), "/bench/small/file.txt", int64(len(content))
}

func wideDirFixture(backend string) (gbfs.Factory, string, int) {
	files := make([]fixtureFile, 0, 4096)
	for i := range 4096 {
		files = append(files, fixtureFile{name: fmt.Sprintf("/bench/wide/file%04d.txt", i), content: "wide\n"})
	}
	return newBackendFactory(backend, files), "/bench/wide", len(files)
}

func deepReadDirFixture(backend string) (gbfs.Factory, string, int) {
	parts := []string{"/bench/readdir-deep"}
	for i := range 24 {
		parts = append(parts, fmt.Sprintf("seg%02d", i))
	}
	directory := path.Join(parts...)
	files := make([]fixtureFile, 0, 32)
	for i := range 32 {
		files = append(files, fixtureFile{name: path.Join(directory, fmt.Sprintf("file%02d.txt", i)), content: "deep\n"})
	}
	return newBackendFactory(backend, files), directory, len(files)
}

func symlinkChainFixture(backend string) (gbfs.Factory, string, string) {
	files := []fixtureFile{{name: "/bench/symlink/target.txt", content: "symlink target\n"}}
	previous := "target.txt"
	for i := range 16 {
		name := fmt.Sprintf("/bench/symlink/link%02d", i)
		files = append(files, fixtureFile{name: name, linkTarget: previous})
		previous = path.Base(name)
	}
	return newBackendFactory(backend, files), "/bench/symlink/link15", "/bench/symlink/target.txt"
}

func renameRemoveFixture(backend string) gbfs.Factory {
	files := make([]fixtureFile, 0, 160)
	for dir := range 16 {
		for file := range 10 {
			files = append(files, fixtureFile{
				name: fmt.Sprintf("/bench/rename/src/dir%02d/file%03d.txt", dir, file), content: "rename payload\n",
			})
		}
	}
	return newBackendFactory(backend, files)
}

func cloneFixture(backend string) (orderedFactory, int) {
	files := make([]fixtureFile, 0, 200)
	for dir := range 10 {
		for file := range 20 {
			files = append(files, fixtureFile{
				name: fmt.Sprintf("/bench/clone/dir%02d/file%03d.txt", dir, file), content: "clone payload\n",
			})
		}
	}
	return newOrderedFactory(backend, files), len(files)
}

func findTreeFixtureBackend(backend string) (orderedFactory, int64) {
	files := make([]fixtureFile, 0, 1000)
	var pathBytes int64
	for i := range 1000 {
		name := fmt.Sprintf("/bench/tree/dir%02d/sub%02d/file%04d.txt", i%25, i%10, i)
		files = append(files, fixtureFile{name: name, content: fmt.Sprintf("find-target-%04d\n", i)})
		pathBytes += int64(len(name))
	}
	return newOrderedFactory(backend, files), pathBytes
}

func sortUniqFixtureBackend(backend string) (orderedFactory, int64) {
	var body strings.Builder
	for repeat := 3; repeat >= 0; repeat-- {
		for i := 4999; i >= 0; i-- {
			fmt.Fprintf(&body, "value-%04d\n", i)
		}
	}
	content := body.String()
	return newOrderedFactory(backend, []fixtureFile{{name: "/bench/sort/input.txt", content: content}}), int64(len(content))
}

func grepSearchFixture() ([]fixtureFile, int64, int64) {
	files := make([]fixtureFile, 0, 200)
	var contentBytes, pathBytes int64
	for i := range 200 {
		var body strings.Builder
		for line := range 250 {
			if line == 125 && i < 40 {
				body.WriteString("needle benchmark target\n")
				continue
			}
			fmt.Fprintf(&body, "file-%03d line-%03d alpha beta gamma\n", i, line)
		}
		name := fmt.Sprintf("/bench/search/group%02d/file%03d.txt", i%20, i)
		content := body.String()
		files = append(files, fixtureFile{name: name, content: content})
		contentBytes += int64(len(content))
		pathBytes += int64(len(name))
	}
	return files, contentBytes, pathBytes
}

func archiveFixture() ([]fixtureFile, int64) {
	files := make([]fixtureFile, 0, 200)
	var totalBytes int64
	for i := range 200 {
		pattern := fmt.Sprintf("archive-file-%03d-", i)
		content := strings.Repeat(pattern, 20480/len(pattern)+1)[:20480]
		files = append(files, fixtureFile{name: fmt.Sprintf("/workspace/archive/dir%02d/file%03d.txt", i%20, i), content: content})
		totalBytes += int64(len(content))
	}
	return files, totalBytes
}

func codebaseExplorationFixture() ([]fixtureFile, int64) {
	files := make([]fixtureFile, 0, 300)
	var totalBytes int64
	for i := range 300 {
		todo := ""
		if i < 30 {
			todo = fmt.Sprintf("// TODO: review benchmark file %03d\n", i)
		}
		content := fmt.Sprintf("package pkg%02d\n%sfunc File%03d() int { return %d }\n", i%12, todo, i, i)
		files = append(files, fixtureFile{name: fmt.Sprintf("/home/agent/project/src/pkg%02d/file%03d.go", i%12, i), content: content})
		totalBytes += int64(len(content))
	}
	return files, totalBytes
}

func refactorPreparationFixture() ([]fixtureFile, int64) {
	files := make([]fixtureFile, 0, 440)
	var totalBytes int64
	for i := range 400 {
		content := fmt.Sprintf("module-%03d\npayload-%03d\n", i, i)
		files = append(files, fixtureFile{name: fmt.Sprintf("/home/agent/project/src/module%02d/file%03d.txt", i%20, i), content: content})
		totalBytes += int64(len(content))
	}
	for i := range 40 {
		content := fmt.Sprintf("# Note %02d\nTODO: follow up on item %02d\n", i, i)
		files = append(files, fixtureFile{name: fmt.Sprintf("/home/agent/project/docs/note%02d.md", i), content: content})
		totalBytes += int64(len(content))
	}
	return files, totalBytes
}
