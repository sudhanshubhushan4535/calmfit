package workout

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

const errWorkoutInProgress = "workout_in_progress"

// skipDay moves the active routine past its next day without a workout (D64): the rotation advances
// exactly as if that day were completed, and nothing is logged, so progression, records, the week
// target and the strength index don't change. Call it again to skip the next one too. A started
// workout with no sets logged is dropped first; one with sets must be finished (409).
func (h *Handler) skipDay(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		p, _, ok, err := nextDay(ctx, tx, uid, true) // locks the program row, like start and complete
		if err != nil {
			return err
		}
		if !ok {
			return errOnboarding
		}
		var open string
		var sets int
		err = tx.QueryRow(ctx, `
			SELECT w.id::text, (SELECT count(*) FROM workout_sets s WHERE s.workout_id = w.id)
			FROM workouts w WHERE w.user_id = $1::uuid AND w.status = 'in_progress' FOR UPDATE`, uid).Scan(&open, &sets)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("in-progress lookup: %w", err)
		case sets > 0:
			return apiError{http.StatusConflict, errWorkoutInProgress}
		default:
			if _, err := tx.Exec(ctx, `DELETE FROM workouts WHERE id = $1::uuid`, open); err != nil {
				return fmt.Errorf("drop empty workout: %w", err)
			}
		}
		if p.RoutineID != nil {
			_, err = tx.Exec(ctx, `UPDATE routines SET last_completed_index = $3, updated_at = now() WHERE id = $2::uuid AND user_id = $1::uuid`,
				uid, *p.RoutineID, p.DayIndex)
		} else {
			_, err = tx.Exec(ctx, `UPDATE user_programs SET last_completed_index = $2, updated_at = now() WHERE user_id = $1::uuid`, uid, p.DayIndex)
		}
		if err != nil {
			return fmt.Errorf("advance past skipped day: %w", err)
		}
		return nil
	})
	if errors.Is(err, errOnboarding) {
		httpx.WriteError(w, http.StatusConflict, errOnboardingRequired)
		return
	}
	if err != nil {
		writeTxError(w, "workout: skip day", err)
		return
	}
	p, _, err := Next(ctx, h.DB, uid)
	if err != nil {
		httpx.InternalError(w, "workout: skip day preview", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}
