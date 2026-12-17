package bench

import (
	"context"
	"slices"
	"testing"
)

func TestSuiteIsValidAndSorted(t *testing.T) {
	cases := Cases()
	if err := validateCases(cases); err != nil {
		t.Fatal(err)
	}
	if got, want := len(cases), 116; got != want {
		t.Fatalf("case count = %d, want %d", got, want)
	}
	if !slices.IsSortedFunc(cases, func(a, b Case) int { return compareStrings(a.ID(), b.ID()) }) {
		t.Fatal("cases are not sorted by ID")
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.ID()] {
			t.Fatalf("duplicate case %s", c.ID())
		}
		seen[c.ID()] = true
	}
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func TestOrderedFactoryProducesCompleteFixture(t *testing.T) {
	factory := newOrderedFactory("memory", []fixtureFile{
		{name: "/z/last.txt", content: "last"},
		{name: "/a/first.txt", content: "first"},
	})
	if factory.files[0].name != "/a/first.txt" || factory.files[1].name != "/z/last.txt" {
		t.Fatalf("fixture files are not sorted: %#v", factory.files)
	}
	filesystem, err := factory.New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info, err := filesystem.Stat(context.Background(), "/a/first.txt")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 5 || !info.ModTime().Equal(fixtureModTime) {
		t.Fatalf("unexpected file info: size=%d modtime=%s", info.Size(), info.ModTime())
	}
}
