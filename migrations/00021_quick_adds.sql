-- Quick add (D69): one row per tap of a fixed food ("1 scoop whey"). The macros live in code
-- (platephoto.QuickFoods), so a row is only who, which day and which food. No AI call.
-- +goose Up
CREATE TABLE quick_adds (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    local_date date NOT NULL,
    food text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX quick_adds_user_day ON quick_adds (user_id, local_date);

-- +goose Down
DROP TABLE quick_adds;
