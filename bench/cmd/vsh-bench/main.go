package main

import (
	"flag"
	"fmt"
	"os"
	"testing"

	bench "github.com/veypi/vsh/bench"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) > 0 && args[0] == "compare" {
		return runCompare(args[1:])
	}
	return runBenchmarks(args)
}

func runCompare(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: vsh-bench compare <baseline.json> <current.json>")
		return 2
	}
	baseline, err := bench.LoadReport(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	current, err := bench.LoadReport(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	comparison, err := bench.Compare(baseline, current)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(bench.RenderComparisonMarkdown(comparison))
	return 0
}

func runBenchmarks(args []string) int {
	testing.Init()
	group := flag.String("group", "", "run only one capability group")
	caseID := flag.String("case", "", "run one full group/name case ID")
	count := flag.Int("count", 5, "number of samples per case")
	benchtime := flag.String("benchtime", "", "override every case benchtime (for example 20x or 2s)")
	output := flag.String("out", "reports", "directory for JSON and Markdown reports")
	flag.CommandLine.Parse(args)
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments; use the compare subcommand for comparisons")
		return 2
	}
	report, err := bench.Run(bench.RunOptions{Group: *group, Case: *caseID, Count: *count, Benchtime: *benchtime})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	paths, err := bench.WriteReports(report, *output)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("JSON: %s\nMarkdown: %s\n", paths.JSON, paths.Markdown)
	if failed := bench.FailedCases(report); failed > 0 {
		fmt.Fprintf(os.Stderr, "%d benchmark case(s) failed; details are in the report\n", failed)
		return 1
	}
	return 0
}
