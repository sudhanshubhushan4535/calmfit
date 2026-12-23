// Package routine manages a user's routines (D55): the built-in Push/Pull/Legs template ("ppl",
// read-only) and custom routines with named days and exercise slots. Each routine remembers its own
// position; activating one never resets another. Workouts copy the day and prescription at start,
// so editing or deleting a routine never changes logged history.
package routine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/program"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
)

// BuiltinID is the id the API uses for the built-in template routine.
const BuiltinID = "ppl"

// Sanity caps only (no product limit on days or exercises): they keep one request bounded.
const (
	maxBodyBytes   = 128 << 10
	maxDays        = 50
	maxSlotsPerDay = 40
	maxNameLen     = 60
	maxDayNameLen  = 40
	maxRestS       = 600
)

// Handler serves the routine endpoints.
type Handler struct {
	DB *pgxpool.Pool
}

// Register adds the routes; every route is wrapped in requireUser.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /routines", requireUser(http.HandlerFunc(h.list)))
	mux.Handle("POST /routines", requireUser(http.HandlerFunc(h.create)))
	mux.Handle("GET /routines/{id}", requireUser(http.HandlerFunc(h.get)))
	mux.Handle("PUT /routines/{id}", requireUser(http.HandlerFunc(h.update)))
	mux.Handle("DELETE /routines/{id}", requireUser(http.HandlerFunc(h.delete)))
	mux.Handle("POST /routines/{id}/activate", requireUser(http.HandlerFunc(h.activate)))
}

// Slot is one exercise in a day. Sets/RepsLow/RepsHigh are all nil for "CalmFit auto" (the engine's
// own prescription, R1, with AutoSets sets: 2–6, nil on input = 3, D77); otherwise straight sets in
// a rep range (R18).
type Slot struct {
	ExerciseID  string `json:"exercise_id"`
	Name        string `json:"name,omitempty"`
	MuscleGroup string `json:"muscle_group,omitempty"`
	Equipment   string `json:"equipment,omitempty"`
	HasEngine   bool   `json:"has_engine"`
	Own         bool   `json:"own"`
	Image       string `json:"image"`
	Measure     string `json:"measure,omitempty"` // reps, time or distance (R19); output only
	Sets        *int   `json:"sets"`
	RepsLow     *int   `json:"reps_low"`
	RepsHigh    *int   `json:"reps_high"`
	AutoSets    *int   `json:"auto_sets"` // auto slots only; always set on output for them
	RestS       *int   `json:"rest_s"`    // nil on input = the exercise's default
}

// Day is one workout day.
type Day struct {
	Name      string `json:"name"`
	Exercises []Slot `json:"exercises"`
}

// Routine is a routine with its days. NextDayIndex is the day its next workout uses.
type Routine struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Builtin      bool      `json:"builtin"`
	Active       bool      `json:"active"`
	NextDayIndex int       `json:"next_day_index"`
	Days         []Day     `json:"days"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Buildup is the build-up stage (D79); nil = build-up is off.
	Buildup *progression.BuildupStage `json:"buildup"`
}

// input is the body of POST and PUT.
type input struct {
	Name string `json:"name"`
	Days []Day  `json:"days"`
	// Buildup turns the build-up on or off (D79). Saving with it on keeps its start, so rounds
	// already done stay done; turning it off and on again starts over.
	Buildup bool `json:"buildup"`
}

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

var errNotFound = apiError{http.StatusNotFound, "routine_not_found"}

func writeErr(w http.ResponseWriter, op string, err error) {
	var ae apiError
	if errors.As(err, &ae) {
		httpx.WriteError(w, ae.status, ae.msg)
		return
	}
	httpx.InternalError(w, op, err)
}

func validUUID(s string) bool {
	var u pgtype.UUID
	return u.Scan(s) == nil
}

// exerciseMeta is what validation needs about an exercise the user may use.
type exerciseMeta struct {
	HasEngine bool
	RestS     int
}

// validate checks the input and fills defaults (rest). meta holds every exercise the input uses.
func validate(in *input, meta map[string]exerciseMeta) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxNameLen {
		return apiError{http.StatusBadRequest, fmt.Sprintf("name must be 1–%d characters", maxNameLen)}
	}
	if len(in.Days) == 0 || len(in.Days) > maxDays {
		return apiError{http.StatusBadRequest, fmt.Sprintf("a routine needs 1–%d days", maxDays)}
	}
	for i := range in.Days {
		d := &in.Days[i]
		d.Name = strings.TrimSpace(d.Name)
		if d.Name == "" || utf8.RuneCountInString(d.Name) > maxDayNameLen {
			return apiError{http.StatusBadRequest, fmt.Sprintf("day %d: name must be 1–%d characters", i+1, maxDayNameLen)}
		}
		if len(d.Exercises) == 0 || len(d.Exercises) > maxSlotsPerDay {
			return apiError{http.StatusBadRequest, fmt.Sprintf("%s: add 1–%d exercises", d.Name, maxSlotsPerDay)}
		}
		seen := map[string]bool{}
		for j := range d.Exercises {
			s := &d.Exercises[j]
			m, ok := meta[s.ExerciseID]
			if !ok {
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: unknown exercise %q", d.Name, s.ExerciseID)}
			}
			if seen[s.ExerciseID] {
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: an exercise can appear once per day", d.Name)}
			}
			seen[s.ExerciseID] = true
			auto := s.Sets == nil && s.RepsLow == nil && s.RepsHigh == nil
			switch {
			case auto && !m.HasEngine:
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: %s needs sets and reps", d.Name, s.ExerciseID)}
			case auto && s.AutoSets != nil && (*s.AutoSets < progression.MinAutoSets || *s.AutoSets > progression.MaxAutoSets):
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: CalmFit auto gives %d–%d sets", d.Name, progression.MinAutoSets, progression.MaxAutoSets)}
			case !auto && s.AutoSets != nil:
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: auto_sets goes only with CalmFit auto", d.Name)}
			case !auto:
				if s.Sets == nil || s.RepsLow == nil || s.RepsHigh == nil {
					return apiError{http.StatusBadRequest, fmt.Sprintf("%s: give sets, reps_low and reps_high together", d.Name)}
				}
				rx := progression.Prescription{Sets: *s.Sets, RepsLow: *s.RepsLow, RepsHigh: *s.RepsHigh}
				if rx.Validate() != nil {
					return apiError{http.StatusBadRequest, fmt.Sprintf("%s: sets must be 1–%d and reps 1–50 (low ≤ high)", d.Name, progression.MaxCustomSets)}
				}
			}
			if s.RestS == nil {
				r := m.RestS
				s.RestS = &r
			}
			if *s.RestS < 0 || *s.RestS > maxRestS {
				return apiError{http.StatusBadRequest, fmt.Sprintf("%s: rest must be 0–%d seconds", d.Name, maxRestS)}
			}
		}
	}
	return nil
}

// loadMeta returns the exercises in ids that this user may use: the library plus their own.
func loadMeta(ctx context.Context, q pgx.Tx, uid string, in input) (map[string]exerciseMeta, error) {
	var ids []string
	for _, d := range in.Days {
		for _, s := range d.Exercises {
			ids = append(ids, s.ExerciseID)
		}
	}
	rows, err := q.Query(ctx, `
		SELECT id, rep_scheme IS NOT NULL, default_rest_s FROM exercises
		WHERE id = ANY($1) AND (owner_id IS NULL OR owner_id = $2::uuid)`, ids, uid)
	if err != nil {
		return nil, fmt.Errorf("load exercises: %w", err)
	}
	defer rows.Close()
	meta := map[string]exerciseMeta{}
	for rows.Next() {
		var id string
		var m exerciseMeta
		if err := rows.Scan(&id, &m.HasEngine, &m.RestS); err != nil {
			return nil, err
		}
		meta[id] = m
	}
	return meta, rows.Err()
}

func decode(w http.ResponseWriter, r *http.Request) (input, bool) {
	var in input
	return in, httpx.DecodeJSON(w, r, maxBodyBytes, &in)
}

// writeDays replaces a routine's days and slots.
func writeDays(ctx context.Context, tx pgx.Tx, id string, days []Day) error {
	if _, err := tx.Exec(ctx, `DELETE FROM routine_days WHERE routine_id = $1::uuid`, id); err != nil {
		return fmt.Errorf("clear days: %w", err)
	}
	for i, d := range days {
		if _, err := tx.Exec(ctx, `INSERT INTO routine_days (routine_id, position, name) VALUES ($1::uuid, $2, $3)`, id, i, d.Name); err != nil {
			return fmt.Errorf("insert day: %w", err)
		}
		for j, s := range d.Exercises {
			auto := s.AutoSets // NULL = the default 3 (D77)
			if auto != nil && *auto == progression.SetsPerExercise {
				auto = nil
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO routine_exercises (routine_id, day_position, position, exercise_id, sets, reps_low, reps_high, auto_sets, rest_s)
				VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
				id, i, j, s.ExerciseID, s.Sets, s.RepsLow, s.RepsHigh, auto, *s.RestS); err != nil {
				return fmt.Errorf("insert slot: %w", err)
			}
		}
	}
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var id string
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		meta, err := loadMeta(ctx, tx, uid, in)
		if err != nil {
			return err
		}
		if err := validate(&in, meta); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO routines (user_id, name, buildup_started_at) VALUES ($1::uuid, $2, CASE WHEN $3 THEN now() END)
			RETURNING id::text`, uid, in.Name, in.Buildup).Scan(&id); err != nil {
			return fmt.Errorf("insert routine: %w", err)
		}
		return writeDays(ctx, tx, id, in.Days)
	})
	if err != nil {
		writeErr(w, "routine: create", err)
		return
	}
	h.respond(w, r, uid, id, http.StatusCreated)
}

// update replaces the name, days and slots. The routine keeps its position (clamped if days were
// removed), and logged workouts are untouched: they hold their own copy of the day.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	if id == BuiltinID {
		httpx.WriteError(w, http.StatusConflict, "builtin_routine_is_read_only")
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if !validUUID(id) {
			return errNotFound
		}
		tag, err := tx.Exec(ctx, `SELECT 1 FROM routines WHERE id = $1::uuid AND user_id = $2::uuid FOR UPDATE`, id, uid)
		if err != nil {
			return fmt.Errorf("lock routine: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		meta, err := loadMeta(ctx, tx, uid, in)
		if err != nil {
			return err
		}
		if err := validate(&in, meta); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE routines SET name = $2, updated_at = now(), last_completed_index = least(last_completed_index, $3),
			       buildup_started_at = CASE WHEN $4 THEN coalesce(buildup_started_at, now()) END
			WHERE id = $1::uuid`, id, in.Name, len(in.Days)-1, in.Buildup); err != nil {
			return fmt.Errorf("update routine: %w", err)
		}
		return writeDays(ctx, tx, id, in.Days)
	})
	if err != nil {
		writeErr(w, "routine: update", err)
		return
	}
	h.respond(w, r, uid, id, http.StatusOK)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	id := r.PathValue("id")
	if id == BuiltinID {
		httpx.WriteError(w, http.StatusConflict, "builtin_routine_is_read_only")
		return
	}
	if !validUUID(id) {
		httpx.WriteError(w, http.StatusNotFound, errNotFound.msg)
		return
	}
	// FKs do the rest: days and slots cascade, an active routine falls back to the built-in one
	// (SET NULL), and logged workouts keep their routine_name.
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM routines WHERE id = $1::uuid AND user_id = $2::uuid`, id, uid)
	if err != nil {
		httpx.InternalError(w, "routine: delete", err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, http.StatusNotFound, errNotFound.msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// activate makes a routine the one "next workout" comes from. Positions are untouched.
func (h *Handler) activate(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	var active *string
	if id != BuiltinID {
		if !validUUID(id) {
			httpx.WriteError(w, http.StatusNotFound, errNotFound.msg)
			return
		}
		active = &id
	}
	err := pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if active != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM routines WHERE id = $1::uuid AND user_id = $2::uuid)`,
				id, uid).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errNotFound
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE user_programs SET active_routine_id = $2::uuid, updated_at = now() WHERE user_id = $1::uuid`, uid, active)
		if err != nil {
			return fmt.Errorf("activate: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return apiError{http.StatusConflict, "onboarding_required"}
		}
		return nil
	})
	if err != nil {
		writeErr(w, "routine: activate", err)
		return
	}
	h.respond(w, r, uid, id, http.StatusOK)
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request, uid, id string, status int) {
	all, err := Load(r.Context(), h.DB, uid)
	if err != nil {
		httpx.InternalError(w, "routine: load", err)
		return
	}
	for _, rt := range all {
		if rt.ID == id {
			httpx.WriteJSON(w, status, rt)
			return
		}
	}
	httpx.WriteError(w, http.StatusNotFound, errNotFound.msg)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	h.respond(w, r, uid, r.PathValue("id"), http.StatusOK)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	all, err := Load(r.Context(), h.DB, uid)
	if err != nil {
		httpx.InternalError(w, "routine: list", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"routines": all})
}

// Load returns the built-in routine first, then the user's custom routines, oldest first.
func Load(ctx context.Context, db *pgxpool.Pool, uid string) ([]Routine, error) {
	var tmpl string
	var last int
	var active *string
	err := db.QueryRow(ctx, `SELECT template_id, last_completed_index, active_routine_id::text FROM user_programs WHERE user_id = $1::uuid`,
		uid).Scan(&tmpl, &last, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		tmpl, last = BuiltinID, -1
	} else if err != nil {
		return nil, fmt.Errorf("load program: %w", err)
	}

	builtin := Routine{ID: BuiltinID, Builtin: true, Active: active == nil}
	var dayNames []string
	if err := db.QueryRow(ctx, `SELECT name, days FROM program_templates WHERE id = $1`, tmpl).Scan(&builtin.Name, &dayNames); err != nil {
		return nil, fmt.Errorf("load template: %w", err)
	}
	builtin.NextDayIndex = program.NextDayIndex(last, len(dayNames))
	for _, d := range dayNames {
		builtin.Days = append(builtin.Days, Day{Name: d, Exercises: []Slot{}})
	}
	rows, err := db.Query(ctx, `
		SELECT te.day, e.id, e.name, coalesce(e.muscle_group, ''), coalesce(e.equipment, ''), e.default_rest_s,
		       coalesce(e.image_paths[1], ''), e.measure
		FROM template_exercises te JOIN exercises e ON e.id = te.exercise_id
		WHERE te.template_id = $1 ORDER BY te.position`, tmpl)
	if err != nil {
		return nil, fmt.Errorf("load template slots: %w", err)
	}
	for rows.Next() {
		var day string
		var s Slot
		var rest int
		if err := rows.Scan(&day, &s.ExerciseID, &s.Name, &s.MuscleGroup, &s.Equipment, &rest, &s.Image, &s.Measure); err != nil {
			rows.Close()
			return nil, err
		}
		three := progression.SetsPerExercise
		s.HasEngine, s.RestS, s.AutoSets = true, &rest, &three
		for i := range builtin.Days {
			if builtin.Days[i].Name == day {
				builtin.Days[i].Exercises = append(builtin.Days[i].Exercises, s)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Routine{builtin}

	rows, err = db.Query(ctx, `
		SELECT r.id::text, r.name, r.last_completed_index, r.updated_at, d.position, d.name,
		       e.id, e.name, coalesce(e.muscle_group, ''), coalesce(e.equipment, ''), e.rep_scheme IS NOT NULL,
		       e.owner_id IS NOT NULL, re.sets, re.reps_low, re.reps_high, re.auto_sets, re.rest_s, coalesce(e.image_paths[1], ''), e.measure
		FROM routines r
		JOIN routine_days d ON d.routine_id = r.id
		JOIN routine_exercises re ON re.routine_id = d.routine_id AND re.day_position = d.position
		JOIN exercises e ON e.id = re.exercise_id
		WHERE r.user_id = $1::uuid
		ORDER BY r.created_at, r.id, d.position, re.position`, uid)
	if err != nil {
		return nil, fmt.Errorf("load routines: %w", err)
	}
	defer rows.Close()
	lasts := map[string]int{}
	for rows.Next() {
		var id, name, dayName string
		var lastIdx, dayPos int
		var updated time.Time
		var s Slot
		if err := rows.Scan(&id, &name, &lastIdx, &updated, &dayPos, &dayName, &s.ExerciseID, &s.Name, &s.MuscleGroup,
			&s.Equipment, &s.HasEngine, &s.Own, &s.Sets, &s.RepsLow, &s.RepsHigh, &s.AutoSets, &s.RestS, &s.Image, &s.Measure); err != nil {
			return nil, err
		}
		if s.Sets == nil && s.AutoSets == nil {
			three := progression.SetsPerExercise
			s.AutoSets = &three
		}
		if out[len(out)-1].ID != id {
			out = append(out, Routine{ID: id, Name: name, UpdatedAt: updated, Active: active != nil && *active == id, Days: []Day{}})
			lasts[id] = lastIdx
		}
		rt := &out[len(out)-1]
		if len(rt.Days) <= dayPos {
			rt.Days = append(rt.Days, Day{Name: dayName, Exercises: []Slot{}})
		}
		rt.Days[dayPos].Exercises = append(rt.Days[dayPos].Exercises, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := 1; i < len(out); i++ {
		out[i].NextDayIndex = program.NextDayIndex(lasts[out[i].ID], len(out[i].Days))
	}
	done, err := BuildupDone(ctx, db, uid, "")
	if err != nil {
		return nil, err
	}
	for i := 1; i < len(out); i++ {
		if n, on := done[out[i].ID]; on {
			b := progression.Buildup(n, len(out[i].Days))
			out[i].Buildup = &b
		}
	}
	return out, nil
}

// BuildupDone returns, for each of the user's routines with build-up on (or only routineID, if
// given), how many workouts were logged in it since build-up was turned on (D79). A routine with
// build-up off is absent. Skipped days log no workout, so they never count.
func BuildupDone(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, uid, routineID string) (map[string]int, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id::text, count(w.id)
		FROM routines r
		LEFT JOIN workouts w ON w.user_id = r.user_id AND w.routine_id = r.id AND w.status = 'completed'
		                    AND w.completed_at >= r.buildup_started_at
		WHERE r.user_id = $1::uuid AND r.buildup_started_at IS NOT NULL AND ($2 = '' OR r.id::text = $2)
		GROUP BY r.id`, uid, routineID)
	if err != nil {
		return nil, fmt.Errorf("build-up counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
