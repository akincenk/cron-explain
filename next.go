package cronexplain

import (
	"fmt"
	"iter"
	"slices"
	"time"
)

// Kind tells how a matching wall-clock time maps to real time.
type Kind int

const (
	// Normal: the wall-clock time happens exactly once.
	Normal Kind = iota
	// Repeated: clocks were set back and the wall-clock time happens twice.
	// The schedule runs once, at the first of the two instants.
	Repeated
	// Skipped: clocks were set forward over this wall-clock time, so it does
	// not exist that day and the schedule does not run.
	Skipped
	// Late: the wall-clock time does not exist that day, and the daemon runs
	// the job right after the clock change instead (see DSTCronie).
	Late
)

func (k Kind) String() string {
	switch k {
	case Repeated:
		return "repeated"
	case Skipped:
		return "skipped"
	case Late:
		return "late"
	}
	return "normal"
}

// DST is what a scheduler does with run times that a clock change skips or
// repeats.
type DST int

const (
	// DSTWallClock runs each wall-clock time once: not at all when it does
	// not exist, and at the first instant when it happens twice.
	DSTWallClock DST = iota
	// DSTCronie follows cronie's cron.c. Jobs whose minute and hour fields
	// both start with something other than "*" run right after a change that
	// skips them, and once when their time happens twice. Other jobs follow
	// DSTEveryInstant. This is for jobs without CRON_TZ: cronie's source
	// says that jobs with it can be missed or run twice around a change.
	DSTCronie
	// DSTEveryInstant runs whenever the clock shows a matching time: twice
	// for a repeated time, not at all for a skipped one, as robfig/cron does.
	DSTEveryInstant
)

// SetDST chooses how Next and Check treat clock changes. The default is
// DSTEveryInstant for the Robfig dialect and DSTWallClock for the others.
func (s *Schedule) SetDST(d DST) { s.dst = d }

// cronieMaxGap is the clock change from which cronie stops catching up and
// just goes on with the new time.
const cronieMaxGap = 3 * time.Hour

// Occurrence is one matching wall-clock time.
type Occurrence struct {
	// Wall is the matching local date and time, stored with time.UTC as its
	// location so that it can hold times that do not exist in the zone.
	Wall time.Time
	// Time is the instant the schedule runs. It is the zero time for Skipped.
	Time time.Time
	// Second is the later instant of a Repeated wall-clock time.
	Second time.Time
	Kind   Kind
}

// searchYears bounds the search for the next run. It covers leap days and
// the 28-year cycle in which every date falls on every weekday.
const searchYears = 30

// Next returns the next n runs strictly after from, in loc. Wall-clock times
// skipped by a daylight saving change are included as Skipped entries and do
// not count toward n. @reboot and @every have no runs. It returns fewer than
// n runs when the expression has no more matches within 30 years, for
// example "0 0 30 2 *".
func (s *Schedule) Next(from time.Time, loc *time.Location, n int) []Occurrence {
	var out []Occurrence
	if n <= 0 || s.untimed() {
		return out
	}
	from = from.In(loc)
	fromWall := wallOf(from)
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := day.AddDate(searchYears, 0, 0)
	runs := 0
	for ; day.Before(end); day = day.AddDate(0, 0, 1) {
		if !s.has(Month, int(day.Month())) {
			day = time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC) // its last day
			continue
		}
		if !s.matchesDay(day) {
			continue
		}
		for o := range s.runsAfter(from, day, loc) {
			if !o.Wall.After(fromWall) && o.Kind == Skipped {
				continue
			}
			if o.Kind != Skipped && !o.Time.After(from) {
				continue
			}
			out = append(out, o)
			if o.Kind != Skipped {
				runs++
				if runs == n {
					return out
				}
			}
		}
	}
	return out
}

// Prev returns the last n runs at or before from, in loc, oldest first.
// Like Next it includes Skipped entries without counting them, and looks at
// most 30 years away.
func (s *Schedule) Prev(from time.Time, loc *time.Location, n int) []Occurrence {
	var out []Occurrence
	if n <= 0 || s.untimed() {
		return out
	}
	from = from.In(loc)
	fromWall := wallOf(from)
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := day.AddDate(-searchYears, 0, 0)
	runs := 0
	for ; runs < n && day.After(end); day = day.AddDate(0, 0, -1) {
		if !s.matchesDay(day) {
			continue
		}
		for _, o := range slices.Backward(s.runsOnDay(day, loc)) {
			if o.Kind == Skipped && o.Wall.After(fromWall) || o.Kind != Skipped && o.Time.After(from) {
				continue
			}
			out = append(out, o)
			if o.Kind != Skipped {
				runs++
				if runs == n {
					break
				}
			}
		}
	}
	slices.Reverse(out)
	return out
}

// matchesDay applies the cron day rule: when both day fields are restricted
// a day matches if either one does, otherwise both must match.
func (s *Schedule) matchesDay(day time.Time) bool {
	if !s.has(Month, int(day.Month())) || !s.matchesYear(day.Year()) {
		return false
	}
	if s.quartz {
		// One day field is "?", which matches every day; Quartz never ORs.
		dom := s.has(DayOfMonth, day.Day())
		if len(s.domRules) > 0 {
			dom = dom && s.domPlain
			for _, r := range s.domRules {
				dom = dom || r.matches(day)
			}
		}
		dow := s.has(DayOfWeek, int(day.Weekday()))
		if s.dowRule != nil {
			dow = s.dowRule.matches(day)
		}
		return dom && dow
	}
	dom := s.has(DayOfMonth, day.Day())
	dow := s.has(DayOfWeek, int(day.Weekday()))
	if s.restricted(DayOfMonth) && s.restricted(DayOfWeek) {
		return dom || dow
	}
	return dom && dow
}

// onDay lists every matching time on one local date, in order.
func (s *Schedule) onDay(day time.Time, loc *time.Location) []Occurrence {
	var out []Occurrence
	for _, h := range s.values(Hour) {
		for _, m := range s.values(Minute) {
			for _, sec := range s.values(Second) {
				wall := day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second)
				out = append(out, resolve(wall, loc))
			}
		}
	}
	return out
}

// runsAfter yields the runs on one local date in order. It may leave out
// some that are not after from. On most dates no clock change is near, so
// each time has one instant, and the ones nobody asks for are never built.
func (s *Schedule) runsAfter(from, day time.Time, loc *time.Location) iter.Seq[Occurrence] {
	// resolve looks 36 hours to either side of a time.
	start := day.Add(-36 * time.Hour).In(loc)
	if _, change := start.ZoneBounds(); !change.IsZero() && change.Before(day.Add(60*time.Hour)) {
		return slices.Values(s.runsOnDay(day, loc))
	}
	_, offset := start.Zone()
	return func(yield func(Occurrence) bool) {
		minutes, seconds := s.values(Minute), s.values(Second)
		for _, h := range s.values(Hour) {
			hour := day.Add(time.Duration(h) * time.Hour)
			utc := hour.Add(-time.Duration(offset) * time.Second)
			if !utc.Add(time.Hour).After(from) {
				continue
			}
			for _, m := range minutes {
				for _, sec := range seconds {
					d := time.Duration(m)*time.Minute + time.Duration(sec)*time.Second
					if !yield(Occurrence{Wall: hour.Add(d), Time: utc.Add(d).In(loc)}) {
						return
					}
				}
			}
		}
	}
}

// everyInstant reports whether a wall-clock time that happens twice runs
// twice.
func (s *Schedule) everyInstant() bool {
	starred := s.parts[Minute][0].star || s.parts[Hour][0].star
	return s.dst == DSTEveryInstant || s.dst == DSTCronie && starred
}

// runsOnDay is onDay with the schedule's DST rule applied, in the order the
// runs happen.
// shortcut: orders runs within one date; a zone that sets clocks back across midnight needs a sort over both dates.
func (s *Schedule) runsOnDay(day time.Time, loc *time.Location) []Occurrence {
	all := s.onDay(day, loc)
	if s.dst == DSTWallClock {
		return all
	}
	var out []Occurrence
	for _, o := range all {
		switch {
		case o.Kind == Repeated && s.everyInstant():
			out = append(out, Occurrence{Wall: o.Wall, Time: o.Time}, Occurrence{Wall: o.Wall, Time: o.Second})
		case o.Kind == Skipped && !s.everyInstant():
			if change, gap := clockChange(o.Wall, loc); gap < cronieMaxGap {
				o.Kind, o.Time = Late, change
			}
			out = append(out, o)
		default:
			out = append(out, o)
		}
	}
	slices.SortStableFunc(out, func(a, b Occurrence) int {
		return a.instant(loc).Compare(b.instant(loc))
	})
	return out
}

// instant is when the occurrence runs, or the clock change that skips it.
func (o Occurrence) instant(loc *time.Location) time.Time {
	if o.Kind == Skipped {
		change, _ := clockChange(o.Wall, loc)
		return change
	}
	return o.Time
}

// clockChange returns the instant clocks move forward over the missing
// time wall, and by how much.
func clockChange(wall time.Time, loc *time.Location) (time.Time, time.Duration) {
	_, before := wall.Add(-36 * time.Hour).In(loc).Zone()
	after := wall.Add(-time.Duration(before) * time.Second).In(loc)
	_, offset := after.Zone()
	change, _ := after.ZoneBounds()
	return change, time.Duration(offset-before) * time.Second
}

// resolve maps a wall-clock time to the instants that show it in loc. Go's
// time.Date picks one instant for missing or doubled times without saying
// so, so this tries the zone offsets in force a day and a half on either
// side and keeps the ones that give back the same wall-clock time.
func resolve(wall time.Time, loc *time.Location) Occurrence {
	o := Occurrence{Wall: wall}
	var found []time.Time
	for _, probe := range []time.Duration{-36 * time.Hour, 0, 36 * time.Hour} {
		_, offset := wall.Add(probe).In(loc).Zone()
		t := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		if !wallOf(t).Equal(wall) {
			continue
		}
		dup := false
		for _, f := range found {
			dup = dup || f.Equal(t)
		}
		if !dup {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 0:
		o.Kind = Skipped
	case 1:
		o.Time = found[0]
	default:
		a, b := found[0], found[1]
		if b.Before(a) {
			a, b = b, a
		}
		o.Kind, o.Time, o.Second = Repeated, a, b
	}
	return o
}

func wallOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// Describe returns a one-line description of the occurrence, such as
// "2026-03-08 02:30:00 skipped: clocks move forward over this time".
func (o Occurrence) Describe() string { return o.describe("15:04:05") }

// Describe12 is Describe with a 12-hour clock: "2026-03-09 2:30:00 AM".
func (o Occurrence) Describe12() string { return o.describe("3:04:05 PM") }

func (o Occurrence) describe(clock string) string {
	switch at := time.DateOnly + " " + clock + " MST (-07:00)"; o.Kind {
	case Skipped:
		return fmt.Sprintf("%s skipped: clocks move forward over this time", o.Wall.Format(time.DateOnly+" "+clock))
	case Late:
		return fmt.Sprintf("%s runs late: %s does not exist that day, so it runs right after clocks move forward",
			o.Time.Format(at), o.Wall.Format(clock))
	case Repeated:
		return fmt.Sprintf("%s runs once; this time happens again at %s when clocks move back",
			o.Time.Format(at), o.Second.Format(clock+" MST (-07:00)"))
	default:
		return o.Time.Format(at + " Mon")
	}
}
