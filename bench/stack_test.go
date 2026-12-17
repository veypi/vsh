package bench

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestStackCasesMatrix(t *testing.T) {
	cases := stackCases()
	if len(cases) != 16 {
		t.Fatalf("stack case count = %d, want 16", len(cases))
	}
	if err := validateCases(cases); err != nil {
		t.Fatal(err)
	}
	families := make(map[string]map[string]Case)
	for _, c := range cases {
		if c.Group != "stack" || c.Family == "" || c.Variant == "" {
			t.Fatalf("incomplete stack identity: %#v", c)
		}
		if families[c.Family] == nil {
			families[c.Family] = make(map[string]Case)
		}
		families[c.Family][c.Variant] = c
	}
	if len(families) != 4 {
		t.Fatalf("stack family count = %d, want 4", len(families))
	}
	for family, variants := range families {
		if len(variants) != 4 {
			t.Fatalf("%s variant count = %d, want 4", family, len(variants))
		}
		reference, ok := variants[stackBashPhysical]
		if !ok {
			t.Fatalf("%s has no Bash reference", family)
		}
		for _, variant := range []string{stackBashPhysical, stackVSHPhysical, stackVSHVirtual, stackVSHMixed} {
			c, ok := variants[variant]
			if !ok {
				t.Fatalf("%s missing variant %s", family, variant)
			}
			if c.Workload["script"] != reference.Workload["script"] || c.Workload["expected_stdout"] != reference.Workload["expected_stdout"] {
				t.Fatalf("%s/%s changed the shared workload", family, variant)
			}
			hasPhysical := slices.Contains(c.Requires, RequirePhysical)
			if hasPhysical != (variant != stackVSHVirtual) {
				t.Fatalf("%s/%s physical requirement = %t", family, variant, hasPhysical)
			}
		}
	}
}

func TestStackExecutorsAgree(t *testing.T) {
	if reason := preflight(Case{Requires: []Requirement{RequireTempDir, RequireHostDir, RequirePhysical, RequireBash}}); reason != "" {
		t.Skip(reason)
	}
	fixture, err := newStackFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, pipeline := range stackPipelines {
		for _, variant := range []string{stackBashPhysical, stackVSHPhysical, stackVSHVirtual, stackVSHMixed} {
			t.Run(pipeline.name+"/"+variant, func(t *testing.T) {
				execute, err := stackExecutor(fixture, variant, pipeline.script)
				if err != nil {
					t.Fatal(err)
				}
				stdout, err := execute(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if got := strings.TrimSpace(stdout); got != pipeline.want {
					t.Fatalf("stdout = %q, want %q", got, pipeline.want)
				}
			})
		}
	}
}

func TestStackPreflightReportsMissingCommands(t *testing.T) {
	t.Setenv("PATH", "")
	if reason := preflight(Case{Requires: []Requirement{RequireBash}}); !strings.Contains(reason, "bash unavailable") {
		t.Fatalf("bash preflight reason = %q", reason)
	}
	if reason := preflight(Case{Requires: []Requirement{RequirePhysical}}); !strings.Contains(reason, "physical command") {
		t.Fatalf("physical preflight reason = %q", reason)
	}
}

func TestAddStackRelativeResults(t *testing.T) {
	report := &Report{Cases: []CaseResult{
		{Group: "stack", Name: "find_count_bash_physical", Family: "find_count", Variant: stackBashPhysical, Status: StatusOK, Validated: true, MedianNSPerOp: 200},
		{Group: "stack", Name: "find_count_vsh_virtual", Family: "find_count", Variant: stackVSHVirtual, Status: StatusOK, Validated: true, MedianNSPerOp: 400},
		{Group: "stack", Name: "find_count_vsh_mixed", Family: "find_count", Variant: stackVSHMixed, Status: StatusFailed},
		{Group: "parse", Name: "script_1k", Status: StatusOK, Validated: true, MedianNSPerOp: 100},
	}}
	addStackRelativeResults(report)
	reference := report.Cases[0].Relative
	if reference == nil || reference.Status != StatusOK || reference.LatencyRatio != 1 || reference.Speedup != 1 {
		t.Fatalf("unexpected reference relative result: %#v", reference)
	}
	virtual := report.Cases[1].Relative
	if virtual == nil || virtual.Status != StatusOK || virtual.LatencyRatio != 2 || virtual.Speedup != 0.5 {
		t.Fatalf("unexpected virtual relative result: %#v", virtual)
	}
	if virtual.ReferenceCase != "stack/find_count_bash_physical" {
		t.Fatalf("reference case = %q", virtual.ReferenceCase)
	}
	if mixed := report.Cases[2].Relative; mixed == nil || mixed.Status != "not_comparable" {
		t.Fatalf("unexpected failed relative result: %#v", mixed)
	}
	if report.Cases[3].Relative != nil {
		t.Fatal("non-stack case received a relative result")
	}
}

func TestStackRelativeResultWithoutSelectedReference(t *testing.T) {
	report := &Report{Cases: []CaseResult{{
		Group: "stack", Name: "cat_bytes_vsh_virtual", Family: "cat_bytes", Variant: stackVSHVirtual,
		Status: StatusOK, Validated: true, MedianNSPerOp: 100,
	}}}
	addStackRelativeResults(report)
	relative := report.Cases[0].Relative
	if relative == nil || relative.Status != "missing_reference" || relative.ReferenceCase != "stack/cat_bytes_bash_physical" {
		t.Fatalf("unexpected relative result: %#v", relative)
	}
}
