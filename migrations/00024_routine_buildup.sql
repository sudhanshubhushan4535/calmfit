-- +goose Up
-- Build-up (D79): when set, the routine caps every slot's sets by round, counted in logged workouts
-- of this routine since this moment. NULL = off (every existing routine). Additive.
ALTER TABLE routines ADD COLUMN buildup_started_at timestamptz;

-- +goose Down
ALTER TABLE routines DROP COLUMN buildup_started_at;
