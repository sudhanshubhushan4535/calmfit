package workout_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	library "github.com/sudhanshubhushan4535/calmfit/internal/exercise"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

// Exercise swaps and editable history (D60).

const (
	backExt  = "Back_Extension"     // bodyweight, no engine config
	legExt   = "Leg_Press"          // machine, engine, not on legs day
	hipThr   = "Barbell_Hip_Thrust" // legs
	legCurl  = "Seated_Leg_Curl"    // legs
	pushUp   = "Push-Up"            // bodyweight, not in legs
	legsSlot = 0                    // squat's position on legs day
)

// toLegs finishes push and pull, so the next workout is legs (squat first).
func (e *env) toLegs(t *testing.T, c *http.Client) workout.Workout {
	t.Helper()
	e.finishDay(t, c)
	e.finishDay(t, c)
	_, w := e.start(t, c)
	if w.Day != "legs" || w.Exercises[legsSlot].ID != squat {
		t.Fatalf("expected legs with squat first: %s %s", w.Day, ids(w))
	}
	return w
}

func (e *env) swap(t *testing.T, c *http.Client, wid, from, to string) (int, []byte) {
	t.Helper()
	return e.do(t, c, "POST", "/workouts/"+wid+"/exercises/"+from+"/swap", fmt.Sprintf(`{"exercise_id":%q}`, to))
}

func (e *env) mustSwap(t *testing.T, c *http.Client, wid, from, to string) workout.Workout {
	t.Helper()
	status, b := e.swap(t, c, wid, from, to)
	if status != http.StatusOK {
		t.Fatalf("swap %s → %s: %d %s", from, to, status, b)
	}
	return decode[workout.Workout](t, b)
}

func (e *env) history(t *testing.T, c *http.Client, ex string) workout.ExerciseHistory {
	t.Helper()
	return decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+ex+"/history", "", http.StatusOK))
}

func (e *env) templateSnapshot(t *testing.T) string {
	t.Helper()
	var s string
	if err := e.db.QueryRow(t.Context(), `SELECT string_agg(template_id || day || position || exercise_id, ',' ORDER BY template_id, day, position) FROM template_exercises`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSwapDuringWorkout(t *testing.T) {
	e := setup(t)
	c := e.user(t, "swap")
	tmpl := e.templateSnapshot(t)
	w := e.toLegs(t, c)

	// Squat is busy: do back extensions instead. Same place in the workout, no routine change.
	w = e.mustSwap(t, c, w.ID, squat, backExt)
	ex := w.Exercises[legsSlot]
	if ex.ID != backExt || ex.PlannedID == nil || *ex.PlannedID != squat || ex.PlannedName == "" || ex.Added {
		t.Fatalf("swapped row: %+v", ex)
	}
	// No engine config: the routine editor's default straight sets, no usual-weight question.
	if ex.Mode != "custom" || ex.PlannedSets != 3 || ex.NeedsUsualWeight || ex.Plan == nil {
		t.Fatalf("swapped prescription: %+v", ex)
	}
	if len(w.Exercises) != 5 {
		t.Fatalf("exercise count changed: %s", ids(w))
	}

	// Errors: an exercise already in the workout, an unknown one, someone else's own exercise.
	if status, _ := e.swap(t, c, w.ID, backExt, hipThr); status != http.StatusConflict {
		t.Fatalf("swap to an exercise already in the workout: %d", status)
	}
	if status, _ := e.swap(t, c, w.ID, backExt, "No_Such_Exercise"); status != http.StatusNotFound {
		t.Fatalf("swap to unknown: %d", status)
	}
	other := e.user(t, "swap-other")
	theirs := decode[library.Item](t, e.must(t, other, "POST", "/exercises", `{"name":"Secret Move"}`, http.StatusCreated))
	if status, _ := e.swap(t, c, w.ID, backExt, theirs.ID); status != http.StatusNotFound {
		t.Fatalf("swap to another user's exercise: %d", status)
	}
	if status, _ := e.swap(t, other, w.ID, backExt, legExt); status != http.StatusNotFound {
		t.Fatalf("another user swapping in my workout: %d", status)
	}

	// Log three bodyweight sets on the actual exercise; a logged exercise can't be swapped any more.
	for n := 1; n <= 3; n++ {
		e.mustLogSet(t, c, w.ID, backExt, n, 0, 15)
	}
	if status, b := e.swap(t, c, w.ID, backExt, legExt); status != http.StatusConflict || errCode(t, b) != "sets_already_logged" {
		t.Fatalf("swap after logging: %d %s", status, b)
	}
	sum := e.mustComplete(t, c, w.ID)
	if summaryFor(t, sum, backExt).Skipped {
		t.Fatal("swapped exercise reported as skipped")
	}

	// It counts for the routine: legs is done and push is next. The template is unchanged.
	if n := e.count(t, `SELECT last_completed_index FROM user_programs WHERE user_id = (SELECT user_id FROM workouts WHERE id = $1)`, w.ID); n != 2 {
		t.Fatalf("legs not completed in rotation: last_completed_index %d", n)
	}
	if e.templateSnapshot(t) != tmpl {
		t.Fatal("swap changed the routine template")
	}
	// Squat was not performed: no squat history; back extension has the three sets.
	if h := e.history(t, c, squat); len(h.Sessions) != 0 {
		t.Fatalf("squat history after a swap: %+v", h.Sessions)
	}
	if h := e.history(t, c, backExt); len(h.Sessions) != 1 || len(h.Sessions[0].Sets) != 3 {
		t.Fatalf("back extension history: %+v", h.Sessions)
	}
	// The next legs day plans squat again, as the routine says.
	e.finishDay(t, c)
	e.finishDay(t, c)
	if p := e.next(t, c); p.Day != "legs" || p.Exercises[legsSlot].ID != squat {
		t.Fatalf("next legs day: %s %+v", p.Day, previewIDs(p))
	}
}

func TestSwapKeepsPrescriptionAndEngine(t *testing.T) {
	e := setup(t)
	c := e.user(t, "swap-rx")
	w := e.toLegs(t, c)

	// Auto slot → an engine exercise stays auto; first time asks the usual weight as usual.
	w = e.mustSwap(t, c, w.ID, squat, legExt)
	ex := w.Exercises[legsSlot]
	if ex.Mode != "auto" || !ex.NeedsUsualWeight || *ex.PlannedID != squat {
		t.Fatalf("auto swap: %+v", ex)
	}
	ex = e.mustColdStart(t, c, w.ID, legExt, `{"usual_kg":30}`)
	if ex.Plan == nil {
		t.Fatal("no plan after the usual-weight answer")
	}
	// Swapping again before logging keeps squat as the planned exercise; swapping back clears it.
	w = e.mustSwap(t, c, w.ID, legExt, backExt)
	if ex := w.Exercises[legsSlot]; *ex.PlannedID != squat {
		t.Fatalf("second swap planned: %+v", ex.PlannedID)
	}
	w = e.mustSwap(t, c, w.ID, backExt, squat)
	if ex := w.Exercises[legsSlot]; ex.ID != squat || ex.PlannedID != nil || ex.Mode != "auto" {
		t.Fatalf("swap back: %+v", ex)
	}

	// A new exercise created during the swap (the picker's "Create …") works the same way.
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"Hyperextension"}`, http.StatusCreated))
	w = e.mustSwap(t, c, w.ID, squat, own.ID)
	ex = w.Exercises[legsSlot]
	if ex.ID != own.ID || ex.Mode != "manual" || ex.PlannedSets != 3 || ex.Plan == nil || *ex.PlannedID != squat {
		t.Fatalf("own exercise swap: %+v", ex)
	}
	e.mustLogSet(t, c, w.ID, own.ID, 1, 0, 12)

	// Custom routine slot: the swap keeps its sets × reps and rest; the routine itself is unchanged.
	body := fmt.Sprintf(`{"name":"Gym B","days":[{"name":"Lower","exercises":[{"exercise_id":%q,"sets":4,"reps_low":6,"reps_high":8,"rest_s":120}]}]}`, squat)
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", body, http.StatusCreated))
	e.mustComplete(t, c, w.ID)
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
	_, w = e.start(t, c)
	w = e.mustSwap(t, c, w.ID, squat, legExt)
	ex = w.Exercises[0]
	if ex.Mode != "custom" || ex.Prescription == nil || ex.Prescription.Sets != 4 || ex.Prescription.RepsLow != 6 || ex.RestS != 120 {
		t.Fatalf("custom slot swap: %+v", ex)
	}
	after := decode[routine.Routine](t, e.must(t, c, "GET", "/routines/"+rt.ID, "", http.StatusOK))
	if got := after.Days[0].Exercises[0].ExerciseID; got != squat {
		t.Fatalf("routine slot changed to %s", got)
	}
}

// edit PUTs an edited workout.
func (e *env) edit(t *testing.T, c *http.Client, wid string, exs []workout.EditExercise) (int, []byte) {
	t.Helper()
	b, _ := json.Marshal(workout.EditRequest{Exercises: exs})
	return e.do(t, c, "PUT", "/workouts/"+wid, string(b))
}

func (e *env) mustEdit(t *testing.T, c *http.Client, wid string, exs []workout.EditExercise) workout.Workout {
	t.Helper()
	status, b := e.edit(t, c, wid, exs)
	if status != http.StatusOK {
		t.Fatalf("edit: %d %s", status, b)
	}
	return decode[workout.Workout](t, b)
}

// asEdit turns a loaded workout into an edit that changes nothing.
func asEdit(w workout.Workout) []workout.EditExercise {
	var out []workout.EditExercise
	for _, ex := range w.Exercises {
		ee := workout.EditExercise{ExerciseID: ex.ID, From: ex.ID, Sets: []workout.EditSet{}}
		for _, s := range ex.Sets {
			ee.Sets = append(ee.Sets, workout.EditSet{WeightG: s.WeightG, Reps: s.Reps})
		}
		out = append(out, ee)
	}
	return out
}

func TestEditFinishedWorkout(t *testing.T) {
	e := setup(t)
	c := e.user(t, "edit")
	tmpl := e.templateSnapshot(t)
	w := e.toLegs(t, c)
	sq := e.mustColdStart(t, c, w.ID, squat, `{"usual_kg":60}`)
	for n := 1; n <= 3; n++ {
		e.mustLogSet(t, c, w.ID, squat, n, sq.Plan.Sets[n-1].WeightG, sq.Plan.Sets[n-1].Reps)
	}
	hip := e.mustColdStart(t, c, w.ID, hipThr, `{"usual_kg":40}`)
	e.mustLogSet(t, c, w.ID, hipThr, 1, hip.Plan.Sets[0].WeightG, hip.Plan.Sets[0].Reps)
	e.mustComplete(t, c, w.ID)
	before := decode[workout.Workout](t, e.must(t, c, "GET", "/workouts/"+w.ID, "", http.StatusOK))
	if before.Status != "completed" || exercise(t, before, squat).PlannedID != nil || exercise(t, before, squat).Added {
		t.Fatalf("loaded workout: %+v", before)
	}
	workouts := e.count(t, `SELECT count(*) FROM workouts WHERE user_id = (SELECT user_id FROM workouts WHERE id = $1)`, w.ID)
	var stamp time.Time
	if err := e.db.QueryRow(t.Context(), `SELECT logged_at FROM workout_sets WHERE workout_id = $1 AND exercise_id = $2 AND set_number = 1`, w.ID, squat).Scan(&stamp); err != nil {
		t.Fatal(err)
	}

	// An unchanged edit is a no-op (and repeating it never duplicates anything).
	for range 2 {
		e.mustEdit(t, c, w.ID, asEdit(before))
	}
	if n := e.count(t, `SELECT count(*) FROM workout_sets WHERE workout_id = $1`, w.ID); n != 4 {
		t.Fatalf("sets after no-op edits: %d", n)
	}

	// Squat was really back extensions (sets kept, corrected), hip thrust set 1 had the wrong weight,
	// leg curl was never done and is removed, and push-ups were done on top.
	edit := asEdit(before)
	var exs []workout.EditExercise
	for _, ee := range edit {
		switch ee.ExerciseID {
		case squat:
			ee.ExerciseID = backExt
			ee.Sets = []workout.EditSet{{0, 15}, {0, 15}, {0, 12}}
		case hipThr:
			ee.Sets[0].WeightG += 5000
		case legCurl:
			continue
		}
		exs = append(exs, ee)
	}
	exs = append(exs, workout.EditExercise{ExerciseID: pushUp, Sets: []workout.EditSet{{0, 20}, {0, 18}}})
	after := e.mustEdit(t, c, w.ID, exs)

	be := exercise(t, after, backExt)
	if be.PlannedID == nil || *be.PlannedID != squat || be.Added || len(be.Sets) != 3 || be.Sets[2].Reps != 12 {
		t.Fatalf("replaced row: %+v", be)
	}
	pu := exercise(t, after, pushUp)
	if !pu.Added || pu.PlannedID != nil || len(pu.Sets) != 2 || pu.PlannedSets != 2 {
		t.Fatalf("added row: %+v", pu)
	}
	if h := exercise(t, after, hipThr); h.Sets[0].WeightG != hip.Plan.Sets[0].WeightG+5000 || h.Plan == nil || h.Mode != "auto" {
		t.Fatalf("edited row kept its plan? %+v", h)
	}
	for _, ex := range after.Exercises {
		if ex.ID == legCurl || ex.ID == squat {
			t.Fatalf("%s still in the workout", ex.ID)
		}
	}
	// Same workout, same dates, same routine; nothing new created; template untouched.
	if !after.StartedAt.Equal(before.StartedAt) || !after.CompletedAt.Equal(*before.CompletedAt) || after.Day != "legs" {
		t.Fatalf("workout identity changed: %+v", after)
	}
	if n := e.count(t, `SELECT count(*) FROM workouts WHERE user_id = (SELECT user_id FROM workouts WHERE id = $1)`, w.ID); n != workouts {
		t.Fatalf("workouts %d → %d", workouts, n)
	}
	if e.templateSnapshot(t) != tmpl {
		t.Fatal("edit changed the routine template")
	}
	// Carried sets keep logged_at; added ones get the workout's completion time.
	var carried, added time.Time
	if err := e.db.QueryRow(t.Context(), `SELECT logged_at FROM workout_sets WHERE workout_id = $1 AND exercise_id = $2 AND set_number = 1`, w.ID, backExt).Scan(&carried); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(t.Context(), `SELECT logged_at FROM workout_sets WHERE workout_id = $1 AND exercise_id = $2 AND set_number = 1`, w.ID, pushUp).Scan(&added); err != nil {
		t.Fatal(err)
	}
	if !carried.Equal(stamp) || !added.Equal(*before.CompletedAt) {
		t.Fatalf("logged_at: carried %v (want %v), added %v (want %v)", carried, stamp, added, before.CompletedAt)
	}

	// History, records and progress follow the edit at once.
	if h := e.history(t, c, squat); len(h.Sessions) != 0 {
		t.Fatalf("squat history after correction: %+v", h.Sessions)
	}
	if h := e.history(t, c, pushUp); len(h.Sessions) != 1 || h.Sessions[0].Date != before.CompletedAt.In(time.FixedZone("IST", 19800)).Format(time.DateOnly) {
		t.Fatalf("push-up history: %+v", h.Sessions)
	}
	if h := e.history(t, c, hipThr); h.Records.Heaviest.WeightG != hip.Plan.Sets[0].WeightG+5000 {
		t.Fatalf("hip thrust record: %+v", h.Records.Heaviest)
	}
	recent := decode[struct{ Workouts []workout.RecentWorkout }](t, e.must(t, c, "GET", "/workouts/recent?limit=1", "", http.StatusOK))
	if r := recent.Workouts[0]; r.ID != w.ID || r.Sets != 6 || r.Exercises[0].PlannedName == "" {
		t.Fatalf("recent after edit: %+v", r)
	}
	// Older pages are reachable.
	older := decode[struct{ Workouts []workout.RecentWorkout }](t, e.must(t, c, "GET", "/workouts/recent?limit=1&offset=1", "", http.StatusOK))
	if len(older.Workouts) != 1 || older.Workouts[0].ID == w.ID {
		t.Fatalf("offset page: %+v", older.Workouts)
	}

	// Correcting back to squat clears the swap mark.
	exs[0].From, exs[0].ExerciseID = backExt, squat
	exs[0].Sets = []workout.EditSet{{60000, 5}}
	exs[len(exs)-1].From = pushUp
	if ex := exercise(t, e.mustEdit(t, c, w.ID, exs), squat); ex.PlannedID != nil || ex.Added {
		t.Fatalf("back to squat: %+v", ex)
	}
}

func TestEditValidation(t *testing.T) {
	e := setup(t)
	c := e.user(t, "edit-bad")
	w := e.finishDay(t, c)
	done := decode[workout.Workout](t, e.must(t, c, "GET", "/workouts/"+w.ID, "", http.StatusOK))
	first := done.Exercises[0].ID
	set := []workout.EditSet{{20000, 10}}

	cases := []struct {
		name string
		exs  []workout.EditExercise
		want int
	}{
		{"duplicate exercise", []workout.EditExercise{{ExerciseID: first, From: first, Sets: set}, {ExerciseID: first, Sets: set}}, http.StatusBadRequest},
		{"from not in workout", []workout.EditExercise{{ExerciseID: first, From: squat, Sets: set}}, http.StatusBadRequest},
		{"unknown exercise", []workout.EditExercise{{ExerciseID: "Nope", Sets: set}}, http.StatusNotFound},
		{"no sets left", []workout.EditExercise{{ExerciseID: first, From: first, Sets: []workout.EditSet{}}}, http.StatusConflict},
		{"added without sets", []workout.EditExercise{{ExerciseID: first, From: first, Sets: set}, {ExerciseID: pushUp}}, http.StatusBadRequest},
		{"auto row at 0 kg", []workout.EditExercise{{ExerciseID: first, From: first, Sets: []workout.EditSet{{0, 10}}}}, http.StatusBadRequest},
		{"too many sets on an auto row", []workout.EditExercise{{ExerciseID: first, From: first, Sets: []workout.EditSet{{20000, 10}, {20000, 10}, {20000, 10}, {20000, 10}}}}, http.StatusBadRequest},
		{"bad reps", []workout.EditExercise{{ExerciseID: first, From: first, Sets: []workout.EditSet{{20000, 0}}}}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		if status, b := e.edit(t, c, w.ID, tc.exs); status != tc.want {
			t.Errorf("%s: %d %s (want %d)", tc.name, status, b, tc.want)
		}
	}
	// Nothing was changed by the rejected edits.
	if n := e.count(t, `SELECT count(*) FROM workout_sets WHERE workout_id = $1`, w.ID); n != 1 {
		t.Fatalf("sets after rejected edits: %d", n)
	}
	// An open workout is edited live, not here; someone else's is invisible.
	_, open := e.start(t, c)
	if status, _ := e.edit(t, c, open.ID, []workout.EditExercise{{ExerciseID: first, Sets: set}}); status != http.StatusConflict {
		t.Fatalf("edit open workout: %d", status)
	}
	other := e.user(t, "edit-other")
	if status, _ := e.edit(t, other, w.ID, asEdit(done)); status != http.StatusNotFound {
		t.Fatalf("edit another user's workout: %d", status)
	}
	if status, _ := e.do(t, other, "GET", "/workouts/"+w.ID, ""); status != http.StatusNotFound {
		t.Fatalf("get another user's workout: %d", status)
	}
}

func TestDeleteFinishedWorkout(t *testing.T) {
	e := setup(t)
	c := e.user(t, "delete")
	keep := e.finishDay(t, c)
	dup := e.finishDay(t, c)
	idx := e.count(t, `SELECT last_completed_index FROM user_programs WHERE user_id = (SELECT user_id FROM workouts WHERE id = $1)`, keep.ID)

	other := e.user(t, "delete-other")
	if status, _ := e.do(t, other, "DELETE", "/workouts/"+dup.ID, ""); status != http.StatusNotFound {
		t.Fatalf("delete another user's workout: %d", status)
	}
	e.must(t, c, "DELETE", "/workouts/"+dup.ID, "", http.StatusNoContent)
	e.must(t, c, "GET", "/workouts/"+dup.ID, "", http.StatusNotFound)
	if n := e.count(t, `SELECT count(*) FROM workout_sets WHERE workout_id = $1`, dup.ID); n != 0 {
		t.Fatalf("sets left behind: %d", n)
	}
	e.must(t, c, "GET", "/workouts/"+keep.ID, "", http.StatusOK)
	if n := e.count(t, `SELECT last_completed_index FROM user_programs WHERE user_id = (SELECT user_id FROM workouts WHERE id = $1)`, keep.ID); n != idx {
		t.Fatalf("rotation moved on delete: %d → %d", idx, n)
	}
	// An open workout can't be deleted here.
	_, open := e.start(t, c)
	if status, _ := e.do(t, c, "DELETE", "/workouts/"+open.ID, ""); status != http.StatusConflict {
		t.Fatalf("delete open workout: %d", status)
	}
}
