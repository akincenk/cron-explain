package cronexplain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The rules below follow org.quartz.CronExpression (Quartz Scheduler 2.x):
// its documentation for the syntax and its source for the details the
// documentation leaves open, such as "L-3" meaning the last day minus 3.

type ruleKind int

const (
	lastDay        ruleKind = iota // L, L-n: the last day of the month minus offset
	nearestWeekday                 // nW, LW, L-nW: Monday to Friday nearest a day
	lastWeekdayOf                  // nL: the last given weekday of the month
	nthWeekdayOf                   // n#k: the k-th given weekday of the month
)

// dayRule is a Quartz L, W or # item, which picks a different day every
// month and so cannot be stored as a set of day numbers.
type dayRule struct {
	kind     ruleKind
	fromLast bool         // nearestWeekday: counted from the last day
	day      int          // nearestWeekday: the day, when not fromLast
	offset   int          // days before the last day
	weekday  time.Weekday // lastWeekdayOf, nthWeekdayOf
	nth      int          // nthWeekdayOf: 1 to 5
}

var (
	quartzLastDay = regexp.MustCompile(`^L(?:-(\d+))?(W?)$`)
	quartzNearest = regexp.MustCompile(`^(\d+)W$`)
	quartzLastDow = regexp.MustCompile(`^([0-9]+|[A-Z]{3})L$`)
	quartzNthDow  = regexp.MustCompile(`^([0-9]+|[A-Z]{3})#(.*)$`)
)

// parseQuartz reads a Quartz expression: second, minute, hour, day of
// month, month, day of week and an optional year. Exactly one day field is
// "?". L, W and # have to be the only item in their field: Quartz refuses
// lists with them in the day of week field, and its documentation warns
// that lists or ranges with L give unexpected results in the day of month
// field. Ranges may wrap around ("22-2", "FRI-MON"), as in Quartz.
func (s *Schedule) parseQuartz(expr string) error {
	s.quartz, s.hasSeconds = true, true
	fail := func(f string, format string, args ...any) error {
		return &ParseError{Expr: expr, Field: f, Msg: fmt.Sprintf(format, args...)}
	}
	fields := strings.Fields(strings.ToUpper(s.expr))
	if len(fields) != 6 && len(fields) != 7 {
		msg := "Quartz expressions have 6 fields (second minute hour day-of-month month day-of-week) or 7 with a year, got %d"
		if strings.HasPrefix(s.expr, "@") {
			msg = "Quartz has no macros such as @daily; " + msg
		}
		return fail("", msg, len(fields))
	}
	for _, f := range []Field{Second, Minute, Hour, Month} {
		parts, err := parseField(fields[f], specs[f], true)
		if err != nil {
			return fail(f.String(), "%v", err)
		}
		s.setParts(f, parts)
	}

	domText, dowText := fields[DayOfMonth], fields[DayOfWeek]
	switch {
	case domText == "?" && dowText == "?":
		return fail("", `"?" can be in day of month or day of week, not both`)
	case domText != "?" && dowText != "?":
		return fail("", `Quartz needs "?" in day of month or day of week; it does not support setting both (got %q and %q)`, domText, dowText)
	}
	all := func(f Field) { s.setParts(f, []part{{lo: specs[f].min, hi: specs[f].top(), step: 1, star: true}}) }
	all(DayOfMonth)
	all(DayOfWeek)

	if domText != "?" {
		// Like Quartz, a day matches when it is one of the listed days or
		// is picked by one of the L and W items: "1,L" is the first and
		// the last day of the month.
		var days []part
		for _, item := range strings.Split(domText, ",") {
			rule, err := quartzDomRule(item)
			if err != nil {
				return fail(DayOfMonth.String(), "%v", err)
			}
			if rule != nil {
				s.domRules = append(s.domRules, rule)
				continue
			}
			p, err := parseField(item, specs[DayOfMonth], true)
			if err != nil {
				return fail(DayOfMonth.String(), "%v", err)
			}
			days = append(days, p...)
		}
		if len(days) > 0 {
			s.domPlain = true
			s.bits[DayOfMonth] = 0
			s.setParts(DayOfMonth, days)
		}
	}
	if dowText != "?" {
		rule, err := quartzDowRule(dowText)
		if err != nil {
			return fail(DayOfWeek.String(), "%v", err)
		}
		switch {
		case rule != nil:
			s.dowRule = rule
		case dowText == "L":
			s.saturdayL = true
			s.bits[DayOfWeek] = 0
			s.setParts(DayOfWeek, []part{{lo: 6, hi: 6, step: 1}})
		default:
			parts, err := parseField(dowText, quartzDowSpec, true)
			if err != nil {
				return fail(DayOfWeek.String(), "%v", err)
			}
			for i := range parts {
				parts[i].lo--
				parts[i].hi--
			}
			s.bits[DayOfWeek] = 0
			s.setParts(DayOfWeek, parts)
		}
	}

	if len(fields) == 7 && fields[6] != "*" {
		parts, err := parseField(fields[6], yearSpec, false)
		if err != nil {
			return fail("year", "%v", err)
		}
		s.years = parts
	}
	return nil
}

// quartzDomRule reads one item: L, L-n, LW, L-nW or nW. It returns nil,
// nil for an ordinary item.
func quartzDomRule(text string) (*dayRule, error) {
	if !strings.ContainsAny(text, "LW") {
		return nil, nil
	}
	if m := quartzLastDay.FindStringSubmatch(text); m != nil {
		offset := 0
		if m[1] != "" {
			offset, _ = strconv.Atoi(m[1])
			if offset > 30 {
				return nil, fmt.Errorf("offset from the last day must be at most 30, got %d", offset)
			}
		}
		if m[2] == "W" {
			return &dayRule{kind: nearestWeekday, fromLast: true, offset: offset}, nil
		}
		return &dayRule{kind: lastDay, offset: offset}, nil
	}
	if m := quartzNearest.FindStringSubmatch(text); m != nil {
		day, _ := strconv.Atoi(m[1])
		if day < 1 || day > 31 {
			return nil, fmt.Errorf("%dW: the day must be 1 to 31", day)
		}
		return &dayRule{kind: nearestWeekday, day: day}, nil
	}
	if strings.ContainsAny(text, "-/") && strings.HasSuffix(text, "W") && !strings.HasPrefix(text, "L") {
		return nil, fmt.Errorf("W works on one day, such as 15W; Quartz ignores the W in %q and runs on every day of the range", text)
	}
	return nil, fmt.Errorf("%q is not a Quartz day: use L, L-n, LW, L-nW or nW with a single day such as 15W", text)
}

// quartzDowRule reads nL and n#k, with n a number from 1 (Sunday) to 7 or
// a weekday name. It returns nil, nil for other fields, including a lone
// "L", which Quartz reads as 7 (Saturday).
func quartzDowRule(text string) (*dayRule, error) {
	if text == "L" || !strings.ContainsAny(text, "L#") {
		return nil, nil
	}
	if strings.Contains(text, ",") {
		if strings.Contains(text, "#") {
			return nil, fmt.Errorf("# works with one weekday only; Quartz ignores the other values in %q", text)
		}
		return nil, fmt.Errorf("L cannot be combined with other weekdays (Quartz refuses %q too)", text)
	}
	if m := quartzLastDow.FindStringSubmatch(text); m != nil {
		wd, err := parseValue(m[1], quartzDowSpec)
		if err != nil {
			return nil, err
		}
		return &dayRule{kind: lastWeekdayOf, weekday: time.Weekday(wd - 1)}, nil
	}
	if m := quartzNthDow.FindStringSubmatch(text); m != nil {
		wd, err := parseValue(m[1], quartzDowSpec)
		if err != nil {
			return nil, err
		}
		nth, err := strconv.Atoi(m[2])
		if err != nil || nth < 1 || nth > 5 {
			return nil, fmt.Errorf("# must be followed by a number from 1 to 5, got %q", m[2])
		}
		return &dayRule{kind: nthWeekdayOf, weekday: time.Weekday(wd - 1), nth: nth}, nil
	}
	if strings.HasSuffix(text, "L") && strings.ContainsAny(text, "-/") {
		return nil, fmt.Errorf("L works on one weekday, such as 6L; Quartz ignores the L in %q and runs on every day of the range", text)
	}
	return nil, fmt.Errorf("%q is not a Quartz weekday: use nL (last) or n#k (k-th) with one weekday, such as 6L or FRI#3", text)
}

// matches reports whether day (a date in time.UTC) is picked by the rule.
func (r *dayRule) matches(day time.Time) bool {
	last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	d := day.Day()
	switch r.kind {
	case lastDay:
		return d == last-r.offset
	case nearestWeekday:
		target := r.day
		if r.fromLast {
			target = last - r.offset
		}
		if target < 1 || target > last {
			return false
		}
		// Quartz moves a Saturday back and a Sunday forward, but never
		// out of the month: Saturday the 1st moves to Monday the 3rd and a
		// Sunday on the last day to the Friday before.
		switch time.Date(day.Year(), day.Month(), target, 0, 0, 0, 0, time.UTC).Weekday() {
		case time.Saturday:
			if target == 1 {
				target += 2
			} else {
				target--
			}
		case time.Sunday:
			if target == last {
				target -= 2
			} else {
				target++
			}
		}
		return d == target
	case lastWeekdayOf:
		return day.Weekday() == r.weekday && d+7 > last
	default:
		return day.Weekday() == r.weekday && (d-1)/7+1 == r.nth
	}
}

func (r *dayRule) phrase() string {
	before := func(n int) string {
		if n == 1 {
			return "the day before the last day of the month"
		}
		return fmt.Sprintf("the %s day before the last day of the month", ordinal(n))
	}
	switch r.kind {
	case lastDay:
		if r.offset == 0 {
			return "on the last day of the month"
		}
		return "on " + before(r.offset)
	case nearestWeekday:
		switch {
		case r.fromLast && r.offset == 0:
			return "on the last weekday (Monday to Friday) of the month"
		case r.fromLast:
			return "on the weekday nearest " + before(r.offset) + " (Monday to Friday, never in another month)"
		}
		return fmt.Sprintf("on the weekday nearest day %d of the month (Monday to Friday, never in another month)", r.day)
	case lastWeekdayOf:
		return fmt.Sprintf("on the last %s of the month", r.weekday)
	}
	return fmt.Sprintf("on the %s %s of the month", [...]string{"first", "second", "third", "fourth", "fifth"}[r.nth-1], r.weekday)
}

func (s *Schedule) matchesYear(y int) bool {
	if len(s.years) == 0 {
		return true
	}
	for _, p := range s.years {
		if y >= p.lo && y <= p.hi && (y-p.lo)%p.step == 0 {
			return true
		}
	}
	return false
}

func (s *Schedule) yearPhrase() string {
	var plain, stepped []string
	for _, p := range s.years {
		switch {
		case p.star && p.step == 1:
			return ""
		case p.single():
			plain = append(plain, fmt.Sprint(p.lo))
		case p.step == 1:
			plain = append(plain, fmt.Sprintf("%d through %d", p.lo, p.hi))
		default:
			stepped = append(stepped, fmt.Sprintf("every %d years from %d through %d", p.step, p.lo, p.hi))
		}
	}
	var out []string
	if len(plain) > 0 {
		out = append(out, "in "+joinAnd(plain))
	}
	return joinAnd(append(out, stepped...))
}

func (s *Schedule) hasNearestWeekday() bool {
	for _, r := range s.domRules {
		if r.kind == nearestWeekday {
			return true
		}
	}
	return false
}
