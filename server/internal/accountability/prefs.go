package accountability

import (
	"context"
	"fmt"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
)

var badRequest = apperr.BadRequest

// Prefs is the notification settings screen.
type Prefs struct {
	RemindersEnabled *bool   `json:"reminders_enabled"`
	ReminderTime     *string `json:"reminder_time"` // "20:00", local
	QuietStart       *string `json:"quiet_start"`   // "22:00"
	QuietEnd         *string `json:"quiet_end"`     // "08:00"
	Nudges           *bool   `json:"nudges"`
	Cheers           *bool   `json:"cheers"`
	GroupUpdates     *bool   `json:"group_updates"`
	WeeklyRecap      *bool   `json:"weekly_recap"`
	Tips             *bool   `json:"tips"` // memory tricks on your words, help requests you could answer
}

func hhmm(m int16) *string {
	s := fmt.Sprintf("%02d:%02d", m/60, m%60)
	return &s
}

func parseHHMM(s *string, what string) (*int16, error) {
	if s == nil {
		return nil, nil
	}
	var h, m int
	if n, err := fmt.Sscanf(*s, "%d:%d", &h, &m); err != nil || n != 2 || h < 0 || h > 23 || m < 0 || m > 59 {
		return nil, badRequest("%s must look like 20:00", what)
	}
	v := int16(h*60 + m)
	return &v, nil
}

// PrefsOf reads u's settings.
func PrefsOf(u database.User) Prefs {
	b := func(v bool) *bool { return &v }
	return Prefs{
		RemindersEnabled: b(u.RemindersEnabled), ReminderTime: hhmm(u.ReminderMinute),
		QuietStart: hhmm(u.QuietStartMinute), QuietEnd: hhmm(u.QuietEndMinute),
		Nudges: b(u.NotifyNudges), Cheers: b(u.NotifyCheers), GroupUpdates: b(u.NotifyGroup), WeeklyRecap: b(u.NotifyRecap),
		Tips: b(u.NotifyTips),
	}
}

// UpdatePrefs changes the fields that are set.
func (s *Service) UpdatePrefs(ctx context.Context, u database.User, p Prefs) (Prefs, error) {
	rem, err := parseHHMM(p.ReminderTime, "reminder_time")
	if err != nil {
		return Prefs{}, err
	}
	qs, err := parseHHMM(p.QuietStart, "quiet_start")
	if err != nil {
		return Prefs{}, err
	}
	qe, err := parseHHMM(p.QuietEnd, "quiet_end")
	if err != nil {
		return Prefs{}, err
	}
	out, err := s.DB.UpdateNotificationPrefs(ctx, database.UpdateNotificationPrefsParams{
		ID: u.ID, RemindersEnabled: p.RemindersEnabled, ReminderMinute: rem,
		QuietStartMinute: qs, QuietEndMinute: qe, NotifyNudges: p.Nudges, NotifyCheers: p.Cheers,
		NotifyGroup: p.GroupUpdates, NotifyRecap: p.WeeklyRecap, NotifyTips: p.Tips,
	})
	if err != nil {
		return Prefs{}, err
	}
	return PrefsOf(out), nil
}
