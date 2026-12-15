package records

import "testing"

func s(w, r int) Set { return Set{WeightG: w, Reps: r} }

func TestCompute(t *testing.T) {
	r := Compute([]Session{
		{Date: "2026-11-20", Sets: []Set{s(60000, 12), s(60000, 12), s(60000, 10)}},
		{Date: "2026-11-23", Sets: []Set{s(62500, 10), s(62500, 10), s(62500, 8)}},
		{Date: "2026-11-26", Sets: []Set{s(65000, 8), s(65000, 8), s(60000, 13)}},
	})
	if r.Heaviest == nil || *r.Heaviest != (Best{65000, 8, "2026-11-26"}) {
		t.Fatalf("heaviest: %+v", r.Heaviest)
	}
	if r.MostReps == nil || *r.MostReps != (Best{60000, 13, "2026-11-26"}) {
		t.Fatalf("most reps: %+v", r.MostReps)
	}
	want := []Best{{65000, 8, "2026-11-26"}, {62500, 10, "2026-11-23"}, {60000, 13, "2026-11-26"}}
	if len(r.ByWeight) != 3 {
		t.Fatalf("by weight: %+v", r.ByWeight)
	}
	for i := range want {
		if r.ByWeight[i] != want[i] {
			t.Fatalf("by weight[%d] = %+v, want %+v", i, r.ByWeight[i], want[i])
		}
	}
	// Best set by estimated 1RM: 60×13 ≈ 86.0 beats 62.5×10 ≈ 83.3 and the heaviest, 65×8 ≈ 82.3.
	if r.Best == nil || *r.Best != (Best{60000, 13, "2026-11-26"}) {
		t.Fatalf("best: %+v", r.Best)
	}
	if e := Compute(nil); e.Best != nil || e.Heaviest != nil || e.MostReps != nil || len(e.ByWeight) != 0 {
		t.Fatalf("empty: %+v", e)
	}
	// A tie keeps the earliest date (the record was set then).
	tie := Compute([]Session{{Date: "2026-11-02", Sets: []Set{s(50000, 10)}}, {Date: "2026-11-01", Sets: []Set{s(50000, 10)}}})
	if tie.Heaviest.Date != "2026-11-01" {
		t.Fatalf("tie date: %+v", tie.Heaviest)
	}
}

func TestBetterPR(t *testing.T) {
	b := func(w, r int, d string) Best { return Best{w, r, d} }
	cases := []struct {
		name string
		a, b Best
		want bool
	}{
		{"more estimated 1RM wins over heavier", b(10000, 12, "2"), b(12500, 2, "1"), true},    // 14.0 vs 13.3
		{"heavier with 30 reps loses to 20 reps", b(60000, 30, "1"), b(40000, 20, "1"), false}, // over 20 drops a tier
		{"equal set: earlier wins", b(50000, 10, "1"), b(50000, 10, "2"), true},
		{"over 20 reps never beats a counted set", b(60000, 40, "1"), b(20000, 5, "1"), false},
		{"over 20 reps only: most reps", b(20000, 30, "1"), b(25000, 25, "1"), true},
		{"bodyweight: most reps", b(0, 18, "1"), b(0, 15, "1"), true},
		{"loaded beats bodyweight", b(5000, 5, "1"), b(0, 30, "1"), true},
	}
	for _, c := range cases {
		if got := BetterPR(c.a, c.b); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestNewIn(t *testing.T) {
	earlier := []Session{{Date: "2026-11-20", Sets: []Set{s(60000, 12), s(62500, 10)}}} // best 60×12 = 84.0
	cases := []struct {
		name    string
		earlier []Session
		cur     []Set
		want    *New
	}{
		{"first session is not a record", nil, []Set{s(60000, 12)}, nil},
		{"heavier and better", earlier, []Set{s(60000, 12), s(65000, 9)}, &New{KindBest, 65000, 9, &Set{WeightG: 60000, Reps: 12}}},
		{"more reps at the same weight", earlier, []Set{s(62500, 11)}, &New{KindBest, 62500, 11, &Set{WeightG: 60000, Reps: 12}}},
		{"lighter with more reps can win", earlier, []Set{s(55000, 18)}, &New{KindBest, 55000, 18, &Set{WeightG: 60000, Reps: 12}}}, // 88.0
		{"heavier but worse is not a record", earlier, []Set{s(65000, 6)}, nil},                                                     // 78.0
		{"equal is not a record", earlier, []Set{s(60000, 12), s(62500, 10)}, nil},
		{"bodyweight reps", []Session{{Sets: []Set{s(0, 15)}}}, []Set{s(0, 18)}, &New{KindBest, 0, 18, &Set{WeightG: 0, Reps: 15}}},
	}
	for _, c := range cases {
		got := NewIn(c.earlier, c.cur)
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%s: got %+v, want none", c.name, got)
		case c.want != nil && (got == nil || *got.PrevBest != *c.want.PrevBest || got.Kind != c.want.Kind || got.WeightG != c.want.WeightG || got.Reps != c.want.Reps):
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestStreakIsForgiving(t *testing.T) {
	w := func(done, target int) Week { return Week{Done: done, Target: target} }
	cases := []struct {
		name  string
		weeks []Week
		want  int
	}{
		{"nothing yet", []Week{w(0, 3)}, 0},
		{"current week not met yet doesn't break it", []Week{w(3, 3), w(4, 3), w(1, 3)}, 2},
		{"current week met counts", []Week{w(3, 3), w(3, 3)}, 2},
		{"a missed week ends it", []Week{w(3, 3), w(2, 3), w(3, 3), w(0, 3)}, 1},
		{"extra workouts are fine", []Week{w(6, 3)}, 1},
	}
	for _, c := range cases {
		if got := Streak(c.weeks); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestStrengthComparison(t *testing.T) {
	// The real incline sessions: best set 27.5×10 both times, but set by set it is mixed (set 1
	// lower, set 2 higher, set 3 down from 10 to 5 reps) and −3.0% summed: a lighter day, not "same".
	prev := []Set{s(27500, 10), s(27500, 7), s(25000, 10)}
	cur := []Set{s(25000, 12), s(27500, 10), s(25000, 5)}
	c := Compare(prev, cur)
	if c.Trend != TrendDown || c.StrengthPct != -3 || c.CurBest != s(27500, 10) || c.VolumePct != -2.4 {
		t.Fatalf("incline: %+v", c)
	}
	// 25×12 scores 35.0, 27.5×10 scores 36.7: the heavier set is better even with fewer reps.
	if c := Compare([]Set{s(25000, 12)}, []Set{s(27500, 10)}); c.Trend != TrendUp || c.StrengthPct != 4.8 {
		t.Fatalf("heavier: %+v", c)
	}
	if c := Compare([]Set{s(60000, 10)}, []Set{s(57500, 8)}); c.Trend != TrendDown {
		t.Fatalf("lighter: %+v", c)
	}
	if c := Compare([]Set{s(60000, 10)}, []Set{s(60000, 11)}); c.Trend != TrendUp {
		t.Fatalf("one more rep at 60: %+v", c) // +3.0%
	}
	if c := Compare([]Set{s(0, 15)}, []Set{s(0, 15), s(0, 12)}); c.Trend != TrendSame || c.VolumePct != 80 {
		t.Fatalf("bodyweight: %+v", c)
	}
	if Compare(nil, cur) != nil || Compare(prev, nil) != nil {
		t.Fatal("no comparison without both sessions")
	}
}

// Compare matches sets by set number (sets are logged contiguously from 1), so a gain on any set
// counts even when the best set didn't move. The Hammer Curl report: +1 rep on sets 1 and 2 at the
// same weights, set 3 the same, was shown as "Same as last time".
func TestCompareSetBySet(t *testing.T) {
	hammerPrev := []Set{s(17500, 10), s(20000, 8), s(22500, 6)}
	cases := []struct {
		name      string
		prev, cur []Set
		trend     string
	}{
		{"hammer curl: +1 rep on sets 1–2", hammerPrev, []Set{s(17500, 11), s(20000, 9), s(22500, 6)}, TrendUp},
		{"more reps, same weight, one set of three", hammerPrev, []Set{s(17500, 11), s(20000, 8), s(22500, 6)}, TrendUp},
		{"more weight, same reps", hammerPrev, []Set{s(17500, 10), s(20000, 8), s(25000, 6)}, TrendUp},
		{"fewer reps, same weight", hammerPrev, []Set{s(17500, 10), s(20000, 7), s(22500, 6)}, TrendDown},
		{"identical", hammerPrev, []Set{s(17500, 10), s(20000, 8), s(22500, 6)}, TrendSame},
		{"mixed, net about even", hammerPrev, []Set{s(17500, 11), s(20000, 7), s(22500, 6)}, TrendSame},
		{"mixed, net clearly lower", hammerPrev, []Set{s(17500, 11), s(20000, 5), s(22500, 4)}, TrendDown},
		{"mixed, net clearly higher", hammerPrev, []Set{s(17500, 9), s(20000, 10), s(22500, 8)}, TrendUp},
		{"decimal weights: 22.5 → 23.75", hammerPrev, []Set{s(17500, 10), s(20000, 8), s(23750, 6)}, TrendUp},
		{"extra set today, first three equal", hammerPrev, []Set{s(17500, 10), s(20000, 8), s(22500, 6), s(15000, 12)}, TrendSame},
		{"only set 1 logged so far, +1 rep", hammerPrev, []Set{s(17500, 11)}, TrendUp},
		{"only set 1 logged so far, equal", hammerPrev, []Set{s(17500, 10)}, TrendSame},
		{"bodyweight: +2 reps on set 2", []Set{s(0, 12), s(0, 10)}, []Set{s(0, 12), s(0, 12)}, TrendUp},
	}
	for _, c := range cases {
		got := Compare(c.prev, c.cur)
		if got == nil || got.Trend != c.trend {
			t.Errorf("%s: %+v, want %s", c.name, got, c.trend)
			continue
		}
		if c.trend == TrendUp && got.StrengthPct <= 0 || c.trend == TrendDown && got.StrengthPct >= 0 {
			t.Errorf("%s: percent %v disagrees with trend %s", c.name, got.StrengthPct, c.trend)
		}
	}
	// The best sets are still reported as they are (the history sheet and PRs use them).
	if c := Compare(hammerPrev, []Set{s(17500, 11), s(20000, 9), s(22500, 6)}); c.PrevBest != s(22500, 6) || c.CurBest != s(22500, 6) || c.StrengthPct != 1.7 {
		t.Fatalf("hammer curl detail: %+v", c)
	}
	// No previous session (first time) → nothing to compare.
	if Compare(nil, hammerPrev) != nil {
		t.Fatal("first session has no comparison")
	}
}
