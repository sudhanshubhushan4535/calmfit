package workout_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	library "github.com/sudhanshubhushan4535/calmfit/internal/exercise"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/testutil"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

const dbBench = "Dumbbell_Bench_Press" // library, dumbbell, engine-capable

func (e *env) must(t *testing.T, c *http.Client, method, path, body string, want int) []byte {
	t.Helper()
	status, b := e.do(t, c, method, path, body)
	if status != want {
		t.Fatalf("%s %s: %d %s (want %d)", method, path, status, b, want)
	}
	return b
}

// finish logs every planned set at its target (prefix done) and completes the workout.
func (e *env) finish(t *testing.T, c *http.Client, w workout.Workout) workout.Summary {
	t.Helper()
	for _, ex := range w.Exercises {
		if ex.NeedsUsualWeight {
			ex = e.mustColdStart(t, c, w.ID, ex.ID, `{"dont_know":true}`)
		}
		for n := 1; n <= ex.PlannedSets; n++ {
			tg := ex.Plan.Sets[n-1]
			e.mustLogSet(t, c, w.ID, ex.ID, n, tg.WeightG, tg.Reps)
		}
	}
	return decode[workout.Summary](t, e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK))
}

func TestNewUserChoosesStartingWorkout(t *testing.T) {
	e := setup(t)
	c := e.user(t, "starter") // onboarded with the default: push first
	if d := e.next(t, c).Day; d != "push" {
		t.Fatalf("default start: %s, want push", d)
	}

	c2 := testutil.Login(t, e.url, e.fv, e.prefix+"starter-legs")
	e.must(t, c2, "POST", "/onboarding", `{"days_per_week":3,"start_day":"legs"}`, http.StatusOK)
	if d := e.next(t, c2).Day; d != "legs" {
		t.Fatalf("start_day legs: next is %s", d)
	}
	// Re-onboarding (Account → gym days) never moves an existing user's position.
	e.must(t, c2, "POST", "/onboarding", `{"days_per_week":4,"start_day":"push"}`, http.StatusOK)
	if d := e.next(t, c2).Day; d != "legs" {
		t.Fatalf("re-onboarding moved the position to %s", d)
	}
	if s, _ := e.do(t, c2, "POST", "/onboarding", `{"days_per_week":3,"start_day":"arms"}`); s != http.StatusBadRequest {
		t.Fatalf("unknown start_day: %d", s)
	}
}

func TestCustomRoutineRotationSwitchingAndSharedHistory(t *testing.T) {
	e := setup(t)
	c := e.user(t, "custom")

	// Built-in routine: do the push day, so its next day is pull.
	_, w := e.start(t, c)
	e.finish(t, c, w)
	if d := e.next(t, c).Day; d != "pull" {
		t.Fatalf("built-in after push: %s", d)
	}

	// A user's own exercise, then a 2-day custom routine using the library and it.
	own := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"  Landmine   Row "}`, http.StatusCreated))
	if own.Name != "Landmine Row" || !own.Own || own.HasEngine {
		t.Fatalf("own exercise: %+v", own)
	}
	body := fmt.Sprintf(`{"name":"Upper Lower","days":[
		{"name":"Upper A","exercises":[
			{"exercise_id":%q},
			{"exercise_id":%q,"sets":4,"reps_low":8,"reps_high":12,"rest_s":90}]},
		{"name":"Lower A","exercises":[
			{"exercise_id":%q},
			{"exercise_id":%q,"sets":3,"reps_low":10,"reps_high":15}]}]}`, inclinePress, dbBench, squat, own.ID)
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", body, http.StatusCreated))
	if rt.Active || len(rt.Days) != 2 || rt.NextDayIndex != 0 || *rt.Days[1].Exercises[1].RestS != library.DefaultRestS {
		t.Fatalf("created: %+v", rt)
	}
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	p := e.next(t, c)
	if p.RoutineID == nil || *p.RoutineID != rt.ID || p.Day != "Upper A" || p.RoutineName != "Upper Lower" || p.DayCount != 2 {
		t.Fatalf("custom next: %+v", p)
	}
	// Shared history: incline press was done in the built-in routine, so the engine has a plan here
	// (no usual-weight question), identical to what the built-in routine would prescribe.
	inc := p.Exercises[0]
	if inc.Mode != "auto" || inc.NeedsUsualWeight || inc.Plan == nil || inc.PlannedSets != 3 {
		t.Fatalf("incline in custom routine: %+v", inc)
	}
	bench := p.Exercises[1]
	if bench.Mode != "custom" || !bench.NeedsUsualWeight || bench.PlannedSets != 4 || bench.RestS != 90 {
		t.Fatalf("bench slot: %+v", bench)
	}

	_, w = e.start(t, c)
	if w.RoutineID == nil || w.RoutineName != "Upper Lower" || w.Day != "Upper A" {
		t.Fatalf("started: %+v", w)
	}
	ex := e.mustColdStart(t, c, w.ID, dbBench, `{"usual_kg":20}`)
	if len(ex.Plan.Sets) != 4 || ex.Plan.Sets[3].WeightG != 20000 || ex.Plan.Sets[0].Reps != 8 {
		t.Fatalf("custom cold start: %+v", ex.Plan)
	}
	// A 4th set is allowed in a 4-set slot, a 5th is not.
	if s, b := e.logSet(t, c, w.ID, dbBench, 5, 20000, 8); s != http.StatusBadRequest {
		t.Fatalf("set 5 of 4: %d %s", s, b)
	}
	// Log bench at the top of the range on every set: next time it goes up one step (R18).
	for n := 1; n <= 4; n++ {
		e.mustLogSet(t, c, w.ID, dbBench, n, 20000, 12)
	}
	for n := 1; n <= 3; n++ {
		tg := inc.Plan.Sets[n-1]
		e.mustLogSet(t, c, w.ID, inclinePress, n, tg.WeightG, tg.Reps)
	}
	sum := decode[workout.Summary](t, e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK))
	for _, se := range sum.Exercises {
		if se.ID == dbBench && (se.Next == nil || se.Next.Sets[0].WeightG != 22500 || se.Next.Sets[0].Reps != 8) {
			t.Fatalf("bench next: %+v", se.Next)
		}
	}

	// Rotation: the custom routine moves on; the built-in one is untouched.
	if d := e.next(t, c).Day; d != "Lower A" {
		t.Fatalf("custom after Upper A: %s", d)
	}
	e.must(t, c, "POST", "/routines/ppl/activate", "", http.StatusOK)
	if p := e.next(t, c); p.Day != "pull" || p.RoutineID != nil {
		t.Fatalf("back on built-in: %+v", p)
	}
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
	p = e.next(t, c)
	if p.Day != "Lower A" {
		t.Fatalf("custom resumed at %s, want Lower A", p.Day)
	}
	// Own exercise: manual mode, no recommendation, still loggable at any weight including 0.
	ownEx := p.Exercises[1]
	if ownEx.Mode != "manual" || ownEx.NeedsUsualWeight || ownEx.Plan == nil || ownEx.Plan.Sets[0].WeightG != 0 {
		t.Fatalf("own exercise slot: %+v", ownEx)
	}
	_, w = e.start(t, c)
	e.mustLogSet(t, c, w.ID, own.ID, 1, 0, 10)
	e.mustLogSet(t, c, w.ID, own.ID, 2, 15000, 10)
	// The engine slot (squat) still refuses 0 kg.
	if s, _ := e.logSet(t, c, w.ID, squat, 1, 0, 10); s != http.StatusBadRequest && s != http.StatusConflict {
		t.Fatalf("0 kg on an engine slot: %d", s)
	}
	e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK)
	if d := e.next(t, c).Day; d != "Upper A" {
		t.Fatalf("custom wraps to %s", d)
	}

	// Editing: drop a day and reorder; history keeps the old workouts' context, position is clamped.
	edit := fmt.Sprintf(`{"name":"Upper only","days":[{"name":"Upper B","exercises":[
		{"exercise_id":%q,"sets":3,"reps_low":6,"reps_high":10},{"exercise_id":%q}]}]}`, dbBench, inclinePress)
	rt = decode[routine.Routine](t, e.must(t, c, "PUT", "/routines/"+rt.ID, edit, http.StatusOK))
	if rt.Name != "Upper only" || len(rt.Days) != 1 || rt.Days[0].Exercises[0].ExerciseID != dbBench || rt.NextDayIndex != 0 {
		t.Fatalf("edited: %+v", rt)
	}
	var n int
	if err := e.db.QueryRow(t.Context(), `SELECT count(*) FROM workouts WHERE routine_id = $1::uuid AND routine_name = 'Upper Lower'`, rt.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("logged workouts after edit: %d %v", n, err)
	}
	// A different prescription only borrows the start weight: the last session's set 1 (20 kg).
	p = e.next(t, c)
	if b := p.Exercises[0]; b.Plan == nil || b.Plan.Sets[0].WeightG != 20000 || b.Plan.Sets[0].Reps != 6 {
		t.Fatalf("new prescription: %+v", b.Plan)
	}

	// Another user can't see, use or change any of it.
	o := e.user(t, "other")
	e.must(t, o, "GET", "/routines/"+rt.ID, "", http.StatusNotFound)
	e.must(t, o, "GET", "/exercises/"+own.ID, "", http.StatusNotFound)
	e.must(t, o, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusNotFound)
	steal := fmt.Sprintf(`{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":%q,"sets":3,"reps_low":8,"reps_high":12}]}]}`, own.ID)
	e.must(t, o, "POST", "/routines", steal, http.StatusBadRequest)

	// Deleting the active routine falls back to the built-in one at its own position.
	e.must(t, c, "DELETE", "/routines/"+rt.ID, "", http.StatusNoContent)
	if p := e.next(t, c); p.RoutineID != nil || p.Day != "pull" {
		t.Fatalf("after delete: %+v", p)
	}
	e.must(t, c, "PUT", "/routines/ppl", edit, http.StatusConflict)
}

func TestRoutineValidation(t *testing.T) {
	e := setup(t)
	c := e.user(t, "valid")
	bad := map[string]string{
		"no days":         `{"name":"x","days":[]}`,
		"empty day":       `{"name":"x","days":[{"name":"d","exercises":[]}]}`,
		"no name":         `{"name":" ","days":[{"name":"d","exercises":[{"exercise_id":"Barbell_Squat"}]}]}`,
		"auto bodyweight": `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Push-Up"}]}]}`,
		"duplicate":       `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Barbell_Squat"},{"exercise_id":"Barbell_Squat"}]}]}`,
		"low > high":      `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Push-Up","sets":3,"reps_low":12,"reps_high":8}]}]}`,
		"half rx":         `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Push-Up","sets":3}]}]}`,
		"unknown":         `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Nope"}]}]}`,
		"long rest":       `{"name":"x","days":[{"name":"d","exercises":[{"exercise_id":"Barbell_Squat","rest_s":601}]}]}`,
	}
	for name, b := range bad {
		if s, body := e.do(t, c, "POST", "/routines", b); s != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, s, body)
		}
	}
	// Many days are fine: no fixed product limit.
	days := ""
	for i := range 12 {
		if i > 0 {
			days += ","
		}
		days += fmt.Sprintf(`{"name":"Day %d","exercises":[{"exercise_id":"Push-Up","sets":3,"reps_low":10,"reps_high":20}]}`, i+1)
	}
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", `{"name":"Twelve","days":[`+days+`]}`, http.StatusCreated))
	if len(rt.Days) != 12 {
		t.Fatalf("12 days: %d", len(rt.Days))
	}
	list := decode[struct{ Routines []routine.Routine }](t, e.must(t, c, "GET", "/routines", "", http.StatusOK))
	if len(list.Routines) != 2 || !list.Routines[0].Builtin || !list.Routines[0].Active || len(list.Routines[0].Days[0].Exercises) == 0 {
		t.Fatalf("list: %+v", list.Routines)
	}
}

func TestExerciseLibrarySearchAndPaging(t *testing.T) {
	e := setup(t)
	c := e.user(t, "lib")
	page := func(q string) library.Page {
		return decode[library.Page](t, e.must(t, c, "GET", "/exercises"+q, "", http.StatusOK))
	}
	seen := map[string]bool{}
	off := 0
	for {
		p := page(fmt.Sprintf("?offset=%d", off))
		for _, it := range p.Items {
			if seen[it.ID] {
				t.Fatalf("duplicate across pages: %s", it.ID)
			}
			seen[it.ID] = true
		}
		if p.NextOffset == nil {
			break
		}
		if len(p.Items) != library.PageSize {
			t.Fatalf("page of %d", len(p.Items))
		}
		off = *p.NextOffset
	}
	if len(seen) < 100 || len(seen) > 150 {
		t.Fatalf("library has %d exercises, want 100–150", len(seen))
	}
	if p := page("?q=bench%20press"); len(p.Items) < 3 {
		t.Fatalf("search bench press: %+v", p.Items)
	}
	// Gym names differ from catalog names in hyphens, spaces, plurals, word order and words (D73).
	has := func(q, id string) {
		t.Helper()
		for _, it := range page("?q=" + url.QueryEscape(q)).Items {
			if it.ID == id {
				return
			}
		}
		t.Errorf("search %q does not find %s", q, id)
	}
	has("pull ups", "Pull-Up")
	has("skull crusher", "EZ-Bar_Skullcrusher")
	has("tricep pushdown", "Triceps_Pushdown")
	has("seated row", "Seated_Cable_Rows")
	has("shrugs", "Barbell_Shrug")
	has("hyperextension", "Back_Extension")
	has("RDL", "Romanian_Deadlift")
	has("military press", "Barbell_Overhead_Press")
	// The pilot's list (D74): every common name reaches its exercise on the first page of results.
	for q, id := range map[string]string{
		"Bench Press": "Barbell_Bench_Press", "Incline Bench Press": "Incline_Barbell_Bench_Press",
		"Dumbbell Bench Press": "Dumbbell_Bench_Press", "Incline Dumbbell Press": "Incline_Dumbbell_Press",
		"Machine Chest Press": "Machine_Chest_Press", "Machine Chest Fly": "Butterfly", "Cable Fly": "Cable_Crossover",
		"Dumbbell Flyes": "Dumbbell_Flyes", "Push-ups": "Push-Up", "Pull-ups": "Pull-Up", "Chin-ups": "Chin-Up",
		"Lat Pulldown": "Close-Grip_Front_Lat_Pulldown", "Seated Cable Row": "Seated_Cable_Rows",
		"Barbell Row": "Bent_Over_Barbell_Row", "Dumbbell Row": "One-Arm_Dumbbell_Row",
		"Chest Supported Row": "Chest-Supported_Dumbbell_Row", "Romanian Deadlift": "Romanian_Deadlift",
		"Overhead Press": "Barbell_Overhead_Press", "OHP": "Barbell_Overhead_Press",
		"Dumbbell Shoulder Press": "Dumbbell_Shoulder_Press", "Arnold Press": "Arnold_Press",
		"Dumbbell Lateral Raise": "Side_Lateral_Raise", "Front Raise": "Front_Dumbbell_Raise",
		"Rear Delt Fly": "Cable_Rear_Delt_Fly", "Face Pulls": "Face_Pull", "Bicep Curl": "Dumbbell_Bicep_Curl",
		"Hammer Curl": "Hammer_Curls", "Preacher Curl": "Two-Arm_Dumbbell_Preacher_Curl", "Cable Curl": "Cable_Curl",
		"Tricep Pushdown": "Triceps_Pushdown", "Skull Crusher": "EZ-Bar_Skullcrusher", "skull": "EZ-Bar_Skullcrusher",
		"Overhead Tricep Extension": "Dumbbell_Overhead_Triceps_Extension", "Dips": "Triceps_Dip",
		"Squat": "Barbell_Squat", "Front Squat": "Front_Squat", "Leg Press": "Leg_Press",
		"Leg Extension": "Leg_Extensions", "Leg Curl": "Seated_Leg_Curl", "Deadlift": "Barbell_Deadlift",
		"Lunges": "Dumbbell_Walking_Lunge", "Calf Raises": "Standing_Calf_Raise", "Hip Thrust": "Barbell_Hip_Thrust",
		"Plank": "Plank", "Side Plank": "Side_Plank", "Hanging Leg Raise": "Hanging_Leg_Raise", "Crunches": "Crunch",
		"Farmer's Carry": "Farmers_Carry", "Dead Hang": "Dead_Hang", "Wall Sit": "Wall_Sit",
		"pull": "Pull-Up", "rdl": "Romanian_Deadlift", "PLANK": "Plank",
	} {
		has(q, id)
	}
	// Best match first: an exact name or alias leads.
	for q, id := range map[string]string{"OHP": "Barbell_Overhead_Press", "Plank": "Plank", "rdl": "Romanian_Deadlift", "Leg Press": "Leg_Press"} {
		if items := page("?q=" + url.QueryEscape(q)).Items; len(items) == 0 || items[0].ID != id {
			t.Errorf("search %q: first result is not %s", q, id)
		}
	}
	has("chest", "Barbell_Bench_Press")       // the muscle group counts as a word
	for _, it := range page("?q=abs").Items { // short words don't match inside names (cABle)
		if strings.Contains(strings.ToLower(it.Name), "cable") {
			t.Fatalf("abs found %s", it.Name)
		}
	}
	for _, it := range page("?group=calves").Items {
		if it.MuscleGroup == nil || *it.MuscleGroup != "calves" {
			t.Fatalf("group filter: %+v", it)
		}
	}
	for _, it := range page("?equipment=bodyweight").Items {
		if it.Equipment != nil || it.HasEngine {
			t.Fatalf("bodyweight filter: %+v", it)
		}
	}
	if p := page("?q=%25"); len(p.Items) != 0 {
		t.Fatalf("a %% search must not match everything: %d", len(p.Items))
	}
	// A user's own exercise shows first for its owner only.
	e.must(t, c, "POST", "/exercises", `{"name":"Zercher Carry Thing"}`, http.StatusCreated)
	if p := page("?q=zercher"); len(p.Items) != 1 || !p.Items[0].Own {
		t.Fatalf("own search: %+v", p.Items)
	}
	o := e.user(t, "lib2")
	var other library.Page
	_ = json.Unmarshal(e.must(t, o, "GET", "/exercises?q=zercher", "", http.StatusOK), &other)
	if len(other.Items) != 0 {
		t.Fatalf("another user sees it: %+v", other.Items)
	}
	e.must(t, c, "POST", "/exercises", `{"name":""}`, http.StatusBadRequest)

	// The same name again (any case) returns the user's own exercise; a library name returns the
	// library one. Nothing new is created, so history isn't split across two ids (D64).
	first := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"Zercher Carry Thing"}`, http.StatusOK))
	again := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"zercher carry thing"}`, http.StatusOK))
	if !first.Existing || !again.Existing || first.ID != again.ID || !again.Own {
		t.Fatalf("same name twice: %+v / %+v", first, again)
	}
	if lib := decode[library.Item](t, e.must(t, c, "POST", "/exercises", `{"name":"barbell squat"}`, http.StatusOK)); lib.ID != "Barbell_Squat" || lib.Own || !lib.Existing {
		t.Fatalf("library name: %+v", lib)
	}
	// Another user's own exercise with the same name is theirs alone: this one gets a new one.
	if mine := decode[library.Item](t, e.must(t, o, "POST", "/exercises", `{"name":"Zercher Carry Thing"}`, http.StatusCreated)); mine.ID == first.ID || mine.Existing {
		t.Fatalf("other user's create: %+v", mine)
	}
}

// A custom slot keeps each set's weight (R18, per set): 17.5×11 · 20×9 · 22.5×6 under 3 × 6–12 gives
// 17.5×12 · 20×10 · 22.5×7, in the preview and in the started workout, not 17.5 kg on every set.
func TestCustomSlotPerSetWeights(t *testing.T) {
	e := setup(t)
	c := e.user(t, "custom-perset")
	const hammer = "Hammer_Curls"
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines",
		fmt.Sprintf(`{"name":"Arms","days":[{"name":"Arms","exercises":[{"exercise_id":%q,"sets":3,"reps_low":6,"reps_high":12}]}]}`, hammer), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	_, w := e.start(t, c)
	if ex := e.mustColdStart(t, c, w.ID, hammer, `{"usual_kg":17.5}`); ex.Mode != "custom" || ex.Plan == nil || ex.Plan.Sets[2].WeightG != 17500 {
		t.Fatalf("first time: %+v", ex)
	}
	e.mustLogSet(t, c, w.ID, hammer, 1, 17500, 11)
	e.mustLogSet(t, c, w.ID, hammer, 2, 20000, 9)
	e.mustLogSet(t, c, w.ID, hammer, 3, 22500, 6)
	sum := e.mustComplete(t, c, w.ID)

	want := [][2]int{{17500, 12}, {20000, 10}, {22500, 7}}
	check := func(where string, p *progression.Plan) {
		t.Helper()
		if p == nil || len(p.Sets) != 3 {
			t.Fatalf("%s: %+v", where, p)
		}
		for i, s := range p.Sets {
			if s.WeightG != want[i][0] || s.Reps != want[i][1] {
				t.Fatalf("%s: set %d is %d g × %d, want %v", where, i+1, s.WeightG, s.Reps, want)
			}
		}
	}
	check("summary next", sum.Exercises[0].Next)
	check("preview", e.next(t, c).Exercises[0].Plan)
	_, w = e.start(t, c)
	check("started workout", w.Exercises[0].Plan)
}
