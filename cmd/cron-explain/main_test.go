package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func runCLI(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, strings.NewReader(""), &out, &errOut, now)
	return code, out.String(), errOut.String()
}

func TestTextOutput(t *testing.T) {
	code, out, _ := runCLI("-tz", "America/Toronto", "-from", "2026-10-31 00:00", "-n", "3", "30 1 * * *")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"At 01:30.",
		"Next runs (America/Toronto):",
		"2026-10-31 01:30:00 EDT (-04:00) Sat",
		"2026-11-01 01:30:00 EDT (-04:00) runs once; this time happens again at 01:30:00 EST (-05:00)",
		"2026-11-02 01:30:00 EST (-05:00) Mon",
		"[dst-repeat] On 2026-11-01",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestUnquotedFieldsAreJoined(t *testing.T) {
	code, out, _ := runCLI("-tz", "UTC", "-n", "1", "0", "9", "1", "1", "1")
	if code != 0 || !strings.Contains(out, "0 9 1 1 1\n") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
}

func TestJSONOutput(t *testing.T) {
	code, out, _ := runCLI("-json", "-tz", "America/Vancouver", "-from", "2026-03-07T12:00:00-08:00", "-n", "1", "30 2 * * *")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var r report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if r.TimeZone != "America/Vancouver" || r.Description != "At 02:30." {
		t.Errorf("header = %+v", r)
	}
	if len(r.Runs) != 2 || r.Runs[0].Kind != "skipped" || r.Runs[0].Time != "" || r.Runs[0].Wall != "2026-03-08T02:30:00" {
		t.Fatalf("runs = %+v", r.Runs)
	}
	if r.Runs[1].Time != "2026-03-09T02:30:00-07:00" {
		t.Errorf("second entry = %+v", r.Runs[1])
	}
}

func TestJSONEmptyListsAreArrays(t *testing.T) {
	_, out, _ := runCLI("-json", "-tz", "UTC", "-n", "0", "@daily")
	if !strings.Contains(out, `"runs": []`) || !strings.Contains(out, `"warnings": []`) {
		t.Errorf("want empty arrays, got:\n%s", out)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{}, 2, "Usage:"},
		{[]string{"61 * * * *"}, 1, "minute field: 61 is out of range 0-59"},
		{[]string{"-tz", "Mars/Base", "@daily"}, 2, `unknown time zone "Mars/Base"`},
		{[]string{"-n", "-1", "@daily"}, 2, "-n must be between 0 and 1000"},
		{[]string{"-from", "yesterday", "@daily"}, 2, `"yesterday" is not RFC 3339`},
		{[]string{"-bogus"}, 2, "flag provided but not defined"},
	}
	for _, tt := range tests {
		code, _, errOut := runCLI(tt.args...)
		if code != tt.code || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, stderr %q; want exit %d and %q", tt.args, code, errOut, tt.code, tt.msg)
		}
	}
}

func TestReboot(t *testing.T) {
	code, out, _ := runCLI("-tz", "UTC", "@reboot")
	if code != 0 || !strings.Contains(out, "none: @reboot is not tied to a time") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestNeverRuns(t *testing.T) {
	code, out, _ := runCLI("-tz", "UTC", "0 0 30 2 *")
	if code != 0 || !strings.Contains(out, "none in the next 30 years") || !strings.Contains(out, "[never-runs]") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func writeFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "crontab")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileText(t *testing.T) {
	p := writeFile(t, "# shop\n15 1 * * * /bin/rotate\nCRON_TZ=America/Toronto\n30 2 * * * /bin/backup\n61 * * * * /bin/bad\n")
	code, out, _ := runCLI("-tz", "UTC", "-n", "1", "-from", "2026-11-20 12:00", "-file", p)
	if code != 1 {
		t.Errorf("exit %d, want 1 because line 5 is bad", code)
	}
	for _, want := range []string{
		"Line 2: 15 1 * * *  /bin/rotate\nAt 01:15.\n\nNext runs (UTC):\n  2026-11-21 01:15:00 UTC (+00:00) Sat\n",
		"Line 4: 30 2 * * *  /bin/backup\nAt 02:30.\n\nNext runs (America/Toronto):\n  2026-11-21 02:30:00 EST (-05:00) Sat\n",
		"[dst-skip]",
		"Line 5: 61 * * * * /bin/bad\nError: cron expression",
		"\n3 job lines: 1 with warnings, 1 with errors.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestFileJSONFromStdin(t *testing.T) {
	var out, errOut bytes.Buffer
	in := strings.NewReader("@reboot root /bin/start\nCRON_TZ=Mars/Base\n0 3 * * * backup /bin/dump\n")
	code := run([]string{"-json", "-system", "-n", "1", "-file", "-"}, in, &out, &errOut, now)
	if code != 1 {
		t.Errorf("exit %d, want 1 for the unknown zone", code)
	}
	var got []struct {
		Line                      int
		User, Command, Expression string
		Error                     string
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if len(got) != 2 {
		t.Fatalf("got %d entries\n%s", len(got), out.String())
	}
	if got[0].Line != 1 || got[0].User != "root" || got[0].Command != "/bin/start" || got[0].Error != "" || got[0].Expression != "@reboot" {
		t.Errorf("first = %+v\n%s", got[0], out.String())
	}
	if got[1].Line != 3 || got[1].User != "backup" || !strings.Contains(got[1].Error, `unknown time zone "Mars/Base"`) || got[1].Expression != "" {
		t.Errorf("second = %+v", got[1])
	}
}

func TestFileUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-file", "x", "0 * * * *"},
		{"-system", "0 * * * *"},
		{"-file", filepath.Join(t.TempDir(), "missing")},
	} {
		if code, _, _ := runCLI(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestStrict(t *testing.T) {
	tests := []struct {
		args []string
		code int
	}{
		{[]string{"0 */7 * * *"}, 0},                                      // warning, but not strict
		{[]string{"-strict", "0 */7 * * *"}, 3},                           // uneven-step left
		{[]string{"-strict", "-ignore", "uneven-step", "0 */7 * * *"}, 0}, // ignored
		{[]string{"-strict", "0 9 * * *"}, 0},                             // no warnings in UTC
		{[]string{"-strict", "-ignore", "uneven-step", "0 0 30 2 *"}, 3},  // never-runs left
	}
	for _, tt := range tests {
		code, out, errOut := runCLI(append([]string{"-tz", "UTC", "-n", "0"}, tt.args...)...)
		if code != tt.code {
			t.Errorf("%v: exit %d, want %d\n%s%s", tt.args, code, tt.code, out, errOut)
		}
	}
	_, out, _ := runCLI("-tz", "UTC", "-n", "0", "-ignore", "uneven-step", "0 */7 * * *")
	if strings.Contains(out, "uneven-step") {
		t.Errorf("ignored warning still printed:\n%s", out)
	}
}

func TestStrictFile(t *testing.T) {
	warn := writeFile(t, "0 */7 * * * /bin/a\n0 9 * * * /bin/b\n")
	if code, _, _ := runCLI("-tz", "UTC", "-n", "0", "-strict", "-file", warn); code != 3 {
		t.Errorf("warnings only: exit %d, want 3", code)
	}
	if code, _, _ := runCLI("-tz", "UTC", "-n", "0", "-strict", "-ignore", " uneven-step , dst-skip", "-file", warn); code != 0 {
		t.Errorf("all ignored: exit %d, want 0", code)
	}
	bad := writeFile(t, "0 */7 * * * /bin/a\n61 * * * * /bin/b\n")
	if code, _, _ := runCLI("-tz", "UTC", "-n", "0", "-strict", "-file", bad); code != 1 {
		t.Errorf("errors win over warnings: exit %d, want 1", code)
	}
}

func TestIgnoreUnknownCode(t *testing.T) {
	code, _, errOut := runCLI("-ignore", "uneven-steps", "0 9 * * *")
	if code != 2 || !strings.Contains(errOut, `unknown warning code "uneven-steps"`) || !strings.Contains(errOut, "never-runs, ") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// TestWarningCodesComplete keeps -ignore in step with the library: every
// code the library can return must be accepted.
func TestWarningCodesComplete(t *testing.T) {
	files, _ := filepath.Glob("../../*.go")
	codeRe := regexp.MustCompile(`\{"([a-z]+(?:-[a-z]+)+)", `) // Warning{"code", ... or {{"code", ...
	found := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range codeRe.FindAllStringSubmatch(string(src), -1) {
			found[m[1]] = true
			if !warningCodes[m[1]] {
				t.Errorf("%s: code %q missing from warningCodes", f, m[1])
			}
		}
	}
	if len(found) != len(warningCodes) {
		t.Errorf("found %d codes in the library, warningCodes has %d", len(found), len(warningCodes))
	}
}

func TestDialectQuartz(t *testing.T) {
	code, out, _ := runCLI("-dialect", "quartz", "-tz", "UTC", "-from", "2027-01-01 00:00", "-n", "2", "0 15 10 ? * 6#3")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"At 10:15, on the third Friday of the month.",
		"2027-01-15 10:15:00 UTC (+00:00) Fri",
		"2027-02-19 10:15:00 UTC (+00:00) Fri",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	code, out, _ = runCLI("-dialect", "quartz", "-strict", "-ignore", "quartz-l-saturday", "-n", "0", "0 0 12 ? * L")
	if code != 0 || strings.Contains(out, "Warnings") {
		t.Errorf("ignored quartz-l-saturday: exit %d\n%s", code, out)
	}
}

func TestDialectErrors(t *testing.T) {
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"-dialect", "spring", "0 0 12 * * *"}, 2, `unknown dialect "spring"`},
		{[]string{"-dialect", "quartz", "-system", "-file", "x"}, 2, "-system is for crontab files"},
		{[]string{"0 0 12 ? * MON-FRI"}, 1, "-dialect quartz"},
		{[]string{"-dialect", "quartz", "0 0 12 * * *"}, 1, `needs "?"`},
	}
	for _, tt := range tests {
		code, _, errOut := runCLI(tt.args...)
		if code != tt.code || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, stderr %q; want exit %d and %q", tt.args, code, errOut, tt.code, tt.msg)
		}
	}
}

func TestFileWithSeveralPaths(t *testing.T) {
	code, out, errOut := runCLI("-file", "a.crontab", "b.crontab", "c.crontab")
	if code != 2 || out != "" || errOut != "cron-explain: -file takes one path; also got b.crontab, c.crontab (run once per file)\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestRobfigDialect(t *testing.T) {
	code, out, _ := runCLI("-dialect", "robfig", "-tz", "UTC", "-n", "2", "0 3 */2 * 1")
	// Saturday the 21st is an odd day, Monday the 23rd is both.
	if code != 0 || !strings.Contains(out, "2026-11-21 03:00:00") || !strings.Contains(out, "2026-11-23 03:00:00") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	code, out, _ = runCLI("-dialect", "robfig", "@every 1h30m")
	if code != 0 || !strings.Contains(out, "none: @every counts from when the scheduler starts") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestDSTCronie(t *testing.T) {
	code, out, _ := runCLI("-dst", "cronie", "-tz", "America/Toronto", "-from", "2026-03-07 12:00", "-n", "1", "30 2 * * *")
	if code != 0 || !strings.Contains(out, "2026-03-08 03:00:00 EDT (-04:00) runs late: 02:30:00 does not exist") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	for _, args := range [][]string{
		{"-dst", "cronie", "-dialect", "quartz", "0 0 12 * * ?"},
		{"-dst", "cronie", "0 30 2 * * *"},
		{"-dst", "vixie", "30 2 * * *"},
	} {
		if code, _, errOut := runCLI(args...); code != 2 || !strings.Contains(errOut, "-dst") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestDSTCronieFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crontab")
	tab := "30 2 * * * own-zone\nCRON_TZ=America/New_York\n30 2 * * * other-zone\nCRON_TZ=\n30 2 * * * reset\n"
	if err := os.WriteFile(path, []byte(tab), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCLI("-dst", "cronie", "-tz", "America/Toronto", "-from", "2026-03-07 12:00", "-n", "1", "-file", path)
	own, other, _ := strings.Cut(out, "other-zone")
	if code != 0 || !strings.Contains(own, "runs late") || strings.Count(other, "02:30:00 skipped") != 2 || strings.Contains(other, "runs late") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestPreviousRuns(t *testing.T) {
	args := []string{"-tz", "UTC", "-from", "2026-11-23 09:00", "-prev", "2", "-n", "1", "0 2 * * 1-5"}
	code, out, _ := runCLI(args...)
	want := "Previous runs (UTC):\n  2026-11-20 02:00:00 UTC (+00:00) Fri\n  2026-11-23 02:00:00 UTC (+00:00) Mon\n\nNext runs (UTC):\n  2026-11-24"
	if code != 0 || !strings.Contains(out, want) {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	_, out, _ = runCLI(append([]string{"-json"}, args...)...)
	var r report
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Previous) != 2 || r.Previous[1].Time != "2026-11-23T02:00:00Z" {
		t.Errorf("err %v, report %+v", err, r)
	}
	if code, _, _ := runCLI("-prev", "-1", "@daily"); code != 2 {
		t.Errorf("-prev -1: exit %d, want 2", code)
	}
}

func TestTwelveHourClock(t *testing.T) {
	_, out, _ := runCLI("-12h", "-dst", "cronie", "-tz", "America/Toronto", "-from", "2026-03-07 00:00", "-n", "2", "30 2 * * *")
	for _, want := range []string{
		"At 2:30 AM.",
		"  2026-03-07 2:30:00 AM EST (-05:00) Sat\n",
		"  2026-03-08 3:00:00 AM EDT (-04:00) runs late: 2:30:00 AM does not exist",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	_, out, _ = runCLI("-12h", "-tz", "America/Toronto", "-from", "2026-11-01 00:00", "-n", "1", "30 1 * * *")
	if want := "2026-11-01 1:30:00 AM EDT (-04:00) runs once; this time happens again at 1:30:00 AM EST (-05:00)"; !strings.Contains(out, want) {
		t.Errorf("output missing %q:\n%s", want, out)
	}
}

func TestQuartzFile(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "shop-triggers.quartz")
	code, out, _ := runCLI("-dialect", "quartz", "-tz", "UTC", "-n", "1", "-file", path)
	for _, want := range []string{
		"Line 3: 0 0 2 ? * MON-FRI\nAt 02:00, on Monday through Friday.",
		"Line 5: 0 15 10 ? * 6#3\nAt 10:15, on the third Friday of the month.",
		"[quartz-l-saturday]",
		"Error: cron expression \"0 0 6 * * *\"",
		"5 expressions: 1 with warnings, 1 with errors.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d, want 1 for a file with an invalid line", code)
	}
	list := filepath.Join(t.TempDir(), "triggers")
	if err := os.WriteFile(list, []byte("0 0 12 ? * L\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI("-dialect", "quartz", "-tz", "UTC", "-strict", "-file", list); code != 3 {
		t.Errorf("-strict with a warning: exit %d, want 3", code)
	}
}

func TestPreviousRunsJSONEmpty(t *testing.T) {
	_, out, _ := runCLI("-json", "-tz", "UTC", "-prev", "2", "0 0 30 2 *")
	if !strings.Contains(out, `"previous_runs": []`) {
		t.Errorf("want an empty array, got:\n%s", out)
	}
	if _, out, _ = runCLI("-json", "-tz", "UTC", "@daily"); strings.Contains(out, "previous_runs") {
		t.Errorf("previous_runs without -prev:\n%s", out)
	}
}

func TestZoneNameEmptyTZ(t *testing.T) {
	t.Setenv("TZ", "")
	if got := zoneName(time.Local); got != "UTC" {
		t.Errorf("zoneName with an empty TZ = %q, want UTC", got)
	}
}
