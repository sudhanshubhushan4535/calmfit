package workout

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
		       array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number)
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
		var ws, rs []int
		if err := rows.Scan(&hs.WorkoutID, &at, &hs.RoutineName, &hs.Day, &ws, &rs); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		hs.Date = at.In(cfg.Location).Format(time.DateOnly)
		for i := range ws {
			hs.Sets = append(hs.Sets, records.Set{WeightG: ws[i], Reps: rs[i]})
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

// newRecords finds the records this workout set, against every earlier completed session.
func newRecords(ctx context.Context, q querier, cfg config.Config, uid string, wo Workout) ([]NewRecord, error) {
	out := []NewRecord{}
	for _, ex := range wo.Exercises {
		if len(ex.Sets) == 0 {
			continue
		}
		earlier, err := sessionsOf(ctx, q, cfg, uid, ex.ID, wo.ID, wo.CompletedAt, 0)
		if err != nil {
			return nil, err
		}
		cur := make([]records.Set, len(ex.Sets))
		for i, s := range ex.Sets {
			cur[i] = records.Set{WeightG: s.WeightG, Reps: s.Reps}
		}
		if n := records.NewIn(toRecordSessions(earlier), cur); n != nil {
			out = append(out, NewRecord{ExerciseID: ex.ID, Name: ex.Name, New: *n})
		}
	}
	return out, nil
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
		       e.id, e.name, array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number)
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
		var ws, rs []int
		if err := rows.Scan(&rw.ID, &done, &started, &rw.RoutineName, &rw.Day, &ex.ID, &ex.Name, &ws, &rs); err != nil {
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
			ex.Sets = append(ex.Sets, records.Set{WeightG: ws[i], Reps: rs[i]})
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
	// Heaviest set per exercise (most reps at it, earliest first), plus when it was last trained.
	rows, err := h.DB.Query(r.Context(), `
		WITH sets AS (
			SELECT s.exercise_id, s.weight_g, s.reps, w.completed_at, w.id AS workout_id
			FROM workouts w JOIN workout_sets s ON s.workout_id = w.id
			WHERE w.user_id = $1::uuid AND w.status = 'completed'
		), best AS (
			SELECT DISTINCT ON (exercise_id) exercise_id, weight_g, reps, completed_at
			FROM sets ORDER BY exercise_id, weight_g DESC, reps DESC, completed_at
		), last AS (
			SELECT exercise_id, max(completed_at) AS last_at, count(DISTINCT workout_id) AS n FROM sets GROUP BY exercise_id
		)
		SELECT b.exercise_id, e.name, coalesce(e.muscle_group, ''), b.weight_g, b.reps, b.completed_at, l.last_at, l.n
		FROM best b JOIN last l USING (exercise_id) JOIN exercises e ON e.id = b.exercise_id
		ORDER BY l.last_at DESC, e.name`, uid)
	if err != nil {
		httpx.InternalError(w, "records: query", err)
		return
	}
	defer rows.Close()
	out := []ExerciseRecord{}
	for rows.Next() {
		var er ExerciseRecord
		var at, last time.Time
		if err := rows.Scan(&er.ExerciseID, &er.Name, &er.MuscleGroup, &er.WeightG, &er.Reps, &at, &last, &er.Sessions); err != nil {
			httpx.InternalError(w, "records: scan", err)
			return
		}
		er.Date = at.In(h.Cfg.Location).Format(time.DateOnly)
		er.LastDate = last.In(h.Cfg.Location).Format(time.DateOnly)
		out = append(out, er)
	}
	if err := rows.Err(); err != nil {
		httpx.InternalError(w, "records: rows", err)
		return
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
