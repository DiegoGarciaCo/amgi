package accountability

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
)

func TestQuietUntil(t *testing.T) {
	chi, _ := time.LoadLocation("America/Chicago")
	u := database.User{Timezone: "America/Chicago", QuietStartMinute: 22 * 60, QuietEndMinute: 8 * 60}
	cases := []struct {
		at    time.Time
		quiet bool
		until string
	}{
		{time.Date(2026, 11, 27, 21, 59, 0, 0, chi), false, ""},
		{time.Date(2026, 11, 27, 22, 0, 0, 0, chi), true, "2026-11-28 08:00"},
		{time.Date(2026, 11, 28, 3, 0, 0, 0, chi), true, "2026-11-28 08:00"},
		{time.Date(2026, 11, 28, 8, 0, 0, 0, chi), false, ""},
	}
	for _, c := range cases {
		until, quiet := quietUntil(u, c.at)
		if quiet != c.quiet || (quiet && until.In(chi).Format("2006-01-02 15:04") != c.until) {
			t.Errorf("quietUntil(%v) = %v %v", c.at, until, quiet)
		}
	}
	// Daytime quiet window (start < end), and disabled (start == end).
	u.QuietStartMinute, u.QuietEndMinute = 9*60, 17*60
	if _, q := quietUntil(u, time.Date(2026, 11, 27, 12, 0, 0, 0, chi)); !q {
		t.Error("noon should be quiet for a 9-17 window")
	}
	u.QuietStartMinute, u.QuietEndMinute = 0, 0
	if _, q := quietUntil(u, time.Date(2026, 11, 27, 3, 0, 0, 0, chi)); q {
		t.Error("equal start/end means no quiet hours")
	}
}

func TestGroupStreak(t *testing.T) {
	d := func(s string) time.Time { x, _ := days.Parse(s); return x }
	a, b := uuid.New(), uuid.New()
	today := d("2026-11-27")
	studied := map[uuid.UUID]map[time.Time]bool{
		a: {d("2026-11-27"): true, d("2026-11-26"): true, d("2026-11-25"): true, d("2026-11-24"): true},
		b: {d("2026-11-26"): true, d("2026-11-25"): true},
	}
	// b joined on the 25th, so the 24th only needed a. Today b hasn't studied yet: still alive.
	members := []memberInfo{{id: a, joined: d("2026-11-01")}, {id: b, joined: d("2026-11-25")}}
	if n := groupStreak(members, studied, today); n != 3 {
		t.Errorf("group streak = %d, want 3 (24th, 25th, 26th)", n)
	}
	studied[b][d("2026-11-27")] = true
	if n := groupStreak(members, studied, today); n != 4 {
		t.Errorf("group streak with today = %d, want 4", n)
	}
	delete(studied[b], d("2026-11-26"))
	if n := groupStreak(members, studied, today); n != 1 {
		t.Errorf("broken yesterday = %d, want 1", n)
	}
}
