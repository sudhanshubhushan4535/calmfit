// Package exercise serves the exercise library (D55): search and browse (20 per page), an
// exercise's how-to, and a user's own exercises. A standard exercise has one id everywhere, so its
// history is shared across routines; a user's own exercise is visible only to its owner.
package exercise

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
	"github.com/sudhanshubhushan4535/calmfit/internal/progression"
	"github.com/sudhanshubhushan4535/calmfit/internal/seed"
)

// CuesStatus marks the seeded cues as not yet checked by a coach.
const CuesStatus = "review"

const (
	// PageSize is how many results one page of the library returns.
	PageSize     = 20
	maxQueryLen  = 60
	maxNameLen   = 60
	maxBodyBytes = 4 << 10
	// DefaultRestS is the rest between sets for a newly created own exercise: 1:30, like everything
	// in the library but the big compound lifts (D78). Existing own exercises keep theirs.
	DefaultRestS = 90
	// CustomPrefix starts every user-made exercise id, so it can never collide with the library.
	CustomPrefix = "custom_"
)

// Handler serves the exercise routes.
type Handler struct {
	DB *pgxpool.Pool
}

// Register adds the routes, wrapped in requireUser.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /exercises", requireUser(http.HandlerFunc(h.list)))
	mux.Handle("POST /exercises", requireUser(http.HandlerFunc(h.create)))
	mux.Handle("GET /exercises/{id}", requireUser(http.HandlerFunc(h.get)))
}

// HowTo is an exercise's instructions, cues and images. Images are served from /static.
type HowTo struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Equipment        *string  `json:"equipment"`
	MuscleGroup      *string  `json:"muscle_group"`
	TargetMuscle     *string  `json:"target_muscle"`
	SecondaryMuscles []string `json:"secondary_muscles"`
	MovementType     *string  `json:"movement_type"`
	DefaultRestS     int      `json:"default_rest_s"`
	HasEngine        bool     `json:"has_engine"`
	Own              bool     `json:"own"`
	Measure          string   `json:"measure"` // reps, time or distance (R19)
	Instructions     []string `json:"instructions"`
	Cues             []string `json:"cues"`
	CuesStatus       string   `json:"cues_status"`
	Images           []string `json:"images"`
}

// Item is one search result.
type Item struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	MuscleGroup  *string `json:"muscle_group"`
	Equipment    *string `json:"equipment"`
	MovementType *string `json:"movement_type"`
	DefaultRestS int     `json:"default_rest_s"`
	HasEngine    bool    `json:"has_engine"`
	Own          bool    `json:"own"`
	Measure      string  `json:"measure"` // reps, time or distance (R19)
	Image        *string `json:"image"`   // first image, or null: the app draws a fallback
	// Existing is set by POST /exercises when the name matched an exercise the user can already
	// see (a library name or alias, or one of their own), which is returned instead of a new one.
	Existing bool `json:"existing,omitempty"`
}

// Page is the response of GET /exercises.
type Page struct {
	Items      []Item `json:"items"`
	NextOffset *int   `json:"next_offset"` // null when there are no more results
}

// searchWords splits a query into the words matched against the name: lower case, letters and
// digits only, a trailing "s" dropped (the SQL side, normName, does the same). Words shorter than 3
// after that are left out: "ab" or "up" would match inside unrelated names (cABle, pull-UP is
// found by "pull"). Gym names vary in hyphens, spaces, plurals and word order, so "pull ups",
// "skull crusher", "tricep pushdown" and "seated row" all find their exercise (pilot feedback, D73).
func searchWords(q string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return unicode.IsSpace(r) || r == '-' || r == '/' }) {
		w := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, f)
		w = strings.TrimSuffix(w, "s")
		if len(w) >= 3 {
			out = append(out, w)
		}
	}
	return out
}

// normName is searchWords' rule in SQL, for a name, alias or muscle group: lower case, each word's
// trailing "s" dropped, then only letters and digits.
func normName(col string) string {
	return `regexp_replace(regexp_replace(lower(` + col + `), 's\y', '', 'g'), '[^a-z0-9]', '', 'g')`
}

// likePattern escapes LIKE wildcards so a search is a plain substring match.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	qs := r.URL.Query()
	q := strings.TrimSpace(qs.Get("q"))
	group, equipment := qs.Get("group"), qs.Get("equipment")
	offset, _ := strconv.Atoi(qs.Get("offset"))
	switch {
	case utf8.RuneCountInString(q) > maxQueryLen:
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("q must be at most %d characters", maxQueryLen))
		return
	case group != "" && !slices.Contains(seed.MuscleGroups, group):
		httpx.WriteError(w, http.StatusBadRequest, "unknown muscle group")
		return
	case offset < 0:
		offset = 0
	}
	if equipment == "bodyweight" {
		equipment = "-" // stored as NULL
	}
	// ~150 rows: a sequential scan with ILIKE is faster than any index would be (no speculative GIN).
	// The user's own exercises come first, then the library by name.
	rows, err := h.DB.Query(r.Context(), `
		SELECT id, name, muscle_group, equipment, movement_type, default_rest_s, rep_scheme IS NOT NULL,
		       owner_id IS NOT NULL, measure, image_paths[1]
		FROM exercises
		WHERE (owner_id IS NULL OR owner_id = $1::uuid)
		  AND ($2 = '' OR name ILIKE $3 OR EXISTS (SELECT 1 FROM unnest(aliases) a WHERE a ILIKE $3)
		       OR (cardinality($8::text[]) > 0 AND (
		           NOT EXISTS (SELECT 1 FROM unnest($8::text[]) w
		                       WHERE strpos(`+normName("name || ' ' || coalesce(muscle_group, '')")+`, w) = 0)
		           OR EXISTS (SELECT 1 FROM unnest(aliases) a WHERE NOT EXISTS (
		               SELECT 1 FROM unnest($8::text[]) w WHERE strpos(`+normName("a")+`, w) = 0)))))
		  AND ($4 = '' OR muscle_group = $4)
		  AND ($5 = '' OR ($5 = '-' AND equipment IS NULL) OR equipment = $5)
		ORDER BY owner_id IS NULL,
		         -- best match first: the exact name or alias ("ohp"), then names that start with the query
		         CASE WHEN $2 = '' THEN 2
		              WHEN lower(name) = lower($2) OR EXISTS (SELECT 1 FROM unnest(aliases) a WHERE lower(a) = lower($2)) THEN 0
		              WHEN name ILIKE $9 OR EXISTS (SELECT 1 FROM unnest(aliases) a WHERE a ILIKE $9) THEN 1
		              ELSE 2 END,
		         name, id
		LIMIT $6 OFFSET $7`, uid, q, likePattern(q), group, equipment, PageSize+1, offset, searchWords(q), strings.TrimPrefix(likePattern(q), "%"))
	if err != nil {
		httpx.InternalError(w, "exercise: search", err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		err := row.Scan(&it.ID, &it.Name, &it.MuscleGroup, &it.Equipment, &it.MovementType, &it.DefaultRestS,
			&it.HasEngine, &it.Own, &it.Measure, &it.Image)
		return it, err
	})
	if err != nil {
		httpx.InternalError(w, "exercise: scan", err)
		return
	}
	p := Page{Items: items}
	if len(items) > PageSize {
		p.Items = items[:PageSize]
		next := offset + PageSize
		p.NextOffset = &next
	}
	if p.Items == nil {
		p.Items = []Item{}
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// create adds a user's own exercise. Only the name is required; it gets logging and history but no
// automatic progression (R18), and is visible only to its owner: other users never see it, so two
// users' names for one movement can't clash or leak. A name the user can already see is reused.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	var body struct {
		Name        string  `json:"name"`
		MuscleGroup *string `json:"muscle_group"`
		Equipment   *string `json:"equipment"`
		Measure     string  `json:"measure"` // "" = reps; time or distance for a hold or a carry (R19)
	}
	if !httpx.DecodeJSON(w, r, maxBodyBytes, &body) {
		return
	}
	body.Name = strings.Join(strings.Fields(body.Name), " ")
	if body.Name == "" || utf8.RuneCountInString(body.Name) > maxNameLen {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("name must be 1–%d characters", maxNameLen))
		return
	}
	if body.MuscleGroup != nil && *body.MuscleGroup == "" {
		body.MuscleGroup = nil
	}
	if body.MuscleGroup != nil && !slices.Contains(seed.MuscleGroups, *body.MuscleGroup) {
		httpx.WriteError(w, http.StatusBadRequest, "unknown muscle group")
		return
	}
	if body.Equipment != nil && (*body.Equipment == "" || *body.Equipment == "bodyweight") {
		body.Equipment = nil
	}
	if body.Measure == "" {
		body.Measure = string(progression.MeasureReps)
	}
	if !progression.Measure(body.Measure).Valid() {
		httpx.WriteError(w, http.StatusBadRequest, "measure must be reps, time or distance")
		return
	}
	if body.Equipment != nil && utf8.RuneCountInString(*body.Equipment) > 30 {
		httpx.WriteError(w, http.StatusBadRequest, "equipment must be at most 30 characters")
		return
	}
	// Same name (any case) as a library exercise or alias, or as one of the user's own: return that
	// one, so the user doesn't split one exercise's history across two ids (D64). Library first.
	var ex Item
	err := h.DB.QueryRow(r.Context(), `
		SELECT id, name, muscle_group, equipment, movement_type, default_rest_s, rep_scheme IS NOT NULL,
		       owner_id IS NOT NULL, measure, image_paths[1]
		FROM exercises
		WHERE (owner_id IS NULL OR owner_id = $1::uuid)
		  AND (lower(name) = lower($2) OR (owner_id IS NULL AND EXISTS (SELECT 1 FROM unnest(aliases) a WHERE lower(a) = lower($2))))
		ORDER BY owner_id IS NOT NULL, id
		LIMIT 1`, uid, body.Name).Scan(&ex.ID, &ex.Name, &ex.MuscleGroup, &ex.Equipment, &ex.MovementType,
		&ex.DefaultRestS, &ex.HasEngine, &ex.Own, &ex.Measure, &ex.Image)
	switch {
	case err == nil:
		ex.Existing = true
		httpx.WriteJSON(w, http.StatusOK, ex)
		return
	case !errors.Is(err, pgx.ErrNoRows):
		httpx.InternalError(w, "exercise: find existing", err)
		return
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		httpx.InternalError(w, "exercise: id", err)
		return
	}
	it := Item{ID: CustomPrefix + hex.EncodeToString(b), Name: body.Name, MuscleGroup: body.MuscleGroup,
		Equipment: body.Equipment, DefaultRestS: DefaultRestS, Own: true, Measure: body.Measure}
	if _, err := h.DB.Exec(r.Context(), `
		INSERT INTO exercises (id, name, owner_id, muscle_group, equipment, default_rest_s, measure)
		VALUES ($1, $2, $3::uuid, $4, $5, $6, $7)`, it.ID, it.Name, uid, it.MuscleGroup, it.Equipment, it.DefaultRestS, it.Measure); err != nil {
		httpx.InternalError(w, "exercise: create", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, it)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	var x HowTo
	err := h.DB.QueryRow(r.Context(), `
		SELECT id, name, equipment, muscle_group, target_muscle, secondary_muscles, movement_type, default_rest_s,
		       rep_scheme IS NOT NULL, owner_id IS NOT NULL, measure, instructions, cues, image_paths
		FROM exercises WHERE id = $1 AND (owner_id IS NULL OR owner_id = $2::uuid)`,
		r.PathValue("id"), uid).Scan(&x.ID, &x.Name, &x.Equipment, &x.MuscleGroup, &x.TargetMuscle, &x.SecondaryMuscles,
		&x.MovementType, &x.DefaultRestS, &x.HasEngine, &x.Own, &x.Measure, &x.Instructions, &x.Cues, &x.Images)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "exercise_not_found")
		return
	}
	if err != nil {
		httpx.InternalError(w, "exercise: load", err)
		return
	}
	x.CuesStatus = CuesStatus
	httpx.WriteJSON(w, http.StatusOK, x)
}
