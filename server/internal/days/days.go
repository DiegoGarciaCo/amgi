// Package days does study-day arithmetic. A study day is a calendar date in a
// person's time zone that starts at their Anki rollover hour (4am by default),
// so a review at 1am still counts for "yesterday", exactly as Anki counts it.
package days

import (
	"time"
)

// Layout is how days travel in JSON.
const Layout = "2006-01-02"

// For returns the study day that instant t falls in.
func For(t time.Time, tz string, rollover int) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	l := t.In(loc).Add(-time.Duration(rollover) * time.Hour)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

// Parse reads a YYYY-MM-DD day (as UTC midnight, like pgx returns DATE).
func Parse(s string) (time.Time, error) { return time.Parse(Layout, s) }

// Add moves a day by n days.
func Add(d time.Time, n int) time.Time { return d.AddDate(0, 0, n) }

// WeekStart is the Monday of d's week.
func WeekStart(d time.Time) time.Time {
	wd := (int(d.Weekday()) + 6) % 7 // Monday = 0
	return Add(d, -wd)
}

// MonthStart is the first of d's month.
func MonthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Streak counts consecutive studied days ending today, or ending yesterday when
// today hasn't been studied yet (the streak is still alive until the day ends).
// studied must be sorted newest first.
func Streak(studied []time.Time, today time.Time) int {
	set := make(map[time.Time]bool, len(studied))
	for _, d := range studied {
		set[d] = true
	}
	d := today
	if !set[d] {
		d = Add(d, -1)
	}
	n := 0
	for set[d] {
		n++
		d = Add(d, -1)
	}
	return n
}

// Longest is the longest run of consecutive days in studied (any order).
func Longest(studied []time.Time) int {
	set := make(map[time.Time]bool, len(studied))
	for _, d := range studied {
		set[d] = true
	}
	best := 0
	for d := range set {
		if set[Add(d, -1)] {
			continue // not the start of a run
		}
		n := 0
		for x := d; set[x]; x = Add(x, 1) {
			n++
		}
		best = max(best, n)
	}
	return best
}
