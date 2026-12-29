package cronexplain

import (
	"strings"
	"testing"
	"time"
)

func codes(w []Warning) string {
	var c []string
	for _, x := range w {
		c = append(c, x.Code)
	}
	return strings.Join(c, ",")
}

func TestCheckCodes(t *testing.T) {
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	tests := []struct{ expr, want string }{
		{"0 9 * * 1-5", ""},
		{"*/15 * * * *", ""},
		{"0 0 30 2 *", "never-runs"},
		{"0 0 31 4,6 *", "never-runs"},
		{"0 0 1 * 1", "day-or-weekday"},
		{"0 0 */2 * 1", "star-step-day"},
		{"0 0 *,5 * 1", ""},
		{"0 0 5,* * 1", "day-or-weekday"},
		{"*/7 * * * *", "uneven-step"},
		{"0 */5 * * *", "uneven-step"},
		{"*/25 * * * * *", "uneven-step"},
		{"0 0 31 * *", "short-month"},
		{"0 0 29 * *", "leap-day"},
		{"0 0 30 1-3 *", "short-month"},
	}
	for _, tt := range tests {
		if got := codes(mustParse(t, tt.expr).Check(from, time.UTC)); got != tt.want {
			t.Errorf("Check(%q) = %q, want %q", tt.expr, got, tt.want)
		}
	}
}

func TestCheckMessages(t *testing.T) {
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	w := mustParse(t, "*/7 * * * *").Check(from, time.UTC)
	want := "*/7 in the minute field restarts at 0: it runs at 0, 7, ... 56 and then at 0, so the last gap is 4 minutes, not 7."
	if len(w) != 1 || w[0].Message != want {
		t.Errorf("got %+v\nwant %q", w, want)
	}
	w = mustParse(t, "0 0 31 * *").Check(from, time.UTC)
	want = "Day 31 does not exist in February, April, June, September and November, so there is no run on that day in those months."
	if len(w) != 1 || w[0].Message != want {
		t.Errorf("got %+v\nwant %q", w, want)
	}
}

func TestCheckDST(t *testing.T) {
	tor := mustLoad(t, "America/Toronto")
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, tor)
	w := mustParse(t, "30 2 * * *").Check(from, tor)
	if codes(w) != "dst-skip" {
		t.Fatalf("02:30 daily from June 2026: got %+v", w)
	}
	if !strings.Contains(w[0].Message, "On 2027-03-14 clocks in America/Toronto move forward: 02:30:00 does not exist") {
		t.Errorf("message = %q", w[0].Message)
	}

	w = mustParse(t, "*/15 1 * * *").Check(from, tor)
	if codes(w) != "dst-repeat" || !strings.Contains(w[0].Message, "4 run times from 01:00:00 to 01:45:00 happen twice") {
		t.Errorf("01:xx on fall-back day: got %+v", w)
	}

	// Days that do not match the schedule are not reported.
	if w := mustParse(t, "30 2 * * 1-5").Check(from, tor); len(w) != 0 {
		t.Errorf("weekday-only schedule should miss the Sunday changes, got %+v", w)
	}
	// Times away from the change are fine.
	if w := mustParse(t, "0 9 * * *").Check(from, tor); len(w) != 0 {
		t.Errorf("09:00 is never skipped, got %+v", w)
	}
}

func TestCheckDSTCronie(t *testing.T) {
	tor := mustLoad(t, "America/Toronto")
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, tor)
	tests := []struct{ expr, want string }{
		{"30 2 * * *", "02:30:00 does not exist that day, so cronie runs the job right after the change, at 03:00 EDT."},
		{"*/30 2 * * *", "so there is no run."},
		{"30 1 * * *", "01:30:00 happens twice; cronie runs the job only the first time (EDT)."},
		{"*/30 1 * * *", "happen twice; the job runs both times."},
	}
	for _, tt := range tests {
		s := mustParse(t, tt.expr)
		s.SetDST(DSTCronie)
		if w := s.Check(from, tor); len(w) != 1 || !strings.HasSuffix(w[0].Message, tt.want) {
			t.Errorf("%s: got %+v, want %q", tt.expr, w, tt.want)
		}
	}
}

func TestCheckDSTOverMidnight(t *testing.T) {
	// Nuuk moved from 2026-03-28 23:00 to 2026-03-29 00:00.
	nuuk := mustLoad(t, "America/Nuuk")
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, nuuk)
	w := mustParse(t, "30 23 28 3 *").Check(from, nuuk)
	if codes(w) != "dst-skip" || !strings.HasPrefix(w[0].Message, "On 2026-03-28 ") {
		t.Errorf("got %+v", w)
	}
}

func TestCheckNeverRunsFollowsRunList(t *testing.T) {
	van := mustLoad(t, "America/Vancouver")
	tests := []struct {
		expr string
		from time.Time
		loc  *time.Location
		want string
	}{
		// Already 2027 in UTC, but the run in Vancouver is still to come.
		{"0 0 20 31 12 ? 2026", time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC), van, ""},
		// The last run was earlier the same day.
		{"0 0 0 1 1 ? 2027", time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), time.UTC, "never-runs"},
	}
	for _, tt := range tests {
		s, err := ParseDialect(tt.expr, Quartz)
		if err != nil {
			t.Fatal(err)
		}
		if got := codes(s.Check(tt.from, tt.loc)); got != tt.want {
			t.Errorf("Check(%q) = %q, want %q", tt.expr, got, tt.want)
		}
	}
}

func TestCheckNoLaterRuns(t *testing.T) {
	s, err := ParseDialect("0 0 12 ? * MON 2020", Quartz)
	if err != nil {
		t.Fatal(err)
	}
	w := s.Check(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	if codes(w) != "never-runs" || !strings.Contains(w[0].Message, "no run in the 30 years after 2026-12-01 00:00") {
		t.Errorf("got %+v", w)
	}
}
