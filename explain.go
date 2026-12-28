package cronexplain

import (
	"fmt"
	"strings"
	"time"
)

// maxListedTimes is the most clock times Explain lists one by one before it
// describes the fields separately.
const maxListedTimes = 12

// Explain describes the schedule in one English sentence, for example
// "At 09:00, Monday through Friday." for "0 9 * * 1-5".
func (s *Schedule) Explain() string {
	if s.reboot {
		return "Once, when the cron daemon starts (usually at boot)."
	}
	if s.every > 0 {
		return "Every " + shortDuration(s.every) + ", counted from when the scheduler starts."
	}
	day, month := s.dayPhrase(), s.monthPhrase()
	if d, m := s.values(DayOfMonth), s.values(Month); day != "" && len(d) == 1 && len(m) == 1 && s.isAll(DayOfWeek) && len(s.domRules) == 0 {
		day, month = fmt.Sprintf("on %s %d", monthName(m[0]), d[0]), "" // "on January 1"
	}
	var out []string
	for _, p := range []string{s.timePhrase(), day, month, s.yearPhrase()} {
		if p != "" {
			out = append(out, p)
		}
	}
	text := strings.Join(out, ", ")
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

// Explain12 is Explain with a 12-hour clock: "At 9:30 AM."
func (s *Schedule) Explain12() string {
	c := *s
	c.clock12 = true
	return c.Explain()
}

// clock formats a time of day, "09:30" or "9:30 AM".
func (s *Schedule) clock(h, m, sec int, showSec bool) string {
	layout := "15:04"
	switch {
	case s.clock12 && showSec:
		layout = "3:04:05 PM"
	case s.clock12:
		layout = "3:04 PM"
	case showSec:
		layout = time.TimeOnly
	}
	return time.Date(2000, 1, 1, h, m, sec, 0, time.UTC).Format(layout)
}

// hour names a whole hour, "09" or "9 AM".
func (s *Schedule) hour(h int) string {
	if s.clock12 {
		return time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC).Format("3 PM")
	}
	return fmt.Sprintf("%02d", h)
}

// hourSpan is the time from the start of hour lo to the end of hour hi.
func (s *Schedule) hourSpan(lo, hi int) string {
	return "from " + s.clock(lo, 0, 0, false) + " through " + s.clock(hi, 59, 0, false)
}

func (s *Schedule) isAll(f Field) bool {
	for _, p := range s.parts[f] {
		if p.star && p.step == 1 {
			return true
		}
	}
	return false
}

func (s *Schedule) allSingle(f Field) bool {
	for _, p := range s.parts[f] {
		if !p.listed(f) {
			return false
		}
	}
	return true
}

// listed reports whether Explain spells out the part's values one by one:
// single values, and steps that do not divide their range evenly ("*/7" in
// the hour field runs at 00, 07, 14 and 21, so "every 7 hours" would be wrong).
func (p part) listed(f Field) bool {
	if p.single() || p.last() == p.lo {
		return true
	}
	if p.step == 1 {
		return false
	}
	if p.whole(f) {
		return (specs[f].max-specs[f].min+1)%p.step != 0
	}
	return (p.hi-p.lo)%p.step != 0
}

// whole reports whether the part spans its field, as "*/2" and "0-23/2" do.
func (p part) whole(f Field) bool { return p.lo == specs[f].min && p.hi == specs[f].top() }

// last is the highest value the part's steps reach.
func (p part) last() int { return p.lo + (p.hi-p.lo)/p.step*p.step }

// covers reports whether every value of a time field or the month matches.
// Day fields need isAll: "1-31" selects every day but still counts as set.
func (s *Schedule) covers(f Field) bool {
	return len(s.values(f)) == specs[f].top()-specs[f].min+1
}

// oneValue reports whether exactly one value of f matches.
func (s *Schedule) oneValue(f Field) bool { return len(s.values(f)) == 1 }

func (s *Schedule) timePhrase() string {
	// Several hour items, such as "9,12-14", read best as a list of times.
	hourList := s.allSingle(Hour) || len(s.parts[Hour]) > 1 && !s.covers(Hour)
	secs, mins, hours := s.values(Second), s.values(Minute), s.values(Hour)
	onMinute := len(secs) == 1 && secs[0] == 0
	if s.allSingle(Second) && s.allSingle(Minute) && hourList {
		if len(secs)*len(mins)*len(hours) <= maxListedTimes {
			showSec := len(secs) > 1 || secs[0] != 0
			var times []string
			for _, h := range hours {
				for _, m := range mins {
					for _, sec := range secs {
						times = append(times, s.clock(h, m, sec, showSec))
					}
				}
			}
			return "at " + joinAnd(times)
		}
	}

	if onMinute && len(mins) == 1 {
		if text := s.everyHours(mins[0]); text != "" {
			return text
		}
	}

	fields := []Field{Minute, Hour}
	if !onMinute {
		fields = []Field{Second, Minute, Hour}
	}
	text := ""
	finerSingle := false
	for i, f := range fields {
		var phrase string
		switch {
		case s.covers(f) && i == 0:
			phrase = "every " + specs[f].name
		case s.covers(f) && finerSingle:
			text += " of every " + specs[f].name
			finerSingle = false
			continue
		case s.covers(f):
			continue
		default:
			phrase = s.fieldPhrase(f, i > 0 && !s.oneValue(fields[i-1]))
		}
		if text != "" {
			text += ", "
		}
		text += phrase
		finerSingle = !s.covers(f)
		for _, p := range s.parts[f] {
			if p.whole(f) && !p.listed(f) {
				finerSingle = false // "every 5 minutes" needs no "of every hour"
			}
		}
	}
	return text
}

// everyHours describes one run at the given minute of regularly spaced
// hours: "every 2 hours from 09:30 through 17:30". It returns "" when the
// hours are not one such range.
func (s *Schedule) everyHours(minute int) string {
	if s.covers(Hour) {
		if minute == 0 {
			return "every hour, on the hour"
		}
		return ""
	}
	if len(s.parts[Hour]) != 1 || s.parts[Hour][0].listed(Hour) {
		return ""
	}
	p := s.parts[Hour][0]
	text := "every hour"
	if p.step > 1 {
		text = fmt.Sprintf("every %d hours", p.step)
	}
	if p.whole(Hour) && minute == 0 {
		return text + ", on the hour"
	}
	return text + " from " + s.clock(p.lo, minute, 0, false) + " through " + s.clock(p.last(), minute, 0, false)
}

// fieldPhrase describes a second, minute or hour field that is not "*".
// With during, the finer field has several values, so a step here selects
// whole minutes or hours in which those happen, not single runs.
func (s *Schedule) fieldPhrase(f Field, during bool) string {
	unit := specs[f].name
	var singles []string
	var others []string
	for _, p := range s.parts[f] {
		switch {
		case p.listed(f):
			for v := p.lo; v <= p.hi; v += p.step {
				if f == Hour {
					singles = append(singles, s.hour(v))
				} else {
					singles = append(singles, fmt.Sprint(v))
				}
			}
		case during && p.step > 1 && f == Hour:
			others = append(others, fmt.Sprintf("during every %s hour %s", ordinal(p.step), s.hourSpan(p.lo, p.last())))
		case during && p.step > 1:
			others = append(others, fmt.Sprintf("during every %s %s from %d through %d", ordinal(p.step), unit, p.lo, p.last()))
		case p.whole(f):
			others = append(others, fmt.Sprintf("every %d %ss", p.step, unit))
		case f == Hour && p.step == 1:
			others = append(others, s.hourSpan(p.lo, p.hi))
		case f == Hour:
			others = append(others, fmt.Sprintf("every %d hours %s", p.step, s.hourSpan(p.lo, p.hi)))
		case p.step == 1:
			others = append(others, fmt.Sprintf("every %s from %d through %d", unit, p.lo, p.hi))
		default:
			others = append(others, fmt.Sprintf("every %d %ss from %d through %d", p.step, unit, p.lo, p.hi))
		}
	}
	var all []string
	if f == Hour && len(singles) == 1 && len(others) == 0 {
		h := s.values(Hour)[0]
		return s.hourSpan(h, h)
	}
	if len(singles) > 0 {
		lead := "at " + unit
		if f == Hour {
			lead = "during hour"
		}
		if len(singles) > 1 {
			lead += "s"
		}
		all = append(all, lead+" "+joinAnd(singles))
	}
	return joinAnd(append(all, others...))
}

func (s *Schedule) dayPhrase() string {
	if len(s.domRules) > 0 {
		var out []string
		if s.domPlain {
			if s.isAll(DayOfMonth) {
				return ""
			}
			out = append(out, s.domPhrase())
		}
		for _, r := range s.domRules {
			out = append(out, r.phrase())
		}
		return joinAnd(out)
	}
	if s.dowRule != nil {
		return s.dowRule.phrase()
	}
	domAll, dowAll := s.isAll(DayOfMonth), s.isAll(DayOfWeek)
	// In "5,*" the star covers every day, but the leading 5 still
	// makes cron use OR when the weekday is also restricted.
	either := s.restricted(DayOfMonth) && s.restricted(DayOfWeek)
	if domAll && dowAll || either && (domAll || dowAll) {
		return ""
	}
	var dom, dow string
	if !domAll {
		dom = s.domPhrase()
	}
	if !dowAll {
		dow = "on " + joinAnd(s.namedParts(DayOfWeek, weekdayName))
	}
	switch {
	case dom == "":
		return dow
	case dow == "":
		return dom
	case either:
		return dom + " or " + dow + " (either one is enough)"
	}
	return dom + ", but only " + dow
}

func (s *Schedule) domPhrase() string {
	var singles, others []string
	for _, p := range s.parts[DayOfMonth] {
		switch {
		case p.single():
			singles = append(singles, fmt.Sprint(p.lo))
		case p.star:
			others = append(others, fmt.Sprintf("every %s day of the month from day 1", ordinal(p.step)))
		case p.step == 1:
			others = append(others, fmt.Sprintf("on days %d through %d of the month", p.lo, p.hi))
		default:
			others = append(others, fmt.Sprintf("every %s day from day %d through %d of the month", ordinal(p.step), p.lo, p.hi))
		}
	}
	var all []string
	if len(singles) == 1 {
		all = append(all, "on day "+singles[0]+" of the month")
	} else if len(singles) > 1 {
		all = append(all, "on days "+joinAnd(singles)+" of the month")
	}
	return joinAnd(append(all, others...))
}

func (s *Schedule) monthPhrase() string {
	if s.covers(Month) {
		return ""
	}
	return "in " + joinAnd(s.namedParts(Month, monthName))
}

// namedParts renders month or weekday parts as names. Ranges read
// "Monday through Friday"; stepped parts are spelled out value by value.
func (s *Schedule) namedParts(f Field, name func(int) string) []string {
	var out []string
	for _, p := range s.parts[f] {
		switch {
		case p.single():
			out = append(out, name(p.lo))
		case f == DayOfWeek && p.step == 1 && p.hi-p.lo == 7: // "0-7"
			out = append(out, "every day of the week")
		case p.step == 1 && !p.star:
			out = append(out, name(p.lo)+" through "+name(p.hi))
		default:
			for v := p.lo; v <= p.hi; v += p.step {
				out = append(out, name(v))
			}
		}
	}
	return out
}

func weekdayName(v int) string { return time.Weekday(v % 7).String() }
func monthName(v int) string   { return time.Month(v).String() }

func ordinal(n int) string {
	suffix := "th"
	switch {
	case n%100 >= 11 && n%100 <= 13:
	case n%10 == 1:
		suffix = "st"
	case n%10 == 2:
		suffix = "nd"
	case n%10 == 3:
		suffix = "rd"
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
