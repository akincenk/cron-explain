// Package cronexplain parses cron expressions, describes them in plain
// English, lists their next run times in a time zone, and warns about
// common mistakes.
package cronexplain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Field identifies one position of a cron expression.
type Field int

// Fields in the order they appear in a six-field expression.
const (
	Second Field = iota
	Minute
	Hour
	DayOfMonth
	Month
	DayOfWeek
)

type fieldSpec struct {
	name     string
	min, max int
	names    map[string]int
}

// top is the highest value "*" and "a/n" reach. In the standard day of
// week field 7 is a second name for Sunday, so they stop at 6.
func (sp fieldSpec) top() int {
	if sp.min == 0 && sp.max == 7 {
		return 6
	}
	return sp.max
}

var monthNames = map[string]int{
	"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6,
	"JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
}

var dayNames = map[string]int{
	"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6,
}

var specs = [...]fieldSpec{
	Second:     {"second", 0, 59, nil},
	Minute:     {"minute", 0, 59, nil},
	Hour:       {"hour", 0, 23, nil},
	DayOfMonth: {"day of month", 1, 31, nil},
	Month:      {"month", 1, 12, monthNames},
	DayOfWeek:  {"day of week", 0, 7, dayNames},
}

func (f Field) String() string { return specs[f].name }

// Dialect selects which cron syntax ParseDialect reads.
type Dialect int

const (
	// Standard is Vixie cron and cronie: five fields, or six with seconds.
	Standard Dialect = iota
	// Quartz is the Java Quartz Scheduler's CronExpression: seconds first,
	// an optional year last, "?" in one day field, L, W and #, and
	// weekdays numbered 1 (Sunday) to 7 (Saturday).
	Quartz
	// Robfig is github.com/robfig/cron v3 for Go, which Kubernetes uses for
	// CronJob schedules. "?" means "*", 7 is not a weekday, "*/n" counts as
	// limiting a day field, and "@every <duration>" is a macro.
	Robfig
)

// quartzDayNames numbers weekdays the Quartz way, 1 = Sunday.
var quartzDayNames = map[string]int{
	"SUN": 1, "MON": 2, "TUE": 3, "WED": 4, "THU": 5, "FRI": 6, "SAT": 7,
}

var (
	quartzDowSpec = fieldSpec{"day of week", 1, 7, quartzDayNames}
	yearSpec      = fieldSpec{"year", 1970, 2199, nil}
	robfigDowSpec = fieldSpec{"day of week", 0, 6, dayNames}
)

// part is one comma-separated item of a field: a single value, a range,
// or a stepped range. A star is a range over the whole field with star set.
type part struct {
	lo, hi, step int
	star         bool
}

func (p part) single() bool { return !p.star && p.lo == p.hi }

// Schedule is a parsed cron expression.
type Schedule struct {
	expr       string
	reboot     bool
	hasSeconds bool
	dst        DST
	clock12    bool // Explain writes "9:30 AM"; set only by Explain12
	parts      [6][]part
	bits       [6]uint64

	// Robfig only.
	robfig bool
	every  time.Duration // set for "@every <duration>"

	// Quartz only.
	quartz    bool
	domRules  []*dayRule // L and W items in day of month
	domPlain  bool       // day of month also lists plain days
	dowRule   *dayRule   // nL or n#k in day of week
	years     []part     // empty means every year
	saturdayL bool       // "L" alone in day of week, which Quartz reads as Saturday
}

// ParseError reports a problem with one field of an expression.
type ParseError struct {
	Expr  string
	Field string // empty when the problem is not tied to one field
	Msg   string
}

func (e *ParseError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("cron expression %q: %s", e.Expr, e.Msg)
	}
	return fmt.Sprintf("cron expression %q: %s field: %s", e.Expr, e.Field, e.Msg)
}

var macros = map[string]string{
	"@yearly":   "0 0 1 1 *",
	"@annually": "0 0 1 1 *",
	"@monthly":  "0 0 1 * *",
	"@weekly":   "0 0 * * 0",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@hourly":   "0 * * * *",
}

// Parse reads a standard five-field expression (minute hour day-of-month
// month day-of-week), a six-field expression with seconds in front, or one
// of the macros @yearly, @annually, @monthly, @weekly, @daily, @midnight,
// @hourly and @reboot. Month and weekday names (JAN, MON) are accepted in any case, and
// both 0 and 7 mean Sunday.
func Parse(expr string) (*Schedule, error) {
	return ParseDialect(expr, Standard)
}

// ParseDialect reads expr in the given dialect. For Quartz see
// parseQuartz, for Robfig parseRobfig; Standard is the same as Parse.
func ParseDialect(expr string, d Dialect) (*Schedule, error) {
	s := &Schedule{expr: strings.TrimSpace(expr)}
	switch d {
	case Quartz:
		return s, s.parseQuartz(expr)
	case Robfig:
		return s, s.parseRobfig(expr)
	}
	text := s.expr
	if strings.EqualFold(text, "@reboot") {
		s.reboot = true
		return s, nil
	}
	if strings.HasPrefix(text, "@") {
		m, ok := macros[strings.ToLower(text)]
		if !ok {
			return nil, &ParseError{Expr: expr, Msg: fmt.Sprintf("unknown macro %s (known: @yearly, @annually, @monthly, @weekly, @daily, @midnight, @hourly, @reboot)", text)}
		}
		text = m
	}
	fields := strings.Fields(text)
	switch len(fields) {
	case 5:
		fields = append([]string{"0"}, fields...)
	case 6:
		s.hasSeconds = true
	default:
		return nil, &ParseError{Expr: expr, Msg: fmt.Sprintf("expected 5 fields (or 6 with seconds), got %d%s", len(fields), quartzHint(fields))}
	}
	for i, text := range fields {
		f := Field(i)
		parts, err := parseField(text, specs[f], false)
		if err != nil {
			return nil, &ParseError{Expr: expr, Field: f.String(), Msg: err.Error() + quartzHint(fields)}
		}
		s.setParts(f, parts)
	}
	return s, nil
}

func (s *Schedule) setParts(f Field, parts []part) {
	s.parts[f] = parts
	for _, p := range parts {
		for v := p.lo; v <= p.hi; v += p.step {
			if f == DayOfWeek && v == 7 {
				s.bits[f] |= 1 // 7 is Sunday, like 0
				break
			}
			s.bits[f] |= 1 << uint(v)
		}
	}
}

// quartzHint points at -dialect quartz when a standard expression that
// failed to parse uses Quartz-only syntax.
func quartzHint(fields []string) string {
	quartz := len(fields) == 7 || strings.ContainsAny(strings.Join(fields, " "), "?#")
	if len(fields) >= 6 {
		quartz = quartz || strings.ContainsAny(strings.ToUpper(fields[3]), "LW")
	}
	if quartz {
		return " (this looks like a Quartz expression; Quartz syntax is read with -dialect quartz)"
	}
	return ""
}

func parseField(text string, spec fieldSpec, wrap bool) ([]part, error) {
	var parts []part
	for _, item := range strings.Split(text, ",") {
		if item == "" {
			return nil, fmt.Errorf("empty item in %q", text)
		}
		p, err := parseItem(item, spec, wrap)
		if err != nil {
			return nil, err
		}
		parts = append(parts, p...)
	}
	return parts, nil
}

// parseItem reads one comma-separated item. With wrap, a range that ends
// before it starts runs past the top of the field and on from the bottom,
// as Quartz reads "22-2" (22, 23, 0, 1, 2); it comes back as two parts.
func parseItem(item string, spec fieldSpec, wrap bool) ([]part, error) {
	p, err := parseOne(item, spec, wrap)
	if err != nil || p.hi >= p.lo {
		return []part{p}, err
	}
	size := spec.max - spec.min + 1
	var low, high []int
	for v := p.lo; v <= p.hi+size; v += p.step {
		if v > spec.max {
			low = append(low, v-size)
		} else {
			high = append(high, v)
		}
	}
	var out []part
	for _, vals := range [][]int{high, low} {
		switch len(vals) {
		case 0:
		case 1:
			out = append(out, part{lo: vals[0], hi: vals[0], step: 1})
		default:
			out = append(out, part{lo: vals[0], hi: vals[len(vals)-1], step: p.step})
		}
	}
	return out, nil
}

func parseOne(item string, spec fieldSpec, wrap bool) (part, error) {
	rangeText, stepText, hasStep := strings.Cut(item, "/")
	p := part{step: 1}
	switch {
	case rangeText == "*":
		p.lo, p.hi, p.star = spec.min, spec.top(), true
	default:
		loText, hiText, isRange := strings.Cut(rangeText, "-")
		lo, err := parseValue(loText, spec)
		if err != nil {
			return p, err
		}
		p.lo, p.hi = lo, lo
		if isRange {
			hi, err := parseValue(hiText, spec)
			if err != nil {
				return p, err
			}
			if hi < lo && !wrap {
				return p, fmt.Errorf("range %s starts after it ends", rangeText)
			}
			p.hi = hi
		} else if hasStep {
			// "5/15" means "5-max/15", as in most cron implementations.
			p.hi = spec.top()
		}
	}
	if hasStep {
		step, err := strconv.Atoi(stepText)
		if err != nil || step < 1 {
			return p, fmt.Errorf("step %q must be a whole number of at least 1", stepText)
		}
		if step > spec.max-spec.min+1 {
			return p, fmt.Errorf("step %d is larger than the field (%d-%d)", step, spec.min, spec.max)
		}
		p.step = step
		if !p.star && p.lo == p.hi {
			return p, fmt.Errorf("step on a single value %s has no effect; use a range like %d-%d/%d", item, p.lo, spec.max, step)
		}
	}
	return p, nil
}

func parseValue(text string, spec fieldSpec) (int, error) {
	if text == "" {
		return 0, fmt.Errorf("missing value")
	}
	if v, ok := spec.names[strings.ToUpper(text)]; ok {
		return v, nil
	}
	v, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number or a known name", text)
	}
	if v < spec.min || v > spec.max {
		return 0, fmt.Errorf("%d is out of range %d-%d", v, spec.min, spec.max)
	}
	return v, nil
}

// String returns the expression as it was given (trimmed).
func (s *Schedule) String() string { return s.expr }

// Reboot reports whether the expression is @reboot, which runs once when
// the cron daemon starts and has no run times.
func (s *Schedule) Reboot() bool { return s.reboot }

// HasSeconds reports whether the expression had a seconds field.
func (s *Schedule) HasSeconds() bool { return s.hasSeconds }

func (s *Schedule) has(f Field, v int) bool { return s.bits[f]&(1<<uint(v)) != 0 }

// restricted reports whether a day field counts as limiting the days. When
// both day fields do, cron runs on days matching either one (OR). Like
// Vixie cron and cronie, a field that starts with "*" (including "*/2")
// does not count as limiting. In robfig/cron only a plain "*" anywhere in
// the list does that, so "*/2" is limiting.
func (s *Schedule) restricted(f Field) bool {
	if s.robfig {
		return !s.isAll(f)
	}
	return !s.parts[f][0].star
}

func (s *Schedule) values(f Field) []int {
	var out []int
	for v := specs[f].min; v <= specs[f].max; v++ {
		if s.has(f, v) {
			out = append(out, v)
		}
	}
	return out
}
