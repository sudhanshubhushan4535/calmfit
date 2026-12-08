-- +goose Up
-- Plate photo → macros (D68). One row per analysis request: it is the quota record (status), the
-- spend log (model, tokens) and, once the user saves, their final edited meal. The photo itself is
-- never stored.
CREATE TABLE plate_photos (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- CASCADE: hard-deleting a user removes their rows (account deletion also deletes them)
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- the user's local calendar date (config timezone, IST): the daily limits count per local day
    local_date    date NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    -- pending: reserved, the model call is running. ok counts toward the daily limit; not_food and
    -- failed don't. A pending row older than a few minutes is treated as failed (a crashed request).
    status        text NOT NULL CHECK (status IN ('pending', 'ok', 'not_food', 'failed')),
    model         text NOT NULL,
    input_tokens  int,
    output_tokens int,
    -- the user's final result (items, totals, score), set by save; NULL until then
    meal          jsonb,
    score         int CHECK (score BETWEEN 0 AND 100),
    saved_at      timestamptz
);

-- Per-user daily count and cooldown. The global daily count scans one day's rows (at most a few
-- hundred), so it gets no index of its own.
CREATE INDEX plate_photos_user_day ON plate_photos (user_id, local_date);

-- +goose Down
DROP TABLE plate_photos;
