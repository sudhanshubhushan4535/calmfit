package workout_test

import (
	"net/http"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

func TestSkipDay(t *testing.T) {
	e := setup(t)
	c := e.user(t, "skip")
	skip := func() (int, workout.Preview) {
		t.Helper()
		status, b := e.do(t, c, "POST", "/workouts/skip", "")
		if status != http.StatusOK {
			return status, workout.Preview{}
		}
		return status, decode[workout.Preview](t, b)
	}

	if p := e.next(t, c); p.Day != "push" {
		t.Fatalf("first day %s", p.Day)
	}
	if _, p := skip(); p.Day != "pull" {
		t.Fatalf("after skipping push: %s, want pull", p.Day)
	}
	// A started workout with nothing logged is dropped, and the day after it comes next.
	e.start(t, c)
	if _, p := skip(); p.Day != "legs" || p.InProgressWorkoutID != nil {
		t.Fatalf("after skipping an empty pull workout: %s in-progress=%v", p.Day, p.InProgressWorkoutID)
	}
	// With a set logged, the workout must be finished first.
	_, w := e.start(t, c)
	ex := w.Exercises[0]
	if ex.NeedsUsualWeight {
		ex = e.mustColdStart(t, c, w.ID, ex.ID, `{"dont_know":true}`)
	}
	e.mustLogSet(t, c, w.ID, ex.ID, 1, ex.Plan.Sets[0].WeightG, ex.Plan.Sets[0].Reps)
	if status, _ := skip(); status != http.StatusConflict {
		t.Fatalf("skip with sets logged: %d, want 409", status)
	}
	// Nothing is counted: no completed workout came from the skips.
	var n int
	if err := e.db.QueryRow(t.Context(), `SELECT count(*) FROM workouts WHERE status = 'completed' AND user_id = (SELECT user_id FROM workouts WHERE id = $1::uuid)`, w.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("completed workouts = %d (%v), want 0", n, err)
	}
}
