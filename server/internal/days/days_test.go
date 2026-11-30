package days

import (
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestFor(t *testing.T) {
	chicago, _ := time.LoadLocation("America/Chicago")
	cases := []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 11, 27, 10, 0, 0, 0, chicago), "2026-11-27"},
		{time.Date(2026, 11, 27, 3, 59, 0, 0, chicago), "2026-11-26"}, // before rollover
		{time.Date(2026, 11, 27, 4, 0, 0, 0, chicago), "2026-11-27"},
		{time.Date(2026, 11, 28, 5, 0, 0, 0, time.UTC), "2026-11-27"}, // 11pm in Chicago
	}
	for _, c := range cases {
		if got := For(c.at, "America/Chicago", 4).Format(Layout); got != c.want {
			t.Errorf("For(%v) = %s, want %s", c.at, got, c.want)
		}
	}
}

func TestWeekAndMonth(t *testing.T) {
	if got := WeekStart(d("2026-11-27")).Format(Layout); got != "2026-11-23" { // Friday → Monday
		t.Errorf("WeekStart = %s", got)
	}
	if got := WeekStart(d("2026-11-23")).Format(Layout); got != "2026-11-23" {
		t.Errorf("WeekStart(Monday) = %s", got)
	}
	if got := WeekStart(d("2026-11-29")).Format(Layout); got != "2026-11-23" { // Sunday
		t.Errorf("WeekStart(Sunday) = %s", got)
	}
	if got := MonthStart(d("2026-11-27")).Format(Layout); got != "2026-11-01" {
		t.Errorf("MonthStart = %s", got)
	}
}

func TestStreak(t *testing.T) {
	today := d("2026-11-27")
	studied := []time.Time{d("2026-11-27"), d("2026-11-26"), d("2026-11-25"), d("2026-11-20")}
	if n := Streak(studied, today); n != 3 {
		t.Errorf("streak incl. today = %d", n)
	}
	if n := Streak(studied[1:], today); n != 2 { // today not studied yet: still alive
		t.Errorf("streak ending yesterday = %d", n)
	}
	if n := Streak(studied[3:], today); n != 0 {
		t.Errorf("broken streak = %d", n)
	}
	if n := Longest(studied); n != 3 {
		t.Errorf("longest = %d", n)
	}
}
