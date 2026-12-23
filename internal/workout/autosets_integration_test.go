package workout_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

const latPulldown = "Close-Grip_Front_Lat_Pulldown" // cable, 5 kg step, engine-capable

// logAll logs these sets (weight g, reps) on one exercise and completes the workout.
func (e *env) logAll(t *testing.T, c *http.Client, w workout.Workout, ex string, sets ...[2]int) workout.Summary {
	t.Helper()
	for i, s := range sets {
		e.mustLogSet(t, c, w.ID, ex, i+1, s[0], s[1])
	}
	return e.mustComplete(t, c, w.ID)
}

func planOf(t *testing.T, p *progression.Plan) (weights, reps []int) {
	t.Helper()
	if p == nil {
		t.Fatal("no plan")
	}
	for _, s := range p.Sets {
		weights, reps = append(weights, s.WeightG), append(reps, s.Reps)
	}
	return weights, reps
}

// D77 regression: Lat Pulldown on CalmFit auto on Upper A and on its own 4 × 8–12 on Upper B. The
// custom slot used the latest session of any kind, which was always Upper A's auto session, so it
// restarted at that session's set 1 weight every time and never progressed. Each slot now builds on
// its own last session; history still shows every session.
func TestLatPulldownAutoOneDayCustomAnother(t *testing.T) {
	e := setup(t)
	c := e.user(t, "pulldown-mixed")
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", fmt.Sprintf(`{"name":"Upper Lower Upper","days":[
		{"name":"Upper A","exercises":[{"exercise_id":%q}]},
		{"name":"Upper B","exercises":[{"exercise_id":%q,"sets":4,"reps_low":8,"reps_high":12}]}]}`, latPulldown, latPulldown), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	// 1. Upper A (auto): cold start at 50 kg, every set with the reps that earn 55 kg (R22).
	_, w := e.start(t, c)
	e.mustColdStart(t, c, w.ID, latPulldown, `{"usual_kg":50}`)
	e.logAll(t, c, w, latPulldown, [2]int{50000, 14}, [2]int{50000, 12}, [2]int{50000, 10})

	// 2. Upper B (custom): no session under 4 × 8–12 yet, so it starts from the auto session's set 1.
	_, w = e.start(t, c)
	if ws, rs := planOf(t, w.Exercises[0].Plan); !slices.Equal(ws, []int{50000, 50000, 50000, 50000}) || !slices.Equal(rs, []int{8, 8, 8, 8}) {
		t.Fatalf("Upper B first time: %v × %v", ws, rs)
	}
	e.logAll(t, c, w, latPulldown, [2]int{50000, 10}, [2]int{50000, 9}, [2]int{50000, 9}, [2]int{50000, 8})

	// 3. Upper A (auto) reads only auto sessions: every set earned the jump, so +5 kg (R5, R22).
	_, w = e.start(t, c)
	if ws, rs := planOf(t, w.Exercises[0].Plan); !slices.Equal(ws, []int{55000, 55000, 55000}) || !slices.Equal(rs, []int{8, 6, 6}) {
		t.Fatalf("Upper A second time: %v × %v, want 55 kg × 8/6/6", ws, rs)
	}
	e.finish(t, c, w)

	// 4. Upper B builds on its own last session (50 × 10/9/9/8): same weight, one more rep each. The
	// bug gave 55 × 8 on every set, from Upper A's set 1.
	_, w = e.start(t, c)
	if ws, rs := planOf(t, w.Exercises[0].Plan); !slices.Equal(ws, []int{50000, 50000, 50000, 50000}) || !slices.Equal(rs, []int{11, 10, 10, 9}) {
		t.Fatalf("Upper B second time: %v × %v, want 50 kg × 11/10/10/9", ws, rs)
	}
	e.finish(t, c, w)

	// History is shared: all four sessions, newest first, alternating routines' days.
	h := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+latPulldown+"/history", "", http.StatusOK))
	var days []string
	for _, s := range h.Sessions {
		days = append(days, s.Day)
	}
	if !slices.Equal(days, []string{"Upper B", "Upper A", "Upper B", "Upper A"}) {
		t.Fatalf("history days: %v", days)
	}
}

// D77: CalmFit auto with 4 sets on Upper A and 3 on Upper B. The routine stores and returns the
// count, the workout plans and accepts exactly that many sets, and alternating never counts as a
// short session or a stall.
func TestAutoSetCountAlternates(t *testing.T) {
	e := setup(t)
	c := e.user(t, "pulldown-auto-sets")
	for _, bad := range []string{`"auto_sets":7`, `"auto_sets":1`, `"auto_sets":4,"sets":3,"reps_low":8,"reps_high":12`} {
		body := fmt.Sprintf(`{"name":"Bad","days":[{"name":"A","exercises":[{"exercise_id":%q,%s}]}]}`, latPulldown, bad)
		e.must(t, c, "POST", "/routines", body, http.StatusBadRequest)
	}
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", fmt.Sprintf(`{"name":"Upper Lower Upper","days":[
		{"name":"Upper A","exercises":[{"exercise_id":%q,"auto_sets":4}]},
		{"name":"Upper B","exercises":[{"exercise_id":%q}]}]}`, latPulldown, latPulldown), http.StatusCreated))
	if a, b := rt.Days[0].Exercises[0].AutoSets, rt.Days[1].Exercises[0].AutoSets; a == nil || *a != 4 || b == nil || *b != 3 {
		t.Fatalf("auto_sets returned: %v, %v", a, b)
	}
	if rt.Days[0].Exercises[0].Sets != nil {
		t.Fatal("a 4-set auto slot must stay auto (sets NULL)")
	}
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	_, w := e.start(t, c)
	ex := w.Exercises[0]
	if ex.Mode != "auto" || ex.PlannedSets != 4 || !slices.Equal(ex.RepTargets, []int{12, 10, 8, 8}) {
		t.Fatalf("4-set auto slot: mode %s, %d sets, targets %v", ex.Mode, ex.PlannedSets, ex.RepTargets)
	}
	ex = e.mustColdStart(t, c, w.ID, latPulldown, `{"usual_kg":50}`)
	if len(ex.Plan.Sets) != 4 {
		t.Fatalf("cold start plan: %d sets", len(ex.Plan.Sets))
	}
	if s, b := e.logSet(t, c, w.ID, latPulldown, 5, 50000, 8); s != http.StatusBadRequest {
		t.Fatalf("set 5 of 4: %d %s", s, b)
	}
	e.finish(t, c, w)

	for i := range 6 {
		_, w = e.start(t, c)
		want := 3
		if i%2 == 1 {
			want = 4
		}
		p := w.Exercises[0].Plan
		if w.Exercises[0].PlannedSets != want || p == nil || len(p.Sets) != want {
			t.Fatalf("workout %d: %d planned, plan %+v; want %d sets", i+2, w.Exercises[0].PlannedSets, p, want)
		}
		if p.Stalled || p.NoProgress != 0 {
			t.Fatalf("workout %d: stalled %v, no-progress %d after full sessions", i+2, p.Stalled, p.NoProgress)
		}
		e.finish(t, c, w)
	}
	if n := e.count(t, `SELECT count(*) FROM workout_exercises we JOIN workouts w ON w.id = we.workout_id
		JOIN users u ON u.id = w.user_id WHERE u.email LIKE $1 AND we.auto_sets = 4`, e.prefix+"pulldown-auto-sets%"); n != 4 {
		t.Fatalf("workouts stored with auto_sets 4: %d, want 4", n)
	}
}
