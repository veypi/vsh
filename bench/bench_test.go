package bench

import "testing"

func BenchmarkSuite(b *testing.B) {
	cases := Cases()
	if err := validateCases(cases); err != nil {
		b.Fatal(err)
	}
	for _, c := range cases {
		c := c
		b.Run(c.ID(), func(b *testing.B) {
			if reason := preflight(c); reason != "" {
				b.Skip(reason)
			}
			b.ReportAllocs()
			c.Fn(b)
		})
	}
}
