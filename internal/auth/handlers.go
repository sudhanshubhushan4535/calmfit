package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/httpx"
)

const (
	// CookieName is the session cookie.
	CookieName         = "calmfit_session"
	sessionTTL         = 30 * 24 * time.Hour
	sessionTTLInterval = "30 days" // keep in sync with sessionTTL; expiry is computed by the DB clock
	tokenBytes         = 32
	maxBodyBytes       = 64 << 10
)

// Handler serves the auth endpoints.
type Handler struct {
	DB       *pgxpool.Pool
	Verifier Verifier
	// VoiceEnabled is reported by GET /me so the app shows the mic only when the voice route exists.
	VoiceEnabled bool
}

// Me is the response of GET /me: the user plus the features the app should show.
type Me struct {
	User
	VoiceEnabled bool `json:"voice_enabled"`
}

// Register adds the auth routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/google", h.googleLogin)
	mux.HandleFunc("POST /auth/google/redirect", h.googleRedirect)
	mux.HandleFunc("POST /auth/logout", h.logout)
	mux.Handle("GET /me", h.RequireUser(http.HandlerFunc(h.me)))
}

type ctxKey struct{}

// UserID returns the authenticated user's id put there by RequireUser.
func UserID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ctxKey{}).(string)
	return id, ok
}

// RequireUser rejects requests without a live session with 401.
func (h *Handler) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hash, ok := cookieHash(r)
		if !ok {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		uid, err := sessionUserID(r.Context(), h.DB, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			httpx.InternalError(w, "auth: session lookup", err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, uid)))
	})
}

func (h *Handler) googleLogin(w http.ResponseWriter, r *http.Request) {
	// Requiring JSON forces a CORS preflight for cross-site callers, which blocks login CSRF.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}
	var body struct {
		Credential string `json:"credential"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil || body.Credential == "" {
		httpx.WriteError(w, http.StatusBadRequest, "body must be {\"credential\": \"...\"}")
		return
	}

	u, err := h.signIn(w, r, body.Credential)
	var le loginError
	if errors.As(err, &le) {
		httpx.WriteError(w, le.status, le.msg)
		return
	}
	if err != nil {
		httpx.InternalError(w, "auth: sign in", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

// loginError is a sign-in failure the client caused (bad token, unverified email).
type loginError struct {
	status int
	msg    string
}

func (e loginError) Error() string { return e.msg }

// signIn verifies a Google ID token, upserts the user, starts a session and sets its cookie. It
// returns a loginError for the client's mistakes; any other error is internal.
func (h *Handler) signIn(w http.ResponseWriter, r *http.Request, credential string) (User, error) {
	id, err := h.Verifier.Verify(r.Context(), credential)
	if err != nil {
		return User{}, loginError{http.StatusUnauthorized, "invalid credential"}
	}
	if !id.EmailVerified {
		return User{}, loginError{http.StatusForbidden, "email not verified"}
	}
	uid, err := upsertUser(r.Context(), h.DB, id)
	if err != nil {
		return User{}, fmt.Errorf("upsert user: %w", err)
	}
	token := make([]byte, tokenBytes)
	if _, err := rand.Read(token); err != nil {
		return User{}, fmt.Errorf("generate token: %w", err)
	}
	hash := sha256.Sum256(token)
	if err := createSession(r.Context(), h.DB, hash[:], uid); err != nil {
		return User{}, fmt.Errorf("create session: %w", err)
	}
	http.SetCookie(w, sessionCookie(r, base64.RawURLEncoding.EncodeToString(token), int(sessionTTL.Seconds())))
	u, err := getUser(r.Context(), h.DB, uid)
	if err != nil {
		return User{}, fmt.Errorf("load user: %w", err)
	}
	return u, nil
}

// googleRedirect is the login_uri for Google's redirect mode, used by the installed app (standalone
// display mode), where the button's popup can't hand the credential back to the app window. Google
// POSTs a form with the ID token; the g_csrf_token field must match the g_csrf_token cookie that
// Google's script set on this origin (double-submit, Google's documented check). Success or not,
// it redirects to /app so the user stays inside the installed app; /app shows sign-in again when
// there is no session.
func (h *Handler) googleRedirect(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/x-www-form-urlencoded" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "content type must be application/x-www-form-urlencoded")
		return
	}
	if err := r.ParseForm(); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad form")
		return
	}
	c, err := r.Cookie("g_csrf_token")
	form := r.PostForm.Get("g_csrf_token")
	switch {
	case err != nil || c.Value == "" || form == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(form)) != 1:
		log.Printf("auth: google redirect: csrf token missing or mismatched")
	default:
		if _, err := h.signIn(w, r, r.PostForm.Get("credential")); err != nil {
			log.Printf("auth: google redirect: %v", err)
		}
	}
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	uid, _ := UserID(r.Context())
	u, err := getUser(r.Context(), h.DB, uid)
	if errors.Is(err, pgx.ErrNoRows) { // deleted between the session check and now
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err != nil {
		httpx.InternalError(w, "auth: load user", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Me{User: u, VoiceEnabled: h.VoiceEnabled})
}

// logout is idempotent: it deletes the session if there is one and always clears the cookie.
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if hash, ok := cookieHash(r); ok {
		if err := deleteSession(r.Context(), h.DB, hash); err != nil {
			httpx.InternalError(w, "auth: delete session", err)
			return
		}
	}
	ClearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// cookieHash decodes the session cookie and returns SHA-256 of the raw token.
func cookieHash(r *http.Request) ([]byte, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	sum := sha256.Sum256(raw)
	return sum[:], true
}

// ClearSessionCookie tells the browser to drop the session cookie (logout, account deletion).
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, sessionCookie(r, "", -1))
}

func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !isLocalhost(r.Host),
	}
}

// isLocalhost reports whether host (optionally with port) is a loopback name, where cookies can't be Secure over http.
func isLocalhost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
