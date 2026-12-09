package workout_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

func TestStrengthIndexEndpoint(t *testing.T) {
	e := setup(t)
	c := e.user(t, "strength")

	// Incline press (chest) day 1: best set 20 kg × 10 (set 2 is lighter). Day 2: 22 kg × 10, +10 %.
	_, w1 := e.start(t, c)
	e.mustColdStart(t, c, w1.ID, inclinePress, `{"usual_kg":20}`)
	e.mustLogSet(t, c, w1.ID, inclinePress, 1, 20000, 10)
	e.mustLogSet(t, c, w1.ID, inclinePress, 2, 17500, 10)
	e.mustComplete(t, c, w1.ID)
	e.finishDay(t, c)
	e.finishDay(t, c)
	_, w2 := e.start(t, c)
	e.mustLogSet(t, c, w2.ID, inclinePress, 1, 22000, 10)
	e.mustComplete(t, c, w2.ID)
	e.setCompletedAt(t, w1.ID, time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC)) // 2026-03-02 IST

	status, b := e.do(t, c, "GET", "/progress/strength", "")
	if status != http.StatusOK {
		t.Fatalf("strength: %d %s", status, b)
	}
	s := decode[workout.StrengthIndex](t, b)
	chest := s.Series["chest"]
	if len(chest) != 2 || chest[0].Date != "2026-03-02" || chest[0].Index != 100 || chest[1].Index != 110 || chest[1].Exercises != 1 {
		t.Fatalf("chest = %+v", chest)
	}
	if o := s.Series[workout.Overall]; len(o) != 2 || o[1].Index != 110 {
		t.Fatalf("overall = %+v", o)
	}
	for _, p := range workout.BodyParts {
		if _, ok := s.Series[p]; !ok {
			t.Fatalf("series has no %q line: %v", p, s.Series)
		}
	}
	if len(s.Workouts) != 4 || s.Workouts[0] != "2026-03-02" {
		t.Fatalf("workouts = %v", s.Workouts)
	}

	other := e.user(t, "strength-other")
	if status, b := e.do(t, other, "GET", "/progress/strength", ""); status != http.StatusOK ||
		len(decode[workout.StrengthIndex](t, b).Workouts) != 0 {
		t.Fatalf("other user: %d %s", status, b)
	}
}
