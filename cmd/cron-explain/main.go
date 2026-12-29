// Command cron-explain prints a plain-English description of a cron
// expression, its next run times in a time zone, and warnings.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	cronexplain "github.com/akincenk/cron-explain"
)

const usage = `Usage: cron-explain [flags] EXPRESSION
       cron-explain [flags] -file CRONTAB

Explains a cron expression and lists its next run times.
EXPRESSION is 5 fields (minute hour day-of-month month day-of-week),
6 fields with seconds first, or a macro such as @daily. Quote it so the
shell does not expand "*". With -file, every job line of a crontab is
checked; CRON_TZ lines in the file override -tz for the lines after them.
With -dialect quartz, EXPRESSION is a Quartz Scheduler expression with 6
fields (seconds first) or 7 with a year, such as '0 0 12 ? * MON-FRI'.
With -dialect robfig, it is read like robfig/cron for Go and Kubernetes
CronJob schedules do. With either one, -file reads one expression per line.

Examples:
  cron-explain '*/15 9-17 * * 1-5'
  cron-explain -tz America/Toronto -n 3 '30 2 * * *'
  cron-explain -prev 2 -n 1 '0 2 * * 1-5'
  cron-explain -json '@weekly'
  cron-explain -dialect quartz '0 15 10 ? * 6#3'
  cron-explain -dialect robfig '0 3 */2 * 1'
  cron-explain -n 1 -file mycrontab
  cron-explain -dialect quartz -strict -file triggers.txt
  cron-explain -system -file /etc/cron.d/backup
  cron-explain -strict -ignore uneven-step -file mycrontab

Flags:
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, time.Now()))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("cron-explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	tzName := fs.String("tz", "", "IANA time zone for run times, such as Europe/Berlin (default: this computer's zone)")
	n := fs.Int("n", 5, "how many next runs to list (0 to list none)")
	prev := fs.Int("prev", 0, "how many previous runs to list, up to and including -from")
	fromText := fs.String("from", "", `start listing after this time: RFC 3339 ("2026-03-08T00:00:00-08:00") or "2006-01-02 15:04" in the -tz zone (default: now)`)
	builtinTZ := fs.Bool("builtin-tz", false, "use the built-in tz database, version "+builtinVersion+", instead of the system's")
	clock12 := fs.Bool("12h", false, "write times like 9:30 AM in descriptions and run lists")
	asJSON := fs.Bool("json", false, "print JSON instead of text")
	file := fs.String("file", "", `check every job line of this crontab file, or with -dialect quartz or robfig a file with one expression per line ("-" reads standard input)`)
	system := fs.Bool("system", false, "with -file: lines have a user column after the schedule, as in /etc/crontab and /etc/cron.d")
	strict := fs.Bool("strict", false, "exit 3 when any warning is left after -ignore (for CI checks)")
	ignoreText := fs.String("ignore", "", "comma-separated warning codes to leave out, such as dst-skip,uneven-step")
	dialectName := fs.String("dialect", "standard", `"standard" (Vixie cron, cronie), "quartz" (Quartz Scheduler) or "robfig" (robfig/cron for Go, Kubernetes CronJob)`)
	dst := fs.String("dst", "wall", `what clock changes do to run times: "wall" (each clock time runs once, a missing one not at all) or "cronie" (as the cronie daemon does); -dialect robfig always follows robfig/cron`)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *file != "" && fs.NArg() > 0 {
		// A shell glob such as "-file deploy/*" leaves the other paths here.
		fmt.Fprintf(stderr, "cron-explain: -file takes one path; also got %s (run once per file)\n", strings.Join(fs.Args(), ", "))
		return 2
	}
	if fs.NArg() == 0 && *file == "" {
		fs.Usage()
		return 2
	}
	dialect, ok := dialects[*dialectName]
	if !ok {
		fmt.Fprintf(stderr, "cron-explain: -dialect: unknown dialect %q (known: standard, quartz, robfig)\n", *dialectName)
		return 2
	}
	if *dst != "wall" && *dst != "cronie" {
		fmt.Fprintf(stderr, "cron-explain: -dst: unknown value %q (known: wall, cronie)\n", *dst)
		return 2
	}
	cronie := *dst == "cronie"
	if cronie && dialect != cronexplain.Standard {
		fmt.Fprintln(stderr, "cron-explain: -dst cronie needs -dialect standard")
		return 2
	}
	if *system && *file == "" {
		fmt.Fprintln(stderr, "cron-explain: -system needs -file")
		return 2
	}
	if *system && dialect != cronexplain.Standard {
		fmt.Fprintf(stderr, "cron-explain: -system is for crontab files, not for -dialect %s\n", *dialectName)
		return 2
	}
	ignore := map[string]bool{}
	for _, c := range strings.Split(*ignoreText, ",") {
		if c = strings.TrimSpace(c); c == "" {
			continue
		}
		if !warningCodes[c] {
			fmt.Fprintf(stderr, "cron-explain: -ignore: unknown warning code %q (known: %s)\n", c, strings.Join(sortedCodes(), ", "))
			return 2
		}
		ignore[c] = true
	}
	for _, f := range []struct {
		name  string
		value int
	}{{"-n", *n}, {"-prev", *prev}} {
		if f.value < 0 || f.value > 1000 {
			fmt.Fprintf(stderr, "cron-explain: %s must be between 0 and 1000\n", f.name)
			return 2
		}
	}
	zones := &zoneSource{builtinOnly: *builtinTZ}
	loc := time.Local
	if *tzName == "" && *builtinTZ {
		var err error
		if loc, err = zones.load(zoneName(loc)); err != nil {
			fmt.Fprintf(stderr, "cron-explain: -builtin-tz: this computer's zone (%s) is not in it, name one with -tz\n", zoneName(time.Local))
			return 2
		}
	}
	if *tzName != "" {
		var err error
		if loc, err = zones.load(*tzName); err != nil {
			fmt.Fprintf(stderr, "cron-explain: unknown time zone %q (use an IANA name such as America/Vancouver)\n", *tzName)
			return 2
		}
	}
	from := now
	if *fromText != "" {
		var err error
		if from, err = parseFrom(*fromText, loc); err != nil {
			fmt.Fprintf(stderr, "cron-explain: -from: %v\n", err)
			return 2
		}
	}

	opt := options{loc: loc, from: from, n: *n, prev: *prev, asJSON: *asJSON, ignore: ignore, strict: *strict, cronie: cronie, clock12: *clock12, dialect: dialect, zones: zones}
	if *file != "" {
		return runFile(*file, *system, stdin, stdout, stderr, opt)
	}

	// Joining lets an unquoted expression with no "*" still work: 0 9 1 1 1
	s, err := cronexplain.ParseDialect(strings.Join(fs.Args(), " "), dialect)
	if err != nil {
		fmt.Fprintf(stderr, "cron-explain: %v\n", err)
		return 1
	}
	if cronie {
		if s.HasSeconds() {
			fmt.Fprintln(stderr, "cron-explain: -dst cronie: cronie has no seconds field, use 5 fields")
			return 2
		}
		s.SetDST(cronexplain.DSTCronie)
	}
	r := newReport(s, opt)
	if opt.asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			fmt.Fprintf(stderr, "cron-explain: %v\n", err)
			return 1
		}
	} else {
		printText(stdout, r.Expression, *r, s, opt)
		fmt.Fprintf(stdout, "\nTime zone data: %s\n", opt.zones)
	}
	if opt.strict && len(r.Warnings) > 0 {
		return 3
	}
	return 0
}

var dialects = map[string]cronexplain.Dialect{
	"standard": cronexplain.Standard,
	"quartz":   cronexplain.Quartz,
	"robfig":   cronexplain.Robfig,
}

// warningCodes are the codes Check can return; -ignore refuses others so a
// typo does not silently let a warning through.
var warningCodes = map[string]bool{
	"never-runs": true, "day-or-weekday": true, "star-step-day": true, "uneven-step": true,
	"short-month": true, "leap-day": true, "dst-skip": true, "dst-repeat": true,
	"quartz-l-saturday": true, "quartz-w-several-times": true,
}

func sortedCodes() []string {
	out := make([]string, 0, len(warningCodes))
	for c := range warningCodes {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// options are the flags that shape a report.
type options struct {
	loc     *time.Location
	from    time.Time
	n, prev int
	asJSON  bool
	ignore  map[string]bool
	strict  bool
	cronie  bool
	clock12 bool
	dialect cronexplain.Dialect
	zones   *zoneSource
}

func newReport(s *cronexplain.Schedule, opt options) *report {
	r := &report{
		Expression:  s.String(),
		Description: s.Explain(),
		TimeZone:    zoneName(opt.loc),
		TZDatabase:  opt.zones.String(),
		Runs:        []runEntry{},
	}
	if opt.clock12 {
		r.Description = s.Explain12()
	}
	for _, w := range s.Check(opt.from, opt.loc) {
		if !opt.ignore[w.Code] {
			r.Warnings = append(r.Warnings, w)
		}
	}
	if opt.prev > 0 {
		r.Previous = []runEntry{}
	}
	for _, o := range s.Prev(opt.from, opt.loc, opt.prev) {
		r.Previous = append(r.Previous, toRun(o, opt.clock12))
	}
	for _, o := range s.Next(opt.from, opt.loc, opt.n) {
		r.Runs = append(r.Runs, toRun(o, opt.clock12))
	}
	if r.Warnings == nil {
		r.Warnings = []cronexplain.Warning{}
	}
	return r
}

type fileEntry struct {
	Line    int    `json:"line"`
	User    string `json:"user,omitempty"`
	Command string `json:"command,omitempty"`
	*report
	Error string `json:"error,omitempty"`
}

// runFile checks every job line of a crontab, or every line of a list of
// expressions in another dialect. It exits 1 when any line
// has an error and still reports the other lines; with strict it exits 3
// when there are warnings but no errors.
func runFile(path string, system bool, stdin io.Reader, stdout, stderr io.Writer, opt options) int {
	in := stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintf(stderr, "cron-explain: %v\n", err)
			return 2
		}
		defer f.Close()
		in = f
	}
	var entries []cronexplain.CrontabEntry
	var err error
	unit := "expression"
	if opt.dialect == cronexplain.Standard {
		unit = "job line"
		entries, err = cronexplain.ParseCrontab(in, system)
	} else {
		entries, err = cronexplain.ParseList(in, opt.dialect)
	}
	if err != nil {
		fmt.Fprintf(stderr, "cron-explain: reading %s: %v\n", path, err)
		return 2
	}
	zones := map[string]*time.Location{"": opt.loc}
	out := []fileEntry{}
	code := 0
	for i, e := range entries {
		fe := fileEntry{Line: e.Line, User: e.User, Command: e.Command}
		z, ok := zones[e.TZ]
		if !ok {
			if z, err = opt.zones.load(e.TZ); err != nil {
				z = nil
			}
			zones[e.TZ] = z
		}
		switch {
		case e.Err != nil:
			fe.Error = e.Err.Error()
		case z == nil:
			fe.Error = fmt.Sprintf("line %d: unknown time zone %q in CRON_TZ", e.Line, e.TZ)
		default:
			if opt.cronie && !e.TZSet {
				e.Schedule.SetDST(cronexplain.DSTCronie)
			}
			lineOpt := opt
			lineOpt.loc = z
			fe.report = newReport(e.Schedule, lineOpt)
		}
		if fe.Error != "" {
			code = 1
		}
		out = append(out, fe)
		if opt.asJSON {
			continue
		}
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		title := fmt.Sprintf("Line %d: %s", e.Line, e.Expr)
		if e.User != "" {
			title += "  (user " + e.User + ")"
		}
		if e.Command != "" {
			title += "  " + e.Command
		}
		if fe.Error != "" {
			fmt.Fprintf(stdout, "Line %d: %s\n", e.Line, e.Text)
			fmt.Fprintln(stdout, "Error: "+strings.TrimPrefix(fe.Error, fmt.Sprintf("line %d: ", e.Line)))
			continue
		}
		printText(stdout, title, *fe.report, e.Schedule, opt)
	}
	if opt.asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "cron-explain: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "\nTime zone data: %s\n", opt.zones)
		fmt.Fprintln(stdout, summary(out, unit))
	}
	if code == 0 && opt.strict {
		for _, e := range out {
			if e.report != nil && len(e.Warnings) > 0 {
				return 3
			}
		}
	}
	return code
}

// zoneName returns the IANA name of loc. For time.Local Go only says
// "Local", so it looks at $TZ and the /etc/localtime link instead.
func zoneName(loc *time.Location) string {
	if loc != time.Local {
		return loc.String()
	}
	if tz, set := os.LookupEnv("TZ"); set {
		if tz == "" {
			return "UTC" // as Go reads it
		}
		return strings.TrimPrefix(tz, ":")
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(target, "zoneinfo/"); ok {
			return name
		}
	}
	return "Local"
}

func parseFrom(text string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", text, loc); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not RFC 3339 or \"YYYY-MM-DD HH:MM\"", text)
}

type report struct {
	Expression  string                `json:"expression"`
	Description string                `json:"description"`
	TimeZone    string                `json:"time_zone"`
	TZDatabase  string                `json:"tz_database"`
	Previous    []runEntry            `json:"previous_runs,omitzero"` // nil without -prev
	Runs        []runEntry            `json:"runs"`
	Warnings    []cronexplain.Warning `json:"warnings"`
}

type runEntry struct {
	Kind string `json:"kind"`
	// Wall is the local date and time that matched, without an offset.
	Wall string `json:"wall"`
	// Time is when it runs; empty for "skipped".
	Time string `json:"time,omitempty"`
	// RepeatsAt is the second instant of a "repeated" wall-clock time.
	RepeatsAt string `json:"repeats_at,omitempty"`
	text      string
}

func toRun(o cronexplain.Occurrence, clock12 bool) runEntry {
	r := runEntry{Kind: o.Kind.String(), Wall: o.Wall.Format("2006-01-02T15:04:05"), text: o.Describe()}
	if clock12 {
		r.text = o.Describe12()
	}
	if o.Kind != cronexplain.Skipped {
		r.Time = o.Time.Format(time.RFC3339)
	}
	if o.Kind == cronexplain.Repeated {
		r.RepeatsAt = o.Second.Format(time.RFC3339)
	}
	return r
}

func summary(out []fileEntry, unit string) string {
	warned, failed := 0, 0
	for _, e := range out {
		switch {
		case e.Error != "":
			failed++
		case len(e.Warnings) > 0:
			warned++
		}
	}
	if len(out) != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s: %d with warnings, %d with errors.", len(out), unit, warned, failed)
}

func printText(w io.Writer, title string, r report, s *cronexplain.Schedule, opt options) {
	fmt.Fprintln(w, title)
	fmt.Fprintln(w, r.Description)
	if opt.prev > 0 {
		printRuns(w, "Previous", "last", r.TimeZone, r.Previous, s)
	}
	if opt.n > 0 {
		printRuns(w, "Next", "next", r.TimeZone, r.Runs, s)
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintln(w, "\nWarnings:")
		for _, x := range r.Warnings {
			fmt.Fprintf(w, "  [%s] %s\n", x.Code, x.Message)
		}
	}
}

func printRuns(w io.Writer, title, span, zone string, runs []runEntry, s *cronexplain.Schedule) {
	fmt.Fprintf(w, "\n%s runs (%s):\n", title, zone)
	if s.Reboot() {
		fmt.Fprintln(w, "  none: @reboot is not tied to a time")
	} else if s.Every() > 0 {
		fmt.Fprintln(w, "  none: @every counts from when the scheduler starts, not from a time of day")
	} else if len(runs) == 0 {
		fmt.Fprintf(w, "  none in the %s 30 years\n", span)
	}
	for _, x := range runs {
		fmt.Fprintln(w, "  "+x.text)
	}
}
