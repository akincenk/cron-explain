package cronexplain_test

import (
	"fmt"
	"log"
	"time"

	"github.com/akincenk/cron-explain"
)

func ExampleParse() {
	s, err := cronexplain.Parse("*/30 * * * * *")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(s.Explain())
	// Output: Every 30 seconds.
}

func ExampleSchedule_Explain() {
	s, err := cronexplain.Parse("30 9 * * MON-FRI")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(s.Explain())
	// Output: At 09:30, on Monday through Friday.
}

func ExampleSchedule_Next() {
	s, err := cronexplain.Parse("30 9 * * MON-FRI")
	if err != nil {
		log.Fatal(err)
	}
	// Start at Friday's run. Next returns only runs strictly after it.
	from := time.Date(2026, time.January, 2, 9, 30, 0, 0, time.UTC)
	for _, run := range s.Next(from, time.UTC, 2) {
		fmt.Println(run.Time.Format(time.RFC3339))
	}
	// Output:
	// 2026-01-05T09:30:00Z
	// 2026-01-06T09:30:00Z
}

func ExampleSchedule_Check() {
	s, err := cronexplain.Parse("0 0 13 * FRI")
	if err != nil {
		log.Fatal(err)
	}
	from := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for _, warning := range s.Check(from, time.UTC) {
		fmt.Println(warning.Message)
	}
	// Output: Day of month and day of week are both set, so cron runs on days that match either one, not only days that match both.
}
