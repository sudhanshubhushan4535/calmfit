-- +goose Up
-- Rest between sets (D64). The app counts up from the moment a set is logged; logging the next set
-- of the same exercise records the gap here, on that next set. NULL = not measured: set 1, a gap
-- over 10 minutes (a break, not a rest), another exercise in between, or sets logged before this.
-- Additive: code without this column keeps working, so a release can be rolled back by image alone.
ALTER TABLE workout_sets
    ADD COLUMN rest_s int CHECK (rest_s BETWEEN 0 AND 600);

-- +goose Down
ALTER TABLE workout_sets DROP COLUMN rest_s;
