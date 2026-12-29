package cronexplain

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/explain.txt again")

// TestExplainGolden compares the wording for common patterns with
// testdata/explain.txt. After a wording change run
//
//	go test -run ExplainGolden . -update
//
// and read the difference before committing it.
func TestExplainGolden(t *testing.T) {
	const path = "testdata/explain.txt"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dialects := map[string]Dialect{"standard": Standard, "quartz": Quartz, "robfig": Robfig}
	var out strings.Builder
	count := 0
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if strings.HasPrefix(line, "#") || len(f) < 2 {
			out.WriteString(line)
			continue
		}
		s, err := ParseDialect(f[1], dialects[f[0]])
		if err != nil {
			t.Fatal(err)
		}
		got := f[0] + "\t" + f[1] + "\t" + s.Explain()
		if want := strings.Join(f, "\t"); got != want && !*update {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		out.WriteString(got + "\n")
		count++
	}
	if count < 100 {
		t.Errorf("only %d expressions", count)
	}
	if *update {
		if err := os.WriteFile(path, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExplain(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"* * * * *", "Every minute."},
		{"*,5 * * * *", "Every minute."},
		{"*/5,8 * * * *", "At minute 8 and every 5 minutes."},
		{"0 0 *,5 * *", "At 00:00."},
		{"0 0 * * *,1", "At 00:00."},
		// The first item still decides whether cron combines the days with OR.
		{"0 0 *,5 * 1", "At 00:00, on Monday."},
		{"0 0 5,* * 1", "At 00:00."},
		{"0 0 5 1 *,1", "At 00:00, on January 5."},
		{"0 0 5 1 1,*", "At 00:00, in January."},
		{"*/5 * * * *", "Every 5 minutes."},
		{"15 * * * *", "At minute 15 of every hour."},
		{"0 9 * * *", "At 09:00."},
		{"0 9,17 * * *", "At 09:00 and 17:00."},
		{"30 9 * * 1-5", "At 09:30, on Monday through Friday."},
		{"15 9-17 * * MON-FRI", "Every hour from 09:15 through 17:15, on Monday through Friday."},
		{"*/10 9 * * *", "Every 10 minutes, from 09:00 through 09:59."},
		{"*/15 9,17 * * *", "Every 15 minutes, during hours 09 and 17."},
		{"23 0-20/2 * * *", "Every 2 hours from 00:23 through 20:23."},
		{"0,30-35 * * * *", "At minute 0 and every minute from 30 through 35 of every hour."},
		{"0 0 1,15 * *", "At 00:00, on days 1 and 15 of the month."},
		{"0 0 13 * 5", "At 00:00, on day 13 of the month or on Friday (either one is enough)."},
		{"0 0 */2 * 1", "At 00:00, every 2nd day of the month from day 1, but only on Monday."},
		{"0 12 * 1-3 *", "At 12:00, in January through March."},
		{"0 0 1 */3 *", "At 00:00, on day 1 of the month, in January, April, July and October."},
		{"0 0 * * 5-7", "At 00:00, on Friday through Sunday."},
		{"@yearly", "At 00:00, on January 1."},
		{"@weekly", "At 00:00, on Sunday."},
		{"*/30 * * * * *", "Every 30 seconds."},
		{"30 */5 * * * *", "At second 30, every 5 minutes."},
		{"0 0 * * * *", "Every hour, on the hour."},
		{"15 30 9 * * *", "At 09:30:15."},
		// Uneven steps list their values: "every 7 hours" would be wrong after 21:00.
		// Even steps keep the short form.
		{"0 */7 * * *", "At 00:00, 07:00, 14:00 and 21:00."},
		{"*/25 * * * *", "At minutes 0, 25 and 50 of every hour."},
		{"0 8-20/5 * * *", "At 08:00, 13:00 and 18:00."},
		{"15 */5 * * 1-5", "At 00:15, 05:15, 10:15, 15:15 and 20:15, on Monday through Friday."},
		{"*/7 9 * * *", "At 09:00, 09:07, 09:14, 09:21, 09:28, 09:35, 09:42, 09:49 and 09:56."},
		{"0 */7,12 * * *", "At 00:00, 07:00, 12:00, 14:00 and 21:00."},
		{"*/40 * * * * *", "At seconds 0 and 40 of every minute."},
		{"0 */6 * * *", "Every 6 hours, on the hour."},
		{"0 0-12/6 * * *", "Every 6 hours from 00:00 through 12:00."},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Explain(); got != tt.want {
			t.Errorf("Explain(%q)\n got  %q\n want %q", tt.expr, got, tt.want)
		}
	}
}

func TestOrdinal(t *testing.T) {
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestExplain12(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"30 9 * * 1-5", "At 9:30 AM, on Monday through Friday."},
		{"0 0,12 * * *", "At 12:00 AM and 12:00 PM."},
		{"15 5 13 * * *", "At 1:05:15 PM."},
		{"*/15 9-17 * * *", "Every 15 minutes, from 9:00 AM through 5:59 PM."},
		{"*/15 9 * * *", "Every 15 minutes, from 9:00 AM through 9:59 AM."},
		{"*/15 9,17 * * *", "Every 15 minutes, during hours 9 AM and 5 PM."},
		{"*/15 8-20/2 * * *", "Every 15 minutes, during every 2nd hour from 8:00 AM through 8:59 PM."},
	}
	for _, tt := range tests {
		s := mustParse(t, tt.expr)
		if got := s.Explain12(); got != tt.want {
			t.Errorf("Explain12(%q)\n got %q\nwant %q", tt.expr, got, tt.want)
		}
	}
}
