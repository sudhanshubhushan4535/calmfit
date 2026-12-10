package workout

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

// Strength index (D62; by body part since D71): one line per body part, 100 = each exercise's first
// session. It works for any routine, because it groups exercises by muscle, not by workout name.
//
//   - A set's estimated 1RM is Epley: weight × (1 + reps/30). Sets above maxIndexReps are skipped:
//     the formula is unreliable there, and so are bodyweight (0 kg) sets.
//   - Per workout, each exercise counts once: its best e1RM that day.
//   - An exercise's baseline is its first valid session ever (all time, never the chosen date range).
//   - A workout's point on a body part's line is 100 + the mean % change of that part's exercises in
//     it that already have a baseline from an earlier session. A first session only sets a baseline;
//     it never counts as 0 %. So a new exercise cannot drag the line down or spike it up.
//   - The part's first workout is the 100 point. A later workout with no comparable exercise for that
//     part gets no point: nothing is drawn for days with no data.
//   - Core, full-body and uncategorised exercises have no line.
//   - The overall line (D72) is the same over every exercise that has a body part: each workout's
//     point is 100 + the mean % change of all its comparable exercises, each exercise counting once.
const maxIndexReps = 20

// BodyParts are the body-part lines of the index, in display order; Overall is one more line.
var BodyParts = []string{"chest", "back", "shoulders", "arms", "legs"}

// Overall is the series key of the whole-body line (D72).
const Overall = "overall"

// StrengthSet is one logged set with what the index needs.
type StrengthSet struct {
	WorkoutID  string
	Date       string // local completion date, YYYY-MM-DD
	Muscle     string // the exercise's muscle_group ("quads", "biceps", ...)
	ExerciseID string
	WeightG    int
	Reps       int
}

// IndexPoint is one workout on a body part's line.
type IndexPoint struct {
	Date      string  `json:"date"`
	Index     float64 `json:"index"`
	Exercises int     `json:"exercises"` // how many exercises were compared (0 on the baseline point)
}

// StrengthIndex is the response of GET /progress/strength. Workouts lists every completed workout's
// date (oldest first) so the client can count any date range without asking again.
type StrengthIndex struct {
	Workouts []string                `json:"workouts"`
	Series   map[string][]IndexPoint `json:"series"` // Overall plus one key per BodyParts entry
}

// partOf maps an exercise's muscle group to its body part; "" for core, full body and unknown.
func partOf(muscle string) string {
	switch strings.ToLower(muscle) {
	case "chest":
		return "chest"
	case "back":
		return "back"
	case "shoulders":
		return "shoulders"
	case "biceps", "triceps", "forearms":
		return "arms"
	case "quads", "hamstrings", "glutes", "calves":
		return "legs"
	}
	return ""
}

func e1rm(weightG, reps int) float64 { return float64(weightG) * (1 + float64(reps)/30) }

// BuildStrengthIndex turns sets (ordered by workout completion, oldest first) into one line per body part.
func BuildStrengthIndex(sets []StrengthSet) map[string][]IndexPoint {
	type session struct {
		date, group string
		best        map[string]float64 // exercise → best e1RM in this workout
		order       []string
	}
	var sessions []*session
	byID := map[string]*session{}
	for _, s := range sets {
		g := partOf(s.Muscle)
		if g == "" || s.WeightG <= 0 || s.Reps < 1 || s.Reps > maxIndexReps {
			continue
		}
		v := e1rm(s.WeightG, s.Reps)
		for _, line := range [2]string{Overall, g} { // one session per workout and line
			key := s.WorkoutID + "\x00" + line
			ss := byID[key]
			if ss == nil {
				ss = &session{date: s.Date, group: line, best: map[string]float64{}}
				byID[key] = ss
				sessions = append(sessions, ss)
			}
			if old, ok := ss.best[s.ExerciseID]; !ok {
				ss.best[s.ExerciseID] = v
				ss.order = append(ss.order, s.ExerciseID)
			} else if v > old {
				ss.best[s.ExerciseID] = v
			}
		}
	}

	out := map[string][]IndexPoint{Overall: {}}
	for _, p := range BodyParts {
		out[p] = []IndexPoint{}
	}
	baseline := map[string]float64{} // line + "\x00" + exercise → first e1RM (each line keeps its own)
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
	// Two workouts with the same body part on one date: keep the later one, so a date has one point per line.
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
		SELECT w.id::text, w.completed_at, coalesce(e.muscle_group, ''), s.exercise_id, s.weight_g, s.reps
		FROM workouts w
		JOIN workout_sets s ON s.workout_id = w.id
		JOIN exercises e ON e.id = s.exercise_id
		WHERE w.user_id = $1::uuid AND w.status = 'completed' AND `+repSetsOnly+`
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
		if err := rows.Scan(&s.WorkoutID, &at, &s.Muscle, &s.ExerciseID, &s.WeightG, &s.Reps); err != nil {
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
