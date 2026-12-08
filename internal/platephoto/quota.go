package platephoto

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits are the cost guards (env-configurable, see cmd/api).
type Limits struct {
	UserDaily   int           // successful analyses per user per local day
	GlobalDaily int           // analyses per local day across all users
	Cooldown    time.Duration // minimum gap between one user's requests (0 = none)
	// PerUser overrides UserDaily for some accounts, keyed by lower-case email
	// (PLATE_PHOTO_USER_LIMITS, set only in the server's env file).
	PerUser map[string]int
}

// DefaultLimits: 3 per user, 300 in all, one request per 15 s.
var DefaultLimits = Limits{UserDaily: 3, GlobalDaily: 300, Cooldown: 15 * time.Second}

var (
	ErrUserLimit   = errors.New("platephoto: user daily limit reached")
	ErrGlobalLimit = errors.New("platephoto: global daily limit reached")
)

// CooldownError says how long until the user may ask again.
type CooldownError struct{ Wait time.Duration }

func (e *CooldownError) Error() string { return fmt.Sprintf("platephoto: cooldown, wait %s", e.Wait) }

// staleAfter: a pending row older than this belongs to a request that died; it stops counting.
// Longer than any call can take (totalDeadline).
const staleAfter = 3 * time.Minute

// lockKey is the advisory lock that serialises reservations (check + insert), so concurrent requests
// can't both see room for one more. It is held only for those few milliseconds, never during the call.
const lockKey = 0x706c617465 // "plate"

// counts is the SQL condition for a row that uses up quota: a success, or a call still running.
const counts = `(status = 'ok' OR (status = 'pending' AND created_at > now() - make_interval(secs => $3)))`

// Reserve checks the limits and, if there is room, records a pending request for uid on day (the
// local date) and returns its id and how many successful analyses the user has left after it.
// Failed and not-food requests never count; a pending one counts until Record or until stale.
func Reserve(ctx context.Context, db *pgxpool.Pool, uid string, day time.Time, model string, l Limits) (string, int, error) {
	var id string
	var used int
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(lockKey)); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		var global int
		var waitS float64
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE user_id = $1::uuid AND `+counts+`),
			       count(*) FILTER (WHERE `+counts+`),
			       coalesce((SELECT extract(epoch FROM max(created_at) + make_interval(secs => $4) - now())
			                 FROM plate_photos WHERE user_id = $1::uuid AND local_date >= $2::date - 1), 0)
			FROM plate_photos WHERE local_date = $2::date`,
			uid, day, staleAfter.Seconds(), l.Cooldown.Seconds()).Scan(&used, &global, &waitS); err != nil {
			return fmt.Errorf("count: %w", err)
		}
		switch {
		case used >= l.UserDaily:
			return ErrUserLimit
		case global >= l.GlobalDaily:
			return ErrGlobalLimit
		case l.Cooldown > 0 && waitS > 0:
			return &CooldownError{Wait: time.Duration(waitS * float64(time.Second))}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO plate_photos (user_id, local_date, status, model) VALUES ($1::uuid, $2::date, 'pending', $3)
			RETURNING id::text`, uid, day, model).Scan(&id)
	})
	if err != nil {
		return "", 0, err
	}
	return id, l.UserDaily - used - 1, nil
}

// Record records how a reserved request ended and what it cost.
func Record(ctx context.Context, db *pgxpool.Pool, id, status string, u Usage) error {
	_, err := db.Exec(ctx, `
		UPDATE plate_photos SET status = $2, model = coalesce(nullif($3, ''), model), input_tokens = $4, output_tokens = $5
		WHERE id = $1::uuid AND status = 'pending'`, id, status, u.Model, u.InputTokens, u.OutputTokens)
	return err
}

// Left is how many successful analyses uid has left on day.
func Left(ctx context.Context, db *pgxpool.Pool, uid string, day time.Time, l Limits) (int, error) {
	var used int
	err := db.QueryRow(ctx, `SELECT count(*) FROM plate_photos WHERE user_id = $1::uuid AND local_date = $2::date AND `+counts,
		uid, day, staleAfter.Seconds()).Scan(&used)
	return max(0, l.UserDaily-used), err
}

// For returns l with UserDaily set for the signed-in user uid: their PerUser override, if any.
func (l Limits) For(ctx context.Context, db *pgxpool.Pool, uid string) (Limits, error) {
	if len(l.PerUser) == 0 {
		return l, nil
	}
	var email string
	if err := db.QueryRow(ctx, `SELECT coalesce(lower(email), '') FROM users WHERE id = $1::uuid`, uid).Scan(&email); err != nil {
		return l, fmt.Errorf("platephoto: user email: %w", err)
	}
	if n, ok := l.PerUser[email]; ok {
		l.UserDaily = n
	}
	return l, nil
}
