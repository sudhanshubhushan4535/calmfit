package workout

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
)

// Exercise swaps in an open workout and edits of finished ones (D60). The rule that keeps history
// honest: workout_exercises.exercise_id and every set always name the exercise actually performed;
// planned_exercise_id only remembers which routine exercise a swap replaced. Routines are never
// written here, and a workout keeps its routine, day and dates, so it still counts for its routine.

const (
	errExerciseUnknown    = "exercise_not_found"
	errAlreadyInWorkout   = "exercise_already_in_workout"
	errWorkoutNotFinished = "workout_not_completed"

	// maxEditBodyBytes fits a full workout: 30 exercises × 10 sets with ids and room to spare.
	maxEditBodyBytes = 64 << 10
	maxEditExercises = 30
)

// workoutRow is one stored workout_exercises row, with what a swap or an edit must carry over.
type workoutRow struct {
	ExerciseID string
	Position   int
	Plan       *progression.Plan
	Sets       *int
	RepsLow    *int
	RepsHigh   *int
	RestS      *int
	PlannedID  *string
	Added      bool
}

func loadRows(ctx context.Context, tx pgx.Tx, id string) ([]workoutRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT exercise_id, position, plan, sets, reps_low, reps_high, rest_s, planned_exercise_id, added
		FROM workout_exercises WHERE workout_id = $1::uuid ORDER BY position`, id)
	if err != nil {
		return nil, fmt.Errorf("load rows: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (workoutRow, error) {
		var w workoutRow
		err := r.Scan(&w.ExerciseID, &w.Position, &w.Plan, &w.Sets, &w.RepsLow, &w.RepsHigh, &w.RestS, &w.PlannedID, &w.Added)
		return w, err
	})
}

// visibleExercise loads an exercise the user may use: the library or their own.
func visibleExercise(ctx context.Context, q querier, uid, exerciseID string) (exerciseInfo, error) {
	x, err := scanExercise(q.QueryRow(ctx, `SELECT `+exerciseCols+` FROM exercises e
		WHERE e.id = $1 AND (e.owner_id IS NULL OR e.owner_id = $2::uuid)`, exerciseID, uid))
	if errors.Is(err, pgx.ErrNoRows) {
		return exerciseInfo{}, apiError{http.StatusNotFound, errExerciseUnknown}
	}
	if err != nil {
		return exerciseInfo{}, fmt.Errorf("load exercise %s: %w", exerciseID, err)
	}
	return x, nil
}

// defaultRx is the routine editor's default for an exercise without automatic progression:
// 3 × 8–12 with equipment, 3 × 10–15 bodyweight (views/routine.js slotFrom).
func defaultRx(x exerciseInfo) progression.Prescription {
	if x.Cfg.Equipment != "" {
		return progression.Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12}
	}
	return progression.Prescription{Sets: 3, RepsLow: 10, RepsHigh: 15}
}

// replacedPlanned is the planned exercise of a row that now performs newID instead: the row's own
// planned exercise if it was already a swap, else the exercise it held. An added row stays added,
// and swapping back to the planned exercise clears the mark.
func replacedPlanned(old workoutRow, newID string) *string {
	if old.Added {
		return nil
	}
	planned := old.ExerciseID
	if old.PlannedID != nil {
		planned = *old.PlannedID
	}
	if planned == newID {
		return nil
	}
	return &planned
}

func ptrIfRx(rx *progression.Prescription) (sets, low, high *int) {
	if rx == nil {
		return nil, nil, nil
	}
	return &rx.Sets, &rx.RepsLow, &rx.RepsHigh
}

// swap replaces one exercise of the user's open workout before any set of it is logged. The new
// exercise takes the slot's place and rest; it keeps the slot's sets × reps, or CalmFit auto when
// the slot is auto (every built-in routine slot is) and the new exercise has an engine config, else
// the routine editor's default.
// Its plan comes from its own history; with none, it asks the usual weight like any first time.
func (h *Handler) swap(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id, from := r.PathValue("id"), r.PathValue("exerciseID")
	var body struct {
		ExerciseID string `json:"exercise_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.ExerciseID == "" {
		httpx.WriteError(w, http.StatusBadRequest, "exercise_id is required")
		return
	}

	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if _, _, err := lockOpenExercise(ctx, tx, uid, id, from); err != nil {
			return err
		}
		if body.ExerciseID == from {
			return nil // already this exercise: idempotent
		}
		var logged bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM workout_sets WHERE workout_id = $1::uuid AND exercise_id = $2)`, id, from).Scan(&logged); err != nil {
			return fmt.Errorf("check sets: %w", err)
		}
		if logged { // those sets were done on the planned exercise; edit them instead
			return apiError{http.StatusConflict, errSetsAlreadyLogged}
		}
		rows, err := loadRows(ctx, tx, id)
		if err != nil {
			return err
		}
		var old workoutRow
		for _, row := range rows {
			switch row.ExerciseID {
			case from:
				old = row
			case body.ExerciseID:
				return apiError{http.StatusConflict, errAlreadyInWorkout}
			}
		}
		x, err := visibleExercise(ctx, tx, uid, body.ExerciseID)
		if err != nil {
			return err
		}
		// Every slot of the built-in routine is CalmFit auto, so there an engine exercise is always
		// auto (also when swapping back after a swap to an exercise without one).
		var builtIn bool
		if err := tx.QueryRow(ctx, `SELECT template_id IS NOT NULL FROM workouts WHERE id = $1::uuid`, id).Scan(&builtIn); err != nil {
			return fmt.Errorf("load workout routine: %w", err)
		}
		rx := rxFrom(old.Sets, old.RepsLow, old.RepsHigh)
		if builtIn && x.HasEngine() {
			rx = nil
		}
		if rx == nil && !x.HasEngine() {
			d := defaultRx(x)
			rx = &d
		}
		sl := slot{X: x, Rx: rx, RestS: x.RestS}
		if old.RestS != nil {
			sl.RestS = *old.RestS
		}
		plan, err := planFor(ctx, tx, uid, sl, nil)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM workout_exercises WHERE workout_id = $1::uuid AND exercise_id = $2`, id, from); err != nil {
			return fmt.Errorf("remove swapped exercise: %w", err)
		}
		sets, low, high := ptrIfRx(rx)
		if _, err := tx.Exec(ctx, `
			INSERT INTO workout_exercises (workout_id, exercise_id, position, plan, sets, reps_low, reps_high, rest_s, planned_exercise_id, added)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			id, x.Cfg.ExerciseID, old.Position, plan, sets, low, high, sl.RestS, replacedPlanned(old, x.Cfg.ExerciseID), old.Added); err != nil {
			return fmt.Errorf("insert swapped exercise: %w", err)
		}
		return nil
	})
	if err != nil {
		writeTxError(w, "workout: swap", err)
		return
	}
	wo, _, err := loadWorkout(ctx, h.DB, uid, id)
	if err != nil {
		httpx.InternalError(w, "workout: swap view", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wo)
}

// get returns one of the user's workouts, open or finished.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	wo, _, err := loadWorkout(r.Context(), h.DB, uid, r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		httpx.WriteError(w, http.StatusNotFound, errWorkoutNotFound)
		return
	}
	if err != nil {
		httpx.InternalError(w, "workout: get", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wo)
}

// EditSet is one set in an edit.
type EditSet struct {
	WeightG int `json:"weight_g"`
	Reps    int `json:"reps"`
}

// EditExercise is one exercise of a finished workout as it should be stored.
type EditExercise struct {
	ExerciseID string `json:"exercise_id"`
	// From is the exercise this entry was in the stored workout (it may have been replaced by
	// ExerciseID); empty for an exercise added in this edit.
	From string    `json:"from"`
	Sets []EditSet `json:"sets"`
}

// EditRequest is the body of PUT /workouts/{id}: the whole workout, in order.
type EditRequest struct {
	Exercises []EditExercise `json:"exercises"`
}

// update replaces a finished workout's exercises and sets with the edited version, atomically.
// The workout row (routine, day, dates) is untouched, so it keeps counting for its routine and its
// date. Stored rows not listed are removed with their sets. An entry with the same exercise keeps
// its plan and prescription; a replaced or added one gets a straight-sets prescription matching
// what was logged and no engine plan, so the engine never treats an edit as one of its sessions
// (R17), while history, records and charts, which read sets, include it at once. Sets keep their
// logged_at where they existed; new ones are stamped with the workout's completion time.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	var req EditRequest
	if !httpx.DecodeJSON(w, r, maxEditBodyBytes, &req) {
		return
	}
	if len(req.Exercises) > maxEditExercises {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("at most %d exercises", maxEditExercises))
		return
	}
	for _, e := range req.Exercises {
		if e.ExerciseID == "" {
			httpx.WriteError(w, http.StatusBadRequest, "exercise_id is required")
			return
		}
		if len(e.Sets) > progression.MaxCustomSets {
			httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("at most %d sets per exercise", progression.MaxCustomSets))
			return
		}
		for _, s := range e.Sets {
			if s.WeightG < 0 || s.WeightG > maxWeightG {
				httpx.WriteError(w, http.StatusBadRequest, "weight_g must be ≥ 0 and at most 1000 kg")
				return
			}
			if s.Reps < progression.MinReps || s.Reps > progression.MaxReps {
				httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("reps must be %d–%d", progression.MinReps, progression.MaxReps))
				return
			}
		}
	}

	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		lw, err := lockWorkout(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if lw.Status != statusCompleted { // an open workout is edited live
			return apiError{http.StatusConflict, errWorkoutNotFinished}
		}
		var completedAt time.Time
		if err := tx.QueryRow(ctx, `SELECT completed_at FROM workouts WHERE id = $1::uuid`, id).Scan(&completedAt); err != nil {
			return fmt.Errorf("load completed_at: %w", err)
		}
		old, err := loadRows(ctx, tx, id)
		if err != nil {
			return err
		}
		byID := map[string]workoutRow{}
		for _, row := range old {
			byID[row.ExerciseID] = row
		}
		// logged_at of every stored set, by exercise and set number
		stamps := map[string]map[int]time.Time{}
		rows, err := tx.Query(ctx, `SELECT exercise_id, set_number, logged_at FROM workout_sets WHERE workout_id = $1::uuid`, id)
		if err != nil {
			return fmt.Errorf("load set times: %w", err)
		}
		for rows.Next() {
			var ex string
			var n int
			var at time.Time
			if err := rows.Scan(&ex, &n, &at); err != nil {
				rows.Close()
				return fmt.Errorf("scan set time: %w", err)
			}
			if stamps[ex] == nil {
				stamps[ex] = map[int]time.Time{}
			}
			stamps[ex][n] = at
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate set times: %w", err)
		}

		type newRow struct {
			workoutRow
			sets  []EditSet
			times map[int]time.Time
		}
		seen, used := map[string]bool{}, map[string]bool{}
		var out []newRow
		total := 0
		for pos, e := range req.Exercises {
			if seen[e.ExerciseID] {
				return apiError{http.StatusBadRequest, "an exercise can appear once per workout"}
			}
			seen[e.ExerciseID] = true
			x, err := visibleExercise(ctx, tx, uid, e.ExerciseID)
			if err != nil {
				return err
			}
			nr := newRow{sets: e.Sets}
			prev, existed := byID[e.From]
			switch {
			case e.From != "" && (!existed || used[e.From]):
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s is not in this workout", e.From)}
			case existed && e.From == e.ExerciseID: // same exercise: keep its plan and prescription
				nr.workoutRow = prev
				rx := rxFrom(prev.Sets, prev.RepsLow, prev.RepsHigh)
				if n := plannedSets(rx); len(e.Sets) > n {
					return apiError{http.StatusBadRequest, fmt.Sprintf("%s: at most %d sets", x.Name, n)}
				}
				if rx == nil {
					for _, s := range e.Sets {
						if s.WeightG == 0 { // auto sessions need a real weight (R15)
							return apiError{http.StatusBadRequest, fmt.Sprintf("%s: weight must be more than 0 kg", x.Name)}
						}
					}
				}
			default: // replaced or added: a straight-sets prescription matching what was logged
				if len(e.Sets) == 0 {
					return apiError{http.StatusBadRequest, fmt.Sprintf("%s: log at least one set", x.Name)}
				}
				rx := progression.Prescription{Sets: len(e.Sets), RepsLow: e.Sets[0].Reps, RepsHigh: e.Sets[0].Reps}
				for _, s := range e.Sets {
					rx.RepsLow, rx.RepsHigh = min(rx.RepsLow, s.Reps), max(rx.RepsHigh, s.Reps)
				}
				rest := x.RestS
				nr.workoutRow = workoutRow{ExerciseID: e.ExerciseID, RestS: &rest, Added: true}
				if existed {
					nr.RestS = prev.RestS
					nr.Added = prev.Added
					nr.PlannedID = replacedPlanned(prev, e.ExerciseID)
				}
				nr.Sets, nr.RepsLow, nr.RepsHigh = &rx.Sets, &rx.RepsLow, &rx.RepsHigh
			}
			if existed {
				used[e.From] = true
				nr.times = stamps[e.From]
			}
			nr.Position = pos
			total += len(e.Sets)
			out = append(out, nr)
		}
		if total == 0 {
			return apiError{http.StatusConflict, errNoSetsLogged} // delete the workout instead
		}

		// Rewrite: rows cascade their sets. One transaction, so readers see the old or the new workout.
		if _, err := tx.Exec(ctx, `DELETE FROM workout_exercises WHERE workout_id = $1::uuid`, id); err != nil {
			return fmt.Errorf("clear workout: %w", err)
		}
		for _, nr := range out {
			if _, err := tx.Exec(ctx, `
				INSERT INTO workout_exercises (workout_id, exercise_id, position, plan, sets, reps_low, reps_high, rest_s, planned_exercise_id, added)
				VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
				id, nr.ExerciseID, nr.Position, nr.Plan, nr.Sets, nr.RepsLow, nr.RepsHigh, nr.RestS, nr.PlannedID, nr.Added); err != nil {
				return fmt.Errorf("insert %s: %w", nr.ExerciseID, err)
			}
			for i, s := range nr.sets {
				at, ok := nr.times[i+1]
				if !ok {
					at = completedAt
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO workout_sets (workout_id, exercise_id, set_number, weight_g, reps, logged_at)
					VALUES ($1::uuid, $2, $3, $4, $5, $6)`, id, nr.ExerciseID, i+1, s.WeightG, s.Reps, at); err != nil {
					return fmt.Errorf("insert set %s/%d: %w", nr.ExerciseID, i+1, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		writeTxError(w, "workout: edit", err)
		return
	}
	wo, _, err := loadWorkout(ctx, h.DB, uid, id)
	if err != nil {
		httpx.InternalError(w, "workout: edit view", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wo)
}

// remove deletes one of the user's finished workouts with its exercises and sets (for a duplicate
// or a mistaken log). Routines are untouched: their position doesn't move back.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		lw, err := lockWorkout(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if lw.Status != statusCompleted {
			return apiError{http.StatusConflict, errWorkoutNotFinished}
		}
		_, err = tx.Exec(ctx, `DELETE FROM workouts WHERE id = $1::uuid AND user_id = $2::uuid`, id, uid)
		return err
	})
	if err != nil {
		writeTxError(w, "workout: delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
