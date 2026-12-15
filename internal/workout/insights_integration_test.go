package workout_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/records"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

func TestHistoryRecordsSummaryAndWeek(t *testing.T) {
	e := setup(t)
	c := e.user(t, "insights")

	// Session 1, built-in routine (push day): only the incline press is logged.
	_, w := e.start(t, c)
	e.mustColdStart(t, c, w.ID, inclinePress, `{"usual_kg":20}`)
	e.mustLogSet(t, c, w.ID, inclinePress, 1, 20000, 12)
	e.mustLogSet(t, c, w.ID, inclinePress, 2, 22500, 10)
	e.mustLogSet(t, c, w.ID, inclinePress, 3, 25000, 8)
	sum := decode[workout.Summary](t, e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK))
	st := sum.Stats
	if st.SetsDone != 3 || st.SetsPlanned != 15 || st.TotalReps != 30 || st.VolumeG != 665000 || st.CompletionPct != 20 || st.DurationS < 0 {
		t.Fatalf("stats: %+v", st)
	}
	if len(sum.Records) != 0 {
		t.Fatalf("a first session sets no records: %+v", sum.Records)
	}
	if sum.Week == nil || sum.Week.Done != 1 || sum.Week.Target != 3 || sum.Week.Streak != 0 || sum.RoutineName != "Push Pull Legs" {
		t.Fatalf("week/routine in summary: %+v %q", sum.Week, sum.RoutineName)
	}

	// Session 2 in a custom routine with the same exercise (same id, shared history).
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines",
		fmt.Sprintf(`{"name":"Chest focus","days":[{"name":"Chest","exercises":[{"exercise_id":%q}]}]}`, inclinePress), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)
	_, w = e.start(t, c)
	if ex := w.Exercises[0]; ex.NeedsUsualWeight || ex.Plan == nil {
		t.Fatalf("history not shared: %+v", ex)
	}
	e.mustLogSet(t, c, w.ID, inclinePress, 1, 20000, 13)
	e.mustLogSet(t, c, w.ID, inclinePress, 2, 27500, 6)
	sum = decode[workout.Summary](t, e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK))
	if len(sum.Records) != 1 {
		t.Fatalf("records: %+v", sum.Records)
	}
	if r := sum.Records[0]; r.Kind != records.KindBest || r.WeightG != 27500 || r.Reps != 6 || r.PrevBest.WeightG != 25000 || r.ExerciseID != inclinePress {
		t.Fatalf("record: %+v", r)
	}
	// vs last time (D58, D75): 20×12 → 20×13 is better; 27.5×6 pairs with the closest weight, 25×8,
	// and is better (≈31.7 → 33.0); 22.5×10 is "not done", not a drop. Up; the pairs sum +3.4%.
	if v := sum.Exercises[0].VsLast; v == nil || v.Trend != records.TrendUp || v.StrengthPct != 3.4 || v.CurBest.WeightG != 27500 ||
		len(v.Sets) != 3 || v.Sets[1].Change != records.SetNotDone {
		t.Fatalf("vs last: %+v", sum.Exercises[0].VsLast)
	}
	if sum.VsLastDay != nil {
		t.Fatalf("first Chest day has nothing to compare with: %+v", sum.VsLastDay)
	}
	if sum.Stats.SetsPlanned != 3 || sum.Stats.SetsDone != 2 || sum.Stats.CompletionPct != 66 {
		t.Fatalf("partial workout stats: %+v", sum.Stats)
	}

	// Exercise history: both sessions, newest first, with their routine context.
	h := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/"+inclinePress+"/history", "", http.StatusOK))
	if len(h.Sessions) != 2 || h.Sessions[0].RoutineName != "Chest focus" || h.Sessions[1].RoutineName != "Push Pull Legs" {
		t.Fatalf("history sessions: %+v", h.Sessions)
	}
	if got := h.Sessions[1].Sets; len(got) != 3 || got[2] != (records.Set{WeightG: 25000, Reps: 8}) {
		t.Fatalf("real previous sets: %+v", got)
	}
	if h.Records.Best == nil || h.Records.Best.WeightG != 27500 || h.Records.Heaviest.WeightG != 27500 || h.Records.MostReps.Reps != 13 {
		t.Fatalf("history records: %+v", h.Records)
	}
	// An exercise never done has an empty history, not an error; a stranger's exercise is a 404.
	if h := decode[workout.ExerciseHistory](t, e.must(t, c, "GET", "/exercises/Barbell_Squat/history", "", http.StatusOK)); len(h.Sessions) != 0 || h.Records.Best != nil {
		t.Fatalf("empty history: %+v", h)
	}
	e.must(t, c, "GET", "/exercises/Nope/history", "", http.StatusNotFound)

	recent := decode[struct{ Workouts []workout.RecentWorkout }](t, e.must(t, c, "GET", "/workouts/recent", "", http.StatusOK))
	if len(recent.Workouts) != 2 || recent.Workouts[0].Day != "Chest" || recent.Workouts[1].Sets != 3 || len(recent.Workouts[1].Exercises) != 1 {
		t.Fatalf("recent: %+v", recent.Workouts)
	}
	all := decode[struct{ Records []workout.ExerciseRecord }](t, e.must(t, c, "GET", "/records", "", http.StatusOK))
	if len(all.Records) != 1 || all.Records[0].WeightG != 27500 || all.Records[0].Sessions != 2 {
		t.Fatalf("records list: %+v", all.Records)
	}
	wk := decode[workout.WeekTarget](t, e.must(t, c, "GET", "/week", "", http.StatusOK))
	if wk.Done != 2 || wk.Target != 3 || wk.Streak != 0 {
		t.Fatalf("week: %+v", wk)
	}
	// Third workout this week meets the target: the streak counts this week.
	_, w = e.start(t, c)
	e.mustLogSet(t, c, w.ID, inclinePress, 1, 20000, 12)
	sum = decode[workout.Summary](t, e.must(t, c, "POST", "/workouts/"+w.ID+"/complete", "", http.StatusOK))
	if d := sum.VsLastDay; d == nil || d.Down != 1 || d.VolumePct >= 0 {
		t.Fatalf("second Chest day vs the first: %+v", sum.VsLastDay)
	}
	if sum.Week.Done != 3 || sum.Week.Streak != 1 {
		t.Fatalf("target met: %+v", sum.Week)
	}
}

// The day roll-up compares volume over the exercises done in both workouts. An exercise added today
// (not done last time) must not read as "more volume", and the set counts cover the same exercises.
// Also the Hammer Curl report end to end: +1 rep on sets 1–2 at the same weights is "up", not "same".
func TestDayChangeOnlyComparesSharedExercises(t *testing.T) {
	e := setup(t)
	c := e.user(t, "daychange")
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines",
		fmt.Sprintf(`{"name":"Arms","days":[{"name":"Arms","exercises":[{"exercise_id":%q},{"exercise_id":%q}]}]}`, inclinePress, lateral), http.StatusCreated))
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	// Last time: only the press, 17.5×10 · 20×8 · 22.5×6.
	_, w := e.start(t, c)
	e.mustColdStart(t, c, w.ID, inclinePress, `{"usual_kg":17.5}`)
	e.mustLogSet(t, c, w.ID, inclinePress, 1, 17500, 10)
	e.mustLogSet(t, c, w.ID, inclinePress, 2, 20000, 8)
	e.mustLogSet(t, c, w.ID, inclinePress, 3, 22500, 6)
	e.mustComplete(t, c, w.ID)

	// Today: the press with one more rep on sets 1–2, plus raises that weren't done last time.
	_, w = e.start(t, c)
	e.mustLogSet(t, c, w.ID, inclinePress, 1, 17500, 11)
	e.mustLogSet(t, c, w.ID, inclinePress, 2, 20000, 9)
	e.mustLogSet(t, c, w.ID, inclinePress, 3, 22500, 6)
	e.mustColdStart(t, c, w.ID, lateral, `{"usual_kg":8}`)
	e.mustLogSet(t, c, w.ID, lateral, 1, 8000, 12)
	e.mustLogSet(t, c, w.ID, lateral, 2, 8000, 12)
	sum := e.mustComplete(t, c, w.ID)

	var press *workout.SummaryExercise
	for i := range sum.Exercises {
		if sum.Exercises[i].ID == inclinePress {
			press = &sum.Exercises[i]
		}
	}
	if press == nil || press.VsLast == nil || press.VsLast.Trend != records.TrendUp || press.VsLast.StrengthPct != 1.7 {
		t.Fatalf("press vs last: %+v", press)
	}
	// Press volume: 175+160+135 = 470 kg → 192.5+180+135 = 507.5 kg: +8.0%. The raises are left out.
	if d := sum.VsLastDay; d == nil || d.VolumePct != 8 || d.Sets != 3 || d.PrevSets != 3 || d.Up != 1 || d.Down != 0 {
		t.Fatalf("day change: %+v", sum.VsLastDay)
	}
}
