package bench

import (
	"bytes"
	"context"
	"fmt"
	"io"
	stdfs "io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/veypi/vsh/shell/expand"
	"github.com/veypi/vsh/shell/syntax"
)

var iterationSink int

func benchmarkParseScript(b *testing.B, lines int) {
	source := parserFixture(lines)
	reader := strings.NewReader(source)
	parser := syntax.NewParser()
	parse := func() (*syntax.File, error) {
		reader.Reset(source)
		return parser.Parse(reader, "benchmark.sh")
	}
	validate := func() {
		file, err := parse()
		must(b, err, "parse")
		must(b, validateParsedScript(file, lines), "validate parsed script")
	}
	validate()
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		file, err := parse()
		must(b, err, "parse")
		require(b, len(file.Stmts) == lines, "statement count = %d, want %d", len(file.Stmts), lines)
		parsedFileSink = file
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

const deepNestedScript = `benchmark_fn() {
  for outer in a b c; do
    for inner in x y; do
      if test -n "$inner"; then
        while false; do
          printf '%s\n' "$(printf '%s' "$outer-$inner")"
        done
      fi
    done
  done
}
benchmark_fn one two <<EOF
$(printf 'heredoc')
EOF
`

func benchmarkParseDeepNested(b *testing.B) {
	validate := func() {
		file, err := syntax.NewParser().Parse(strings.NewReader(deepNestedScript), "nested.sh")
		must(b, err, "parse deep nested script")
		require(b, len(file.Stmts) == 2, "statement count = %d, want 2", len(file.Stmts))
		_, function := file.Stmts[0].Cmd.(*syntax.FuncDecl)
		_, call := file.Stmts[1].Cmd.(*syntax.CallExpr)
		require(b, function && call, "unexpected deep script AST shape")
		require(b, len(file.Stmts[1].Redirs) == 1, "heredoc redirect count = %d, want 1", len(file.Stmts[1].Redirs))
		parsedFileSink = file
	}
	validate()
	parser := syntax.NewParser()
	reader := strings.NewReader(deepNestedScript)
	b.SetBytes(int64(len(deepNestedScript)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		reader.Reset(deepNestedScript)
		file, err := parser.Parse(reader, "nested.sh")
		must(b, err, "parse deep nested script")
		require(b, len(file.Stmts) == 2, "statement count = %d, want 2", len(file.Stmts))
		parsedFileSink = file
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkPrintScript1K(b *testing.B) {
	source := parserFixture(1000)
	file, err := syntax.NewParser().Parse(strings.NewReader(source), "benchmark.sh")
	must(b, err, "parse print fixture")
	printer := syntax.NewPrinter()
	validate := func() {
		var output bytes.Buffer
		must(b, printer.Print(&output, file), "print script")
		require(b, output.String() == source, "printed script differs from canonical input")
	}
	validate()
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		must(b, printer.Print(io.Discard, file), "print script")
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkExpandGlob(b *testing.B, mode string) {
	var factory orderedFactory
	var pattern string
	var wantCount int
	switch mode {
	case "wide", "no_match":
		files := make([]fixtureFile, 0, 1000)
		for i := range 1000 {
			files = append(files, fixtureFile{name: fmt.Sprintf("/bench/glob/file%04d.txt", i), content: "glob\n"})
		}
		factory = newOrderedFactory("memory", files)
		pattern = "/bench/glob/*.txt"
		wantCount = 1000
		if mode == "no_match" {
			pattern = "/bench/glob/*.none"
			wantCount = 1
		}
	case "deep":
		files := make([]fixtureFile, 0, 32)
		directory := "/bench/glob-deep"
		for i := range 32 {
			directory = fmt.Sprintf("%s/dir%02d", directory, i)
			files = append(files, fixtureFile{name: directory + "/target.txt", content: "glob\n"})
		}
		factory = newOrderedFactory("memory", files)
		pattern = "/bench/glob-deep/**/*.txt"
		wantCount = 32
	default:
		fail(b, "unknown glob mode %q", mode)
	}
	filesystem, err := factory.New(context.Background())
	must(b, err, "create glob filesystem")
	word := parseSecondWord(b, pattern)
	config := &expand.Config{
		GlobStar: mode == "deep",
		ReadDir: func(name string) ([]stdfs.DirEntry, error) {
			return filesystem.ReadDir(context.Background(), name)
		},
	}
	validate := func() {
		fields, err := expand.Fields(config, word)
		must(b, err, "expand glob")
		require(b, len(fields) == wantCount, "glob field count = %d, want %d", len(fields), wantCount)
		if mode == "no_match" {
			require(b, reflect.DeepEqual(fields, []string{pattern}), "unmatched glob = %#v, want literal", fields)
		} else {
			seen := make(map[string]bool, len(fields))
			for _, field := range fields {
				require(b, strings.HasSuffix(field, ".txt") && !seen[field], "unexpected or duplicate glob field %q", field)
				seen[field] = true
			}
		}
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		fields, err := expand.Fields(config, word)
		must(b, err, "expand glob")
		require(b, len(fields) == wantCount, "glob field count = %d, want %d", len(fields), wantCount)
		fieldsSink = fields
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkExpandEnvironEach(b *testing.B) {
	pairs := make([]string, 200)
	for i := range pairs {
		pairs[i] = fmt.Sprintf("VAR_%03d=value_%03d", i, i)
	}
	environment := expand.ListEnviron(pairs...)
	validate := func() {
		seen := map[string]string{}
		for name, variable := range environment.Each() {
			seen[name] = variable.Str
			require(b, variable.Exported, "variable %s is not exported", name)
		}
		require(b, len(seen) == len(pairs), "environment count = %d, want %d", len(seen), len(pairs))
		for i := range pairs {
			name := fmt.Sprintf("VAR_%03d", i)
			require(b, seen[name] == fmt.Sprintf("value_%03d", i), "unexpected value for %s", name)
		}
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		count := 0
		for range environment.Each() {
			count++
		}
		require(b, count == len(pairs), "environment count = %d, want %d", count, len(pairs))
		iterationSink = count
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

func benchmarkExpandArithm(b *testing.B) {
	word := parseSecondWord(b, "$((3 + 4 * 5))")
	require(b, len(word.Parts) == 1, "arithmetic word part count = %d, want 1", len(word.Parts))
	expression, ok := word.Parts[0].(*syntax.ArithmExp)
	require(b, ok, "arithmetic word part = %T", word.Parts[0])
	config := &expand.Config{}
	validate := func() {
		value, err := expand.Arithm(config, expression.X)
		must(b, err, "evaluate arithmetic")
		require(b, value == 23, "arithmetic result = %d, want 23", value)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		value, err := expand.Arithm(config, expression.X)
		must(b, err, "evaluate arithmetic")
		require(b, value == 23, "arithmetic result = %d, want 23", value)
		iterationSink = value
	}
	b.StopTimer()
	validate()
	markValidated(b)
}
