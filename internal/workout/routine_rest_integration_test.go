package workout_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	library "github.com/sudhanshubhushan4535/calmfit/internal/exercise"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
)

// D78: a new own exercise rests 1:30, and a saved routine keeps the rest it was saved with when the
// exercise's default changes later (the library re-seed changes defaults, never saved slots).
func TestSavedRoutineKeepsItsRest(t *testing.T) {
	e := setup(t)
	c := e.user(t, "rest-kept")
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"Cable Y Raise"}`, http.StatusCreated))
	if own.DefaultRestS != 90 {
		t.Fatalf("new own exercise rests %d s, want 90", own.DefaultRestS)
	}
	body := fmt.Sprintf(`{"name":"Shoulders","days":[{"name":"A","exercises":[{"exercise_id":%q,"sets":3,"reps_low":10,"reps_high":15}]}]}`, own.ID)
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", body, http.StatusCreated))

	if _, err := e.db.Exec(context.Background(), `UPDATE exercises SET default_rest_s = 180 WHERE id = $1`, own.ID); err != nil {
		t.Fatal(err)
	}
	got := decode[routine.Routine](t, e.must(t, c, "GET", "/routines/"+rt.ID, "", http.StatusOK))
	if r := got.Days[0].Exercises[0].RestS; r == nil || *r != 90 {
		t.Fatalf("saved slot rest after the default changed: %v, want 90", r)
	}
	again := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", body, http.StatusCreated))
	if r := again.Days[0].Exercises[0].RestS; r == nil || *r != 180 {
		t.Fatalf("a newly added slot: %v, want the new default 180", r)
	}
}
