package cronexplain

import (
	"fmt"
	"strings"
	"time"
)

// parseRobfig reads an expression the way github.com/robfig/cron v3 does:
// five fields (cron.ParseStandard, also used by Kubernetes) or six with
// seconds in front (cron.WithSeconds). The rules follow its parser.go.
func (s *Schedule) parseRobfig(expr string) error {
	s.robfig, s.dst = true, DSTEveryInstant
	fail := func(f string, format string, args ...any) error {
		return &ParseError{Expr: expr, Field: f, Msg: fmt.Sprintf(format, args...)}
	}
	text := s.expr
	if strings.HasPrefix(text, "TZ=") || strings.HasPrefix(text, "CRON_TZ=") {
		return fail("", "leave out the time zone prefix and choose the zone separately (robfig/cron accepts the prefix; Kubernetes refuses it and has a timeZone field instead)")
	}
	if d, ok := strings.CutPrefix(text, "@every "); ok {
		every, err := time.ParseDuration(d)
		if err != nil {
			return fail("", "@every needs a Go duration such as 90s or 1h30m, got %q", d)
		}
		// Like cron.Every: at least a second, in whole seconds.
		s.every = max(every, time.Second).Truncate(time.Second)
		return nil
	}
	if strings.HasPrefix(text, "@") {
		m, ok := macros[text]
		if !ok {
			return fail("", "robfig/cron does not know %s (known: @yearly, @annually, @monthly, @weekly, @daily, @midnight, @hourly in lower case, and @every with a duration)", text)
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
		return fail("", "expected 5 fields (or 6 with seconds), got %d%s", len(fields), quartzHint(fields))
	}
	for i, text := range fields {
		f, spec := Field(i), specs[i]
		if f == DayOfWeek {
			spec = robfigDowSpec
		}
		parts, err := parseField(strings.ReplaceAll(text, "?", "*"), spec, false)
		if err != nil {
			return fail(f.String(), "%v", err)
		}
		s.setParts(f, parts)
	}
	return nil
}

// Every returns the interval of a robfig/cron "@every" schedule, or 0. Such
// a schedule counts from the moment the scheduler starts, so it has no
// fixed run times.
func (s *Schedule) Every() time.Duration { return s.every }

// untimed reports whether the schedule has no run times on the clock.
func (s *Schedule) untimed() bool { return s.reboot || s.every > 0 }

// shortDuration formats d without the zero units time.Duration adds: "1h30m".
func shortDuration(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}
