package workout

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

// Strength index (D62): one Push, Pull and Legs line, 100 = each exercise's first session.
//
//   - A set's estimated 1RM is Epley: weight × (1 + reps/30). Sets above maxIndexReps are skipped:
//     the formula is unreliable there.
//   - Per workout, each exercise counts once: its best e1RM that day.
//   - An exercise's baseline is its first valid session ever (all time, never the chosen date
//     range), kept per group: the same lift on a Push and a Legs day is two series.
//   - A workout's group index is 100 + the mean % change of the exercises in it that already have
//     a baseline from an earlier session. A first session only sets a baseline; it never counts as
//     0 %. So a new exercise cannot drag the line down or spike it up.
//   - The group's first workout is the 100 point. A later workout with no comparable exercise gets
//     no point: nothing is drawn for days with no data.
const maxIndexReps = 20

// StrengthSet is one logged set with what the index needs.
type StrengthSet struct {
	WorkoutID  string
	Date       string // local completion date, YYYY-MM-DD
	Day        string // the workout's day name ("push", "Push A", "Legs", ...)
	ExerciseID string
	WeightG    int
	Reps       int
}

// IndexPoint is one workout on a group's line.
type IndexPoint struct {
	Date      string  `json:"date"`
	Index     float64 `json:"index"`
	Exercises int     `json:"exercises"` // how many exercises were compared (0 on the baseline point)
}

// StrengthIndex is the response of GET /progress/strength. Workouts lists every completed workout's
// date (oldest first) so the client can count any date range without asking again.
type StrengthIndex struct {
	Workouts []string                `json:"workouts"`
	Series   map[string][]IndexPoint `json:"series"` // push, pull, legs
}

// groupOf maps a workout day name to push, pull or legs; "" for anything else (e.g. "Upper").
func groupOf(day string) string {
	d := strings.ToLower(day)
	switch {
	case strings.Contains(d, "push"):
		return "push"
	case strings.Contains(d, "pull"):
		return "pull"
	case strings.Contains(d, "leg"):
		return "legs"
	}
	return ""
}

func e1rm(weightG, reps int) float64 { return float64(weightG) * (1 + float64(reps)/30) }

// BuildStrengthIndex turns sets (ordered by workout completion, oldest first) into the three lines.
func BuildStrengthIndex(sets []StrengthSet) map[string][]IndexPoint {
	type session struct {
		date, group string
		best        map[string]float64 // exercise → best e1RM in this workout
		order       []string
	}
	var sessions []*session
	byID := map[string]*session{}
	for _, s := range sets {
		g := groupOf(s.Day)
		if g == "" || s.WeightG <= 0 || s.Reps < 1 || s.Reps > maxIndexReps {
			continue
		}
		ss := byID[s.WorkoutID]
		if ss == nil {
			ss = &session{date: s.Date, group: g, best: map[string]float64{}}
			byID[s.WorkoutID] = ss
			sessions = append(sessions, ss)
		}
		v := e1rm(s.WeightG, s.Reps)
		if old, ok := ss.best[s.ExerciseID]; !ok {
			ss.best[s.ExerciseID] = v
			ss.order = append(ss.order, s.ExerciseID)
		} else if v > old {
			ss.best[s.ExerciseID] = v
		}
	}

	out := map[string][]IndexPoint{"push": {}, "pull": {}, "legs": {}}
	baseline := map[string]float64{} // group + "\x00" + exercise → first e1RM
	for _, ss := range sessions {
		first := len(out[ss.group]) == 0
		var sum float64
		n := 0
		for _, ex := range ss.order {
			key := ss.group + "\x00" + ex
			b, ok := baseline[key]
			if !ok {
				baseline[key] = ss.best[ex]
				continue
			}
			sum += (ss.best[ex] - b) / b * 100
			n++
		}
		switch {
		case n > 0:
			out[ss.group] = append(out[ss.group], IndexPoint{Date: ss.date, Index: round1(100 + sum/float64(n)), Exercises: n})
		case first:
			out[ss.group] = append(out[ss.group], IndexPoint{Date: ss.date, Index: 100})
		}
	}
	// Two workouts of a group on one date: keep the later one, so a date has one point per line.
	for g, pts := range out {
		dedup := pts[:0]
		for _, p := range pts {
			if len(dedup) > 0 && dedup[len(dedup)-1].Date == p.Date {
				dedup[len(dedup)-1] = p
				continue
			}
			dedup = append(dedup, p)
		}
		out[g] = dedup
	}
	return out
}

func round1(f float64) float64 {
	if f < 0 {
		return -round1(-f)
	}
	return float64(int64(f*10+0.5)) / 10
}

func (h *Handler) strengthIndex(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	rows, err := h.DB.Query(ctx, `
		SELECT w.id::text, w.completed_at, w.day, s.exercise_id, s.weight_g, s.reps
		FROM workouts w
		JOIN workout_sets s ON s.workout_id = w.id
		WHERE w.user_id = $1::uuid AND w.status = 'completed'
		ORDER BY w.completed_at, w.started_at, s.exercise_id, s.set_number`, uid)
	if err != nil {
		httpx.InternalError(w, "strength: query", err)
		return
	}
	defer rows.Close()
	var sets []StrengthSet
	for rows.Next() {
		var s StrengthSet
		var at time.Time
		if err := rows.Scan(&s.WorkoutID, &at, &s.Day, &s.ExerciseID, &s.WeightG, &s.Reps); err != nil {
			httpx.InternalError(w, "strength: scan", err)
			return
		}
		s.Date = at.In(h.Cfg.Location).Format(time.DateOnly)
		sets = append(sets, s)
	}
	if err := rows.Err(); err != nil {
		httpx.InternalError(w, "strength: rows", err)
		return
	}

	// Workout count: every completed workout, with or without logged sets.
	wrows, err := h.DB.Query(ctx, `SELECT completed_at FROM workouts WHERE user_id = $1::uuid AND status = 'completed' ORDER BY completed_at`, uid)
	if err != nil {
		httpx.InternalError(w, "strength: workouts", err)
		return
	}
	defer wrows.Close()
	dates := []string{}
	for wrows.Next() {
		var at time.Time
		if err := wrows.Scan(&at); err != nil {
			httpx.InternalError(w, "strength: scan workout", err)
			return
		}
		dates = append(dates, at.In(h.Cfg.Location).Format(time.DateOnly))
	}
	if err := wrows.Err(); err != nil {
		httpx.InternalError(w, "strength: workout rows", err)
		return
	}
	sort.Strings(dates)
	httpx.WriteJSON(w, http.StatusOK, StrengthIndex{Workouts: dates, Series: BuildStrengthIndex(sets)})
}
