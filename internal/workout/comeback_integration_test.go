package workout_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

// squatRoutine activates a one-day routine of squats (auto) and curls-free lat pulldown (custom).
func (e *env) squatRoutine(t *testing.T, c *http.Client) {
	t.Helper()
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", fmt.Sprintf(`{"name":"Legs","days":[
		{"name":"Legs","exercises":[{"exercise_id":%q},{"exercise_id":%q,"sets":3,"reps_low":8,"reps_high":12}]}]}`, squat, latPulldown), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
}

// age moves a workout into the past, keeping its length.
func (e *env) age(t *testing.T, wid string, days int, length time.Duration) {
	t.Helper()
	if _, err := e.db.Exec(context.Background(), `
		UPDATE workouts SET completed_at = now() - make_interval(days => $2, mins => 5),
		                    started_at = now() - make_interval(days => $2, mins => 5) - $3::interval
		WHERE id = $1::uuid`, wid, days, length); err != nil {
		t.Fatal(err)
	}
}

// R21 through the API: the preview and the started workout ease off after a break, "usual weights"
// turns it off, and a long break stores one set fewer.
func TestComebackAfterABreak(t *testing.T) {
	e := setup(t)
	c := e.user(t, "comeback")
	e.squatRoutine(t, c)
	_, w := e.start(t, c)
	e.mustColdStart(t, c, w.ID, squat, `{"usual_kg":65}`)
	e.mustColdStart(t, c, w.ID, latPulldown, `{"usual_kg":50}`)
	for i, s := range [][2]int{{65000, 12}, {75000, 9}, {80000, 6}} {
		e.mustLogSet(t, c, w.ID, squat, i+1, s[0], s[1])
	}
	for i := range 3 {
		e.mustLogSet(t, c, w.ID, latPulldown, i+1, 50000, 12)
	}
	sum := e.mustComplete(t, c, w.ID)
	if n := summaryFor(t, sum, squat).Next; n.Comeback != nil || n.Sets[0].WeightG != 67500 {
		t.Fatalf("the summary right after the workout is the normal plan: %+v", n)
	}

	for _, tt := range []struct {
		days         int
		squatW, latW []int
		pct          int
		on           bool
	}{
		{13, []int{67500, 75000, 80000}, []int{55000, 55000, 55000}, 0, false},
		{19, []int{65000, 75000, 80000}, []int{50000, 50000, 50000}, 0, true},
		{28, []int{57500, 67500, 72500}, []int{45000, 45000, 45000}, 10, true},
		{60, []int{52500, 60000}, []int{40000, 40000}, 20, true},
	} {
		e.age(t, w.ID, tt.days, time.Hour)
		p := e.next(t, c)
		for id, want := range map[string][]int{squat: tt.squatW, latPulldown: tt.latW} {
			ex := exByID(t, p.Exercises, id)
			ws, _ := planOf(t, ex.Plan)
			if !slices.Equal(ws, want) || (ex.Plan.Comeback != nil) != tt.on || ex.PlannedSets != len(want) {
				t.Fatalf("%d days, %s: %v (comeback %+v, %d planned sets), want %v", tt.days, id, ws, ex.Plan.Comeback, ex.PlannedSets, want)
			}
			if tt.on && (ex.Plan.Comeback.Days != tt.days || ex.Plan.Comeback.EasePct != tt.pct) {
				t.Fatalf("%d days, %s: %+v", tt.days, id, *ex.Plan.Comeback)
			}
		}
	}

	// Turned off for one workout: the normal plan, from the same history.
	usual := decode[workout.Preview](t, e.must(t, c, "GET", "/workouts/next?weights=usual", "", http.StatusOK))
	if pl := exByID(t, usual.Exercises, squat).Plan; pl.Comeback != nil || pl.Sets[0].WeightG != 67500 || len(pl.Sets) != 3 {
		t.Fatalf("usual weights: %+v", pl)
	}

	// Started after 60 days: two sets are planned, accepted and finish the exercise.
	_, w = e.start(t, c)
	ex := exercise(t, w, squat)
	if ex.PlannedSets != 2 || len(ex.Plan.Sets) != 2 || !ex.Plan.Comeback.FewerSets {
		t.Fatalf("started: %d planned sets, plan %+v", ex.PlannedSets, ex.Plan)
	}
	e.mustLogSet(t, c, w.ID, squat, 1, 52500, 12)
	ex = e.mustLogSet(t, c, w.ID, squat, 2, 60000, 10)
	if ex.Next == nil || ex.Next.Sets[0].WeightG != 55000 {
		t.Fatalf("next after the comeback session: %+v", ex.Next)
	}
	if status, b := e.logSet(t, c, w.ID, squat, 3, 60000, 8); status == http.StatusOK {
		t.Fatalf("a third set was accepted: %s", b)
	}
	e.mustComplete(t, c, w.ID)
	// Back to three sets, building up from what was lifted, with no stall counted.
	pl := exByID(t, e.next(t, c).Exercises, squat).Plan
	if ws, _ := planOf(t, pl); !slices.Equal(ws, []int{55000, 62500, 62500}) || pl.NoProgress != 0 || pl.Comeback != nil {
		t.Fatalf("after the comeback: %v %+v", ws, pl)
	}
}

// R21 counts days per exercise across routines and prescriptions: doing it recently another way is
// not a break.
func TestComebackCountsAnyPrescription(t *testing.T) {
	e := setup(t)
	c := e.user(t, "comeback-mixed")
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", fmt.Sprintf(`{"name":"Mix","days":[
		{"name":"A","exercises":[{"exercise_id":%q}]},
		{"name":"B","exercises":[{"exercise_id":%q,"sets":3,"reps_low":5,"reps_high":8}]}]}`, squat, squat), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
	_, a := e.start(t, c)
	e.mustColdStart(t, c, a.ID, squat, `{"usual_kg":60}`)
	e.logAll(t, c, a, squat, [2]int{60000, 12}, [2]int{60000, 10}, [2]int{60000, 8})
	_, b := e.start(t, c)
	e.logAll(t, c, b, squat, [2]int{70000, 5}, [2]int{70000, 5}, [2]int{70000, 5})
	e.age(t, a.ID, 40, time.Hour)
	e.age(t, b.ID, 3, time.Hour)
	if pl := e.next(t, c).Exercises[0].Plan; pl.Comeback != nil || pl.Sets[0].WeightG != 62500 {
		t.Fatalf("squat done 3 days ago was treated as a break: %+v", pl)
	}
}

// D83: next time's plan appears with the last planned set and matches the completion screen's.
func TestNextTimeOnTheCard(t *testing.T) {
	e := setup(t)
	c := e.user(t, "next-card")
	e.squatRoutine(t, c)
	_, w := e.start(t, c)
	e.mustColdStart(t, c, w.ID, squat, `{"usual_kg":60}`)
	for i, r := range []int{12, 10} {
		if ex := e.mustLogSet(t, c, w.ID, squat, i+1, 60000, r); ex.Next != nil {
			t.Fatalf("next shown after set %d", i+1)
		}
	}
	ex := e.mustLogSet(t, c, w.ID, squat, 3, 60000, 8)
	if ex.Next == nil {
		t.Fatal("no next plan after the last set")
	}
	got, reps := planOf(t, ex.Next)
	want, wantReps := planOf(t, summaryFor(t, e.mustComplete(t, c, w.ID), squat).Next)
	if !slices.Equal(got, want) || !slices.Equal(reps, wantReps) {
		t.Fatalf("card %v × %v, summary %v × %v", got, reps, want, wantReps)
	}
}

// D83: the usual length is the median of the last 3 workouts of the day, ignoring one left open.
func TestUsualMinutes(t *testing.T) {
	e := setup(t)
	c := e.user(t, "usual-min")
	e.squatRoutine(t, c)
	for i, m := range []int{97, 24 * 60, 74, 71} {
		if got := e.next(t, c).UsualMin; got != 0 {
			t.Fatalf("usual minutes after %d workouts: %d", i, got)
		}
		w := e.finishDay(t, c)
		e.age(t, w.ID, 10-i, time.Duration(m)*time.Minute)
	}
	if got := e.next(t, c).UsualMin; got != 75 {
		t.Fatalf("usual minutes = %d, want 75", got)
	}
}
