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
	if e := Compute(nil); e.Heaviest != nil || e.MostReps != nil || len(e.ByWeight) != 0 {
		t.Fatalf("empty: %+v", e)
	}
	// A tie keeps the earliest date (the record was set then).
	tie := Compute([]Session{{Date: "2026-11-02", Sets: []Set{s(50000, 10)}}, {Date: "2026-11-01", Sets: []Set{s(50000, 10)}}})
	if tie.Heaviest.Date != "2026-11-01" {
		t.Fatalf("tie date: %+v", tie.Heaviest)
	}
}

func TestNewIn(t *testing.T) {
	earlier := []Session{{Date: "2026-11-20", Sets: []Set{s(60000, 12), s(62500, 10)}}}
	cases := []struct {
		name    string
		earlier []Session
		cur     []Set
		want    *New
	}{
		{"first session is not a record", nil, []Set{s(60000, 12)}, nil},
		{"heavier than ever", earlier, []Set{s(60000, 12), s(65000, 6)}, &New{KindHeaviest, 65000, 6, &Set{62500, 10}}},
		{"more reps at a known weight", earlier, []Set{s(60000, 13), s(62500, 10)}, &New{KindRepsAtWeight, 60000, 13, &Set{60000, 12}}},
		{"heaviest such weight wins", earlier, []Set{s(60000, 13), s(62500, 11)}, &New{KindRepsAtWeight, 62500, 11, &Set{62500, 10}}},
		{"equal is not a record", earlier, []Set{s(60000, 12), s(62500, 10)}, nil},
		{"a new lighter weight is not a record", earlier, []Set{s(55000, 15)}, nil},
		{"bodyweight reps", []Session{{Sets: []Set{s(0, 15)}}}, []Set{s(0, 18)}, &New{KindRepsAtWeight, 0, 18, &Set{0, 15}}},
	}
	for _, c := range cases {
		got := NewIn(c.earlier, c.cur)
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%s: got %+v, want none", c.name, got)
		case c.want != nil && (got == nil || got.Kind != c.want.Kind || got.WeightG != c.want.WeightG ||
			got.Reps != c.want.Reps || *got.PrevBest != *c.want.PrevBest):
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
	// The real incline sessions: best set 27.5×10 both times → strength the same; volume a bit lower.
	prev := []Set{s(27500, 10), s(27500, 7), s(25000, 10)}
	cur := []Set{s(25000, 12), s(27500, 10), s(25000, 5)}
	c := Compare(prev, cur)
	if c.Trend != TrendSame || c.StrengthPct != 0 || c.CurBest != s(27500, 10) || c.VolumePct != -2.4 {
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
