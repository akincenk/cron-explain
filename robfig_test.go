package cronexplain

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRobfigMatchesRobfigLibrary compares parsing and run times with the
// answers of robfig/cron v3.0.1 in testdata/robfig (see gen.go).
func TestRobfigMatchesRobfigLibrary(t *testing.T) {
	f, err := os.Open("testdata/robfig/robfig-3.0.1.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tor := mustLoad(t, "America/Toronto")
	starts := []time.Time{ // as in gen.go
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 8, 0, 0, 0, 0, tor),
		time.Date(2026, 11, 1, 0, 0, 0, 0, tor),
	}
	sc := bufio.NewScanner(f)
	checked := 0
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		expr, want, _ := strings.Cut(line, "\t")
		s, err := ParseDialect(expr, Robfig)
		if (err != nil) != (want == "ERR") {
			t.Errorf("%q: error = %v, robfig/cron says %q", expr, err, want)
			continue
		}
		if err != nil {
			continue
		}
		for i, want := range strings.Split(want, "\t") {
			var got []string
			for _, o := range s.Next(starts[i], starts[i].Location(), 5) {
				if o.Kind == Skipped {
					continue
				}
				// robfig/cron gives up after five years.
				if n := len(strings.Fields(want)); len(got) == n && n < 5 && o.Time.Year() > starts[i].Year()+4 {
					break
				}
				got = append(got, strconv.FormatInt(o.Time.Unix(), 10))
			}
			if strings.Join(got, " ") != want {
				t.Errorf("%q from %s:\n got %v\nwant %v", expr, starts[i], got, want)
			}
		}
		checked++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 200 {
		t.Fatalf("only %d expressions checked", checked)
	}
}

func TestRobfigErrors(t *testing.T) {
	tests := []struct{ expr, msg string }{
		{"0 0 * * 7", "out of range 0-6"},
		{"@reboot", "does not know @reboot"},
		{"@Daily", "lower case"},
		{"@every soon", "Go duration"},
		{"CRON_TZ=Asia/Tokyo 0 5 * * *", "time zone prefix"},
		{"0 0 * *", "got 4"},
		{"0 0 L * *", "not a number"},
	}
	for _, tt := range tests {
		_, err := ParseDialect(tt.expr, Robfig)
		if err == nil || !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("ParseDialect(%q) error = %v, want it to contain %q", tt.expr, err, tt.msg)
		}
	}
}

func TestRobfigExplain(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"0 3 */2 * 1", "At 03:00, every 2nd day of the month from day 1 or on Monday (either one is enough)."},
		{"0 3 ? * 1", "At 03:00, on Monday."},
		{"0 3 5,* * 1", "At 03:00, on Monday."},
		{"@daily", "At 00:00."},
		{"@every 1h30m", "Every 1h30m, counted from when the scheduler starts."},
		{"@every 2h", "Every 2h, counted from when the scheduler starts."},
		{"@every 90s", "Every 1m30s, counted from when the scheduler starts."},
		{"@every 10m", "Every 10m, counted from when the scheduler starts."},
		{"@every 5ms", "Every 1s, counted from when the scheduler starts."},
	}
	for _, tt := range tests {
		s, err := ParseDialect(tt.expr, Robfig)
		if err != nil {
			t.Fatalf("ParseDialect(%q): %v", tt.expr, err)
		}
		if got := s.Explain(); got != tt.want {
			t.Errorf("Explain(%q)\n got %q\nwant %q", tt.expr, got, tt.want)
		}
	}
}

func TestRobfigWarnings(t *testing.T) {
	tor := mustLoad(t, "America/Toronto")
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, tor)
	tests := []struct{ expr, want string }{
		{"0 3 */2 * 1", "day-or-weekday"},
		{"0 3 */2 * *", ""},
		{"0 3 31 * *", "short-month"},
		{"30 1 * * *", "dst-repeat"},
		{"@every 1h", ""},
	}
	for _, tt := range tests {
		s, err := ParseDialect(tt.expr, Robfig)
		if err != nil {
			t.Fatal(err)
		}
		w := s.Check(from, tor)
		if got := codes(w); got != tt.want {
			t.Errorf("Check(%q) = %q, want %q", tt.expr, got, tt.want)
		}
		if tt.want == "dst-repeat" && !strings.Contains(w[0].Message, "the job runs both times") {
			t.Errorf("message = %q", w[0].Message)
		}
	}
}
