package workout

import "testing"

func TestBuildStrengthIndex(t *testing.T) {
	set := func(w, date, day, ex string, kg, reps int) StrengthSet {
		return StrengthSet{WorkoutID: w, Date: date, Day: day, ExerciseID: ex, WeightG: kg * 1000, Reps: reps}
	}
	got := BuildStrengthIndex([]StrengthSet{
		set("w1", "2026-11-01", "push", "bench", 60, 10), set("w1", "2026-11-01", "push", "bench", 50, 10),
		set("w2", "2026-11-02", "Legs", "squat", 100, 5),
		set("w3", "2026-11-04", "push", "bench", 66, 10),   // +10 %
		set("w3", "2026-11-04", "push", "dips", 20, 10),    // new: baseline only, not 0 %
		set("w4", "2026-11-05", "Upper", "bench", 200, 10), // not PPL: ignored
		set("w5", "2026-11-08", "push", "bench", 60, 10),   // 0 %
		set("w5", "2026-11-08", "push", "dips", 22, 10),    // +10 %
		set("w6", "2026-11-09", "legs", "lunge", 30, 10),   // only a new exercise: no point
		set("w7", "2026-11-10", "pull", "row", 50, 25),     // above maxIndexReps: no data at all
	})
	want := map[string][]IndexPoint{
		"push": {{"2026-11-01", 100, 0}, {"2026-11-04", 110, 1}, {"2026-11-08", 105, 2}},
		"legs": {{"2026-11-02", 100, 0}},
		"pull": {},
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
