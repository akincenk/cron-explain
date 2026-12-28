package cronexplain

import (
	"testing"
	"time"
)

func BenchmarkNext(b *testing.B) {
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		b.Fatal(err)
	}
	from := time.Date(2026, 1, 1, 12, 0, 0, 0, loc)
	for _, bench := range []struct {
		name, expr string
		n          int
	}{
		{"EverySecond", "* * * * * *", 5},
		{"EveryFiveMinutes", "*/5 * * * *", 5},
		{"Nightly", "30 2 * * *", 5},
		{"LeapDayMonday", "0 0 29 2 */7,1", 1}, // "*/7,1" keeps the AND rule: Sunday or Monday
		{"NeverRuns", "0 0 30 2 *", 1},
	} {
		s, err := Parse(bench.expr)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(bench.name, func(b *testing.B) {
			for b.Loop() {
				s.Next(from, loc, bench.n)
			}
		})
	}
}
