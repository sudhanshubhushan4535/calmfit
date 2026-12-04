package workout_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/sudhanshubhushan4535/calmfit/internal/records"
	"github.com/sudhanshubhushan4535/calmfit/internal/workout"
)

// The Progress dashboard (D61) reads actual exercises: swaps, edits and deletes (D60) change it at once.

func (e *env) overview(t *testing.T, c *http.Client) workout.Overview {
	t.Helper()
	return decode[workout.Overview](t, e.must(t, c, "GET", "/progress/overview", "", http.StatusOK))
}

func (e *env) detail(t *testing.T, c *http.Client, ex string) workout.ExerciseDetail {
	t.Helper()
	return decode[workout.ExerciseDetail](t, e.must(t, c, "GET", "/exercises/"+ex+"/progress", "", http.StatusOK))
}

func sets(pairs ...int) []workout.EditSet {
	var out []workout.EditSet
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, workout.EditSet{WeightG: pairs[i], Reps: pairs[i+1]})
	}
	return out
}

func TestProgressDashboard(t *testing.T) {
	e := setup(t)
	c := e.user(t, "dash")

	// Empty states: nothing invented.
	ov := e.overview(t, c)
	if ov.TotalWorkouts != 0 || ov.TotalVolumeG != 0 || ov.ActiveWeeks != 0 || ov.FirstDate != "" || len(ov.Weeks) != 12 || len(ov.Trends) != 0 {
		t.Fatalf("empty overview: %+v", ov)
	}
	if d := e.detail(t, c, inclinePress); len(d.Points) != 0 || d.Latest != nil || d.Records.BestSet != nil || d.Weighted {
		t.Fatalf("empty detail: %+v", d)
	}
	e.must(t, c, "GET", "/exercises/No_Such/progress", "", http.StatusNotFound)

	now := time.Now()
	// Two weeks ago, push: incline 20×10 ×2, plus push-ups (bodyweight) added in an edit.
	w1 := e.finishDay(t, c)
	e.mustEdit(t, c, w1.ID, []workout.EditExercise{
		{ExerciseID: inclinePress, From: inclinePress, Sets: sets(20000, 10, 20000, 10)},
		{ExerciseID: pushUp, Sets: sets(0, 15)}})
	e.setCompletedAt(t, w1.ID, now.Add(-14*24*time.Hour))
	// Last week, pull: the pulldown was swapped for incline press, 22.5×10.
	w2 := e.finishDay(t, c)
	e.mustEdit(t, c, w2.ID, []workout.EditExercise{{ExerciseID: inclinePress, From: pulldown, Sets: sets(22500, 10)}})
	e.setCompletedAt(t, w2.ID, now.Add(-7*24*time.Hour))
	// Today, legs: squat 60×5.
	w3 := e.finishDay(t, c)
	e.mustEdit(t, c, w3.ID, []workout.EditExercise{{ExerciseID: squat, From: squat, Sets: sets(60000, 5)}})

	// Incline: two sessions, the swapped one counts for incline (never for pulldown).
	d := e.detail(t, c, inclinePress)
	if len(d.Points) != 2 || !d.Weighted || d.Points[0].E1RMKg != 26.7 || d.Points[1].E1RMKg != 30 {
		t.Fatalf("incline points: %+v", d.Points)
	}
	if d.Latest == nil || !d.Latest.Comparable || d.Latest.Trend != records.TrendUp || d.Latest.ChangePct != 12.5 || d.Latest.SetsChange != -1 {
		t.Fatalf("incline latest: %+v", d.Latest)
	}
	if r := d.Records; r.Heaviest.WeightG != 22500 || r.BestSet.E1RMKg != 30 || r.BestSet.Date != d.Points[1].Date || r.MostReps.Reps != 10 {
		t.Fatalf("incline records: %+v", r)
	}
	if p := e.detail(t, c, pulldown); len(p.Points) != 0 {
		t.Fatalf("pulldown credited for a swap: %+v", p.Points)
	}
	if p := e.detail(t, c, pushUp); p.Weighted || len(p.Points) != 1 || p.Points[0].VolumeG != 0 || p.Records.BestSet.Reps != 15 {
		t.Fatalf("push-ups: %+v", p)
	}
	if s := e.detail(t, c, squat); len(s.Points) != 1 || s.Latest != nil {
		t.Fatalf("one squat session: %+v", s)
	}

	ov = e.overview(t, c)
	// Volume: 20×10×2 + 22.5×10 + 60×5 kg; the push-up set is a set but adds no volume.
	if ov.TotalWorkouts != 3 || ov.TotalSets != 5 || ov.BodyweightSet != 1 || ov.TotalVolumeG != 925000 {
		t.Fatalf("totals: %+v", ov)
	}
	var workouts, vol int64
	for _, wk := range ov.Weeks {
		workouts += int64(wk.Workouts)
		vol += wk.VolumeG
		if wk.Target != 3 {
			t.Fatalf("target: %+v", wk)
		}
	}
	if workouts != 3 || vol != 925000 {
		t.Fatalf("weekly sums: %d workouts, %d volume", workouts, vol)
	}
	if ov.ActiveWeeks < 3 || ov.WeeksTrained != 3 || ov.Improved != 1 || ov.Held != 0 || ov.Lower != 0 || len(ov.Trends) != 1 || ov.Trends[0].ExerciseID != inclinePress {
		t.Fatalf("consistency/trends: %+v", ov)
	}

	// A history edit updates progress at once: last week's incline was really 15×10.
	e.mustEdit(t, c, w2.ID, []workout.EditExercise{{ExerciseID: inclinePress, From: inclinePress, Sets: sets(15000, 10)}})
	if ov := e.overview(t, c); ov.Improved != 0 || ov.Lower != 1 || ov.TotalVolumeG != 850000 {
		t.Fatalf("after edit: %+v", ov)
	}
	if d := e.detail(t, c, inclinePress); d.Records.Heaviest.WeightG != 20000 || d.Latest.Trend != records.TrendDown {
		t.Fatalf("incline after edit: %+v", d)
	}
	// Deleting a duplicate removes it everywhere.
	e.must(t, c, "DELETE", "/workouts/"+w3.ID, "", http.StatusNoContent)
	if ov := e.overview(t, c); ov.TotalWorkouts != 2 || ov.TotalVolumeG != 550000 {
		t.Fatalf("after delete: %+v", ov)
	}
	if s := e.detail(t, c, squat); len(s.Points) != 0 {
		t.Fatalf("squat after delete: %+v", s.Points)
	}
	// Another user sees none of it.
	other := e.user(t, "dash-other")
	if ov := e.overview(t, other); ov.TotalWorkouts != 0 {
		t.Fatalf("other user: %+v", ov)
	}
}
