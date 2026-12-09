package workout

import "testing"

func TestBuildStrengthIndex(t *testing.T) {
	set := func(w, date, muscle, ex string, kg, reps int) StrengthSet {
		return StrengthSet{WorkoutID: w, Date: date, Muscle: muscle, ExerciseID: ex, WeightG: kg * 1000, Reps: reps}
	}
	got := BuildStrengthIndex([]StrengthSet{
		set("w1", "2026-11-01", "chest", "bench", 60, 10), set("w1", "2026-11-01", "chest", "bench", 50, 10),
		set("w1", "2026-11-01", "triceps", "pushdown", 20, 10),
		set("w2", "2026-11-02", "quads", "squat", 100, 5),
		set("w3", "2026-11-04", "chest", "bench", 66, 10),      // +10 %
		set("w3", "2026-11-04", "chest", "dips", 20, 10),       // new: baseline only, not 0 %
		set("w3", "2026-11-04", "biceps", "curl", 10, 10),      // arms: new, baseline only
		set("w3", "2026-11-04", "triceps", "pushdown", 22, 10), // arms: +10 %
		set("w4", "2026-11-05", "core", "crunch", 20, 10),      // no line
		set("w5", "2026-11-08", "chest", "bench", 60, 10),      // 0 %
		set("w5", "2026-11-08", "chest", "dips", 22, 10),       // +10 %
		set("w6", "2026-11-09", "hamstrings", "rdl", 30, 10),   // legs: only a new exercise, no point
		set("w7", "2026-11-10", "back", "row", 50, 25),         // above maxIndexReps: no data at all
		set("w8", "2026-11-11", "", "custom", 40, 10),          // uncategorised: no line
	})
	want := map[string][]IndexPoint{
		"chest":     {{"2026-11-01", 100, 0}, {"2026-11-04", 110, 1}, {"2026-11-08", 105, 2}},
		"arms":      {{"2026-11-01", 100, 0}, {"2026-11-04", 110, 1}},
		"legs":      {{"2026-11-02", 100, 0}},
		"back":      {},
		"shoulders": {},
		// w1 baseline; w3 bench +10, pushdown +10 → 110 (dips, curl new); w5 bench 0, dips +10 → 105.
		// w2 (squat) and w6 (rdl) only set baselines: no point.
		"overall": {{"2026-11-01", 100, 0}, {"2026-11-04", 110, 2}, {"2026-11-08", 105, 2}},
	}
	if len(got) != len(want) {
		t.Fatalf("got lines %v, want %d", got, len(want))
	}
	for g, w := range want {
		if len(got[g]) != len(w) {
			t.Fatalf("%s: got %v, want %v", g, got[g], w)
		}
		for i := range w {
			if got[g][i] != w[i] {
				t.Errorf("%s[%d] = %+v, want %+v", g, i, got[g][i], w[i])
			}
		}
	}
}

// The same exercise keeps one baseline whatever day it is trained on: any routine works.
func TestStrengthIndexIgnoresDayNames(t *testing.T) {
	got := BuildStrengthIndex([]StrengthSet{
		{WorkoutID: "a", Date: "2026-11-01", Muscle: "chest", ExerciseID: "bench", WeightG: 60000, Reps: 10},
		{WorkoutID: "b", Date: "2026-11-03", Muscle: "chest", ExerciseID: "bench", WeightG: 63000, Reps: 10},
	})
	if c := got["chest"]; len(c) != 2 || c[1].Index != 105 {
		t.Fatalf("chest = %+v", c)
	}
}
