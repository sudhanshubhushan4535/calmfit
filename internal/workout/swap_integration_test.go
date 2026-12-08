package workout_test

import (
	"net/http"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

const bench = "Barbell_Bench_Press"

func TestSwapExercise(t *testing.T) {
	e := setup(t)
	c := e.user(t, "swap")
	_, w := e.start(t, c) // push: incline press first
	swap := func(from, to string) (int, workout.Workout) {
		t.Helper()
		status, b := e.do(t, c, "POST", "/workouts/"+w.ID+"/exercises/"+from+"/swap", `{"exercise_id":"`+to+`"}`)
		if status != http.StatusOK {
			return status, workout.Workout{}
		}
		return status, decode[workout.Workout](t, b)
	}

	// Busy incline bench: do the flat bench instead, in the same place in the workout.
	status, got := swap(inclinePress, bench)
	if status != http.StatusOK || got.Exercises[0].ID != bench || got.Exercises[0].SwappedFrom != "Incline Dumbbell Press" ||
		!got.Exercises[0].NeedsUsualWeight || got.Exercises[0].Mode != "auto" {
		t.Fatalf("swap: %d %+v", status, got.Exercises[0])
	}
	// Not into something already in the workout, and not from something no longer in it.
	if status, _ := swap(bench, lateral); status != http.StatusConflict {
		t.Fatalf("swap into an exercise already in the workout: %d, want 409", status)
	}
	if status, _ := swap(inclinePress, bench); status != http.StatusNotFound {
		t.Fatalf("swap from an exercise not in the workout: %d, want 404", status)
	}
	if status, _ := swap(bench, "No_Such_Exercise"); status != http.StatusNotFound {
		t.Fatalf("swap to an unknown exercise: %d, want 404", status)
	}

	// The bench is logged as itself; once a set is logged it can't be swapped.
	ex := e.mustColdStart(t, c, w.ID, bench, `{"usual_kg":60}`)
	e.mustLogSet(t, c, w.ID, bench, 1, ex.Plan.Sets[0].WeightG, 10)
	if status, _ := swap(bench, inclinePress); status != http.StatusConflict {
		t.Fatalf("swap after a set: %d, want 409", status)
	}
	e.mustComplete(t, c, w.ID)

	// The routine didn't change: next push day has the incline press again (after pull and legs).
	e.finishDay(t, c)
	e.finishDay(t, c)
	if p := e.next(t, c); p.Exercises[0].ID != inclinePress {
		t.Fatalf("next push day starts with %s, want %s", p.Exercises[0].ID, inclinePress)
	}

	// Swapping back to the planned exercise clears the mark.
	_, w = e.start(t, c)
	swap(inclinePress, bench)
	if _, got := swap(bench, inclinePress); got.Exercises[0].ID != inclinePress || got.Exercises[0].SwappedFrom != "" {
		t.Fatalf("swap back: %+v", got.Exercises[0])
	}
}
