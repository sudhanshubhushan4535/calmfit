package workout_test

import (
	"fmt"
	"net/http"
	"testing"

	library "github.com/sudhanshubhushan4535/calmfit/internal/exercise"
	"github.com/sudhanshubhushan4535/calmfit/internal/records"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

// vsLast finds one exercise's "vs last time" in a completion summary.
func vsLast(t *testing.T, sum workout.Summary, id string) *workout.VsLast {
	t.Helper()
	for _, ex := range sum.Exercises {
		if ex.ID == id {
			return ex.VsLast
		}
	}
	t.Fatalf("%s not in summary", id)
	return nil
}

// A user's own exercise (no engine) is compared with its own history like any other.
func TestCompareOwnExercise(t *testing.T) {
	e := setup(t)
	c := e.user(t, "cmp-own")
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"Cable Hammer Curl"}`, http.StatusCreated))
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines",
		fmt.Sprintf(`{"name":"Arms","days":[{"name":"Arms","exercises":[{"exercise_id":%q,"sets":3,"reps_low":6,"reps_high":12}]}]}`, own.ID), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	session := func(sets [][2]int) workout.Summary {
		t.Helper()
		_, w := e.start(t, c)
		if ex := w.Exercises[0]; ex.NeedsUsualWeight {
			e.mustColdStart(t, c, w.ID, own.ID, `{"usual_kg":17.5}`)
		}
		for i, s := range sets {
			e.mustLogSet(t, c, w.ID, own.ID, i+1, s[0], s[1])
		}
		return e.mustComplete(t, c, w.ID)
	}
	if v := vsLast(t, session([][2]int{{17500, 10}, {20000, 8}, {22500, 6}}), own.ID); v != nil {
		t.Fatalf("first time has nothing to compare with: %+v", v)
	}
	if v := vsLast(t, session([][2]int{{17500, 11}, {20000, 9}, {22500, 6}}), own.ID); v == nil || v.Trend != records.TrendUp {
		t.Fatalf("+1 rep on sets 1–2: %+v", v)
	}
	if v := vsLast(t, session([][2]int{{17500, 11}, {20000, 9}, {22500, 6}}), own.ID); v == nil || v.Trend != records.TrendSame || v.StrengthPct != 0 {
		t.Fatalf("identical: %+v", v)
	}
	if v := vsLast(t, session([][2]int{{17500, 11}, {20000, 8}}), own.ID); v == nil || v.Trend != records.TrendDown {
		t.Fatalf("one rep fewer on set 2, set 3 not done: %+v", v)
	}
}

// A swapped-in exercise logs to its own history, never to the one it replaced, and a completed
// workout's sets can't be changed afterwards (there is no past-workout editing in v1).
func TestCompareSwapAndCompletedIsFinal(t *testing.T) {
	e := setup(t)
	c := e.user(t, "cmp-swap")
	_, w := e.start(t, c) // push: incline press first
	e.must(t, c, "POST", "/workouts/"+w.ID+"/exercises/"+inclinePress+"/swap", `{"exercise_id":"`+bench+`"}`, http.StatusOK)
	e.mustColdStart(t, c, w.ID, bench, `{"usual_kg":60}`)
	e.mustLogSet(t, c, w.ID, bench, 1, 60000, 10)
	sum := e.mustComplete(t, c, w.ID)
	if v := vsLast(t, sum, bench); v != nil {
		t.Fatalf("first bench session: %+v", v)
	}
	hb := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+bench+"/history", "", http.StatusOK))
	hi := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+inclinePress+"/history", "", http.StatusOK))
	if len(hb.Sessions) != 1 || len(hi.Sessions) != 0 {
		t.Fatalf("history after a swap: bench %d sessions, incline %d", len(hb.Sessions), len(hi.Sessions))
	}

	// Re-sending a set to the completed workout is refused and changes nothing.
	if status, _ := e.logSet(t, c, w.ID, bench, 1, 100000, 10); status < 400 {
		t.Fatalf("set on a completed workout: %d", status)
	}
	hb = decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+bench+"/history", "", http.StatusOK))
	if got := hb.Sessions[0].Sets; len(got) != 1 || got[0] != (records.Set{WeightG: 60000, Reps: 10}) {
		t.Fatalf("completed workout changed: %+v", got)
	}
	// Completing again returns the same summary (idempotent), not a new comparison.
	if again := e.mustComplete(t, c, w.ID); vsLast(t, again, bench) != nil {
		t.Fatalf("re-complete: %+v", vsLast(t, again, bench))
	}
}

// D75 end to end, actual logged sets against actual logged sets (the plan never enters it):
// a lighter weight for more reps, the engine's weight bump, and a mixed session with an extra set.
func TestCompareActualVsActual(t *testing.T) {
	e := setup(t)
	c := e.user(t, "cmp-actual")
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"Audit Curl Variant"}`, http.StatusCreated))
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines",
		fmt.Sprintf(`{"name":"Arms","days":[{"name":"Arms","exercises":[{"exercise_id":%q,"sets":4,"reps_low":6,"reps_high":12}]}]}`, own.ID), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
	session := func(sets ...[2]int) workout.Summary {
		t.Helper()
		_, w := e.start(t, c)
		if w.Exercises[0].NeedsUsualWeight {
			e.mustColdStart(t, c, w.ID, own.ID, `{"usual_kg":10}`)
		}
		for i, s := range sets {
			e.mustLogSet(t, c, w.ID, own.ID, i+1, s[0], s[1])
		}
		return e.mustComplete(t, c, w.ID)
	}
	changes := func(v *workout.VsLast) []string {
		var out []string
		for _, sc := range v.Sets {
			out = append(out, sc.Change)
		}
		return out
	}

	session([2]int{10000, 6})
	// 10 kg × 6 → 7.5 kg × 8: two more reps don't make up for 25% less weight. Lower, honestly.
	v := vsLast(t, session([2]int{7500, 8}), own.ID)
	if v == nil || v.Trend != records.TrendDown || len(v.Sets) != 1 || v.Sets[0].Change != records.SetWorse ||
		*v.Sets[0].Prev != (records.Set{WeightG: 10000, Reps: 6}) || *v.Sets[0].Cur != (records.Set{WeightG: 7500, Reps: 8}) || v.Sets[0].Number != 1 {
		t.Fatalf("10×6 → 7.5×8: %+v", v)
	}

	// The engine's weight bump: 20×10 ×3 → 22.5×8 ×3. Volume is down 10%, every set is better.
	session([2]int{20000, 10}, [2]int{20000, 10}, [2]int{20000, 10})
	v = vsLast(t, session([2]int{22500, 8}, [2]int{22500, 8}, [2]int{22500, 8}), own.ID)
	if v == nil || v.Trend != records.TrendUp || v.VolumePct != -10 || fmt.Sprint(changes(v)) != "[better better better]" {
		t.Fatalf("weight bump: %+v", v)
	}

	// Mixed, with an extra lighter set: 22.5×8 ×3 → 22.5×9 · 22.5×6 · 22.5×8 · 15×12.
	sum := session([2]int{22500, 9}, [2]int{22500, 6}, [2]int{22500, 8}, [2]int{15000, 12})
	v = vsLast(t, sum, own.ID)
	if v == nil || v.Trend != records.TrendMixed || v.Overall != "" || fmt.Sprint(changes(v)) != "[extra worse even better]" || v.Sets[0].Number != 4 {
		t.Fatalf("mixed with an extra set: %+v", v)
	}
	if d := sum.VsLastDay; d == nil || d.Mixed != 1 || d.Up != 0 || d.Down != 0 || d.Same != 0 {
		t.Fatalf("day roll-up counts mixed: %+v", sum.VsLastDay)
	}
}
