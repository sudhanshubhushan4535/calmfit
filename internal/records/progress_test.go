package records

import "testing"

func TestE1RMIsEpley(t *testing.T) {
	cases := []struct {
		set  Set
		want float64
	}{
		{Set{WeightG: 100000, Reps: 1}, 103.3}, // 100 × (1 + 1/30)
		{Set{WeightG: 60000, Reps: 10}, 80},    // 60 × 4/3
		{Set{WeightG: 27500, Reps: 8}, 34.8},   // 27.5 × 1.2667 = 34.83
		{Set{WeightG: 0, Reps: 20}, 0},         // bodyweight: no estimate
	}
	for _, c := range cases {
		if got := E1RMKg(c.set); got != c.want {
			t.Errorf("E1RMKg(%+v) = %v, want %v", c.set, got, c.want)
		}
	}
}

func TestSummarize(t *testing.T) {
	p, ok := Summarize(Session{Date: "2026-12-01", Sets: []Set{{60000, 10}, {65000, 6}, {60000, 8}, {0, 20}}})
	if !ok {
		t.Fatal("not ok")
	}
	// Best set by e1RM: 60×10 = 80, 65×6 = 78; the stray 0 kg set (20 reps) never wins.
	if p.BestSet != (Set{60000, 10}) || p.E1RMKg != 80 || !p.Weighted {
		t.Fatalf("best: %+v", p)
	}
	if p.TopSet != (Set{65000, 6}) || p.MostReps != 20 || p.TotalReps != 44 || p.Sets != 4 {
		t.Fatalf("summary: %+v", p)
	}
	// Volume counts weight × reps only: 600 + 390 + 480 kg; the bodyweight set adds nothing.
	if p.VolumeG != 60000*10+65000*6+60000*8 {
		t.Fatalf("volume: %d", p.VolumeG)
	}
	if _, ok := Summarize(Session{Date: "2026-12-01"}); ok {
		t.Fatal("empty session summarised")
	}
	bw, _ := Summarize(Session{Date: "d", Sets: []Set{{0, 12}, {0, 15}}})
	if bw.Weighted || bw.E1RMKg != 0 || bw.VolumeG != 0 || bw.BestSet.Reps != 15 {
		t.Fatalf("bodyweight: %+v", bw)
	}
}

func TestBests(t *testing.T) {
	pts := Points([]Session{
		{Date: "2026-11-01", Sets: []Set{{50000, 12}, {55000, 8}}}, // e1RM 70, 69.7
		{Date: "2026-11-08", Sets: []Set{{60000, 5}}},              // heaviest; e1RM 70
		{Date: "2026-11-15", Sets: []Set{{55000, 12}}},             // best e1RM 77
		{Date: "2026-11-22", Sets: []Set{{0, 25}}},                 // bodyweight: not a strength record
		{Date: "2026-11-29", Sets: []Set{}},                        // skipped
		{Date: "2026-11-30", Sets: []Set{{60000, 5}, {50000, 12}}}, // ties: earliest wins
	})
	if len(pts) != 5 {
		t.Fatalf("points: %d", len(pts))
	}
	r := Bests(pts)
	if r.Heaviest == nil || r.Heaviest.Set != (Set{60000, 5}) || r.Heaviest.Date != "2026-11-08" {
		t.Fatalf("heaviest: %+v", r.Heaviest)
	}
	if r.BestSet == nil || r.BestSet.Set != (Set{55000, 12}) || r.BestSet.E1RMKg != 77 || r.BestSet.Date != "2026-11-15" {
		t.Fatalf("best set: %+v", r.BestSet)
	}
	if r.MostReps == nil || r.MostReps.Reps != 25 || r.MostReps.Date != "2026-11-22" {
		t.Fatalf("most reps: %+v", r.MostReps)
	}
	if empty := Bests(nil); empty.Heaviest != nil || empty.BestSet != nil || empty.MostReps != nil {
		t.Fatalf("no sessions: %+v", empty)
	}
	// A bodyweight-only exercise: best set is the most reps, no heaviest weight.
	bw := Bests(Points([]Session{{Date: "a", Sets: []Set{{0, 10}}}, {Date: "b", Sets: []Set{{0, 14}}}}))
	if bw.Heaviest != nil || bw.BestSet.Reps != 14 || bw.BestSet.Date != "b" {
		t.Fatalf("bodyweight bests: %+v", bw)
	}
}

func TestLatestAndSpan(t *testing.T) {
	if Latest(nil) != nil || Latest(Points([]Session{{Date: "a", Sets: []Set{{10000, 10}}}})) != nil {
		t.Fatal("fewer than two sessions must give nil")
	}
	pts := Points([]Session{
		{Date: "a", Sets: []Set{{50000, 10}, {50000, 10}}}, // 66.7
		{Date: "b", Sets: []Set{{52500, 10}, {52500, 9}}},  // 70
		{Date: "c", Sets: []Set{{52500, 10}}},              // 70: same, one set fewer
	})
	c := Latest(pts)
	if !c.Comparable || c.Basis != "e1rm" || c.Trend != TrendSame || c.ChangePct != 0 || c.SetsChange != -1 {
		t.Fatalf("latest: %+v", c)
	}
	s := Span(pts)
	if s.Trend != TrendUp || s.ChangePct != 5 || s.Previous.Date != "a" {
		t.Fatalf("span: %+v", s)
	}
	// Weighted vs bodyweight are different work: shown, never judged.
	mixed := Latest(Points([]Session{{Date: "a", Sets: []Set{{20000, 10}}}, {Date: "b", Sets: []Set{{0, 15}}}}))
	if mixed.Comparable || mixed.Trend != "" {
		t.Fatalf("mixed: %+v", mixed)
	}
	// Span skips back to the last session of the same kind.
	sp := Span(Points([]Session{{Date: "a", Sets: []Set{{0, 10}}}, {Date: "b", Sets: []Set{{20000, 10}}}, {Date: "c", Sets: []Set{{0, 12}}}}))
	if sp == nil || sp.Basis != "reps" || sp.Previous.Date != "a" || sp.Trend != TrendUp {
		t.Fatalf("span same kind: %+v", sp)
	}
}
