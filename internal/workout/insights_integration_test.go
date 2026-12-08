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
	// vs last time (D58): best set 25×8 (≈31.7) → 27.5×6 (33.0) is +4.2%, stronger.
	if v := sum.Exercises[0].VsLast; v == nil || v.Trend != records.TrendUp || v.StrengthPct != 4.2 || v.CurBest.WeightG != 27500 {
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
