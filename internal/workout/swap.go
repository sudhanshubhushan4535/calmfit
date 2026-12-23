package workout

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
)

const (
	errSwapTargetNotFound = "exercise_not_found"
	errAlreadyInWorkout   = "exercise_already_in_workout"
)

// swapRx is the prescription an engine slot takes when the exercise swapped in has no engine config
// (a user's own exercise): 3 straight sets of 8–12 (R18).
var swapRx = progression.Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12}

// swap replaces an exercise of the user's open workout with another one, for today only (D64): the
// machine is busy, so do something else. Only before any set of it is logged. The routine is not
// changed, so the planned exercise is back next time. The new exercise gets its own plan from its
// own history (its sets are its own, R17/R18); the replaced one's history is untouched.
// workout_exercises.planned_exercise_id (00018) remembers what was planned, and swapping back clears it.
func (h *Handler) swap(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id, oldID := r.PathValue("id"), r.PathValue("exerciseID")
	var body struct {
		ExerciseID string `json:"exercise_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.ExerciseID == "" || body.ExerciseID == oldID {
		httpx.WriteError(w, http.StatusBadRequest, "exercise_id must name a different exercise")
		return
	}
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		_, old, err := lockOpenExercise(ctx, tx, uid, id, oldID)
		if err != nil {
			return err
		}
		rx := old.Rx
		var logged, present bool
		var planned *string
		var restS int
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM workout_sets WHERE workout_id = $1::uuid AND exercise_id = $2),
			       EXISTS (SELECT 1 FROM workout_exercises WHERE workout_id = $1::uuid AND exercise_id = $3),
			       we.planned_exercise_id, coalesce(we.rest_s, e.default_rest_s)
			FROM workout_exercises we JOIN exercises e ON e.id = we.exercise_id
			WHERE we.workout_id = $1::uuid AND we.exercise_id = $2`, id, oldID, body.ExerciseID).Scan(&logged, &present, &planned, &restS); err != nil {
			return fmt.Errorf("swap: check: %w", err)
		}
		switch {
		case logged:
			return apiError{http.StatusConflict, errSetsAlreadyLogged}
		case present:
			return apiError{http.StatusConflict, errAlreadyInWorkout}
		}
		x, err := scanExercise(tx.QueryRow(ctx, `SELECT `+exerciseCols+` FROM exercises e
			WHERE e.id = $1 AND (e.owner_id IS NULL OR e.owner_id = $2::uuid)`, body.ExerciseID, uid))
		if errors.Is(err, pgx.ErrNoRows) {
			return apiError{http.StatusNotFound, errSwapTargetNotFound}
		}
		if err != nil {
			return fmt.Errorf("swap: load exercise: %w", err)
		}
		if rx == nil && !x.HasEngine() {
			r := swapRx
			rx = &r
		}
		// An auto slot swapped to another engine exercise keeps its set count (D77).
		sl := slot{X: x, Rx: rx, AutoSets: old.AutoSets, RestS: restS}
		sl, plan, err := planSlot(ctx, tx, uid, sl, false)
		if err != nil {
			return err
		}
		if planned == nil {
			planned = &oldID
		}
		if *planned == body.ExerciseID { // swapped back to what was planned
			planned = nil
		}
		var sets, low, high *int
		if rx = sl.Rx; rx != nil {
			sets, low, high = &rx.Sets, &rx.RepsLow, &rx.RepsHigh
		}
		_, err = tx.Exec(ctx, `
			UPDATE workout_exercises SET exercise_id = $3, planned_exercise_id = $4, plan = $5, sets = $6, reps_low = $7, reps_high = $8, auto_sets = $9
			WHERE workout_id = $1::uuid AND exercise_id = $2`, id, oldID, body.ExerciseID, planned, plan, sets, low, high, sl.autoCol())
		if err != nil {
			return fmt.Errorf("swap: update: %w", err)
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
