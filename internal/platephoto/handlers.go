package platephoto

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/config"
	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

const (
	// MaxImageBytes caps an upload. The app sends ~150 KB (1024 px JPEG); 5 MB allows an unresized photo.
	MaxImageBytes = 5 << 20
	maxSaveBytes  = 32 << 10
	// The upload and the model call outlast the server's 15 s defaults (cmd/api); nginx allows 75 s.
	readDeadline  = 30 * time.Second
	writeDeadline = 75 * time.Second
)

// Error codes the app shows as messages (format.js MESSAGES).
const (
	errUnavailable = "photo_unavailable" // no API key configured
	errType        = "unsupported_image"
	errTooLarge    = "image_too_large"
	errUserLimit   = "photo_daily_limit"
	errGlobalLimit = "photo_global_limit"
	errCooldown    = "photo_cooldown"
	errNotFood     = "not_food"
	errBadReply    = "photo_unreadable"
	errProvider    = "photo_analysis_failed"
)

var allowedTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// Handler serves the plate-photo routes. Analyzer nil means the feature isn't configured (no
// ANTHROPIC_API_KEY): the routes still answer, with a clear 503, and the rest of the app is unaffected.
type Handler struct {
	DB       *pgxpool.Pool
	Cfg      config.Config
	Analyzer Analyzer
	Model    string
	Limits   Limits
	Now      func() time.Time // nil means time.Now
}

// Register adds the routes, all for signed-in users only.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /plate/photo/quota", requireUser(http.HandlerFunc(h.quota)))
	mux.Handle("POST /plate/photo", requireUser(http.HandlerFunc(h.analyze)))
	mux.Handle("PUT /plate/photo/{id}", requireUser(http.HandlerFunc(h.save)))
	mux.Handle("GET /plate/quick", requireUser(http.HandlerFunc(h.quickGet)))
	mux.Handle("POST /plate/quick/{food}", requireUser(http.HandlerFunc(h.quickAdd)))
	mux.Handle("DELETE /plate/quick/{food}", requireUser(http.HandlerFunc(h.quickRemove)))
}

func (h *Handler) today() time.Time {
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	return h.Cfg.Today(now())
}

// Quota is GET /plate/photo/quota and part of every analysis answer.
type Quota struct {
	Enabled bool `json:"enabled"`
	Limit   int  `json:"limit"`
	Left    int  `json:"left"`
}

func (h *Handler) quota(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	l, err := h.Limits.For(r.Context(), h.DB, uid)
	if err != nil {
		httpx.InternalError(w, "platephoto: quota", err)
		return
	}
	left, err := Left(r.Context(), h.DB, uid, h.today(), l)
	if err != nil {
		httpx.InternalError(w, "platephoto: quota", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Quota{Enabled: h.Analyzer != nil, Limit: l.UserDaily, Left: left})
}

// Analysis is the answer to POST /plate/photo.
type Analysis struct {
	ID     string `json:"id"`
	Result Result `json:"result"`
	Quota  Quota  `json:"quota"`
}

// analyze takes the photo as the raw request body (Content-Type image/jpeg, png or webp).
func (h *Handler) analyze(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := auth.UserID(ctx)
	if h.Analyzer == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, errUnavailable)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(readDeadline)) // not supported by every writer (tests); fine
	_ = rc.SetWriteDeadline(time.Now().Add(writeDeadline))

	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if !allowedTypes[mt] {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, errType)
		return
	}
	img, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxImageBytes))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, errTooLarge)
		return
	case err != nil:
		httpx.WriteError(w, http.StatusBadRequest, "could not read the image")
		return
	case len(img) == 0 || http.DetectContentType(img) != mt: // the bytes must be what the header says
		httpx.WriteError(w, http.StatusUnsupportedMediaType, errType)
		return
	}

	l, err := h.Limits.For(ctx, h.DB, uid)
	if err != nil {
		httpx.InternalError(w, "platephoto: limits", err)
		return
	}
	day := h.today()
	id, left, err := Reserve(ctx, h.DB, uid, day, h.Model, l)
	var cool *CooldownError
	switch {
	case errors.Is(err, ErrUserLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, errUserLimit)
		return
	case errors.Is(err, ErrGlobalLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, errGlobalLimit)
		return
	case errors.As(err, &cool):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(cool.Wait.Seconds()))))
		httpx.WriteError(w, http.StatusTooManyRequests, errCooldown)
		return
	case err != nil:
		httpx.InternalError(w, "platephoto: reserve", err)
		return
	}

	res, usage, err := h.Analyzer.Analyze(ctx, img, mt)
	status := "ok"
	switch {
	case errors.Is(err, ErrNotFood):
		status = "not_food"
	case err != nil:
		status = "failed"
	}
	// The outcome is recorded even if the user has gone (the request context may be cancelled).
	if ferr := Record(context.WithoutCancel(ctx), h.DB, id, status, usage); ferr != nil {
		log.Printf("platephoto: finish %s: %v", id, ferr)
	}
	if status != "ok" {
		left++ // it didn't count
	}
	q := Quota{Enabled: true, Limit: l.UserDaily, Left: left}
	switch {
	case status == "not_food":
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": errNotFood, "note": res.Note, "quota": q})
	case errors.Is(err, ErrBadReply):
		log.Printf("platephoto: %v", err)
		httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"error": errBadReply, "quota": q})
	case err != nil:
		log.Printf("platephoto: %v", err)
		httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"error": errProvider, "quota": q})
	default:
		httpx.WriteJSON(w, http.StatusOK, Analysis{ID: id, Result: res, Quota: q})
	}
}

// Saved is the meal as stored: the user's final items, the totals and score computed from them.
type Saved struct {
	Items  []Item `json:"items"`
	Totals Totals `json:"totals"`
	Score  int    `json:"score"`
}

// save stores the user's final version of an analysed meal (edited names and portions). Only this
// JSON is kept; totals and score are recomputed here, never taken from the client.
func (h *Handler) save(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UserID(r.Context())
	var body struct {
		Items []Item `json:"items"`
	}
	if !httpx.DecodeJSON(w, r, maxSaveBytes, &body) {
		return
	}
	items, err := CleanItems(body.Items)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(items) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "keep at least one item")
		return
	}
	f := Finish(Result{IsFood: true, Items: items})
	meal, err := json.Marshal(Saved{Items: f.Items, Totals: f.Totals, Score: f.Score})
	if err != nil {
		httpx.InternalError(w, "platephoto: marshal", err)
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE plate_photos SET meal = $3, score = $4, saved_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND status = 'ok'`, r.PathValue("id"), uid, meal, f.Score)
	if err != nil || tag.RowsAffected() == 0 { // a malformed id is a 404 too
		httpx.WriteError(w, http.StatusNotFound, "meal_not_found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Saved{Items: f.Items, Totals: f.Totals, Score: f.Score})
}
