package workout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sudhanshubhushan4535/calmfit/internal/events"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
)

// querier is satisfied by both *pgxpool.Pool and pgx.Tx, so loaders work in and out of a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var errNotFound = errors.New("workout: not found")

// exerciseInfo is an exercise row: display fields plus its engine config.
type exerciseInfo struct {
	Name         string
	TargetMuscle string
	MovementType string
	MuscleGroup  string
	RestS        int                 // default rest between sets, seconds
	Own          bool                // a user's own exercise: no progression metadata (R18)
	Image        string              // first photo path, "" for none (the app draws a muscle-group tile)
	Measure      progression.Measure // reps, time or distance (R19)
	Cfg          progression.Config
}

// HasEngine reports whether the engine (R1–R17) has a config for this exercise.
func (x exerciseInfo) HasEngine() bool { return x.Cfg.Scheme != "" }

// Timed reports whether a set of this exercise is a duration or a distance, not reps (R19).
func (x exerciseInfo) Timed() bool { return x.Measure != progression.MeasureReps }

// repSetsOnly keeps weight × reps sets in a query over workout_sets s: strength, records, the weekly
// review and volume never compare a plank's seconds with a bench press (R19).
const repSetsOnly = `s.duration_s IS NULL AND s.distance_m IS NULL`

// exerciseCols must be scanned with scanExercise; the table alias is e. Engine columns are NULL for
// exercises without automatic progression (D55) and scan as zero values.
const exerciseCols = `e.id, e.name, coalesce(e.target_muscle, ''), coalesce(e.movement_type, ''), coalesce(e.equipment, ''),
	coalesce(e.muscle_size, ''), coalesce(e.rep_scheme, ''), coalesce(e.rep_step, 0), coalesce(e.weight_step_g, 0),
	coalesce(e.muscle_group, ''), e.default_rest_s, e.owner_id IS NOT NULL, coalesce(e.image_paths[1], ''), e.measure`

func scanExercise(row pgx.Row, extra ...any) (exerciseInfo, error) {
	var x exerciseInfo
	var size, scheme, measure string
	dest := append([]any{&x.Cfg.ExerciseID, &x.Name, &x.TargetMuscle, &x.MovementType, &x.Cfg.Equipment,
		&size, &scheme, &x.Cfg.RepStep, &x.Cfg.WeightStepG, &x.MuscleGroup, &x.RestS, &x.Own, &x.Image, &measure}, extra...)
	if err := row.Scan(dest...); err != nil {
		return exerciseInfo{}, err
	}
	x.Cfg.Size = progression.MuscleSize(size)
	x.Cfg.Movement = progression.Movement(x.MovementType)
	x.Cfg.Scheme = progression.RepScheme(scheme)
	x.Measure = progression.Measure(measure)
	return x, nil
}

// slot is one exercise of a day with its prescription. Rx nil means the engine's own (CalmFit auto).
type slot struct {
	X  exerciseInfo
	Rx *progression.Prescription
	// AutoSets is an auto slot's set count, 2–6 (D77); 0 = the engine's default 3.
	AutoSets int
	RestS    int
}

// autoFrom reads a nullable auto_sets column (NULL = the default 3).
func autoFrom(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// autoCol is the auto_sets column value for a slot: NULL for the default 3 or a custom slot.
func (sl slot) autoCol() *int {
	if sl.Rx != nil || sl.AutoSets == 0 || sl.AutoSets == progression.SetsPerExercise {
		return nil
	}
	n := sl.AutoSets
	return &n
}

// autoN is an auto slot's set count.
func (sl slot) autoN() int {
	if sl.AutoSets == 0 {
		return progression.SetsPerExercise
	}
	return sl.AutoSets
}

// rxFrom builds a prescription from nullable columns (NULL sets = the engine's).
func rxFrom(sets, low, high *int) *progression.Prescription {
	if sets == nil || low == nil || high == nil {
		return nil
	}
	return &progression.Prescription{Sets: *sets, RepsLow: *low, RepsHigh: *high}
}

// plannedSets is how many sets a slot prescribes.
func (sl slot) plannedSets() int {
	if sl.Rx == nil {
		return sl.autoN()
	}
	return sl.Rx.Sets
}

// history returns the user's last two completed sessions of an exercise, oldest first (R17).
// A session is a completed workout with at least one logged set on the exercise. If upTo is set,
// only workouts completed at or before it count, so a workout's summary never changes later.
func history(ctx context.Context, q querier, uid, exerciseID string, upTo *time.Time) ([]progression.Session, error) {
	// The inner query picks the two sessions first, walking the user's workouts newest first
	// (workouts_user_completed_idx backwards) and stopping after two matches; only those two are
	// aggregated. Grouping before the LIMIT read every workout the user ever did (docs/BENCHMARKS.md).
	rows, err := q.Query(ctx, `
		SELECT w.completed_at, we.plan,
		       array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number)
		FROM (
			SELECT w.id, w.completed_at, w.started_at
			FROM workouts w
			WHERE w.user_id = $1::uuid AND w.status = 'completed'
			  AND ($3::timestamptz IS NULL OR w.completed_at <= $3)
			  AND EXISTS (SELECT 1 FROM workout_exercises we
			              WHERE we.workout_id = w.id AND we.exercise_id = $2 AND we.plan IS NOT NULL
			                AND we.sets IS NULL) -- engine sessions only: custom prescriptions keep their own state (R18)
			  AND EXISTS (SELECT 1 FROM workout_sets s WHERE s.workout_id = w.id AND s.exercise_id = $2)
			ORDER BY w.completed_at DESC, w.started_at DESC
			LIMIT 2
		) w
		JOIN workout_exercises we ON we.workout_id = w.id AND we.exercise_id = $2
		JOIN workout_sets s ON s.workout_id = w.id AND s.exercise_id = $2
		GROUP BY w.id, w.completed_at, w.started_at, we.plan
		ORDER BY w.completed_at DESC, w.started_at DESC`, uid, exerciseID, upTo)
	if err != nil {
		return nil, fmt.Errorf("query history: %w", err)
	}
	var out []progression.Session
	for rows.Next() {
		var s progression.Session
		var weights, reps []int
		if err := rows.Scan(&s.Date, &s.Plan, &weights, &reps); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan history: %w", err)
		}
		for i := range weights {
			s.Done = append(s.Done, progression.Set{WeightG: weights[i], Reps: reps[i]})
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate history: %w", err)
	}
	// Newest first from SQL; the engine wants date order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// lastSession returns the user's most recent completed session of an exercise from any routine
// (history is shared by exercise id), with the prescription it was logged under. nil if none. If
// upTo is set, only workouts completed at or before it count. If rx is set, only sessions logged
// under its rep range count, whatever their set count (a custom slot's own state, R18/D77/D79).
func lastSession(ctx context.Context, q querier, uid, exerciseID string, upTo *time.Time, rx *progression.Prescription) (*loggedSession, error) {
	var ls loggedSession
	var sets, low, high *int
	var rxLow, rxHigh *int
	if rx != nil {
		rxLow, rxHigh = &rx.RepsLow, &rx.RepsHigh
	}
	var weights, reps, secs, metres []int
	err := q.QueryRow(ctx, `
		SELECT w.completed_at, we.sets, we.reps_low, we.reps_high,
		       array_agg(s.weight_g ORDER BY s.set_number), array_agg(s.reps ORDER BY s.set_number),
		       array_agg(coalesce(s.duration_s, 0) ORDER BY s.set_number), array_agg(coalesce(s.distance_m, 0) ORDER BY s.set_number)
		FROM (
			SELECT w.id, w.completed_at, w.started_at FROM workouts w
			WHERE w.user_id = $1::uuid AND w.status = 'completed'
			  AND ($3::timestamptz IS NULL OR w.completed_at <= $3)
			  AND EXISTS (SELECT 1 FROM workout_sets s WHERE s.workout_id = w.id AND s.exercise_id = $2)
			  AND ($4::int IS NULL OR EXISTS (SELECT 1 FROM workout_exercises we
			              WHERE we.workout_id = w.id AND we.exercise_id = $2
			                AND we.reps_low = $4 AND we.reps_high = $5))
			ORDER BY w.completed_at DESC, w.started_at DESC
			LIMIT 1
		) w
		JOIN workout_exercises we ON we.workout_id = w.id AND we.exercise_id = $2
		JOIN workout_sets s ON s.workout_id = w.id AND s.exercise_id = $2
		GROUP BY w.id, w.completed_at, we.sets, we.reps_low, we.reps_high`, uid, exerciseID, upTo, rxLow, rxHigh).Scan(&ls.At, &sets, &low, &high, &weights, &reps, &secs, &metres)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("last session %s: %w", exerciseID, err)
	}
	ls.Rx = rxFrom(sets, low, high)
	for i := range weights {
		ls.Done = append(ls.Done, progression.Set{WeightG: weights[i], Reps: reps[i], DurationS: secs[i], DistanceM: metres[i]})
	}
	return &ls, nil
}

// loggedSession is one completed session of an exercise and the prescription it was logged under.
type loggedSession struct {
	At   time.Time
	Rx   *progression.Prescription // nil = the engine's
	Done []progression.Set
}

// daysOff is how many whole days ago the user last did an exercise in any routine (R21). at is the
// date of the session a plan builds on: only when that is long enough ago to matter is the latest
// session of any kind looked up, since the exercise may have been done since under another prescription.
func daysOff(ctx context.Context, q querier, uid, exerciseID string, upTo *time.Time, at time.Time) (int, error) {
	now := time.Now()
	if upTo != nil {
		now = *upTo
	}
	days := func(t time.Time) int { return int(now.Sub(t).Hours() / 24) }
	if days(at) < progression.ComebackRepeatDays {
		return 0, nil
	}
	last, err := lastSession(ctx, q, uid, exerciseID, upTo, nil)
	if err != nil || last == nil {
		return 0, err
	}
	return days(last.At), nil
}

// planSlot is planFor for a workout about to start: the plan eased after time off (R21) unless the
// user asked for their usual weights, and the slot with the plan's own set count.
func planSlot(ctx context.Context, q querier, uid string, sl slot, usual bool) (slot, *progression.Plan, error) {
	plan, err := planFor(ctx, q, uid, sl, nil, !usual)
	if err != nil || plan == nil || plan.Comeback == nil || !plan.Comeback.FewerSets {
		return sl, plan, err
	}
	if sl.Rx != nil {
		rx := *sl.Rx
		rx.Sets = len(plan.Sets)
		sl.Rx = &rx
	} else {
		sl.AutoSets = len(plan.Sets)
	}
	return sl, plan, nil
}

// planFor returns a slot's plan, or nil when a cold-start answer is needed first. Engine slots use
// the engine's own history (R17); custom prescriptions use R18 with the shared last session; a
// user's own exercise gets ManualPlan. upTo bounds history (nil = everything). ease applies R21.
func planFor(ctx context.Context, q querier, uid string, sl slot, upTo *time.Time, ease bool) (*progression.Plan, error) {
	cfg := sl.X.Cfg
	if sl.X.Timed() { // R19: last time's durations or distances, never the engine
		last, err := lastSession(ctx, q, uid, cfg.ExerciseID, upTo, nil)
		if err != nil {
			return nil, err
		}
		var prev []progression.Set
		if last != nil {
			prev = last.Done
		}
		p, err := progression.TimedPlan(sl.plannedSets(), sl.X.Measure, prev)
		if err != nil {
			return nil, fmt.Errorf("progression.TimedPlan(%s): %w", cfg.ExerciseID, err)
		}
		return &p, nil
	}
	if sl.Rx == nil {
		hist, err := history(ctx, q, uid, cfg.ExerciseID, upTo)
		if err != nil {
			return nil, err
		}
		if len(hist) == 0 {
			return nil, nil
		}
		p, err := progression.NextSets(cfg, sl.autoN(), hist, progression.ColdStart{})
		if err != nil {
			return nil, fmt.Errorf("progression.NextSets(%s): %w", cfg.ExerciseID, err)
		}
		if ease {
			last := hist[len(hist)-1]
			days, err := daysOff(ctx, q, uid, cfg.ExerciseID, upTo, last.Date)
			if err != nil {
				return nil, err
			}
			if p, err = progression.EaseBack(cfg, p, last, days); err != nil {
				return nil, fmt.Errorf("progression.EaseBack(%s): %w", cfg.ExerciseID, err)
			}
		}
		return &p, nil
	}
	// A custom slot builds on its own last session (same prescription, from any routine), so an
	// exercise on auto one day and custom another keeps both progressions (D77). Without one it
	// starts from the latest session of any kind (R18).
	last, err := lastSession(ctx, q, uid, cfg.ExerciseID, upTo, sl.Rx)
	if err == nil && last == nil {
		last, err = lastSession(ctx, q, uid, cfg.ExerciseID, upTo, nil)
	}
	if err != nil {
		return nil, err
	}
	if sl.X.Own {
		var done []progression.Set
		if last != nil {
			done = last.Done
		}
		p := progression.ManualPlan(*sl.Rx, done)
		return &p, nil
	}
	var ls *progression.LastSession
	if last != nil {
		// Same rep range = same prescription (D79): a build-up cap or a set count change keeps the
		// progression going.
		same := last.Rx != nil && last.Rx.RepsLow == sl.Rx.RepsLow && last.Rx.RepsHigh == sl.Rx.RepsHigh
		ls = &progression.LastSession{Done: last.Done, SameRx: same}
		if last.Rx != nil {
			ls.Sets = last.Rx.Sets
		}
	} else if cfg.WeightStepG > 0 {
		return nil, nil // first time with weights: ask the usual weight (R13's question, R18)
	}
	p, err := progression.NextCustom(*sl.Rx, cfg.WeightStepG, cfg.Equipment, ls, progression.ColdStart{})
	if err != nil {
		return nil, fmt.Errorf("progression.NextCustom(%s): %w", cfg.ExerciseID, err)
	}
	if ease && ls != nil {
		days, err := daysOff(ctx, q, uid, cfg.ExerciseID, upTo, last.At)
		if err != nil {
			return nil, err
		}
		from := ls.Done
		if !ls.SameRx { // the plan starts every set from set 1's weight (R18)
			from = []progression.Set{{WeightG: p.Sets[0].WeightG, Reps: p.Sets[0].Reps}}
		}
		p = progression.EaseBackCustom(*sl.Rx, p, cfg.WeightStepG, cfg.Equipment, from, days)
	}
	return &p, nil
}

// validUUID reports whether s parses as a UUID, so a malformed path id is a 404, not a cast error.
func validUUID(s string) bool {
	var u pgtype.UUID
	return u.Scan(s) == nil
}

// lockedWorkout is the row lockWorkout returns.
type lockedWorkout struct {
	Status    string
	DayIndex  int
	RoutineID *string // nil for the built-in template routine (or a deleted custom one)
	Template  *string
}

// lockWorkout locks the user's workout row; errNotFound if it doesn't exist or belongs to someone else.
func lockWorkout(ctx context.Context, tx pgx.Tx, uid, id string) (lockedWorkout, error) {
	var lw lockedWorkout
	if !validUUID(id) {
		return lw, errNotFound
	}
	err := tx.QueryRow(ctx, `
		SELECT status, day_index, routine_id::text, template_id FROM workouts WHERE id = $1::uuid AND user_id = $2::uuid FOR UPDATE`,
		id, uid).Scan(&lw.Status, &lw.DayIndex, &lw.RoutineID, &lw.Template)
	if errors.Is(err, pgx.ErrNoRows) {
		return lw, errNotFound
	}
	return lw, err
}

// loadWorkout returns the full view of the user's workout; errNotFound if it isn't theirs.
func loadWorkout(ctx context.Context, q querier, uid, id string) (Workout, map[string]slot, error) {
	if !validUUID(id) {
		return Workout{}, nil, errNotFound
	}
	var w Workout
	err := q.QueryRow(ctx, `
		SELECT w.id::text, coalesce(w.template_id, ''), w.routine_id::text, coalesce(w.routine_name, pt.name, ''),
		       w.day, w.day_index, w.status, w.started_at, w.completed_at
		FROM workouts w LEFT JOIN program_templates pt ON pt.id = w.template_id
		WHERE w.id = $1::uuid AND w.user_id = $2::uuid`, id, uid).
		Scan(&w.ID, &w.TemplateID, &w.RoutineID, &w.RoutineName, &w.Day, &w.DayIndex, &w.Status, &w.StartedAt, &w.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workout{}, nil, errNotFound
	}
	if err != nil {
		return Workout{}, nil, fmt.Errorf("load workout: %w", err)
	}

	rows, err := q.Query(ctx, `
		SELECT `+exerciseCols+`, we.plan, we.sets, we.reps_low, we.reps_high, we.auto_sets, we.rest_s, coalesce(pe.name, '')
		FROM workout_exercises we JOIN exercises e ON e.id = we.exercise_id
		LEFT JOIN exercises pe ON pe.id = we.planned_exercise_id
		WHERE we.workout_id = $1::uuid
		ORDER BY we.position`, id)
	if err != nil {
		return Workout{}, nil, fmt.Errorf("load workout exercises: %w", err)
	}
	infos := map[string]slot{}
	byID := map[string]int{}
	for rows.Next() {
		var plan *progression.Plan
		var sets, low, high, auto, rest *int
		var swappedFrom string
		x, err := scanExercise(rows, &plan, &sets, &low, &high, &auto, &rest, &swappedFrom)
		if err != nil {
			rows.Close()
			return Workout{}, nil, fmt.Errorf("scan workout exercise: %w", err)
		}
		sl := slot{X: x, Rx: rxFrom(sets, low, high), AutoSets: autoFrom(auto), RestS: x.RestS}
		if rest != nil {
			sl.RestS = *rest
		}
		ex, err := newExercise(sl, plan)
		if err != nil {
			rows.Close()
			return Workout{}, nil, err
		}
		ex.SwappedFrom = swappedFrom
		infos[x.Cfg.ExerciseID] = sl
		byID[x.Cfg.ExerciseID] = len(w.Exercises)
		w.Exercises = append(w.Exercises, ex)
	}
	if err := rows.Err(); err != nil {
		return Workout{}, nil, fmt.Errorf("iterate workout exercises: %w", err)
	}

	rows, err = q.Query(ctx, `
		SELECT exercise_id, set_number, weight_g, reps, coalesce(duration_s, 0), coalesce(distance_m, 0), logged_at, rest_s
		FROM workout_sets WHERE workout_id = $1::uuid
		ORDER BY exercise_id, set_number`, id)
	if err != nil {
		return Workout{}, nil, fmt.Errorf("load sets: %w", err)
	}
	for rows.Next() {
		var exID string
		var s LoggedSet
		if err := rows.Scan(&exID, &s.SetNumber, &s.WeightG, &s.Reps, &s.DurationS, &s.DistanceM, &s.LoggedAt, &s.RestS); err != nil {
			rows.Close()
			return Workout{}, nil, fmt.Errorf("scan set: %w", err)
		}
		ex := &w.Exercises[byID[exID]]
		ex.Sets = append(ex.Sets, s)
	}
	if err := rows.Err(); err != nil {
		return Workout{}, nil, fmt.Errorf("iterate sets: %w", err)
	}

	// Remaining targets only make sense while the workout is open.
	for i := range w.Exercises {
		ex := &w.Exercises[i]
		ex.Remaining = []progression.Target{}
		if ex.Plan == nil || w.Status != statusInProgress {
			continue
		}
		if infos[ex.ID].Rx != nil || infos[ex.ID].X.Timed() { // no in-session rule for custom (R18) or timed (R19)
			if n := len(ex.Sets); n < len(ex.Plan.Sets) {
				ex.Remaining = ex.Plan.Sets[n:]
			}
			continue
		}
		if ex.Remaining, err = progression.AdjustInSession(infos[ex.ID].X.Cfg, *ex.Plan, done(ex.Sets)); err != nil {
			return Workout{}, nil, fmt.Errorf("adjust %s: %w", ex.ID, err)
		}
	}
	for i := range w.Exercises { // the last planned set is in: show next time's targets now (D83)
		ex := &w.Exercises[i]
		if w.Status != statusInProgress || ex.Plan == nil || len(ex.Sets) < len(ex.Plan.Sets) {
			continue
		}
		if ex.Next, err = nextAfter(ctx, q, uid, infos[ex.ID], *ex.Plan, done(ex.Sets)); err != nil {
			return Workout{}, nil, err
		}
	}
	return w, infos, nil
}

// nextAfter is the plan after today's sets of a finished exercise, before the workout is completed:
// the same one planFor gives once it is. nil for timed and own exercises, which have no progression.
func nextAfter(ctx context.Context, q querier, uid string, sl slot, plan progression.Plan, sets []progression.Set) (*progression.Plan, error) {
	cfg := sl.X.Cfg
	if sl.X.Timed() || sl.X.Own {
		return nil, nil
	}
	var p progression.Plan
	var err error
	if sl.Rx != nil {
		p, err = progression.NextCustom(*sl.Rx, cfg.WeightStepG, cfg.Equipment,
			&progression.LastSession{Done: sets, SameRx: true, Sets: sl.Rx.Sets}, progression.ColdStart{})
	} else {
		var hist []progression.Session
		if hist, err = history(ctx, q, uid, cfg.ExerciseID, nil); err != nil {
			return nil, err
		}
		hist = append(hist[max(0, len(hist)-1):], progression.Session{Date: time.Now(), Plan: plan, Done: sets})
		p, err = progression.NextSets(cfg, sl.autoN(), hist, progression.ColdStart{})
	}
	if err != nil {
		return nil, fmt.Errorf("next after %s: %w", cfg.ExerciseID, err)
	}
	return &p, nil
}

// usualMinutes is the median length of the user's last 3 workouts of a routine's day (D83), rounded
// to 5 minutes; 0 until there are 3. Workouts over 4 hours were left open by mistake and don't count.
func usualMinutes(ctx context.Context, q querier, uid string, routineID *string, dayIndex int) (int, error) {
	var n int
	var secs *float64
	err := q.QueryRow(ctx, `
		SELECT count(*), percentile_cont(0.5) WITHIN GROUP (ORDER BY secs) FROM (
			SELECT extract(epoch FROM completed_at - started_at)::float8 AS secs
			FROM workouts
			WHERE user_id = $1::uuid AND status = 'completed' AND day_index = $3
			  AND routine_id IS NOT DISTINCT FROM $2::uuid AND ($2::uuid IS NOT NULL OR template_id IS NOT NULL)
			  AND completed_at - started_at BETWEEN interval '5 minutes' AND interval '4 hours'
			ORDER BY completed_at DESC LIMIT 3) t`, uid, routineID, dayIndex).Scan(&n, &secs)
	if err != nil {
		return 0, fmt.Errorf("usual minutes: %w", err)
	}
	if n < 3 || secs == nil {
		return 0, nil
	}
	return max(5, int(*secs/300+0.5)*5), nil
}

// done converts logged sets (contiguous from set 1) to engine sets.
func done(sets []LoggedSet) []progression.Set {
	out := make([]progression.Set, len(sets))
	for i, s := range sets {
		out[i] = progression.Set{WeightG: s.WeightG, Reps: s.Reps, DurationS: s.DurationS, DistanceM: s.DistanceM}
	}
	return out
}

// loggedSets returns a workout's sets for the workout.logged event, in workout order.
func loggedSets(ctx context.Context, q querier, workoutID string) ([]events.LoggedSet, error) {
	rows, err := q.Query(ctx, `
		SELECT s.exercise_id, s.set_number, s.weight_g, s.reps
		FROM workout_sets s
		JOIN workout_exercises we ON we.workout_id = s.workout_id AND we.exercise_id = s.exercise_id
		WHERE s.workout_id = $1::uuid
		ORDER BY we.position, s.set_number`, workoutID)
	if err != nil {
		return nil, fmt.Errorf("load sets for event: %w", err)
	}
	sets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (events.LoggedSet, error) {
		var s events.LoggedSet
		err := r.Scan(&s.ExerciseID, &s.SetNumber, &s.WeightG, &s.Reps)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan sets for event: %w", err)
	}
	return sets, nil
}
