package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuiltinTZ(t *testing.T) {
	code, out, _ := runCLI("-builtin-tz", "-tz", "America/Toronto", "-from", "2026-10-31 12:00", "-n", "1", "30 1 * * *")
	if code != 0 || !strings.Contains(out, "2026-11-01 01:30:00 EDT (-04:00) runs once") || !strings.Contains(out, "Time zone data: "+builtinVersion+" (built in)") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	if code, _, errOut := runCLI("-builtin-tz", "-tz", "Mars/Olympus", "@daily"); code != 2 || !strings.Contains(errOut, "unknown time zone") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// The built-in copy loads by name only, and the version in the source
// matches the copy: 2026c knows that British Columbia stays on UTC-7.
func TestBuiltinCopy(t *testing.T) {
	for _, name := range []string{"UTC", "America/Vancouver", "Europe/Berlin", "Asia/Kathmandu"} {
		if _, err := loadBuiltin(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"", "America", "../main.go", "Local"} {
		if _, err := loadBuiltin(name); err == nil {
			t.Errorf("%q: want an error", name)
		}
	}
	van, err := loadBuiltin("America/Vancouver")
	if err != nil {
		t.Fatal(err)
	}
	if _, offset := time.Date(2026, 12, 15, 0, 0, 0, 0, van).Zone(); offset != -7*3600 {
		t.Errorf("Vancouver in December 2026: offset %d, want UTC-7", offset)
	}
}

func TestSystemVersion(t *testing.T) {
	dir := t.TempDir()
	if got := systemVersion(dir); got != "unknown version" {
		t.Errorf("empty directory: %q", got)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("tzdata.zi", "# version 2026a-rearguard\n# more\n")
	if got := systemVersion(dir); got != "2026a-rearguard" {
		t.Errorf("tzdata.zi: %q", got)
	}
	write("+VERSION", "2026b\n")
	if got := systemVersion(dir); got != "2026b" {
		t.Errorf("+VERSION: %q", got)
	}
}
