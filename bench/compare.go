package bench

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	CompareOK                   = "ok"
	CompareRegression           = "regression"
	CompareUnstable             = "unstable"
	CompareNoisy                = "noisy"
	CompareMissingBaseline      = "missing_baseline"
	CompareMissingCurrent       = "missing_current"
	CompareIncompatibleSchema   = "incompatible_schema"
	CompareChangedWorkload      = "changed_workload"
	CompareDifferentEnvironment = "different_environment"
	CompareNotComparable        = "not_comparable"
)

// CaseDifference is a non-blocking comparison hint. DeltaRatio is nil whenever
// environment or workload identity cannot be established.
type CaseDifference struct {
	Case            string   `json:"case"`
	Noise           Noise    `json:"noise"`
	Status          string   `json:"status"`
	Reason          string   `json:"reason,omitempty"`
	BaselineNSPerOp *float64 `json:"baseline_ns_per_op,omitempty"`
	CurrentNSPerOp  *float64 `json:"current_ns_per_op,omitempty"`
	DeltaRatio      *float64 `json:"delta_ratio,omitempty"`
	BaselineSpread  float64  `json:"baseline_spread,omitempty"`
	CurrentSpread   float64  `json:"current_spread,omitempty"`
}

// Comparison contains all case IDs from both reports.
type Comparison struct {
	Cases    []CaseDifference `json:"cases"`
	Warnings []string         `json:"warnings,omitempty"`
}

// Compare compares two reports without returning a regression as an error.
func Compare(baseline, current *Report) (*Comparison, error) {
	if baseline == nil || current == nil {
		return nil, fmt.Errorf("baseline and current reports are required")
	}
	comparison := &Comparison{}
	if baseline.Environment.Dirty {
		comparison.Warnings = append(comparison.Warnings, "baseline report was produced from a dirty worktree")
	}
	if current.Environment.Dirty {
		comparison.Warnings = append(comparison.Warnings, "current report was produced from a dirty worktree")
	}
	schemaCompatible := baseline.SchemaVersion == currentSchemaVersion && current.SchemaVersion == currentSchemaVersion
	environmentReason := environmentMismatch(baseline.Environment, current.Environment)
	baselineCases := make(map[string]CaseResult, len(baseline.Cases))
	currentCases := make(map[string]CaseResult, len(current.Cases))
	ids := make(map[string]struct{}, len(baseline.Cases)+len(current.Cases))
	for _, result := range baseline.Cases {
		baselineCases[result.ID()] = result
		ids[result.ID()] = struct{}{}
	}
	for _, result := range current.Cases {
		currentCases[result.ID()] = result
		ids[result.ID()] = struct{}{}
	}
	orderedIDs := make([]string, 0, len(ids))
	for id := range ids {
		orderedIDs = append(orderedIDs, id)
	}
	slices.Sort(orderedIDs)
	for _, id := range orderedIDs {
		base, hasBaseline := baselineCases[id]
		now, hasCurrent := currentCases[id]
		difference := CaseDifference{Case: id}
		switch {
		case !hasBaseline:
			difference.Status = CompareMissingBaseline
			difference.Noise = now.Noise
			difference.CurrentNSPerOp = floatPointer(now.MedianNSPerOp)
			comparison.Cases = append(comparison.Cases, difference)
			continue
		case !hasCurrent:
			difference.Status = CompareMissingCurrent
			difference.Noise = base.Noise
			difference.BaselineNSPerOp = floatPointer(base.MedianNSPerOp)
			comparison.Cases = append(comparison.Cases, difference)
			continue
		}
		difference.Noise = now.Noise
		difference.BaselineNSPerOp = floatPointer(base.MedianNSPerOp)
		difference.CurrentNSPerOp = floatPointer(now.MedianNSPerOp)
		difference.BaselineSpread = base.Spread
		difference.CurrentSpread = now.Spread
		switch {
		case !schemaCompatible:
			difference.Status = CompareIncompatibleSchema
			difference.Reason = fmt.Sprintf("schema versions %d and %d differ", baseline.SchemaVersion, current.SchemaVersion)
		case base.WorkloadVersion != now.WorkloadVersion || canonicalWorkload(base.Workload) != canonicalWorkload(now.Workload):
			difference.Status = CompareChangedWorkload
			difference.Reason = "workload version or parameters differ"
		case environmentReason != "":
			difference.Status = CompareDifferentEnvironment
			difference.Reason = environmentReason
		case base.Status != StatusOK || now.Status != StatusOK || !base.Validated || !now.Validated || len(base.Samples) == 0 || len(now.Samples) == 0:
			difference.Status = CompareNotComparable
			difference.Reason = "both cases must be validated successful runs with samples"
		case base.MedianNSPerOp <= 0:
			difference.Status = CompareNotComparable
			difference.Reason = "baseline median ns/op is zero"
		default:
			delta := (now.MedianNSPerOp - base.MedianNSPerOp) / base.MedianNSPerOp
			difference.DeltaRatio = &delta
			switch {
			case now.Noise == Noisy || base.Noise == Noisy:
				difference.Status = CompareNoisy
			case base.Spread > 0.20 || now.Spread > 0.20:
				difference.Status = CompareUnstable
				difference.Reason = "sample spread exceeds 20%"
			case delta > 0.20:
				difference.Status = CompareRegression
				difference.Reason = "median ns/op increased by more than 20%"
			default:
				difference.Status = CompareOK
			}
		}
		comparison.Cases = append(comparison.Cases, difference)
	}
	return comparison, nil
}

func floatPointer(value float64) *float64 { return &value }

func canonicalWorkload(workload map[string]any) string {
	encoded, err := json.Marshal(workload)
	if err != nil {
		return fmt.Sprintf("invalid:%v", err)
	}
	return string(encoded)
}

func environmentMismatch(baseline, current Environment) string {
	stringFields := []struct {
		name, baseline, current string
	}{
		{"go_version", baseline.GoVersion, current.GoVersion},
		{"goos", baseline.GOOS, current.GOOS},
		{"goarch", baseline.GOARCH, current.GOARCH},
		{"os_version", baseline.OSVersion, current.OSVersion},
		{"cpu_model", baseline.CPUModel, current.CPUModel},
	}
	for _, field := range stringFields {
		if field.baseline == "" || field.current == "" || field.baseline == "unknown" || field.current == "unknown" {
			return field.name + " is unknown"
		}
		if field.baseline != field.current {
			return fmt.Sprintf("%s differs: %q vs %q", field.name, field.baseline, field.current)
		}
	}
	if baseline.NumCPU != current.NumCPU {
		return fmt.Sprintf("num_cpu differs: %d vs %d", baseline.NumCPU, current.NumCPU)
	}
	if baseline.GOMAXPROCS != current.GOMAXPROCS {
		return fmt.Sprintf("gomaxprocs differs: %d vs %d", baseline.GOMAXPROCS, current.GOMAXPROCS)
	}
	if !maps.Equal(baseline.BuildSettings, current.BuildSettings) {
		return "build settings differ"
	}
	return ""
}

func RenderComparisonMarkdown(comparison *Comparison) string {
	var output strings.Builder
	output.WriteString("# vsh benchmark comparison\n\n")
	if len(comparison.Warnings) > 0 {
		for _, warning := range comparison.Warnings {
			fmt.Fprintf(&output, "- Warning: %s\n", warning)
		}
		output.WriteString("\n")
	}
	output.WriteString("| Case | Status | Baseline ns/op | Current ns/op | Delta | Baseline spread | Current spread | Reason |\n")
	output.WriteString("| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |\n")
	for _, difference := range comparison.Cases {
		baseline, current, delta := "—", "—", "—"
		if difference.BaselineNSPerOp != nil {
			baseline = formatNumber(*difference.BaselineNSPerOp)
		}
		if difference.CurrentNSPerOp != nil {
			current = formatNumber(*difference.CurrentNSPerOp)
		}
		if difference.DeltaRatio != nil {
			delta = formatPercent(*difference.DeltaRatio)
		}
		fmt.Fprintf(&output, "| %s | %s | %s | %s | %s | %s | %s | %s |\n",
			markdownCell(difference.Case), difference.Status, baseline, current, delta,
			formatPercent(difference.BaselineSpread), formatPercent(difference.CurrentSpread), markdownCell(difference.Reason))
	}
	return output.String()
}
