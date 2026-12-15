package workout

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/config"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/records"
)

// Exercise history, personal records, recent workouts and the weekly target (D56). Everything is
// read from completed workouts and the sets the user logged; nothing is estimated.

const (
	maxHistorySessions = 30
	maxRecent          = 20
	streakLookbackWeek = 52
)

// HistorySession is one completed session of an exercise, from any routine.
type HistorySession struct {
	WorkoutID   string        `json:"workout_id"`
	Date        string        `json:"date"` // local completion date
	RoutineName string        `json:"routine_name"`
	Day         string        `json:"day"`
	Sets        []records.Set `json:"sets"`
	VolumeG     int64         `json:"volume_g"`
}

// ExerciseHistory is the response of GET /exercises/{id}/history.
type ExerciseHistory struct {
	ExerciseID string           `json:"exercise_id"`
	Name       string           `json:"name"`
	Sessions   []HistorySession `json:"sessions"` // newest first
	Records    records.Records  `json:"records"`  // over every session, not only the ones listed
}

// sessionsOf loads completed sessions of an exercise, newest first. exclude skips one workout (the
// one being summarised); upTo bounds by completion time; limit 0 means all.
func sessionsOf(ctx context.Context, q querier, cfg config.Config, uid, exerciseID string, exclude string, upTo *time.Time, limit int) ([]HistorySession, error) {
	var lim *int
	if limit > 0 {
		lim = &limit
	}
	var excl *string
	if exclude != "" {
		excl = &exclude
	}
	rows, err := q.Query(ctx, `
		SELECT w.id::text, w.completed_at, coalesce(w.routine_name, pt.name, ''), w.day,
		       array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number),
		       array_agg(coalesce(s.duration_s, 0) ORDER BY s.set_number), array_agg(coalesce(s.distance_m, 0) ORDER BY s.set_number)
		FROM workouts w
		JOIN workout_sets s ON s.workout_id = w.id AND s.exercise_id = $2
		LEFT JOIN program_templates pt ON pt.id = w.template_id
		WHERE w.user_id = $1::uuid AND w.status = 'completed'
		  AND ($3::uuid IS NULL OR w.id <> $3::uuid)
		  AND ($4::timestamptz IS NULL OR w.completed_at <= $4)
		GROUP BY w.id, w.completed_at, w.started_at, pt.name
		ORDER BY w.completed_at DESC, w.started_at DESC
		LIMIT $5`, uid, exerciseID, excl, upTo, lim)
	if err != nil {
		return nil, fmt.Errorf("query sessions: %w", err)
	}
	defer rows.Close()
	out := []HistorySession{}
	for rows.Next() {
		var hs HistorySession
		var at time.Time
		var ws, rs, ds, ms []int
		if err := rows.Scan(&hs.WorkoutID, &at, &hs.RoutineName, &hs.Day, &ws, &rs, &ds, &ms); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		hs.Date = at.In(cfg.Location).Format(time.DateOnly)
		for i := range ws {
			hs.Sets = append(hs.Sets, records.Set{WeightG: ws[i], Reps: rs[i], DurationS: ds[i], DistanceM: ms[i]})
			hs.VolumeG += int64(ws[i]) * int64(rs[i])
		}
		out = append(out, hs)
	}
	return out, rows.Err()
}

func toRecordSessions(hs []HistorySession) []records.Session {
	out := make([]records.Session, len(hs))
	for i, h := range hs {
		out[i] = records.Session{Date: h.Date, Sets: h.Sets}
	}
	return out
}

func (h *Handler) exerciseHistory(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	eh := ExerciseHistory{ExerciseID: r.PathValue("id")}
	err := h.DB.QueryRow(ctx, `SELECT name FROM exercises WHERE id = $1 AND (owner_id IS NULL OR owner_id = $2::uuid)`,
		eh.ExerciseID, uid).Scan(&eh.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "exercise_not_found")
		return
	}
	if err != nil {
		httpx.InternalError(w, "history: exercise", err)
		return
	}
	all, err := sessionsOf(ctx, h.DB, h.Cfg, uid, eh.ExerciseID, "", nil, 0)
	if err != nil {
		httpx.InternalError(w, "history: sessions", err)
		return
	}
	eh.Records = records.Compute(toRecordSessions(all))
	eh.Sessions = all[:min(len(all), maxHistorySessions)]
	httpx.WriteJSON(w, http.StatusOK, eh)
}

// Stats are a completed workout's totals.
type Stats struct {
	VolumeG       int64 `json:"volume_g"`
	SetsDone      int   `json:"sets_done"`
	SetsPlanned   int   `json:"sets_planned"`
	TotalReps     int   `json:"total_reps"`
	DurationS     int   `json:"duration_s"`
	CompletionPct int   `json:"completion_pct"`
}

// NewRecord is a record set in this workout.
type NewRecord struct {
	ExerciseID string `json:"exercise_id"`
	Name       string `json:"name"`
	records.New
}

// WeekTarget is this week's workouts against the user's weekly target, and the streak of weeks that
// met it. A missed day never resets anything; only whole weeks count.
type WeekTarget struct {
	WeekStart string `json:"week_start"`
	Done      int    `json:"done"`
	Target    int    `json:"target"`
	Streak    int    `json:"streak"`
}

// weekTarget computes the current week's target and streak as of today.
func weekTarget(ctx context.Context, q querier, cfg config.Config, uid string, today time.Time) (WeekTarget, bool, error) {
	last := config.WeekStart(today)
	first := last.AddDate(0, 0, -7*(streakLookbackWeek-1))
	counts, ok, err := weekCounts(ctx, q, cfg, uid, first, streakLookbackWeek)
	if err != nil || !ok {
		return WeekTarget{}, ok, err
	}
	weeks := make([]records.Week, len(counts))
	for i, c := range counts {
		weeks[i] = records.Week{Done: c.Done, Target: c.Planned}
	}
	cur := counts[len(counts)-1]
	return WeekTarget{WeekStart: cur.WeekStart, Done: cur.Done, Target: cur.Planned, Streak: records.Streak(weeks)}, true, nil
}

// stats totals a loaded completed workout.
func stats(wo Workout) Stats {
	var st Stats
	for _, ex := range wo.Exercises {
		st.SetsPlanned += ex.PlannedSets
		for _, s := range ex.Sets {
			st.SetsDone++
			st.TotalReps += s.Reps
			st.VolumeG += int64(s.WeightG) * int64(s.Reps)
		}
	}
	if wo.CompletedAt != nil {
		st.DurationS = int(wo.CompletedAt.Sub(wo.StartedAt).Seconds())
	}
	if st.SetsPlanned > 0 {
		st.CompletionPct = min(100, st.SetsDone*100/st.SetsPlanned)
	}
	return st
}

// VsLast compares one exercise with its previous session from any routine (D58).
type VsLast struct {
	PrevDate string `json:"prev_date"`
	*records.Change
}

// DayChange rolls a workout up against the previous workout of the same routine day.
type DayChange struct {
	PrevDate  string  `json:"prev_date"`
	VolumePct float64 `json:"volume_pct"`
	Sets      int     `json:"sets"`      // today's sets on the compared exercises
	PrevSets  int     `json:"prev_sets"` // last time's sets on the same exercises
	Up        int     `json:"up"`
	Same      int     `json:"same"`
	Down      int     `json:"down"`
	Mixed     int     `json:"mixed"` // some sets better, some worse
}

// exerciseInsights finds, per exercise in a completed workout, the records it set and how it
// compares with the previous session of that exercise (earlier completed workouts only).
func exerciseInsights(ctx context.Context, q querier, cfg config.Config, uid string, wo Workout) ([]NewRecord, map[string]*VsLast, error) {
	recs := []NewRecord{}
	vs := map[string]*VsLast{}
	for _, ex := range wo.Exercises {
		if len(ex.Sets) == 0 || ex.Measure != "reps" {
			continue // timed and distance sets have no strength score (R19)
		}
		earlier, err := sessionsOf(ctx, q, cfg, uid, ex.ID, wo.ID, wo.CompletedAt, 0)
		if err != nil {
			return nil, nil, err
		}
		cur := make([]records.Set, len(ex.Sets))
		for i, s := range ex.Sets {
			cur[i] = records.Set{WeightG: s.WeightG, Reps: s.Reps}
		}
		if n := records.NewIn(toRecordSessions(earlier), cur); n != nil {
			recs = append(recs, NewRecord{ExerciseID: ex.ID, Name: ex.Name, New: *n})
		}
		if len(earlier) > 0 {
			vs[ex.ID] = &VsLast{PrevDate: earlier[0].Date, Change: records.Compare(earlier[0].Sets, cur)}
		}
	}
	return recs, vs, nil
}

// dayChange compares a workout's volume with the previous completed workout of the same routine
// and day, over the exercises done in both (skipped ones don't count as a drop), and counts its
// exercises' strength trends. nil when there is no earlier such workout.
func dayChange(ctx context.Context, q querier, cfg config.Config, uid string, wo Workout, vs map[string]*VsLast) (*DayChange, error) {
	var prevID string
	var prevAt time.Time
	err := q.QueryRow(ctx, `
		SELECT w.id::text, w.completed_at FROM workouts w LEFT JOIN program_templates pt ON pt.id = w.template_id
		WHERE w.user_id = $1::uuid AND w.status = 'completed' AND w.id <> $2::uuid AND w.completed_at <= $3
		  AND w.day = $4 AND coalesce(w.routine_name, pt.name, '') = $5
		ORDER BY w.completed_at DESC, w.started_at DESC LIMIT 1`,
		uid, wo.ID, wo.CompletedAt, wo.Day, wo.RoutineName).Scan(&prevID, &prevAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("previous day: %w", err)
	}
	// Only the exercises done today: a short session isn't "less volume" than a full day.
	var done []string
	for _, ex := range wo.Exercises {
		if len(ex.Sets) > 0 {
			done = append(done, ex.ID)
		}
	}
	rows, err := q.Query(ctx, `SELECT exercise_id, weight_g, reps FROM workout_sets s WHERE workout_id = $1::uuid AND exercise_id = ANY($2) AND `+repSetsOnly, prevID, done)
	if err != nil {
		return nil, fmt.Errorf("previous day sets: %w", err)
	}
	inPrev := map[string]bool{}
	prev, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (records.Set, error) {
		var s records.Set
		var exID string
		err := r.Scan(&exID, &s.WeightG, &s.Reps)
		inPrev[exID] = true
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan previous day sets: %w", err)
	}
	// Today's side covers the same exercises as prev: done in both, rep sets only (like prev). An
	// exercise added today is not "more volume".
	var cur []records.Set
	for _, ex := range wo.Exercises {
		if !inPrev[ex.ID] || ex.Measure != "reps" {
			continue
		}
		for _, s := range ex.Sets {
			cur = append(cur, records.Set{WeightG: s.WeightG, Reps: s.Reps})
		}
	}
	if len(prev) == 0 {
		return nil, nil // none of today's exercises were done last time
	}
	dc := &DayChange{PrevDate: prevAt.In(cfg.Location).Format(time.DateOnly), Sets: len(cur), PrevSets: len(prev)}
	if c := records.Compare(prev, cur); c != nil {
		dc.VolumePct = c.VolumePct // only the volume: prev and cur are several exercises' sets end to end
	}
	for _, v := range vs {
		switch v.Trend {
		case records.TrendUp:
			dc.Up++
		case records.TrendDown:
			dc.Down++
		case records.TrendMixed:
			dc.Mixed++
		default:
			dc.Same++
		}
	}
	return dc, nil
}

// RecentWorkout is one completed workout for the Progress screen.
type RecentWorkout struct {
	ID          string           `json:"id"`
	Date        string           `json:"date"`
	RoutineName string           `json:"routine_name"`
	Day         string           `json:"day"`
	DurationS   int              `json:"duration_s"`
	Sets        int              `json:"sets"`
	VolumeG     int64            `json:"volume_g"`
	Exercises   []RecentExercise `json:"exercises"`
}

// RecentExercise is one exercise's sets in a recent workout.
type RecentExercise struct {
	ID   string        `json:"id"`
	Name string        `json:"name"`
	Sets []records.Set `json:"sets"`
}

func (h *Handler) recentWorkouts(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	limit := 10
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxRecent {
			httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit must be 1–%d", maxRecent))
			return
		}
		limit = n
	}
	rows, err := h.DB.Query(ctx, `
		SELECT w.id::text, w.completed_at, w.started_at, coalesce(w.routine_name, pt.name, ''), w.day,
		       e.id, e.name, array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number),
		       array_agg(coalesce(s.duration_s, 0) ORDER BY s.set_number), array_agg(coalesce(s.distance_m, 0) ORDER BY s.set_number)
		FROM (SELECT * FROM workouts WHERE user_id = $1::uuid AND status = 'completed'
		      ORDER BY completed_at DESC, started_at DESC LIMIT $2) w
		LEFT JOIN program_templates pt ON pt.id = w.template_id
		JOIN workout_exercises we ON we.workout_id = w.id
		JOIN exercises e ON e.id = we.exercise_id
		JOIN workout_sets s ON s.workout_id = w.id AND s.exercise_id = we.exercise_id
		GROUP BY w.id, w.completed_at, w.started_at, w.routine_name, pt.name, w.day, e.id, e.name, we.position
		ORDER BY w.completed_at DESC, w.started_at DESC, we.position`, uid, limit)
	if err != nil {
		httpx.InternalError(w, "recent: query", err)
		return
	}
	defer rows.Close()
	out := []RecentWorkout{}
	for rows.Next() {
		var rw RecentWorkout
		var done, started time.Time
		var ex RecentExercise
		var ws, rs, ds, ms []int
		if err := rows.Scan(&rw.ID, &done, &started, &rw.RoutineName, &rw.Day, &ex.ID, &ex.Name, &ws, &rs, &ds, &ms); err != nil {
			httpx.InternalError(w, "recent: scan", err)
			return
		}
		if len(out) == 0 || out[len(out)-1].ID != rw.ID {
			rw.Date = done.In(h.Cfg.Location).Format(time.DateOnly)
			rw.DurationS = int(done.Sub(started).Seconds())
			rw.Exercises = []RecentExercise{}
			out = append(out, rw)
		}
		cur := &out[len(out)-1]
		for i := range ws {
			ex.Sets = append(ex.Sets, records.Set{WeightG: ws[i], Reps: rs[i], DurationS: ds[i], DistanceM: ms[i]})
			cur.Sets++
			cur.VolumeG += int64(ws[i]) * int64(rs[i])
		}
		cur.Exercises = append(cur.Exercises, ex)
	}
	if err := rows.Err(); err != nil {
		httpx.InternalError(w, "recent: rows", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"workouts": out})
}

// ExerciseRecord is one trained exercise's heaviest set, for the Progress records list.
type ExerciseRecord struct {
	ExerciseID  string `json:"exercise_id"`
	Name        string `json:"name"`
	MuscleGroup string `json:"muscle_group"`
	LastDate    string `json:"last_date"`
	Sessions    int    `json:"sessions"`
	records.Best
}

func (h *Handler) allRecords(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	// Every completed set, folded per exercise with records.BetterPR (D66) so the list, the history
	// sheet and the after-workout PR all use one rule. Most recently set record first.
	rows, err := h.DB.Query(r.Context(), `
		SELECT s.exercise_id, e.name, coalesce(e.muscle_group, ''), s.weight_g, s.reps, w.completed_at, w.id::text
		FROM workouts w JOIN workout_sets s ON s.workout_id = w.id JOIN exercises e ON e.id = s.exercise_id
		WHERE w.user_id = $1::uuid AND w.status = 'completed' AND `+repSetsOnly+`
		ORDER BY w.completed_at`, uid)
	if err != nil {
		httpx.InternalError(w, "records: query", err)
		return
	}
	defer rows.Close()
	type acc struct {
		er       ExerciseRecord
		at, last time.Time
		seen     map[string]bool
	}
	by := map[string]*acc{}
	for rows.Next() {
		var id, name, muscle, wid string
		var set records.Set
		var at time.Time
		if err := rows.Scan(&id, &name, &muscle, &set.WeightG, &set.Reps, &at, &wid); err != nil {
			httpx.InternalError(w, "records: scan", err)
			return
		}
		a := by[id]
		if a == nil {
			a = &acc{er: ExerciseRecord{ExerciseID: id, Name: name, MuscleGroup: muscle}, seen: map[string]bool{}}
			by[id] = a
		}
		if !a.seen[wid] {
			a.seen[wid] = true
			a.er.Sessions++
		}
		a.last = at
		if set.Reps <= 0 {
			continue
		}
		// Rows come oldest first, so a tie keeps the earlier set; the date field only orders here.
		cand := records.Best{WeightG: set.WeightG, Reps: set.Reps, Date: "1"}
		if a.at.IsZero() || records.BetterPR(cand, records.Best{WeightG: a.er.WeightG, Reps: a.er.Reps, Date: "0"}) {
			a.er.WeightG, a.er.Reps, a.at = set.WeightG, set.Reps, at
		}
	}
	if err := rows.Err(); err != nil {
		httpx.InternalError(w, "records: rows", err)
		return
	}
	list := make([]*acc, 0, len(by))
	for _, a := range by {
		if !a.at.IsZero() {
			a.er.Date = a.at.In(h.Cfg.Location).Format(time.DateOnly)
			a.er.LastDate = a.last.In(h.Cfg.Location).Format(time.DateOnly)
			list = append(list, a)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].at.Equal(list[j].at) {
			return list[i].at.After(list[j].at)
		}
		return list[i].er.Name < list[j].er.Name
	})
	out := make([]ExerciseRecord, len(list))
	for i, a := range list {
		out[i] = a.er
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"records": out})
}

func (h *Handler) week(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	wt, ok, err := weekTarget(r.Context(), h.DB, h.Cfg, uid, h.today())
	if err != nil {
		httpx.InternalError(w, "week: target", err)
		return
	}
	if !ok {
		httpx.WriteError(w, http.StatusConflict, errOnboardingRequired)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wt)
}
