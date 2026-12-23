// Package workout runs a training session: start the next day's workout with the engine's plan,
// log sets, and complete it, returning what changes next time. Every query is scoped to the
// session user; another user's workout is indistinguishable from a missing one (404).
package workout

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/analytics"
	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/config"
	"github.com/sudhanshubhushan4535/calmfit/internal/events"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/outbox"
	"github.com/sudhanshubhushan4535/calmfit/internal/program"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
)

const (
	statusInProgress = "in_progress"
	statusCompleted  = "completed"

	maxBodyBytes = 4 << 10
	maxWeightG   = progression.MaxWeightG
	maxRestS     = 600 // a longer gap is a break, not a rest (D64)
)

// Error codes returned as {"error": code}.
const (
	errOnboardingRequired = "onboarding_required"
	errWorkoutNotFound    = "workout_not_found"
	errExerciseNotFound   = "exercise_not_in_workout"
	errWorkoutCompleted   = "workout_completed"
	errNeedsUsualWeight   = "needs_usual_weight"
	errSetsAlreadyLogged  = "sets_already_logged"
	errHasHistory         = "exercise_has_history"
	errNoSetsLogged       = "no_sets_logged"
)

// Handler serves the workout endpoints.
type Handler struct {
	DB  *pgxpool.Pool
	Cfg config.Config    // timezone for local dates and Mon–Sun weeks
	Now func() time.Time // nil means time.Now
	// Voice enables POST /workouts/{id}/voice/parse; nil means the route doesn't exist (404).
	Voice *Voice
}

// Register adds the routes; every route is wrapped in requireUser.
// POSTs without a body (start, complete) rely on the SameSite=Lax session cookie against cross-site posts.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /workouts/next", requireUser(http.HandlerFunc(h.next)))
	mux.Handle("POST /workouts/start", requireUser(http.HandlerFunc(h.start)))
	mux.Handle("POST /workouts/skip", requireUser(http.HandlerFunc(h.skipDay)))
	mux.Handle("POST /workouts/{id}/exercises/{exerciseID}/cold-start", requireUser(http.HandlerFunc(h.coldStart)))
	mux.Handle("POST /workouts/{id}/exercises/{exerciseID}/later", requireUser(http.HandlerFunc(h.later)))
	mux.Handle("POST /workouts/{id}/exercises/{exerciseID}/swap", requireUser(http.HandlerFunc(h.swap)))
	mux.Handle("POST /workouts/{id}/sets", requireUser(http.HandlerFunc(h.logSet)))
	mux.Handle("POST /workouts/{id}/complete", requireUser(http.HandlerFunc(h.complete)))
	mux.Handle("DELETE /workouts/{id}", requireUser(http.HandlerFunc(h.deleteWorkout)))
	mux.Handle("GET /review/weekly", requireUser(http.HandlerFunc(h.weeklyReview)))
	mux.Handle("GET /progress/weekly", requireUser(http.HandlerFunc(h.weeklyProgress)))
	mux.Handle("GET /progress/strength", requireUser(http.HandlerFunc(h.strengthIndex)))
	mux.Handle("GET /progress/{exerciseID}", requireUser(http.HandlerFunc(h.exerciseProgress)))
	mux.Handle("GET /exercises/{id}/history", requireUser(http.HandlerFunc(h.exerciseHistory)))
	mux.Handle("GET /workouts/recent", requireUser(http.HandlerFunc(h.recentWorkouts)))
	mux.Handle("GET /records", requireUser(http.HandlerFunc(h.allRecords)))
	mux.Handle("GET /week", requireUser(http.HandlerFunc(h.week)))
	if h.Voice != nil {
		mux.Handle("POST /workouts/{id}/voice/parse", requireUser(http.HandlerFunc(h.voiceParse)))
	}
}

// LoggedSet is one logged working set.
type LoggedSet struct {
	SetNumber int       `json:"set_number"`
	WeightG   int       `json:"weight_g"`
	Reps      int       `json:"reps"` // 0 for a timed or distance set (R19)
	DurationS int       `json:"duration_s,omitempty"`
	DistanceM int       `json:"distance_m,omitempty"`
	LoggedAt  time.Time `json:"logged_at"`
	RestS     *int      `json:"rest_s"` // rest before this set, seconds; nil = not measured (D64)
}

// Exercise is one exercise in a workout or a preview.
type Exercise struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	TargetMuscle string `json:"target_muscle"`
	MovementType string `json:"movement_type"`
	Equipment    string `json:"equipment"`
	RepScheme    string `json:"rep_scheme"`
	WeightStepG  int    `json:"weight_step_g"`
	RepTargets   []int  `json:"rep_targets"`
	MuscleGroup  string `json:"muscle_group"`
	Measure      string `json:"measure"` // reps, time or distance (R19)
	// Mode is "auto" (the engine, R1–R17), "custom" (a routine's sets × rep range, R18) or "manual"
	// (a user's own exercise: no progression, last numbers only).
	Mode         string                    `json:"mode"`
	Prescription *progression.Prescription `json:"prescription"` // nil in auto mode
	PlannedSets  int                       `json:"planned_sets"`
	RestS        int                       `json:"rest_s"`
	Own          bool                      `json:"own"`
	SwappedFrom  string                    `json:"swapped_from"` // the routine's exercise this one replaced today; "" if none (D64)
	Image        string                    `json:"image"`        // "" when the exercise has no photo
	// NeedsUsualWeight is true when there is no history and no cold-start answer yet (Plan is nil).
	NeedsUsualWeight bool              `json:"needs_usual_weight"`
	Plan             *progression.Plan `json:"plan"`
	Sets             []LoggedSet       `json:"sets"`
	// Remaining is the targets for the sets not yet logged (R10); empty once completed.
	Remaining []progression.Target `json:"remaining"`
	// Next is next time's plan, once every planned set is logged in an open workout (D83).
	Next *progression.Plan `json:"next,omitempty"`
}

// Workout is a started or completed workout.
type Workout struct {
	ID          string     `json:"id"`
	TemplateID  string     `json:"template_id"` // "" for a custom routine's workout
	RoutineID   *string    `json:"routine_id"`  // nil for the built-in routine
	RoutineName string     `json:"routine_name"`
	Day         string     `json:"day"`
	DayIndex    int        `json:"day_index"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Exercises   []Exercise `json:"exercises"`
}

// Preview is the response of GET /workouts/next.
type Preview struct {
	TemplateID  string  `json:"template_id"` // "" when a custom routine is active
	RoutineID   *string `json:"routine_id"`  // nil = the built-in routine
	RoutineName string  `json:"routine_name"`
	Day         string  `json:"day"`
	DayIndex    int     `json:"day_index"`
	DayCount    int     `json:"day_count"`
	// InProgressWorkoutID is set when a workout is already started; POST /workouts/start resumes it.
	InProgressWorkoutID *string    `json:"in_progress_workout_id"`
	Exercises           []Exercise `json:"exercises"`
	// Buildup is the routine's build-up stage (D79); nil when it is off. While it caps, every
	// exercise's planned sets are already capped.
	Buildup *progression.BuildupStage `json:"buildup"`
	// UsualMin is how long this day usually takes the user (D83); 0 until there are 3 workouts of it.
	UsualMin int `json:"usual_min"`
}

// SessionResult is what was prescribed and what was done for one exercise.
type SessionResult struct {
	Plan progression.Plan  `json:"plan"`
	Done []progression.Set `json:"done"`
}

// SummaryExercise compares this session with the next one for an exercise.
type SummaryExercise struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Skipped     bool              `json:"skipped"`
	ThisSession *SessionResult    `json:"this_session"`
	Next        *progression.Plan `json:"next"`    // Next.Summary is the why
	VsLast      *VsLast           `json:"vs_last"` // nil the first time (D58)
}

// Summary is the "next time" screen returned by POST /workouts/{id}/complete.
type Summary struct {
	WorkoutID   string            `json:"workout_id"`
	RoutineName string            `json:"routine_name"`
	Day         string            `json:"day"`
	DayIndex    int               `json:"day_index"`
	StartedAt   time.Time         `json:"started_at"`
	CompletedAt time.Time         `json:"completed_at"`
	Exercises   []SummaryExercise `json:"exercises"`
	Stats       Stats             `json:"stats"`
	Records     []NewRecord       `json:"records"`     // records set in this workout (D56)
	VsLastDay   *DayChange        `json:"vs_last_day"` // nil without an earlier same-day workout (D58)
	Week        *WeekTarget       `json:"week"`        // as of the completion date
}

func newExercise(sl slot, plan *progression.Plan) (Exercise, error) {
	x := sl.X
	ex := Exercise{
		ID: x.Cfg.ExerciseID, Name: x.Name, TargetMuscle: x.TargetMuscle, MovementType: x.MovementType,
		Equipment: x.Cfg.Equipment, RepScheme: string(x.Cfg.Scheme), WeightStepG: x.Cfg.WeightStepG,
		MuscleGroup: x.MuscleGroup, Measure: string(x.Measure), Image: x.Image, Prescription: sl.Rx, PlannedSets: sl.plannedSets(), RestS: sl.RestS, Own: x.Own,
		NeedsUsualWeight: plan == nil, Plan: plan, Sets: []LoggedSet{}, Remaining: []progression.Target{},
	}
	switch {
	case x.Timed(): // R19: the plan's durations or distances are the targets
		ex.Mode, ex.RepTargets = "timed", []int{}
	case sl.Rx == nil:
		targets, err := progression.TargetsFor(x.Cfg.Scheme, x.Cfg.RepStep, false, sl.autoN())
		if err != nil {
			return Exercise{}, fmt.Errorf("rep targets for %s: %w", x.Cfg.ExerciseID, err)
		}
		ex.Mode, ex.RepTargets = "auto", targets
	default:
		ex.Mode = "custom"
		if x.Own {
			ex.Mode = "manual"
		}
		for range sl.Rx.Sets {
			ex.RepTargets = append(ex.RepTargets, sl.Rx.RepsLow)
		}
	}
	return ex, nil
}

// nextDay reads the user's active routine and the slots of the day after its last completed one:
// the built-in template (user_programs) or a custom routine (routines, D55). Each routine keeps its
// own position, so switching never resets either. Pass lock=true inside a transaction to serialize
// start/complete per user. ok=false means not onboarded.
func nextDay(ctx context.Context, q querier, uid string, lock bool) (p Preview, slots []slot, ok bool, err error) {
	sql := `
		SELECT up.template_id, up.last_completed_index, pt.days, pt.name, up.active_routine_id::text
		FROM user_programs up JOIN program_templates pt ON pt.id = up.template_id
		WHERE up.user_id = $1::uuid`
	if lock {
		sql += ` FOR UPDATE OF up`
	}
	var last int
	var days []string
	err = q.QueryRow(ctx, sql, uid).Scan(&p.TemplateID, &last, &days, &p.RoutineName, &p.RoutineID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preview{}, nil, false, nil
	}
	if err != nil {
		return Preview{}, nil, false, fmt.Errorf("load program: %w", err)
	}

	var rows pgx.Rows
	if p.RoutineID == nil {
		// Rotation is purely sequential; days_per_week doesn't affect which day comes next.
		p.DayIndex = program.NextDayIndex(last, len(days))
		p.Day, p.DayCount = days[p.DayIndex], len(days)
		rows, err = q.Query(ctx, `
			SELECT `+exerciseCols+`, NULL::int, NULL::int, NULL::int, NULL::int, NULL::int
			FROM template_exercises te JOIN exercises e ON e.id = te.exercise_id
			WHERE te.template_id = $1 AND te.day = $2
			ORDER BY te.position`, p.TemplateID, p.Day)
	} else {
		p.TemplateID = ""
		err = q.QueryRow(ctx, `
			SELECT r.name, r.last_completed_index, array_agg(d.name ORDER BY d.position)
			FROM routines r JOIN routine_days d ON d.routine_id = r.id
			WHERE r.id = $1::uuid AND r.user_id = $2::uuid
			GROUP BY r.id`, *p.RoutineID, uid).Scan(&p.RoutineName, &last, &days)
		if err != nil {
			return Preview{}, nil, false, fmt.Errorf("load routine: %w", err)
		}
		p.DayIndex = program.NextDayIndex(last, len(days))
		p.Day, p.DayCount = days[p.DayIndex], len(days)
		rows, err = q.Query(ctx, `
			SELECT `+exerciseCols+`, re.sets, re.reps_low, re.reps_high, re.auto_sets, re.rest_s
			FROM routine_exercises re JOIN exercises e ON e.id = re.exercise_id
			WHERE re.routine_id = $1::uuid AND re.day_position = $2
			ORDER BY re.position`, *p.RoutineID, p.DayIndex)
	}
	if err != nil {
		return Preview{}, nil, false, fmt.Errorf("load day slots: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sets, low, high, auto, rest *int
		x, err := scanExercise(rows, &sets, &low, &high, &auto, &rest)
		if err != nil {
			return Preview{}, nil, false, fmt.Errorf("scan slot: %w", err)
		}
		sl := slot{X: x, Rx: rxFrom(sets, low, high), AutoSets: autoFrom(auto), RestS: x.RestS}
		if rest != nil {
			sl.RestS = *rest
		}
		slots = append(slots, sl)
	}
	if err := rows.Err(); err != nil {
		return Preview{}, nil, false, fmt.Errorf("iterate slots: %w", err)
	}
	rows.Close()
	if p.RoutineID != nil {
		done, err := routine.BuildupDone(ctx, q, uid, *p.RoutineID)
		if err != nil {
			return Preview{}, nil, false, err
		}
		if n, on := done[*p.RoutineID]; on {
			b := progression.Buildup(n, p.DayCount)
			p.Buildup = &b
			for i := range slots {
				slots[i] = capSets(slots[i], b)
			}
		}
	}
	return p, slots, true, nil
}

// capSets limits a slot's sets to the build-up round's cap (D79): auto and custom slots alike. The
// rep range is kept, so a custom slot's progression carries on (R18 compares rep ranges only).
func capSets(sl slot, b progression.BuildupStage) slot {
	if sl.Rx != nil {
		if n := b.Cap(sl.Rx.Sets); n != sl.Rx.Sets {
			rx := *sl.Rx
			rx.Sets = n
			sl.Rx = &rx
		}
		return sl
	}
	sl.AutoSets = b.Cap(sl.autoN())
	return sl
}

func (h *Handler) next(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	p, ok, err := preview(r.Context(), h.DB, uid, usualWeights(r))
	if err != nil {
		httpx.InternalError(w, "workout: next", err)
		return
	}
	if !ok {
		httpx.WriteError(w, http.StatusConflict, errOnboardingRequired)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// Next builds the "your next workout" preview with the engine's plan for each exercise, exactly as
// GET /workouts/next returns it. The reminder sender uses it too, so a reminder can never disagree
// with the app. ok=false means the user isn't onboarded.
func Next(ctx context.Context, q querier, uid string) (Preview, bool, error) {
	return preview(ctx, q, uid, false)
}

// usualWeights reports ?weights=usual: plan this workout without easing off after a break (D81).
func usualWeights(r *http.Request) bool { return r.URL.Query().Get("weights") == "usual" }

func preview(ctx context.Context, q querier, uid string, usual bool) (Preview, bool, error) {
	p, xs, ok, err := nextDay(ctx, q, uid, false)
	if err != nil || !ok {
		return Preview{}, ok, err
	}
	var inProgress string
	err = q.QueryRow(ctx, `SELECT id::text FROM workouts WHERE user_id = $1::uuid AND status = 'in_progress'`, uid).Scan(&inProgress)
	switch {
	case err == nil:
		p.InProgressWorkoutID = &inProgress
	case !errors.Is(err, pgx.ErrNoRows):
		return Preview{}, false, fmt.Errorf("in-progress lookup: %w", err)
	}

	if p.UsualMin, err = usualMinutes(ctx, q, uid, p.RoutineID, p.DayIndex); err != nil {
		return Preview{}, false, err
	}
	p.Exercises = []Exercise{}
	for _, sl := range xs {
		sl, plan, err := planSlot(ctx, q, uid, sl, usual)
		if err != nil {
			return Preview{}, false, fmt.Errorf("preview plan: %w", err)
		}
		ex, err := newExercise(sl, plan)
		if err != nil {
			return Preview{}, false, fmt.Errorf("preview exercise: %w", err)
		}
		if plan != nil {
			ex.Remaining = plan.Sets
		}
		p.Exercises = append(p.Exercises, ex)
	}
	return p, true, nil
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()

	var id string
	created := false
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		// Locking the program row serializes concurrent starts (and start vs complete) for this user.
		p, xs, ok, err := nextDay(ctx, tx, uid, true)
		if err != nil {
			return err
		}
		if !ok {
			return errOnboarding
		}
		err = tx.QueryRow(ctx, `SELECT id::text FROM workouts WHERE user_id = $1::uuid AND status = 'in_progress'`, uid).Scan(&id)
		if err == nil {
			return nil // idempotent: resume the open workout
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("in-progress lookup: %w", err)
		}

		var template *string
		if p.RoutineID == nil {
			template = &p.TemplateID
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO workouts (user_id, template_id, routine_id, routine_name, day, day_index, status)
			VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, 'in_progress') RETURNING id::text`,
			uid, template, p.RoutineID, p.RoutineName, p.Day, p.DayIndex).Scan(&id); err != nil {
			return fmt.Errorf("insert workout: %w", err)
		}
		for pos, sl := range xs {
			sl, plan, err := planSlot(ctx, tx, uid, sl, usualWeights(r))
			if err != nil {
				return err
			}
			var sets, low, high *int
			if sl.Rx != nil {
				sets, low, high = &sl.Rx.Sets, &sl.Rx.RepsLow, &sl.Rx.RepsHigh
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO workout_exercises (workout_id, exercise_id, position, plan, sets, reps_low, reps_high, auto_sets, rest_s)
				VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
				id, sl.X.Cfg.ExerciseID, pos, plan, sets, low, high, sl.autoCol(), sl.RestS); err != nil {
				return fmt.Errorf("insert workout exercise %s: %w", sl.X.Cfg.ExerciseID, err)
			}
		}
		created = true
		return nil
	})
	if errors.Is(err, errOnboarding) {
		httpx.WriteError(w, http.StatusConflict, errOnboardingRequired)
		return
	}
	if err != nil {
		httpx.InternalError(w, "workout: start", err)
		return
	}

	wo, _, err := loadWorkout(ctx, h.DB, uid, id)
	if err != nil {
		httpx.InternalError(w, "workout: load started workout", err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, wo)
}

var errOnboarding = errors.New("workout: onboarding required")

// apiError is a client-facing failure raised inside a transaction.
type apiError struct {
	status int
	code   string
}

func (e apiError) Error() string { return e.code }

// writeTxError maps a transaction error to a response.
func writeTxError(w http.ResponseWriter, op string, err error) {
	var ae apiError
	switch {
	case errors.As(err, &ae):
		httpx.WriteError(w, ae.status, ae.code)
	case errors.Is(err, errNotFound):
		httpx.WriteError(w, http.StatusNotFound, errWorkoutNotFound)
	default:
		httpx.InternalError(w, op, err)
	}
}

// decodeJSON decodes a JSON body capped at maxBodyBytes (see httpx.DecodeJSON).
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return httpx.DecodeJSON(w, r, maxBodyBytes, v)
}

// lockOpenExercise locks the user's workout, checks it is still open and contains the exercise,
// and returns the exercise's stored plan (nil before a cold-start answer) and its slot's prescription
// (Rx nil = engine, with AutoSets sets).
func lockOpenExercise(ctx context.Context, tx pgx.Tx, uid, id, exerciseID string) (*progression.Plan, slot, error) {
	lw, err := lockWorkout(ctx, tx, uid, id)
	if err != nil {
		return nil, slot{}, err
	}
	if lw.Status != statusInProgress {
		return nil, slot{}, apiError{http.StatusConflict, errWorkoutCompleted}
	}
	var plan *progression.Plan
	var sets, low, high, auto *int
	err = tx.QueryRow(ctx, `
		SELECT plan, sets, reps_low, reps_high, auto_sets FROM workout_exercises WHERE workout_id = $1::uuid AND exercise_id = $2`,
		id, exerciseID).Scan(&plan, &sets, &low, &high, &auto)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, slot{}, apiError{http.StatusNotFound, errExerciseNotFound}
	}
	if err != nil {
		return nil, slot{}, fmt.Errorf("load workout exercise: %w", err)
	}
	return plan, slot{Rx: rxFrom(sets, low, high), AutoSets: autoFrom(auto)}, nil
}

// writeExercise responds with one exercise's current view (sets and remaining targets).
func (h *Handler) writeExercise(w http.ResponseWriter, ctx context.Context, uid, id, exerciseID, op string) {
	wo, _, err := loadWorkout(ctx, h.DB, uid, id)
	if err != nil {
		httpx.InternalError(w, op, err)
		return
	}
	for _, ex := range wo.Exercises {
		if ex.ID == exerciseID {
			httpx.WriteJSON(w, http.StatusOK, ex)
			return
		}
	}
	httpx.InternalError(w, op, fmt.Errorf("exercise %s vanished from workout %s", exerciseID, id))
}

func (h *Handler) coldStart(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id, exerciseID := r.PathValue("id"), r.PathValue("exerciseID")

	var body struct {
		UsualKg  *float64 `json:"usual_kg"`
		DontKnow bool     `json:"dont_know"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var cold progression.ColdStart
	switch {
	case body.DontKnow && body.UsualKg == nil:
		cold.DontKnow = true
	case !body.DontKnow && body.UsualKg != nil && *body.UsualKg > 0 && *body.UsualKg*1000 <= maxWeightG:
		cold.UsualWeightG = int(math.Round(*body.UsualKg * 1000))
	default:
		httpx.WriteError(w, http.StatusBadRequest, `send either {"usual_kg": <kg, 0–1000>} or {"dont_know": true}`)
		return
	}

	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		_, sl, err := lockOpenExercise(ctx, tx, uid, id, exerciseID)
		if err != nil {
			return err
		}
		rx := sl.Rx
		var logged bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM workout_sets WHERE workout_id = $1::uuid AND exercise_id = $2)`,
			id, exerciseID).Scan(&logged); err != nil {
			return fmt.Errorf("check sets: %w", err)
		}
		if logged {
			return apiError{http.StatusConflict, errSetsAlreadyLogged}
		}
		x, err := scanExercise(tx.QueryRow(ctx, `SELECT `+exerciseCols+` FROM exercises e WHERE e.id = $1`, exerciseID))
		if err != nil {
			return fmt.Errorf("load exercise: %w", err)
		}
		var plan progression.Plan
		if rx != nil { // custom prescription: only when the exercise has never been done (R18)
			last, err := lastSession(ctx, tx, uid, exerciseID, nil, nil)
			if err != nil {
				return err
			}
			if last != nil || x.Own {
				return apiError{http.StatusConflict, errHasHistory}
			}
			plan, err = progression.NextCustom(*rx, x.Cfg.WeightStepG, x.Cfg.Equipment, nil, cold)
			if errors.Is(err, progression.ErrInvalidInput) {
				return apiError{http.StatusBadRequest, err.Error()}
			}
			if err != nil {
				return fmt.Errorf("progression.NextCustom cold start: %w", err)
			}
			_, err = tx.Exec(ctx, `UPDATE workout_exercises SET plan = $3 WHERE workout_id = $1::uuid AND exercise_id = $2`,
				id, exerciseID, plan)
			return err
		}
		hist, err := history(ctx, tx, uid, exerciseID, nil)
		if err != nil {
			return err
		}
		if len(hist) > 0 {
			return apiError{http.StatusConflict, errHasHistory}
		}
		plan, err = progression.NextSets(x.Cfg, sl.autoN(), nil, cold)
		if errors.Is(err, progression.ErrInvalidInput) {
			return apiError{http.StatusBadRequest, err.Error()}
		}
		if err != nil {
			return fmt.Errorf("progression.Next cold start: %w", err)
		}
		_, err = tx.Exec(ctx, `UPDATE workout_exercises SET plan = $3 WHERE workout_id = $1::uuid AND exercise_id = $2`,
			id, exerciseID, plan)
		return err
	})
	if err != nil {
		writeTxError(w, "workout: cold start", err)
		return
	}
	h.writeExercise(w, ctx, uid, id, exerciseID, "workout: cold start view")
}

// later ("do later") moves an exercise to the end of the user's open workout. Only this workout's
// order changes: the template and every plan are untouched. Moving the last exercise is a no-op,
// so the call is idempotent. The moved row gets max(position)+1; reads only ORDER BY position, so
// gaps are harmless, and moving a single row can't collide with UNIQUE (workout_id, position).
func (h *Handler) later(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id, exerciseID := r.PathValue("id"), r.PathValue("exerciseID")

	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if _, _, err := lockOpenExercise(ctx, tx, uid, id, exerciseID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE workout_exercises we
			SET position = m.max_pos + 1
			FROM (SELECT max(position) AS max_pos FROM workout_exercises WHERE workout_id = $1::uuid) m
			WHERE we.workout_id = $1::uuid AND we.exercise_id = $2 AND we.position < m.max_pos`,
			id, exerciseID)
		if err != nil {
			return fmt.Errorf("move exercise: %w", err)
		}
		return nil
	})
	if err != nil {
		writeTxError(w, "workout: do later", err)
		return
	}
	wo, _, err := loadWorkout(ctx, h.DB, uid, id)
	if err != nil {
		httpx.InternalError(w, "workout: do later view", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wo)
}

func (h *Handler) logSet(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")

	var body struct {
		ExerciseID string `json:"exercise_id"`
		SetNumber  int    `json:"set_number"`
		WeightG    int    `json:"weight_g"`
		Reps       int    `json:"reps"`
		DurationS  *int   `json:"duration_s"` // a timed exercise's set (R19), seconds; reps 0 or omitted
		DistanceM  *int   `json:"distance_m"` // a distance exercise's set (R19), metres; reps 0 or omitted
		RestS      *int   `json:"rest_s"`     // rest since the previous set of this exercise, measured by the app
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	switch {
	case body.ExerciseID == "":
		httpx.WriteError(w, http.StatusBadRequest, "exercise_id is required")
		return
	case body.SetNumber < 1 || body.SetNumber > progression.MaxCustomSets:
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("set_number must be 1–%d", progression.MaxCustomSets))
		return
	case body.WeightG < 0 || body.WeightG > maxWeightG:
		httpx.WriteError(w, http.StatusBadRequest, "weight_g must be ≥ 0 and at most 1000 kg")
		return
	case body.Reps < 0 || body.Reps > progression.MaxReps:
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("reps must be %d–%d", progression.MinReps, progression.MaxReps))
		return
	case body.DurationS != nil && (*body.DurationS < 1 || *body.DurationS > progression.MaxDurationS):
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("duration_s must be 1–%d", progression.MaxDurationS))
		return
	case body.DistanceM != nil && (*body.DistanceM < 1 || *body.DistanceM > progression.MaxDistanceM):
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("distance_m must be 1–%d", progression.MaxDistanceM))
		return
	case body.RestS != nil && (*body.RestS < 0 || *body.RestS > maxRestS):
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("rest_s must be 0–%d", maxRestS))
		return
	}
	if body.SetNumber == 1 {
		body.RestS = nil // nothing before set 1 to rest from
	}

	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		plan, sl, err := lockOpenExercise(ctx, tx, uid, id, body.ExerciseID)
		if err != nil {
			return err
		}
		rx := sl.Rx
		if plan == nil {
			return apiError{http.StatusConflict, errNeedsUsualWeight}
		}
		var measure progression.Measure
		if err := tx.QueryRow(ctx, `SELECT measure FROM exercises WHERE id = $1`, body.ExerciseID).Scan(&measure); err != nil {
			return fmt.Errorf("exercise measure: %w", err)
		}
		if msg := measureError(measure, body.Reps, body.DurationS, body.DistanceM); msg != "" {
			return apiError{http.StatusBadRequest, msg}
		}
		if n := sl.plannedSets(); body.SetNumber > n {
			return apiError{http.StatusBadRequest, fmt.Sprintf("set_number must be 1–%d", n)}
		}
		if rx == nil && measure == progression.MeasureReps && body.WeightG == 0 { // the engine needs a real weight (R15); 0 kg is bodyweight
			return apiError{http.StatusBadRequest, "weight_g must be > 0 and at most 1000 kg"}
		}
		// Sets are contiguous from 1, so the done list handed to AdjustInSession is always a prefix.
		if body.SetNumber > 1 {
			var prevLogged bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM workout_sets WHERE workout_id = $1::uuid AND exercise_id = $2 AND set_number = $3)`,
				id, body.ExerciseID, body.SetNumber-1).Scan(&prevLogged); err != nil {
				return fmt.Errorf("check previous set: %w", err)
			}
			if !prevLogged {
				return apiError{http.StatusBadRequest, fmt.Sprintf("log set %d first", body.SetNumber-1)}
			}
		}
		// Upsert: a retry or an edit of the same set never creates a second row. An edit sends no
		// rest, so the measured one is kept.
		_, err = tx.Exec(ctx, `
			INSERT INTO workout_sets (workout_id, exercise_id, set_number, weight_g, reps, duration_s, distance_m, rest_s)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (workout_id, exercise_id, set_number)
			DO UPDATE SET weight_g = EXCLUDED.weight_g, reps = EXCLUDED.reps, duration_s = EXCLUDED.duration_s,
			              distance_m = EXCLUDED.distance_m, logged_at = now(),
			              rest_s = coalesce(EXCLUDED.rest_s, workout_sets.rest_s)`,
			id, body.ExerciseID, body.SetNumber, body.WeightG, body.Reps, body.DurationS, body.DistanceM, body.RestS)
		return err
	})
	if err != nil {
		writeTxError(w, "workout: log set", err)
		return
	}
	h.writeExercise(w, ctx, uid, id, body.ExerciseID, "workout: log set view")
}

// measureError checks that a set records exactly what its exercise measures (R19): reps 1–50 for a
// reps exercise, a duration for a timed one, a distance for a distance one. "" when it does.
func measureError(m progression.Measure, reps int, durationS, distanceM *int) string {
	switch m {
	case progression.MeasureTime:
		if durationS == nil || reps != 0 || distanceM != nil {
			return "this exercise is timed: send duration_s (seconds), not reps or distance"
		}
	case progression.MeasureDistance:
		if distanceM == nil || reps != 0 || durationS != nil {
			return "this exercise is measured by distance: send distance_m (metres), not reps or time"
		}
	default:
		if reps < progression.MinReps || durationS != nil || distanceM != nil {
			return fmt.Sprintf("reps must be %d–%d", progression.MinReps, progression.MaxReps)
		}
	}
	return ""
}

func (h *Handler) complete(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")

	var sum Summary
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		// Lock order program row -> workout row, same as start, so the two can't deadlock.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM user_programs WHERE user_id = $1::uuid FOR UPDATE`, uid); err != nil {
			return fmt.Errorf("lock program: %w", err)
		}
		lw, err := lockWorkout(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if lw.Status == statusInProgress {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM workout_sets WHERE workout_id = $1::uuid`, id).Scan(&n); err != nil {
				return fmt.Errorf("count sets: %w", err)
			}
			if n == 0 {
				return apiError{http.StatusConflict, errNoSetsLogged}
			}
			ev := events.WorkoutLogged{WorkoutID: id}
			if err := tx.QueryRow(ctx, `
				UPDATE workouts SET status = 'completed', completed_at = now() WHERE id = $1::uuid
				RETURNING day, completed_at`, id).Scan(&ev.Day, &ev.CompletedAt); err != nil {
				return fmt.Errorf("mark completed: %w", err)
			}
			// SET, never increment: replaying a completion can't skip a day. The workout advances the
			// routine it belongs to, even if another routine became active meanwhile.
			switch {
			case lw.RoutineID != nil:
				if _, err := tx.Exec(ctx, `
					UPDATE routines SET last_completed_index = $3, updated_at = now() WHERE id = $2::uuid AND user_id = $1::uuid`,
					uid, *lw.RoutineID, lw.DayIndex); err != nil {
					return fmt.Errorf("advance routine: %w", err)
				}
			case lw.Template != nil:
				if _, err := tx.Exec(ctx, `
					UPDATE user_programs SET last_completed_index = $2, updated_at = now() WHERE user_id = $1::uuid`,
					uid, lw.DayIndex); err != nil {
					return fmt.Errorf("advance program: %w", err)
				}
			}

			// The workout.logged event commits if and only if the completion does. It is written
			// once: only on the in_progress -> completed transition.
			if ev.Sets, err = loggedSets(ctx, tx, id); err != nil {
				return err
			}
			if err := outbox.Enqueue(ctx, tx, uid, events.TypeWorkoutLogged, events.V1, ev); err != nil {
				return err
			}
			// Analytics (D48), also only on the transition: count includes this workout.
			var completed int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM workouts WHERE user_id = $1::uuid AND status = 'completed'`, uid).Scan(&completed); err != nil {
				return fmt.Errorf("count completed: %w", err)
			}
			for _, name := range analytics.WorkoutEvents(completed) {
				if err := analytics.Record(ctx, tx, uid, name); err != nil {
					return err
				}
			}
		}
		// Already completed: no writes; the summary is recomputed and is the same (history is bounded by completed_at).
		sum, err = summarize(ctx, tx, h.Cfg, uid, id)
		return err
	})
	if err != nil {
		writeTxError(w, "workout: complete", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sum)
}

// deleteWorkout removes one completed workout from history (D70): its exercises and sets cascade.
// Records, the strength index and the engine's next weights are read from what's left, so they
// follow at once. The worker takes it out of weekly_stats through a workout.deleted event, written
// in the same transaction. The routine's next day is not rewound. An in-progress workout answers
// 409: it is ended from the workout screen, not deleted from history.
func (h *Handler) deleteWorkout(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		lw, err := lockWorkout(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if lw.Status != statusCompleted {
			return apiError{http.StatusConflict, errWorkoutInProgress}
		}
		ev := events.WorkoutDeleted{WorkoutID: id}
		if err := tx.QueryRow(ctx, `SELECT completed_at FROM workouts WHERE id = $1::uuid`, id).Scan(&ev.CompletedAt); err != nil {
			return fmt.Errorf("read completed_at: %w", err)
		}
		if ev.Sets, err = loggedSets(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM workouts WHERE id = $1::uuid AND user_id = $2::uuid`, id, uid); err != nil {
			return fmt.Errorf("delete workout: %w", err)
		}
		return outbox.Enqueue(ctx, tx, uid, events.TypeWorkoutDeleted, events.V1, ev)
	})
	if err != nil {
		writeTxError(w, "workout: delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// summarize builds the "next time" screen: per exercise, this session vs the engine's next plan.
func summarize(ctx context.Context, q querier, cfg config.Config, uid, id string) (Summary, error) {
	wo, infos, err := loadWorkout(ctx, q, uid, id)
	if err != nil {
		return Summary{}, err
	}
	if wo.CompletedAt == nil {
		return Summary{}, fmt.Errorf("summarize: workout %s is not completed", id)
	}
	sum := Summary{WorkoutID: wo.ID, RoutineName: wo.RoutineName, Day: wo.Day, DayIndex: wo.DayIndex,
		StartedAt: wo.StartedAt, CompletedAt: *wo.CompletedAt, Exercises: []SummaryExercise{}, Stats: stats(wo)}
	recs, vs, err := exerciseInsights(ctx, q, cfg, uid, wo)
	if err != nil {
		return Summary{}, err
	}
	sum.Records = recs
	if sum.VsLastDay, err = dayChange(ctx, q, cfg, uid, wo, vs); err != nil {
		return Summary{}, err
	}
	wt, ok, err := weekTarget(ctx, q, cfg, uid, cfg.Today(*wo.CompletedAt))
	if err != nil {
		return Summary{}, err
	}
	if ok {
		sum.Week = &wt
	}
	for _, ex := range wo.Exercises {
		se := SummaryExercise{ID: ex.ID, Name: ex.Name, VsLast: vs[ex.ID]}
		if len(ex.Sets) == 0 || ex.Plan == nil {
			se.Skipped = true
			sum.Exercises = append(sum.Exercises, se)
			continue
		}
		se.ThisSession = &SessionResult{Plan: *ex.Plan, Done: done(ex.Sets)}
		next, err := planFor(ctx, q, uid, infos[ex.ID], wo.CompletedAt, true)
		if err != nil {
			return Summary{}, err
		}
		se.Next = next
		sum.Exercises = append(sum.Exercises, se)
	}
	return sum, nil
}
