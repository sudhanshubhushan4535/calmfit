package platephoto

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

// QuickFood is a food the user logs with one tap: fixed macros per unit, no photo, no AI (D69).
type QuickFood struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Short string `json:"short"` // chip label
	Unit  string `json:"unit"`  // what one tap is
	Per   Totals `json:"per"`   // macros for one unit
	Count int    `json:"count"`
}

// QuickFoods is the fixed list. Whey: one ~30 g scoop of a typical concentrate.
var QuickFoods = []QuickFood{
	{ID: "whey", Name: "Whey protein", Short: "Whey", Unit: "1 scoop",
		Per: Totals{Calories: 120, ProteinG: 24, CarbsG: 3, FatG: 1.5, FiberG: 0}},
}

// maxQuickPerDay caps taps per food per day (a stuck finger, not a diet rule).
const maxQuickPerDay = 20

func quickFood(id string) (QuickFood, bool) {
	for _, f := range QuickFoods {
		if f.ID == id {
			return f, true
		}
	}
	return QuickFood{}, false
}

// QuickDay is GET /plate/quick: today's count per food and the macros they add up to.
type QuickDay struct {
	Date   string      `json:"date"`
	Foods  []QuickFood `json:"foods"`
	Totals Totals      `json:"totals"`
}

func quickDay(ctx context.Context, db *pgxpool.Pool, uid string, day time.Time) (QuickDay, error) {
	counts := map[string]int{}
	rows, err := db.Query(ctx, `SELECT food, count(*) FROM quick_adds WHERE user_id = $1::uuid AND local_date = $2::date GROUP BY food`, uid, day)
	if err != nil {
		return QuickDay{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var f string
		var n int
		if err := rows.Scan(&f, &n); err != nil {
			return QuickDay{}, err
		}
		counts[f] = n
	}
	if err := rows.Err(); err != nil {
		return QuickDay{}, err
	}
	out := QuickDay{Date: day.Format("2006-01-02"), Foods: make([]QuickFood, 0, len(QuickFoods))}
	var t Totals
	for _, f := range QuickFoods {
		f.Count = counts[f.ID]
		n := float64(f.Count)
		t.Calories += f.Per.Calories * n
		t.ProteinG += f.Per.ProteinG * n
		t.CarbsG += f.Per.CarbsG * n
		t.FatG += f.Per.FatG * n
		t.FiberG += f.Per.FiberG * n
		out.Foods = append(out.Foods, f)
	}
	out.Totals = Totals{round1(t.Calories), round1(t.ProteinG), round1(t.CarbsG), round1(t.FatG), round1(t.FiberG)}
	return out, nil
}

func (h *Handler) quickGet(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	d, err := quickDay(r.Context(), h.DB, uid, h.today())
	if err != nil {
		httpx.InternalError(w, "platephoto: quick", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// quickAdd is POST /plate/quick/{food}: one more unit today.
func (h *Handler) quickAdd(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := auth.UserID(ctx)
	f, ok := quickFood(r.PathValue("food"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "unknown_food")
		return
	}
	day := h.today()
	// Insert only while under the cap, in one statement, so two fast taps can't pass it together
	// by much (at most one over; harmless).
	tag, err := h.DB.Exec(ctx, `
		INSERT INTO quick_adds (user_id, local_date, food)
		SELECT $1::uuid, $2::date, $3
		WHERE (SELECT count(*) FROM quick_adds WHERE user_id = $1::uuid AND local_date = $2::date AND food = $3) < $4`,
		uid, day, f.ID, maxQuickPerDay)
	if err != nil {
		httpx.InternalError(w, "platephoto: quick add", err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, http.StatusTooManyRequests, "quick_limit")
		return
	}
	h.quickGet(w, r)
}

// quickRemove is DELETE /plate/quick/{food}: undo today's latest unit (none left: no change).
func (h *Handler) quickRemove(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := auth.UserID(ctx)
	f, ok := quickFood(r.PathValue("food"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "unknown_food")
		return
	}
	if _, err := h.DB.Exec(ctx, `
		DELETE FROM quick_adds WHERE id = (
			SELECT id FROM quick_adds WHERE user_id = $1::uuid AND local_date = $2::date AND food = $3
			ORDER BY created_at DESC LIMIT 1)`, uid, h.today(), f.ID); err != nil {
		httpx.InternalError(w, "platephoto: quick remove", err)
		return
	}
	h.quickGet(w, r)
}
