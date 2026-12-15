package records

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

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

// compareCase is one entry of testdata/compare_cases.json, shared with the JS tests.
type compareCase struct {
	Name      string   `json:"name"`
	Prev      [][2]int `json:"prev"`
	Cur       [][2]int `json:"cur"`
	Changes   []string `json:"changes"`
	Trend     string   `json:"trend"`
	Overall   string   `json:"overall"`
	Numbers   []int    `json:"numbers"`
	VolumePct *float64 `json:"volume_pct"`
}

func sets(raw [][2]int) []Set {
	out := make([]Set, len(raw))
	for i, r := range raw {
		out[i] = s(r[0], r[1])
	}
	return out
}

// The same cases run in internal/web/app.test.mjs, so the server and the live chip agree.
func TestCompareSharedCases(t *testing.T) {
	b, err := os.ReadFile("testdata/compare_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Cases []compareCase }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 30 {
		t.Fatalf("only %d cases loaded", len(f.Cases))
	}
	for _, tc := range f.Cases {
		c := Compare(sets(tc.Prev), sets(tc.Cur))
		if c == nil {
			t.Errorf("%s: nil", tc.Name)
			continue
		}
		var got []string
		var nums []int
		for _, sc := range c.Sets {
			got = append(got, sc.Change)
			nums = append(nums, sc.Number)
		}
		if !slices.Equal(got, tc.Changes) || c.Trend != tc.Trend || c.Overall != tc.Overall {
			t.Errorf("%s: changes %v trend %s overall %q, want %v %s %q", tc.Name, got, c.Trend, c.Overall, tc.Changes, tc.Trend, tc.Overall)
		}
		if tc.Numbers != nil && !slices.Equal(nums, tc.Numbers) {
			t.Errorf("%s: set numbers %v, want %v", tc.Name, nums, tc.Numbers)
		}
		if tc.VolumePct != nil && c.VolumePct != *tc.VolumePct {
			t.Errorf("%s: volume %v, want %v", tc.Name, c.VolumePct, *tc.VolumePct)
		}
		for _, sc := range c.Sets { // a pair carries both sets; extra and not-done carry one
			if (sc.Prev == nil) != (sc.Change == SetExtra) || (sc.Cur == nil) != (sc.Change == SetNotDone) || (sc.Cur == nil) != (sc.Number == 0) {
				t.Errorf("%s: malformed set change %+v", tc.Name, sc)
			}
		}
	}
	if Compare(nil, sets([][2]int{{10000, 6}})) != nil || Compare(sets([][2]int{{10000, 6}}), nil) != nil {
		t.Fatal("first session (or nothing logged yet) has no comparison")
	}
}

// The best sets are reported as logged (PRs and the history sheet use them); the percent is the
// pairs' summed change, used only to rank lifts.
func TestCompareDetail(t *testing.T) {
	c := Compare([]Set{s(17500, 10), s(20000, 8), s(22500, 6)}, []Set{s(17500, 11), s(20000, 9), s(22500, 6)})
	if c.PrevBest != s(22500, 6) || c.CurBest != s(22500, 6) || c.StrengthPct != 1.7 || c.VolumePct != 8 {
		t.Fatalf("hammer curl detail: %+v", c)
	}
	if *c.Sets[0].Prev != s(17500, 10) || *c.Sets[0].Cur != s(17500, 11) || c.Sets[0].Number != 1 {
		t.Fatalf("pair detail: %+v", c.Sets[0])
	}
}

// randSession is 1–6 sets of 0–60 kg (2.5 kg steps; 0 is bodyweight) × 1–20 reps.
func randSession(r *rand.Rand) []Set {
	out := make([]Set, 1+r.IntN(6))
	for i := range out {
		out[i] = s(2500*r.IntN(25), 1+r.IntN(20))
	}
	return out
}

var flipped = map[string]string{SetBetter: SetWorse, SetWorse: SetBetter, SetEven: SetEven, SetExtra: SetNotDone, SetNotDone: SetExtra,
	TrendUp: TrendDown, TrendDown: TrendUp, TrendSame: TrendSame, TrendMixed: TrendMixed, OverallHigher: OverallLower, OverallLower: OverallHigher, "": ""}

func TestCompareProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(58, 75))
	improved := 0
	defer func() {
		if improved < 4000 {
			t.Errorf("only %d of 5000 improvements kept their rank: the property barely ran", improved)
		}
	}()
	for range 5000 {
		a, b := randSession(r), randSession(r)
		// Same session: same, every set even.
		if c := Compare(a, a); c.Trend != TrendSame || slices.ContainsFunc(c.Sets, func(sc SetChange) bool { return sc.Change != SetEven }) {
			t.Fatalf("self %v: %+v", a, c)
		}
		// Swapping which session is "previous" swaps better and worse, up and down, extra and not done.
		ab, ba := Compare(a, b), Compare(b, a)
		if ba.Trend != flipped[ab.Trend] || ba.Overall != flipped[ab.Overall] {
			t.Fatalf("antisymmetry %v vs %v: %s/%s, reversed %s/%s", a, b, ab.Trend, ab.Overall, ba.Trend, ba.Overall)
		}
		// The verdict follows the classes.
		up := slices.ContainsFunc(ab.Sets, func(sc SetChange) bool { return sc.Change == SetBetter })
		down := slices.ContainsFunc(ab.Sets, func(sc SetChange) bool { return sc.Change == SetWorse })
		want := map[[2]bool]string{{false, false}: TrendSame, {true, false}: TrendUp, {false, true}: TrendDown, {true, true}: TrendMixed}[[2]bool{up, down}]
		if ab.Trend != want || (ab.Trend != TrendMixed && ab.Overall != "") {
			t.Fatalf("verdict %v vs %v: %+v", a, b, ab)
		}
		// One clear-cut improvement on one set (a rep, or 2.5 kg) is always "up", never same or down,
		// as long as the set keeps its rank in the session. (Known limit of rank matching: 45×2 · 45×10
		// → 47.5×2 · 45×10 moves the first set past the second, the pairs shift, and it can read mixed.)
		cur := slices.Clone(a)
		k := r.IntN(len(cur))
		if r.IntN(2) == 0 {
			cur[k].Reps++
		} else {
			cur[k].WeightG += 2500
		}
		if slices.Index(lightestFirst(a), k) == slices.Index(lightestFirst(cur), k) {
			improved++
			if c := Compare(a, cur); c.Trend != TrendUp {
				t.Fatalf("one set improved %v -> %v: %+v", a, cur, c)
			}
		}
		// Every set is accounted for exactly once.
		np, nc := 0, 0
		for _, sc := range ab.Sets {
			if sc.Prev != nil {
				np++
			}
			if sc.Cur != nil {
				nc++
			}
		}
		if np != len(a) || nc != len(b) || len(ab.Sets) != max(len(a), len(b)) {
			t.Fatalf("sets lost or doubled %v vs %v: %+v", a, b, ab.Sets)
		}
	}
}

func TestClassifySetBodyweightCrossing(t *testing.T) {
	for _, c := range []struct {
		prev, cur Set
		want      string
	}{
		{s(0, 12), s(5000, 8), SetBetter}, // weight added: better, though fewer reps
		{s(5000, 8), s(0, 15), SetWorse},  // weight dropped: lower, though more reps
		{s(0, 12), s(5000, 12), SetBetter},
		{s(0, 12), s(0, 10), SetWorse},
	} {
		if got := ClassifySet(c.prev, c.cur); got != c.want {
			t.Errorf("%v -> %v: %s, want %s", c.prev, c.cur, got, c.want)
		}
	}
}
