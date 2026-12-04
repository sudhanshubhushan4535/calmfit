package workout

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/config"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/records"
)

// The Progress dashboard (D61): "am I getting stronger?". Read-only, computed on request from
// completed workouts and their logged sets, like D56: no new table, nothing to keep in sync, so
// swaps and history edits (D60) show up at once. Sets always belong to the exercise performed.

// dashboardWeeks is the overview's window: weekly charts and "improved" use the last 12 weeks.
const dashboardWeeks = 12

// WeekStat is one Mon–Sun local week of training.
type WeekStat struct {
	WeekStart string `json:"week_start"`
	Workouts  int    `json:"workouts"`
	Target    int    `json:"target"`
	Sets      int    `json:"sets"`
	VolumeG   int64  `json:"volume_g"` // Σ weight × reps of weighted sets
}

// ExerciseTrend is one exercise's first vs latest session in the window.
type ExerciseTrend struct {
	ExerciseID  string `json:"exercise_id"`
	Name        string `json:"name"`
	MuscleGroup string `json:"muscle_group"`
	Sessions    int    `json:"sessions"` // in the window
	records.SessionChange
}

// Overview is the response of GET /progress/overview.
type Overview struct {
	TotalWorkouts int    `json:"total_workouts"`
	TotalSets     int    `json:"total_sets"`
	TotalVolumeG  int64  `json:"total_volume_g"`
	BodyweightSet int    `json:"bodyweight_sets"` // logged at 0 kg: counted in sets, not in volume
	FirstDate     string `json:"first_date"`      // "" before the first workout
	Target        int    `json:"target"`          // days_per_week
	WindowWeeks   int    `json:"window_weeks"`
	// ActiveWeeks is how many of the window's weeks the user has had the app (since the first
	// workout), so a new user's average isn't diluted by weeks before they started.
	ActiveWeeks  int             `json:"active_weeks"`
	WeeksTrained int             `json:"weeks_trained"` // of ActiveWeeks, weeks with ≥ 1 workout
	Weeks        []WeekStat      `json:"weeks"`         // oldest first
	Improved     int             `json:"improved"`
	Held         int             `json:"held"`
	Lower        int             `json:"lower"`
	Trends       []ExerciseTrend `json:"trends"` // exercises with 2+ comparable sessions; biggest gain first
}

func (h *Handler) progressOverview(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ov, ok, err := overview(r.Context(), h.DB, h.Cfg, uid, h.today())
	if err != nil {
		httpx.InternalError(w, "progress: overview", err)
		return
	}
	if !ok {
		httpx.WriteError(w, http.StatusConflict, errOnboardingRequired)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ov)
}

func overview(ctx context.Context, q querier, cfg config.Config, uid string, today time.Time) (Overview, bool, error) {
	ov := Overview{WindowWeeks: dashboardWeeks, Trends: []ExerciseTrend{}}
	first := config.WeekStart(today).AddDate(0, 0, -7*(dashboardWeeks-1))
	counts, ok, err := weekCounts(ctx, q, cfg, uid, first, dashboardWeeks)
	if err != nil || !ok {
		return ov, ok, err
	}

	var firstAt *time.Time
	if err := q.QueryRow(ctx, `
		SELECT count(DISTINCT w.id), count(s.workout_id), coalesce(sum(s.weight_g::bigint * s.reps), 0),
		       count(s.workout_id) FILTER (WHERE s.weight_g = 0), min(w.completed_at)
		FROM workouts w LEFT JOIN workout_sets s ON s.workout_id = w.id
		WHERE w.user_id = $1::uuid AND w.status = 'completed'`, uid).
		Scan(&ov.TotalWorkouts, &ov.TotalSets, &ov.TotalVolumeG, &ov.BodyweightSet, &firstAt); err != nil {
		return ov, false, fmt.Errorf("totals: %w", err)
	}

	ov.Weeks = make([]WeekStat, len(counts))
	for i, c := range counts {
		ov.Weeks[i] = WeekStat{WeekStart: c.WeekStart, Workouts: c.Done, Target: c.Planned}
		ov.Target = c.Planned
	}
	if firstAt != nil {
		start := config.WeekStart(config.Date(firstAt.In(cfg.Location)))
		ov.FirstDate = firstAt.In(cfg.Location).Format(time.DateOnly)
		ov.ActiveWeeks = dashboardWeeks
		if start.After(first) {
			ov.ActiveWeeks = dashboardWeeks - int(start.Sub(first).Hours())/(7*24)
		}
		for _, wk := range ov.Weeks[dashboardWeeks-ov.ActiveWeeks:] {
			if wk.Workouts > 0 {
				ov.WeeksTrained++
			}
		}
	}

	// One pass over the window's sessions (one row per workout and exercise) gives weekly volume and
	// each exercise's sessions, oldest first.
	rows, err := q.Query(ctx, `
		SELECT s.exercise_id, e.name, coalesce(e.muscle_group, ''), w.completed_at,
		       array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number)
		FROM workouts w
		JOIN workout_sets s ON s.workout_id = w.id
		JOIN exercises e ON e.id = s.exercise_id
		WHERE w.user_id = $1::uuid AND w.status = 'completed' AND w.completed_at >= $2
		GROUP BY s.exercise_id, e.name, e.muscle_group, w.id, w.completed_at, w.started_at
		ORDER BY w.completed_at, w.started_at`, uid, cfg.StartOf(first))
	if err != nil {
		return ov, false, fmt.Errorf("window sessions: %w", err)
	}
	defer rows.Close()
	type ex struct {
		trend    ExerciseTrend
		sessions []records.Session
	}
	byID := map[string]*ex{}
	var order []string
	for rows.Next() {
		var id, name, group string
		var at time.Time
		var ws, rs []int
		if err := rows.Scan(&id, &name, &group, &at, &ws, &rs); err != nil {
			return ov, false, fmt.Errorf("scan window session: %w", err)
		}
		local := at.In(cfg.Location)
		s := records.Session{Date: local.Format(time.DateOnly)}
		i := int(config.WeekStart(config.Date(local)).Sub(first).Hours()) / (7 * 24)
		for k := range ws {
			s.Sets = append(s.Sets, records.Set{WeightG: ws[k], Reps: rs[k]})
			if i >= 0 && i < len(ov.Weeks) {
				ov.Weeks[i].Sets++
				ov.Weeks[i].VolumeG += int64(ws[k]) * int64(rs[k])
			}
		}
		e := byID[id]
		if e == nil {
			e = &ex{trend: ExerciseTrend{ExerciseID: id, Name: name, MuscleGroup: group}}
			byID[id] = e
			order = append(order, id)
		}
		e.sessions = append(e.sessions, s)
	}
	if err := rows.Err(); err != nil {
		return ov, false, fmt.Errorf("iterate window sessions: %w", err)
	}

	for _, id := range order {
		e := byID[id]
		span := records.Span(records.Points(e.sessions))
		if span == nil || !span.Comparable {
			continue
		}
		e.trend.SessionChange = *span
		e.trend.Sessions = len(e.sessions)
		switch span.Trend {
		case records.TrendUp:
			ov.Improved++
		case records.TrendDown:
			ov.Lower++
		default:
			ov.Held++
		}
		ov.Trends = append(ov.Trends, e.trend)
	}
	slices.SortStableFunc(ov.Trends, func(a, b ExerciseTrend) int {
		switch {
		case a.ChangePct > b.ChangePct:
			return -1
		case a.ChangePct < b.ChangePct:
			return 1
		}
		return 0
	})
	return ov, true, nil
}

// ExerciseDetail is the response of GET /exercises/{id}/progress.
type ExerciseDetail struct {
	ExerciseID  string `json:"exercise_id"`
	Name        string `json:"name"`
	MuscleGroup string `json:"muscle_group"`
	Image       string `json:"image"`
	// Weighted is true when any session had weight: the strength charts apply. Otherwise the
	// exercise is tracked by reps.
	Weighted bool                   `json:"weighted"`
	Points   []records.Point        `json:"points"` // every completed session, oldest first
	Records  records.PRs            `json:"records"`
	Latest   *records.SessionChange `json:"latest"` // latest vs previous session; nil with < 2
}

func (h *Handler) exerciseDetail(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	d := ExerciseDetail{ExerciseID: r.PathValue("id")}
	err := h.DB.QueryRow(ctx, `SELECT name, coalesce(muscle_group, ''), coalesce(image_paths[1], '') FROM exercises
		WHERE id = $1 AND (owner_id IS NULL OR owner_id = $2::uuid)`, d.ExerciseID, uid).Scan(&d.Name, &d.MuscleGroup, &d.Image)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, errExerciseUnknown)
		return
	}
	if err != nil {
		httpx.InternalError(w, "progress: exercise detail", err)
		return
	}
	all, err := sessionsOf(ctx, h.DB, h.Cfg, uid, d.ExerciseID, "", nil, 0) // newest first
	if err != nil {
		httpx.InternalError(w, "progress: exercise sessions", err)
		return
	}
	slices.Reverse(all)
	d.Points = records.Points(toRecordSessions(all))
	for _, p := range d.Points {
		d.Weighted = d.Weighted || p.Weighted
	}
	d.Records = records.Bests(d.Points)
	d.Latest = records.Latest(d.Points)
	httpx.WriteJSON(w, http.StatusOK, d)
}
