package cronexplain

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestQuartzMatchesQuartzLibrary compares parsing and run times with the
// results of the real Quartz 2.5.2 library in testdata/quartz (see Gen.java).
// Lines where W moves a day that has several run times are left out of that
// file: Quartz itself fires only some of them (see quartz-w-several-times).
func TestQuartzMatchesQuartzLibrary(t *testing.T) {
	f, err := os.Open("testdata/quartz/quartz-2.5.2.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	sc := bufio.NewScanner(f)
	checked := 0
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		expr, want, _ := strings.Cut(line, "\t")
		s, err := ParseDialect(expr, Quartz)
		if want == "ERR" {
			if err == nil {
				t.Errorf("%q: Quartz refuses it, cron-explain accepted it", expr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: Quartz accepts it, cron-explain says %v", expr, err)
			continue
		}
		var wantTimes []string
		if want != "" {
			wantTimes = strings.Split(want, " ")
		}
		var got []string
		for _, o := range s.Next(from, time.UTC, len(wantTimes)) {
			got = append(got, strconv.FormatInt(o.Time.Unix(), 10))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q:\n got %v\nwant %v", expr, got, wantTimes)
		}
		checked++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 300 {
		t.Fatalf("only %d expressions checked", checked)
	}
}

func TestQuartzErrors(t *testing.T) {
	tests := []struct{ expr, field, msg string }{
		{"0 0 12 * * *", "", `needs "?"`},
		{"0 0 12 ? * ?", "", "not both"},
		{"0 0 12 * *", "", "6 fields"},
		{"0 0 12 ? * * 2027 1", "", "got 8"},
		{"@daily", "", "no macros"},
		// Quartz accepts these but ignores part of them; cron-explain refuses.
		{"0 0 12 1-5W * ?", "day of month", "ignores the W"},
		{"0 0 12 ? * 2-6L", "day of week", "ignores the L"},
		{"0 0 12 ? * 2#1,6", "day of week", "ignores the other values"},
		{"0 0 12 ? * 6L,2", "day of week", "cannot be combined"},
		{"0 0 12 ? * 2#6", "day of week", "1 to 5"},
		{"0 0 12 ? * 0", "day of week", "out of range 1-7"},
		{"0 0 12 L-31 * ?", "day of month", "at most 30"},
		{"0 0 12 32W * ?", "day of month", "1 to 31"},
		{"0 0 12 ? * * 1969", "year", "out of range 1970-2199"},
		{"0 0 12 ? * * 2030-2027", "year", "starts after it ends"},
	}
	for _, tt := range tests {
		_, err := ParseDialect(tt.expr, Quartz)
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("ParseDialect(%q) error = %v, want *ParseError", tt.expr, err)
		}
		if pe.Field != tt.field || !strings.Contains(pe.Msg, tt.msg) {
			t.Errorf("ParseDialect(%q) = field %q msg %q, want field %q msg containing %q", tt.expr, pe.Field, pe.Msg, tt.field, tt.msg)
		}
	}
}

func TestStandardPointsToQuartz(t *testing.T) {
	for _, expr := range []string{"0 0 12 ? * MON-FRI", "0 0 12 L * *", "0 0 0 1 1 ? 2027", "0 15 10 * * 6#3"} {
		_, err := Parse(expr)
		if err == nil || !strings.Contains(err.Error(), "-dialect quartz") {
			t.Errorf("Parse(%q) error = %v, want a hint about -dialect quartz", expr, err)
		}
	}
	if _, err := Parse("0 0 32 * *"); err == nil || strings.Contains(err.Error(), "quartz") {
		t.Errorf("plain mistake should not mention Quartz: %v", err)
	}
}

func TestQuartzExplain(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"0 0 2 ? * MON-FRI", "At 02:00, on Monday through Friday."},
		{"0 0 2 ? * 2-6", "At 02:00, on Monday through Friday."},
		{"0 0 12 L * ?", "At 12:00, on the last day of the month."},
		{"0 0 12 L-1 * ?", "At 12:00, on the day before the last day of the month."},
		{"0 0 23 L-2 * ?", "At 23:00, on the 2nd day before the last day of the month."},
		{"0 0 9 LW * ?", "At 09:00, on the last weekday (Monday to Friday) of the month."},
		{"0 30 6 15W * ?", "At 06:30, on the weekday nearest day 15 of the month (Monday to Friday, never in another month)."},
		{"0 0 12 1,L * ?", "At 12:00, on day 1 of the month and on the last day of the month."},
		{"0 0 12 *,L * ?", "At 12:00."},
		{"0 0 12 ? * * 2028,*", "At 12:00."},
		{"0 0 18 ? * 6L", "At 18:00, on the last Friday of the month."},
		{"0 15 10 ? * FRI#3", "At 10:15, on the third Friday of the month."},
		{"0 0 12 ? * L", "At 12:00, on Saturday."},
		{"0 0 22-2 ? * FRI-MON", "At minute 0, from 22:00 through 23:59 and from 00:00 through 02:59, on Friday through Saturday and Sunday through Monday."},
		{"0 0 0 1 1 ? 2027", "At 00:00, on January 1, in 2027."},
		{"0 0 12 ? * * 2027-2029,2031", "At 12:00, in 2027 through 2029 and 2031."},
		{"0 0 12 ? * * 2028/4", "At 12:00, every 4 years from 2028 through 2199."},
	}
	for _, tt := range tests {
		s, err := ParseDialect(tt.expr, Quartz)
		if err != nil {
			t.Fatalf("ParseDialect(%q): %v", tt.expr, err)
		}
		if got := s.Explain(); got != tt.want {
			t.Errorf("Explain(%q)\n got %q\nwant %q", tt.expr, got, tt.want)
		}
	}
}

func TestQuartzWarnings(t *testing.T) {
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	codes := func(expr string) string {
		s, err := ParseDialect(expr, Quartz)
		if err != nil {
			t.Fatalf("ParseDialect(%q): %v", expr, err)
		}
		var out []string
		for _, w := range s.Check(from, time.UTC) {
			out = append(out, w.Code)
		}
		return strings.Join(out, ",")
	}
	tests := []struct{ expr, want string }{
		{"0 0 12 ? * L", "quartz-l-saturday"},
		{"0 0 12 ? * 7", ""},
		{"0 0/15 9 15W * ?", "quartz-w-several-times"},
		{"0 0 9 15W * ?", ""},
		{"0 0 12 31 * ?", "short-month"},
		{"0 0 12 L * ?", ""},
		{"0 0 12 1 1 ? 2020", "never-runs"},
	}
	for _, tt := range tests {
		if got := codes(tt.expr); got != tt.want {
			t.Errorf("Check(%q) = %q, want %q", tt.expr, got, tt.want)
		}
	}
}
