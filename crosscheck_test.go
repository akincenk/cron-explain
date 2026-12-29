package cronexplain

import (
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func FuzzParse(f *testing.F) {
	for _, expr := range []string{
		"*/15 9-17 * * 1-5", "0 0 1,15 JAN-MAR sun", "@daily", "@reboot", "5/15 * * * * *", "0 0 30 2 *",
		"0 15 10 ? * 6#3", "0 0 12 L-3W * ? 2027/2", "0 0 22-2 ? * FRI-MON", "@every 1h30m", "0 3 ? * 1", "", "* * * *", "-1/0 , - / *",
	} {
		f.Add(expr)
	}
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, expr string) {
		for _, d := range []Dialect{Standard, Quartz, Robfig} {
			s, err := ParseDialect(expr, d)
			if err != nil {
				continue
			}
			if text := s.Explain(); len(text) < 2 || !strings.HasSuffix(text, ".") {
				t.Errorf("dialect %d: Explain(%q) = %q", d, expr, text)
			}
			for _, o := range s.Next(from, time.UTC, 2) {
				if !o.Time.After(from) || !s.matchesDay(o.Wall.Truncate(24*time.Hour)) {
					t.Errorf("dialect %d: %q lists %s", d, expr, o.Time)
				}
			}
			s.Check(from, time.UTC)
		}
	})
}

// slowMatch reports whether wall matches a five-field expression. It works
// on the text and shares no code with the parser.
func slowMatch(expr string, wall time.Time) bool {
	fields := strings.Fields(expr)
	match := func(i, v, top int) bool {
		for _, item := range strings.Split(fields[i], ",") {
			span, stepText, _ := strings.Cut(item, "/")
			step, lo, hi := 1, 0, top
			if stepText != "" {
				step, _ = strconv.Atoi(stepText)
			}
			if i == 2 || i == 3 {
				lo = 1
			}
			if span != "*" {
				a, b, isRange := strings.Cut(span, "-")
				lo, _ = strconv.Atoi(a)
				if isRange {
					hi, _ = strconv.Atoi(b)
				} else if stepText == "" {
					hi = lo
				}
			}
			if v >= lo && v <= hi && (v-lo)%step == 0 {
				return true
			}
		}
		return false
	}
	dom, dow := match(2, wall.Day(), 31), match(4, int(wall.Weekday()), 6)
	day := dom && dow
	if fields[2][0] != '*' && fields[4][0] != '*' {
		day = dom || dow
	}
	return day && match(0, wall.Minute(), 59) && match(1, wall.Hour(), 23) && match(3, int(wall.Month()), 12)
}

func randomExpr(r *rand.Rand) string {
	field := func(lo, hi int, star int) string {
		if r.Intn(10) < star {
			return "*"
		}
		var items []string
		for {
			a, b, step := lo+r.Intn(hi-lo+1), lo+r.Intn(hi-lo+1), 1+r.Intn(8)
			if step > hi-lo+1 {
				step = 2
			}
			if a > b {
				a, b = b, a
			}
			switch k := r.Intn(5); {
			case k == 0:
				items = append(items, fmt.Sprintf("*/%d", step))
			case k == 1 && a < b:
				items = append(items, fmt.Sprintf("%d-%d", a, b))
			case k == 2 && a < b:
				items = append(items, fmt.Sprintf("%d-%d/%d", a, b, step))
			case k == 3 && a < hi:
				items = append(items, fmt.Sprintf("%d/%d", a, step))
			default:
				items = append(items, strconv.Itoa(a))
			}
			if r.Intn(3) > 0 {
				return strings.Join(items, ",")
			}
		}
	}
	return strings.Join([]string{field(0, 59, 2), field(0, 23, 5), field(1, 31, 6), field(1, 12, 9), field(0, 6, 6)}, " ")
}

// TestNextMatchesSlowSearch compares Next with a walk over every minute of
// four days around clock changes, for random expressions.
func TestNextMatchesSlowSearch(t *testing.T) {
	windows := []struct {
		zone string
		from time.Time // midnight UTC of the day before the change
	}{
		{"America/Toronto", time.Date(2026, 3, 7, 0, 0, 0, 0, time.UTC)},
		{"America/Toronto", time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)},
		{"Australia/Lord_Howe", time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)}, // 30 minutes back
		{"Australia/Lord_Howe", time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)},
		{"America/Santiago", time.Date(2024, 4, 6, 0, 0, 0, 0, time.UTC)}, // 24:00 to 23:00
		{"America/Santiago", time.Date(2024, 9, 7, 0, 0, 0, 0, time.UTC)}, // 00:00 to 01:00
		{"Asia/Kathmandu", time.Date(2026, 2, 27, 0, 0, 0, 0, time.UTC)},  // no change, UTC+5:45
	}
	for i, win := range windows {
		t.Run(win.zone, func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(int64(i)))
			loc := mustLoad(t, win.zone)
			from := win.from.Add(time.Duration(r.Intn(600)) * time.Minute)
			end := win.from.AddDate(0, 0, 4)
			type minute struct{ at, wall time.Time }
			var minutes []minute
			shown := map[time.Time]bool{}
			for at := from.Add(time.Minute); !at.After(end); at = at.Add(time.Minute) {
				wall := wallOf(at.In(loc))
				minutes = append(minutes, minute{at, wall})
				shown[wall] = true
			}
			last := minutes[len(minutes)-1].wall
			var missing []time.Time
			for wall := minutes[0].wall; wall.Before(last); wall = wall.Add(time.Minute) {
				if !shown[wall] {
					missing = append(missing, wall)
				}
			}
			for range 150 {
				expr := randomExpr(r)
				var once, always, skipped []string
				seen := map[time.Time]bool{wallOf(from.In(loc)): true}
				for _, m := range minutes {
					if !slowMatch(expr, m.wall) {
						continue
					}
					text := m.at.In(loc).Format(time.RFC3339)
					always = append(always, text)
					if !seen[m.wall] {
						once = append(once, text)
					}
					seen[m.wall] = true
				}
				for _, wall := range missing {
					if slowMatch(expr, wall) {
						skipped = append(skipped, wall.Format(time.DateTime))
					}
				}
				for _, dst := range []DST{DSTWallClock, DSTEveryInstant} {
					want := once
					if dst == DSTEveryInstant {
						want = always
					}
					s := mustParse(t, expr)
					s.SetDST(dst)
					var got, gotSkipped []string
					for _, o := range s.Next(from, loc, len(want)+1) {
						if o.Kind == Skipped {
							if o.Wall.Before(last) {
								gotSkipped = append(gotSkipped, o.Wall.Format(time.DateTime))
							}
						} else if !o.Time.After(end) {
							got = append(got, o.Time.Format(time.RFC3339))
						}
					}
					if !slices.Equal(got, want) || !slices.Equal(gotSkipped, skipped) {
						t.Errorf("%q in %s after %s, DST rule %d:\n got %v skipped %v\nwant %v skipped %v",
							expr, win.zone, from, dst, got, gotSkipped, want, skipped)
					}
				}
			}
		})
	}
}
