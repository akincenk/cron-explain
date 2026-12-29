// Gen writes robfig-3.0.1.txt: random expressions with the answers of
// robfig/cron itself. To run it, copy it to an empty directory, then:
//
//	go mod init gen && go get github.com/robfig/cron/v3@v3.0.1
//	go run gen.go > robfig-3.0.1.txt
//
// Each line is the expression, a tab, and either ERR or three lists of Unix
// times separated by tabs: the next five runs after 2027-01-01 in UTC, and
// after midnight of the two days in 2026 when clocks change in Toronto
// (fewer when there are none within robfig/cron's five-year search).
package main

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

var r = rand.New(rand.NewSource(3))

func item(lo, hi int, names []string) string {
	val := func(v int) string {
		if names != nil && r.Intn(2) == 0 {
			return names[(v-lo)%len(names)]
		}
		return strconv.Itoa(v)
	}
	a, b := lo+r.Intn(hi-lo+1), lo+r.Intn(hi-lo+1)
	if a > b && r.Intn(20) > 0 {
		a, b = b, a
	}
	step := strconv.Itoa(1 + r.Intn(6))
	switch r.Intn(9) {
	case 0, 1:
		return "*/" + step
	case 2:
		return val(a) + "-" + val(b)
	case 3:
		if a == b {
			return val(a)
		}
		return val(a) + "-" + val(b) + "/" + step
	case 4:
		if a == hi {
			return val(a)
		}
		return val(a) + "/" + step
	case 5:
		return "?"
	case 6:
		return strconv.Itoa(hi + r.Intn(2)) // sometimes one too high
	}
	return val(a)
}

func field(lo, hi int, names []string) string {
	if r.Intn(4) == 0 {
		return "*"
	}
	items := []string{item(lo, hi, names)}
	for r.Intn(4) == 0 {
		if r.Intn(4) == 0 {
			items = append(items, "*")
		}
		items = append(items, item(lo, hi, names))
	}
	return strings.Join(items, ",")
}

func main() {
	count := 300
	if len(os.Args) > 1 {
		count, _ = strconv.Atoi(os.Args[1])
	}
	tor, err := time.LoadLocation("America/Toronto")
	if err != nil {
		panic(err)
	}
	starts := []time.Time{
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 8, 0, 0, 0, 0, tor),
		time.Date(2026, 11, 1, 0, 0, 0, 0, tor),
	}
	months := strings.Fields("jan FEB Mar apr MAY jun jul AUG sep oct NOV dec")
	days := strings.Fields("sun MON Tue wed THU fri SAT")
	p := cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	fmt.Println("# Answers of github.com/robfig/cron v3.0.1, written by gen.go.")
	for range count {
		f := []string{field(0, 59, nil), field(0, 23, nil), field(1, 31, nil), field(1, 12, months), field(0, 6, days)}
		if r.Intn(5) == 0 {
			f = append([]string{field(0, 59, nil)}, f...)
		}
		expr := strings.Join(f, " ")
		s, err := p.Parse(expr)
		if err != nil {
			fmt.Println(expr + "\tERR")
			continue
		}
		fmt.Print(expr)
		for _, t := range starts {
			var runs []string
			for range 5 {
				if t = s.Next(t); t.IsZero() {
					break
				}
				runs = append(runs, strconv.FormatInt(t.Unix(), 10))
			}
			fmt.Print("\t" + strings.Join(runs, " "))
		}
		fmt.Println()
	}
}
