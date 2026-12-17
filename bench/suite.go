package bench

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Noise describes the expected measurement noise of a case. It is only a hint;
// compare also inspects the observed sample spread.
type Noise string

const (
	Stable Noise = "stable"
	Noisy  Noise = "noisy"
)

// Requirement identifies a host capability needed by a case.
type Requirement string

const (
	RequireTempDir    Requirement = "tempdir"
	RequireSymlink    Requirement = "symlink"
	RequireUnixSocket Requirement = "unixsocket"
	RequireHostDir    Requirement = "hostdir"
	RequireLoopback   Requirement = "loopback"
	RequireBash       Requirement = "bash"
	RequirePhysical   Requirement = "physical_commands"
)

// Case is one leaf benchmark. Workload contains only JSON values and
// is part of the comparison identity.
type Case struct {
	Group           string
	Name            string
	WorkloadVersion int
	Workload        map[string]any
	Noise           Noise
	Family          string
	Variant         string
	Requires        []Requirement
	Backends        []string
	Benchtime       string
	Fn              func(*testing.B)
}

func (c Case) ID() string { return c.Group + "/" + c.Name }

var (
	groupPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	casePattern  = regexp.MustCompile(`^[A-Za-z0-9_]+(?:/[A-Za-z0-9_]+)*$`)
)

// Cases returns the stable, sorted capability list.
func Cases() []Case {
	cases := registeredCases()
	slices.SortFunc(cases, func(a, b Case) int { return strings.Compare(a.ID(), b.ID()) })
	return cases
}

func validateCases(cases []Case) error {
	seen := make(map[string]struct{}, len(cases))
	for _, c := range cases {
		if !groupPattern.MatchString(c.Group) {
			return fmt.Errorf("invalid benchmark group %q", c.Group)
		}
		if !casePattern.MatchString(c.Name) {
			return fmt.Errorf("invalid benchmark case name %q", c.Name)
		}
		id := c.ID()
		if _, ok := seen[id]; ok {
			return fmt.Errorf("duplicate benchmark case %q", id)
		}
		seen[id] = struct{}{}
		if c.WorkloadVersion <= 0 {
			return fmt.Errorf("%s: workload version must be positive", id)
		}
		if c.Workload == nil {
			return fmt.Errorf("%s: workload is required", id)
		}
		if c.Noise != Stable && c.Noise != Noisy {
			return fmt.Errorf("%s: invalid noise %q", id, c.Noise)
		}
		if c.Fn == nil {
			return fmt.Errorf("%s: nil benchmark function", id)
		}
		for _, req := range c.Requires {
			switch req {
			case RequireTempDir, RequireSymlink, RequireUnixSocket, RequireHostDir, RequireLoopback, RequireBash, RequirePhysical:
			default:
				return fmt.Errorf("%s: unknown requirement %q", id, req)
			}
		}
		for _, backend := range c.Backends {
			switch backend {
			case "memory", "trie", "host-backed", "overlay", "mountable", "readwrite":
			default:
				return fmt.Errorf("%s: unknown backend %q", id, backend)
			}
		}
		if backend, _ := c.Workload["backend"].(string); backend != "" && len(c.Backends) > 0 && !slices.Contains(c.Backends, backend) {
			return fmt.Errorf("%s: workload backend %q is not in declared backends", id, backend)
		}
	}
	return nil
}
