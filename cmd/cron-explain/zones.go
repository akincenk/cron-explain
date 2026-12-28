package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// zoneinfo.zip is lib/time/zoneinfo.zip of the Go distribution. To update
// it, copy the file from a newer Go and set builtinVersion to CODE in
// lib/time/update.bash next to it.
//
//go:embed zoneinfo.zip
var zoneinfoZip []byte

const builtinVersion = "2026c"

// zoneSource loads time zones, from the system's tz database when it has
// one and from the built-in copy otherwise, or always from the copy.
type zoneSource struct {
	builtinOnly bool
	usedBuiltin bool
}

func (z *zoneSource) load(name string) (*time.Location, error) {
	if !z.builtinOnly {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, nil
		}
	}
	loc, err := loadBuiltin(name)
	if err == nil {
		z.usedBuiltin = true
	}
	return loc, err
}

func loadBuiltin(name string) (*time.Location, error) {
	r, err := zip.NewReader(bytes.NewReader(zoneinfoZip), int64(len(zoneinfoZip)))
	if err != nil {
		return nil, err
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %s", name)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return time.LoadLocationFromTZData(name, data)
}

// String names the tz database in use, such as "2026c (built in)".
func (z *zoneSource) String() string {
	if z.usedBuiltin {
		return builtinVersion + " (built in)"
	}
	if os.Getenv("ZONEINFO") != "" { // Go looks there first
		return "unknown version ($ZONEINFO)"
	}
	return systemVersion("/usr/share/zoneinfo") + " (system)"
}

// systemVersion reads the version from the files macOS (+VERSION) and
// Linux distributions (tzdata.zi) keep in the zone directory.
func systemVersion(dir string) string {
	if data, err := os.ReadFile(dir + "/+VERSION"); err == nil {
		return strings.TrimSpace(string(data))
	}
	if f, err := os.Open(dir + "/tzdata.zi"); err == nil {
		defer f.Close()
		line, _ := bufio.NewReader(f).ReadString('\n')
		if v, ok := strings.CutPrefix(line, "# version "); ok {
			return strings.TrimSpace(v)
		}
	}
	return "unknown version"
}
