package workout_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	library "github.com/sudhanshubhushan4535/calmfit/internal/exercise"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

const (
	plank = "Plank"
	carry = "Farmers_Carry"
)

// logTimed logs a timed or distance set: body is the JSON after exercise_id and set_number.
func (e *env) logTimed(t *testing.T, c *http.Client, wid, ex string, n int, rest string) (int, []byte) {
	t.Helper()
	return e.do(t, c, "POST", "/workouts/"+wid+"/sets", fmt.Sprintf(`{"exercise_id":%q,"set_number":%d,%s}`, ex, n, rest))
}

func exByID(t *testing.T, exs []workout.Exercise, id string) workout.Exercise {
	t.Helper()
	for _, x := range exs {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("%s not in %v", id, exs)
	return workout.Exercise{}
}

// R19 end to end: a plank (seconds) and a farmer's carry (weight + metres) in a custom routine with
// its own set counts, logged, completed, shown in history and planned from last time, and kept out
// of strength, records and the weekly review.
func TestTimedAndDistanceExercises(t *testing.T) {
	e := setup(t)
	c := e.user(t, "timed")

	body := fmt.Sprintf(`{"name":"Core and carry","days":[{"name":"Core","exercises":[
		{"exercise_id":%q,"sets":4,"reps_low":8,"reps_high":12},
		{"exercise_id":%q,"sets":3,"reps_low":8,"reps_high":12},
		{"exercise_id":%q,"sets":2,"reps_low":8,"reps_high":12}]}]}`, bench, plank, carry)
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", body, http.StatusCreated))
	if m := rt.Days[0].Exercises[1].Measure; m != "time" {
		t.Fatalf("routine slot measure %q, want time", m)
	}
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	// The preview: a plank is 3 holds of 30 s, a carry 2 × 20 m; neither asks for a usual weight.
	p := e.next(t, c)
	pl, ca := exByID(t, p.Exercises, plank), exByID(t, p.Exercises, carry)
	if pl.Measure != "time" || pl.Mode != "timed" || pl.NeedsUsualWeight || pl.PlannedSets != 3 || pl.Plan.Sets[2].DurationS != 30 {
		t.Fatalf("plank preview: %+v %+v", pl, pl.Plan)
	}
	if ca.Measure != "distance" || ca.PlannedSets != 2 || ca.Plan.Sets[0].DistanceM != 20 || ca.WeightStepG != 2500 {
		t.Fatalf("carry preview: %+v %+v", ca, ca.Plan)
	}
	if b := exByID(t, p.Exercises, bench); b.Measure != "reps" || b.PlannedSets != 4 {
		t.Fatalf("bench preview: %+v", b)
	}

	_, w := e.start(t, c)
	// Each exercise takes only its own measure.
	for _, bad := range []struct{ ex, body string }{
		{plank, `"weight_g":0,"reps":10`},
		{plank, `"weight_g":0,"reps":0,"distance_m":20`},
		{plank, `"weight_g":0,"reps":0,"duration_s":0`},
		{plank, `"weight_g":0,"reps":0,"duration_s":3601`},
		{carry, `"weight_g":24000,"reps":0,"duration_s":40`},
		{carry, `"weight_g":24000,"reps":0,"distance_m":10001`},
	} {
		if s, b := e.logTimed(t, c, w.ID, bad.ex, 1, bad.body); s != http.StatusBadRequest {
			t.Fatalf("%s {%s}: %d %s, want 400", bad.ex, bad.body, s, b)
		}
	}
	for n, secs := range []int{45, 60, 60} {
		if s, b := e.logTimed(t, c, w.ID, plank, n+1, fmt.Sprintf(`"weight_g":0,"reps":0,"duration_s":%d`, secs)); s != http.StatusOK {
			t.Fatalf("plank set %d: %d %s", n+1, s, b)
		}
	}
	for n := 1; n <= 2; n++ {
		if s, b := e.logTimed(t, c, w.ID, carry, n, `"weight_g":24000,"reps":0,"distance_m":30`); s != http.StatusOK {
			t.Fatalf("carry set %d: %d %s", n, s, b)
		}
	}
	// An edit of a logged hold keeps it a hold.
	if s, b := e.logTimed(t, c, w.ID, plank, 3, `"weight_g":0,"reps":0,"duration_s":50`); s != http.StatusOK {
		t.Fatalf("edit plank set 3: %d %s", s, b)
	}
	bx := e.mustColdStart(t, c, w.ID, bench, `{"usual_kg":40}`)
	if s, b := e.logTimed(t, c, w.ID, bench, 1, `"weight_g":40000,"reps":0,"duration_s":40`); s != http.StatusBadRequest {
		t.Fatalf("bench as a hold: %d %s, want 400", s, b)
	}
	for n := 1; n <= 4; n++ {
		e.mustLogSet(t, c, w.ID, bench, n, bx.Plan.Sets[n-1].WeightG, 10)
	}
	sum := e.mustComplete(t, c, w.ID)
	if sum.Stats.SetsDone != 9 || sum.Stats.SetsPlanned != 9 || sum.Stats.TotalReps != 40 || sum.Stats.VolumeG != 4*40000*10 {
		t.Fatalf("stats count holds as sets but never as reps or volume: %+v", sum.Stats)
	}
	for _, r := range sum.Records {
		if r.ExerciseID == plank || r.ExerciseID == carry {
			t.Fatalf("a hold or a carry became a strength record: %+v", r)
		}
	}
	for _, se := range sum.Exercises {
		switch se.ID {
		case plank:
			if se.Skipped || se.VsLast != nil || se.Next == nil || se.Next.Sets[0].DurationS != 45 || se.Next.Sets[2].DurationS != 50 {
				t.Fatalf("plank summary: %+v next %+v", se, se.Next)
			}
		case carry:
			if se.Next == nil || se.Next.Sets[1].DistanceM != 30 || se.Next.Sets[1].WeightG != 24000 {
				t.Fatalf("carry summary next: %+v", se.Next)
			}
		}
	}

	// History, last time and recent workouts show seconds and metres, never "0 reps".
	h := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+plank+"/history", "", http.StatusOK))
	if len(h.Sessions) != 1 || h.Sessions[0].Sets[0].DurationS != 45 || h.Sessions[0].Sets[2].DurationS != 50 || h.Records.Best != nil {
		t.Fatalf("plank history: %+v", h)
	}
	recent := e.must(t, c, "GET", "/workouts/recent", "", http.StatusOK)
	if !strings.Contains(string(recent), `"distance_m":30`) || !strings.Contains(string(recent), `"duration_s":60`) {
		t.Fatalf("recent workouts lack the hold or the carry: %s", recent)
	}
	prog := decode[workout.ExerciseProgress](t, e.must(t, c, "GET", "/progress/"+carry, "", http.StatusOK))
	if len(prog.Points) != 1 || prog.Points[0].DistanceM != 30 {
		t.Fatalf("carry progress: %+v", prog)
	}

	// Strength, records and the weekly review read reps sets only: the bench is there, the hold isn't.
	recs := string(e.must(t, c, "GET", "/records", "", http.StatusOK))
	if !strings.Contains(recs, bench) || strings.Contains(recs, plank) || strings.Contains(recs, carry) {
		t.Fatalf("records: %s", recs)
	}
	e.must(t, c, "GET", "/progress/strength", "", http.StatusOK)
	if rv := string(e.must(t, c, "GET", "/review/weekly", "", http.StatusOK)); strings.Contains(rv, "Plank") {
		t.Fatalf("review mentions the plank: %s", rv)
	}

	// Next time: last time's numbers are the targets.
	p = e.next(t, c)
	if pl := exByID(t, p.Exercises, plank); pl.Plan.Sets[1].DurationS != 60 || pl.Plan.Sets[2].DurationS != 50 {
		t.Fatalf("plank next plan: %+v", pl.Plan)
	}

	// The account export carries the measures.
	var export map[string]any
	if err := json.Unmarshal(e.must(t, c, "GET", "/me/export", "", http.StatusOK), &export); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(export); !strings.Contains(string(b), `"duration_s":45`) {
		t.Fatalf("export lacks duration_s")
	}
}

// A user's own exercise can be timed (a hold the library lacks), and the library search finds the
// new holds and carries by their gym names.
func TestOwnTimedExerciseAndSearch(t *testing.T) {
	e := setup(t)
	c := e.user(t, "own-timed")
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"L-Sit Hold","measure":"time"}`, http.StatusCreated))
	if own.Measure != "time" || own.HasEngine {
		t.Fatalf("own timed exercise: %+v", own)
	}
	if s, _ := e.do(t, c, "POST", "/exercises", `{"name":"Sled Lap","measure":"laps"}`); s != http.StatusBadRequest {
		t.Fatalf("unknown measure: %d", s)
	}
	for q, id := range map[string]string{"plank": plank, "farmer walk": carry, "farmers carry": carry, "dead hang": "Dead_Hang", "wall sit": "Wall_Sit", "side plank": "Side_Plank"} {
		page := decode[library.Page](t, e.must(t, c, "GET", "/exercises?q="+strings.ReplaceAll(q, " ", "+"), "", http.StatusOK))
		if len(page.Items) == 0 || page.Items[0].ID != id {
			t.Errorf("search %q: first result %v, want %s", q, page.Items, id)
		}
	}
}
