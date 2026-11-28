package decks

import (
	"testing"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/days"
)

func day(s string) time.Time {
	t, err := days.Parse(s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestComputePace(t *testing.T) {
	today := day("2026-11-27")

	// 140 new cards in 14 days = 10/day; 900 left → 90 days → 2027-02-25.
	p := ComputePace(900, 140, 14, today, nil)
	if p.NewPerDay != 10 || p.ProjectedFinish == nil || *p.ProjectedFinish != "2027-02-25" || *p.DaysToFinish != 90 {
		t.Fatalf("pace = %+v", p)
	}
	if p.OnTrack != nil || p.RequiredPerDay != nil {
		t.Fatal("no target: no on-track verdict")
	}

	// Target March 1 (95 days incl. the day itself): on track, need ~9.5/day.
	target := day("2027-03-01")
	p = ComputePace(900, 140, 14, today, &target)
	if p.OnTrack == nil || !*p.OnTrack || *p.RequiredPerDay != 9.5 {
		t.Fatalf("with target = %+v (req %v)", p, *p.RequiredPerDay)
	}

	// Half the pace: behind.
	p = ComputePace(900, 70, 14, today, &target)
	if *p.OnTrack || *p.DaysToFinish != 180 {
		t.Fatalf("slow = %+v", p)
	}

	// Nothing new lately: no projection, not on track.
	p = ComputePace(900, 0, 14, today, &target)
	if p.ProjectedFinish != nil || *p.OnTrack {
		t.Fatalf("idle = %+v", p)
	}

	// Done.
	p = ComputePace(0, 0, 14, today, &target)
	if !p.Finished || !*p.OnTrack {
		t.Fatalf("finished = %+v", p)
	}

	// A trickle that would take decades: no date.
	p = ComputePace(50000, 1, 14, today, nil)
	if p.ProjectedFinish != nil {
		t.Fatalf("decades = %+v", p)
	}
}
