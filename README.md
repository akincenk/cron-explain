# cron-explain

[![CI](https://github.com/akincenk/cron-explain/actions/workflows/ci.yml/badge.svg)](https://github.com/akincenk/cron-explain/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/akincenk/cron-explain/badge)](https://scorecard.dev/viewer/?uri=github.com/akincenk/cron-explain)

A Go library and command-line tool that reads a cron expression and tells you:

- what it means, in one plain English sentence,
- when it runs next, in a time zone you choose, including what happens on the days clocks change for daylight saving time,
- which parts are likely mistakes.

```console
$ cron-explain -tz America/Toronto -from '2026-10-31 00:00' -n 3 '30 1 * * *'
30 1 * * *
At 01:30.

Next runs (America/Toronto):
  2026-10-31 01:30:00 EDT (-04:00) Sat
  2026-11-01 01:30:00 EDT (-04:00) runs once; this time happens again at 01:30:00 EST (-05:00) when clocks move back
  2026-11-02 01:30:00 EST (-05:00) Mon

Warnings:
  [dst-repeat] On 2026-11-01 clocks in America/Toronto move back: 01:30:00 happens twice; this tool counts one run each, at the first one (EDT).

Time zone data: 2026f (system)
```

## Who it is for

People who write or review crontab lines, CI schedules and job scheduler settings and want to check them before they go live: developers, system administrators, and anyone who has had a nightly job silently skip a night in March.

## What it checks

| Code | Meaning |
| --- | --- |
| `never-runs` | No date matches, for example `0 0 30 2 *` (February 30). |
| `day-or-weekday` | Day of month and day of week are both set, so cron runs when either matches. `0 6 1 * 1` runs on the 1st and on every Monday. |
| `star-step-day` | One day field is `*/n` and the other is set. Vixie cron and cronie require both to match; robfig/cron (Go) runs when either matches. |
| `uneven-step` | A step that does not divide the field, such as `*/7` in minutes: runs at :56 and again at :00. |
| `short-month` | Day 29 to 31 is missing in some of the selected months. |
| `leap-day` | February 29 exists only in leap years. |
| `dst-skip` | A run time falls in the hour skipped when clocks move forward (within the next year). |
| `dst-repeat` | A run time falls in the hour that happens twice when clocks move back (within the next year). |
| `quartz-l-saturday` | Quartz only: `L` alone in the day of week field, which Quartz reads as Saturday, not the last day. |
| `quartz-w-several-times` | Quartz only: `W` with more than one run time a day. On a day that `W` moves, Quartz 2.5.2 can fire only some of them. |

## Supported syntax

- Five fields: minute, hour, day of month, month, day of week.
- Six fields: a seconds field in front.
- `*`, single values, ranges `a-b`, lists `a,b`, steps `*/n`, `a-b/n` and `a/n` (same as `a-max/n`).
- Month names `JAN`-`DEC` and weekday names `SUN`-`SAT`, any case. `0` and `7` both mean Sunday.
- Macros `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight`, `@hourly`, `@reboot`.

With `-dialect quartz`, Quartz Scheduler syntax; see [Quartz](#quartz) below. With `-dialect robfig`, the rules of robfig/cron and Kubernetes; see [robfig/cron and Kubernetes](#robfigcron-and-kubernetes).

### Day of month and day of week

Like Vixie cron and cronie, a day field that starts with `*` (including `*/2`) counts as "not set". When both day fields are set, a day matches if either one matches. Otherwise both have to match.

### Where dialects disagree

| | `standard` (Vixie cron, cronie) | `robfig` (robfig/cron v3, Kubernetes) | `quartz` (Quartz 2.x) |
| --- | --- | --- | --- |
| Fields | 5 (6 with seconds in this tool) | 5 (6 with `cron.WithSeconds`; Kubernetes takes 5) | 6, or 7 with a year |
| Weekday numbers | 0 to 7, 0 and 7 are Sunday | 0 to 6, 0 is Sunday | 1 to 7, 1 is Sunday |
| `0 3 */2 * 1` | odd days that are Mondays | odd days, and every Monday | not accepted, one day field must be `?` |
| `0 3 13 * 5` | the 13th, and every Friday | the 13th, and every Friday | not accepted |
| `?` | not accepted | same as `*` | "no value", in one day field |
| `L`, `W`, `#` | not accepted | not accepted | accepted |
| `@daily` and similar | yes | yes, lower case only | no |
| `@reboot` | yes | no | no |
| `@every 1h30m` | no | yes | no |

### robfig/cron and Kubernetes

`-dialect robfig` (`ParseDialect(expr, cronexplain.Robfig)` in Go) reads expressions like [robfig/cron](https://github.com/robfig/cron) v3 for Go, the library behind Kubernetes CronJob schedules:

- A day field counts as "not set" only when it contains a plain `*` (or `?`). `*/2` counts as set, so `0 3 */2 * 1` runs on odd days and also on every Monday.
- `7` is not a weekday; use `0` or `SUN` for Sunday.
- `@every` with a Go duration counts from the moment the scheduler starts, so there is no run list for it.
- A `TZ=` or `CRON_TZ=` prefix is refused: use `-tz`. Kubernetes refuses the prefix too and has a `timeZone` field.
- When clocks move back, a job in the repeated hour runs both times, and both are listed. A time that does not exist is skipped.
- In zones that change clocks at midnight (such as Cairo) or by half an hour (Lord Howe Island), robfig/cron v3.0.1 can also miss a run later on the day of the change. cron-explain lists that run, because the expression describes it.

Results were compared with robfig/cron v3.0.1 on 20,000 random expressions, 8,000 of them also across the clock changes in Toronto; [testdata/robfig](testdata/robfig) keeps 300 of them with its own answers. cron-explain is stricter in a few places where robfig/cron accepts something that does nothing useful, such as an empty list item (`1,,2`) or a step larger than the field (`*/90`).

### Quartz

`-dialect quartz` (`ParseDialect(expr, cronexplain.Quartz)` in Go) reads expressions for the Java [Quartz Scheduler](https://github.com/quartz-scheduler/quartz) `CronExpression`:

- Six fields: second, minute, hour, day of month, month, day of week, and an optional seventh field for the year (1970 to 2199).
- Weekdays are numbered 1 (Sunday) to 7 (Saturday). `2-6` is Monday to Friday here, but Tuesday to Saturday in standard cron.
- Exactly one of the two day fields is `?`. Quartz does not support setting both.
- Day of month: `L` is the last day, `L-3` the last day minus 3 (January 28), `LW` the last weekday, `15W` the weekday (Monday to Friday) nearest the 15th, never moving into another month. They can be listed with plain days: `1,L` is the first and the last day.
- Day of week: `6L` is the last Friday, `6#3` the third Friday (no run in months without a fifth one for `#5`). `L` alone means Saturday, which gets a warning.
- Ranges can wrap around: `22-2` in the hour field, `NOV-FEB`, `FRI-MON`.
- No macros such as `@daily`.

The rules come from Quartz's documentation and, where it is vague, its source code. Results were compared with the real Quartz 2.5.2 library on about 30,000 random expressions; [testdata/quartz](testdata/quartz) keeps 400 of them with Quartz's own answers, and the tests check every one. Where cron-explain and Quartz 2.5.2 differ:

- Quartz accepts `1-5W`, `2-6L` and `2#1,6` but ignores part of them (the `W`, the `L`, and the `6`). cron-explain refuses them and says what Quartz would do.
- When `W` moves a run to another day and the expression has several run times a day, Quartz 2.5.2 fires only some of them: `0 0/15 9 15W * ?` runs only at 09:00 on Monday 2027-08-16, because the 15th is a Sunday. cron-explain lists all four times and warns.
- cron-explain looks 30 years ahead; Quartz looks further for rare dates such as the fifth Sunday of February.

A standard expression that fails to parse but looks like Quartz (a `?` or `#`, seven fields, or `L` or `W` in the day of month of a six-field expression) gets a hint to use `-dialect quartz`.

### Daylight saving time

cron-explain works with wall-clock time in the chosen zone:

- A run time that does not exist because clocks move forward is listed as `skipped` and is not counted as a run.
- A run time that happens twice because clocks move back runs once, at the first instant. The output shows both instants.

Real schedulers differ here. `-dst cronie` lists the runs the way the [cronie](https://github.com/cronie-crond/cronie) daemon (the default on Fedora and RHEL) makes them:

- When neither the minute nor the hour field starts with `*`, as in `30 2 * * *`, a run time that does not exist is listed as `late`: cronie runs the job right after the change. A time that happens twice runs once, the first time.
- When one of them starts with `*`, as in `*/30 2 * * *` or `@hourly`, the job follows the clock: no run in the skipped hour, and runs both times in the repeated one.
- With `-file`, this applies to lines before any `CRON_TZ`; `-tz` stands for the zone cronie itself runs in. cronie's source says that jobs with their own zone can be missed or run twice around a clock change, and advises against scheduling them then. cron-explain does not predict that: it lists those lines as with `-dst wall`.
- Clock changes of three hours or more get no special treatment.

```console
$ cron-explain -dst cronie -tz America/Toronto -from '2026-03-07 12:00' -n 2 '30 2 * * *'
30 2 * * *
At 02:30.

Next runs (America/Toronto):
  2026-03-08 03:00:00 EDT (-04:00) runs late: 02:30:00 does not exist that day, so it runs right after clocks move forward
  2026-03-09 02:30:00 EDT (-04:00) Mon

Warnings:
  [dst-skip] On 2026-03-08 clocks in America/Toronto move forward: 02:30:00 does not exist that day, so cronie runs the job right after the change, at 03:00 EDT.

Time zone data: 2026f (system)
```

These rules come from cronie's manual and, where it is vague, its source (`cron.c`, `entry.c`); they were not compared with a running daemon. `-dialect robfig` always lists runs as robfig/cron makes them: every job follows the clock.

Time zone rules come from the system's tz database, with a built-in copy (from the Go distribution) as a fallback. The last line of the output, and `tz_database` in JSON, says which one was used and its version when the system records it. `-builtin-tz` always uses the built-in copy, so the same release gives the same answer on every computer. Rules do change: British Columbia, for example, stays on UTC-7 all year from November 2026, so older databases give different answers for `America/Vancouver`.

## Install and run

You need Go 1.26 or newer.

```console
go install github.com/akincenk/cron-explain/cmd/cron-explain@latest
```

Or from a clone:

```console
git clone https://github.com/akincenk/cron-explain
cd cron-explain
go build ./cmd/cron-explain
./cron-explain '*/15 9-17 * * 1-5'
```

Releases after v0.1.0 also have binaries for macOS, Linux and Windows, with their checksums in `SHA256SUMS`. They are not signed, so macOS may refuse to open one you downloaded with a browser.

Quote the expression so your shell does not expand `*`.

### Crontab files

`-file` checks every job line of a crontab and prints one report per line, with its line number, followed by a count of lines with warnings and errors. `-file -` reads standard input, so `crontab -l | cron-explain -n 1 -file -` checks your own crontab.

```console
cron-explain -n 1 -file examples/shop-server.crontab
cron-explain -n 1 -system -file /etc/cron.d/backup
```

- Blank lines and lines starting with `#` are skipped. A `#` later in a job line is part of the command, as in cron.
- `NAME=value` lines are variables. `CRON_TZ` sets the time zone for the job lines after it and overrides `-tz`; `CRON_TZ=` goes back to `-tz`. `TZ` is only passed to commands and does not change the schedule, which is how cronie handles it.
- `-system` reads the format of `/etc/crontab` and `/etc/cron.d`, where a user column follows the schedule.
- Crontab files have five time fields. A line with a seconds field shifts the columns, so a time-like value where the command (or user) should be is reported as an error, as is a user column that looks like a command.
- `-from` is read in the `-tz` zone even when the file sets `CRON_TZ`; use RFC 3339 with an offset to be exact.

The exit code is 1 when any line has an error; the other lines are still reported. With `-json` the output is a list of objects with `line`, `user`, `command`, the fields of a single report, and `error` for lines that could not be read.

### Lists of Quartz or robfig expressions

With `-dialect quartz` or `-dialect robfig`, `-file` reads one expression per line, for example the triggers of an application. Blank lines and lines that start with `#` are skipped. The report and the exit codes are the same as for crontab files, so `-strict` works in CI too.

```console
cron-explain -dialect quartz -n 1 -file examples/shop-triggers.quartz
```

### Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-tz` | this computer's zone | IANA time zone, such as `Europe/Berlin` |
| `-n` | 5 | how many next runs to list (0 to 1000) |
| `-builtin-tz` | off | use the built-in tz database instead of the system's |
| `-prev` | 0 | how many previous runs to list, up to and including `-from` (0 to 1000); answers "should this have run last night?" |
| `-from` | now | list runs after this time: RFC 3339 or `YYYY-MM-DD HH:MM` in the `-tz` zone |
| `-12h` | off | write times like `9:30 AM` in descriptions and run lists; warnings and the times in JSON stay in 24-hour form |
| `-json` | off | print JSON (`expression`, `description`, `time_zone`, `tz_database`, `runs`, `warnings`, and `previous_runs` with `-prev`) |
| `-file` | none | check every job line of a crontab file (or every line of a list with `-dialect`), `-` for standard input |
| `-system` | off | with `-file`: lines have a user column (`/etc/crontab`, `/etc/cron.d`) |
| `-strict` | off | exit 3 when any warning is left after `-ignore` |
| `-ignore` | none | comma-separated warning codes to leave out, such as `dst-skip,uneven-step`; an unknown code is an error |
| `-dst` | `wall` | `wall` (each clock time runs once, a missing one not at all) or `cronie` (as the cronie daemon does); see [Daylight saving time](#daylight-saving-time) |
| `-dialect` | `standard` | `standard` (Vixie cron, cronie), `quartz` (Quartz Scheduler) or `robfig` (robfig/cron for Go, Kubernetes CronJob); with the last two, `-file` reads one expression per line |

Exit codes: 0 success, 1 invalid expression (or any invalid line with `-file`), 2 invalid flags or unreadable file, 3 warnings with `-strict` (only when nothing is invalid).

### Checking crontab files in CI

`-strict` turns warnings into a failing exit code, and `-ignore` allows the ones you have accepted. `-n 0` leaves out the run list. A GitHub Actions step for a repository that keeps crontabs under `deploy/cron/`:

```yaml
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version: stable
      - name: Check crontabs
        run: |
          go install github.com/akincenk/cron-explain/cmd/cron-explain@latest
          for f in deploy/cron/*; do
            cron-explain -strict -ignore uneven-step -n 0 -tz UTC -file "$f" || exit 1
          done
```

Pin `@latest` to a release tag (for example `@v0.1.0`) to keep results stable. The same check as a local [pre-commit](https://pre-commit.com) hook, with `cron-explain` already on the `PATH`. pre-commit passes the changed files as arguments and `-file` takes one path, so the entry loops over them:

```yaml
repos:
  - repo: local
    hooks:
      - id: cron-explain
        name: cron-explain
        entry: sh -c 'for f; do cron-explain -strict -n 0 -tz UTC -file "$f" || exit 1; done' --
        language: system
        files: ^deploy/cron/
```

## Library

```go
s, err := cronexplain.Parse("30 2 * * *")
if err != nil {
	log.Fatal(err) // *cronexplain.ParseError names the field and the problem
}
fmt.Println(s.Explain()) // At 02:30.

loc, _ := time.LoadLocation("America/Toronto")
for _, o := range s.Next(time.Now(), loc, 5) {
	fmt.Println(o.Describe())
}
for _, w := range s.Check(time.Now(), loc) {
	fmt.Println(w.Code, w.Message)
}

f, _ := os.Open("crontab")
entries, err := cronexplain.ParseCrontab(f, false) // true for /etc/crontab format
for _, e := range entries {
	if e.Err != nil {
		fmt.Println(e.Err) // line number and problem
		continue
	}
	fmt.Println(e.Line, e.Schedule.Explain(), e.TZ) // TZ is CRON_TZ in effect, or ""
}
```

## Example

[examples/shop-server.crontab](examples/shop-server.crontab) is a made-up crontab with several of the mistakes above, and [examples/shop-cron.d](examples/shop-cron.d) a made-up `/etc/cron.d` file with a missing user column, a seconds field and a misspelled `CRON_TZ`. Both were used to try the tool by hand:

```console
cron-explain -n 1 -file examples/shop-server.crontab
cron-explain -n 1 -system -file examples/shop-cron.d
```

## Development

```console
go test -race ./...
go vet ./...
gofmt -l .
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Similar projects

- [lnquy/cron](https://github.com/lnquy/cron) turns cron expressions into descriptions in many languages. It does not list run times.
- [adhocore/gronx](https://github.com/adhocore/gronx) and [robfig/cron](https://github.com/robfig/cron) parse expressions and compute next run times for scheduling jobs.
- [crontab.guru](https://crontab.guru) explains expressions in the browser.

cron-explain puts the description, the run list with daylight saving details, and the warnings in one offline command.

## License

MIT, see [LICENSE](LICENSE).
