package workout_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

func TestRestIsRecordedOnTheNextSet(t *testing.T) {
	e := setup(t)
	c := e.user(t, "rest")
	_, w := e.start(t, c)
	ex := e.mustColdStart(t, c, w.ID, inclinePress, `{"usual_kg":20}`)
	log := func(n, reps int, rest string) (int, workout.Exercise) {
		t.Helper()
		body := fmt.Sprintf(`{"exercise_id":%q,"set_number":%d,"weight_g":%d,"reps":%d%s}`, inclinePress, n, ex.Plan.Sets[0].WeightG, reps, rest)
		status, b := e.do(t, c, "POST", "/workouts/"+w.ID+"/sets", body)
		if status != http.StatusOK {
			return status, workout.Exercise{}
		}
		return status, decode[workout.Exercise](t, b)
	}
	restOf := func(x workout.Exercise, n int) *int { return x.Sets[n-1].RestS }

	_, got := log(1, 12, `,"rest_s":40`) // nothing before set 1: ignored
	if restOf(got, 1) != nil {
		t.Fatalf("set 1 rest = %v, want none", *restOf(got, 1))
	}
	_, got = log(2, 10, `,"rest_s":95`)
	if r := restOf(got, 2); r == nil || *r != 95 {
		t.Fatalf("set 2 rest = %v, want 95", r)
	}
	_, got = log(2, 9, ``) // an edit keeps the measured rest
	if r := restOf(got, 2); r == nil || *r != 95 || got.Sets[1].Reps != 9 {
		t.Fatalf("after edit: %+v", got.Sets[1])
	}
	if status, _ := log(3, 8, `,"rest_s":601`); status != http.StatusBadRequest {
		t.Fatalf("rest over 10 min: %d, want 400", status)
	}
	if _, got = log(3, 8, ``); restOf(got, 3) != nil { // not measured
		t.Fatalf("set 3 rest = %v, want none", *restOf(got, 3))
	}
}
