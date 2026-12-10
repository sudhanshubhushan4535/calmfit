-- +goose Up
-- Timed and distance exercises (D74): a plank is held for seconds and a farmer's carry walked for
-- metres; neither has reps. Additive: every existing exercise is 'reps' and every existing set keeps
-- reps 1–50 with no duration or distance. A timed or distance set stores reps = 0 (not NULL), so
-- code without this migration still reads every row, and a release can be rolled back by image alone.
-- Weight stays its own property (weight_step_g), so a carry is weight + distance and a plank is
-- time alone.
ALTER TABLE exercises
    ADD COLUMN measure text NOT NULL DEFAULT 'reps' CHECK (measure IN ('reps', 'time', 'distance')),
    -- the engine (R1–R17) progresses weight × reps only
    ADD CONSTRAINT exercises_measure_engine_check CHECK (measure = 'reps' OR rep_scheme IS NULL);

ALTER TABLE workout_sets
    -- a hold or a timed carry, seconds (up to an hour)
    ADD COLUMN duration_s int CHECK (duration_s BETWEEN 1 AND 3600),
    -- a carry or a sled push, metres (up to 10 km)
    ADD COLUMN distance_m int CHECK (distance_m BETWEEN 1 AND 10000),
    DROP CONSTRAINT workout_sets_reps_check,
    ADD CONSTRAINT workout_sets_reps_check CHECK (reps BETWEEN 0 AND 50),
    -- exactly one measure per set: reps 1–50, or reps 0 with a duration or a distance (not both)
    ADD CONSTRAINT workout_sets_measure_check CHECK (
        CASE WHEN reps > 0 THEN duration_s IS NULL AND distance_m IS NULL
             ELSE (duration_s IS NULL) <> (distance_m IS NULL) END);

-- +goose Down
-- Fails while timed or distance sets exist: they have no reps to fall back to.
ALTER TABLE workout_sets
    DROP CONSTRAINT workout_sets_measure_check,
    DROP CONSTRAINT workout_sets_reps_check,
    ADD CONSTRAINT workout_sets_reps_check CHECK (reps BETWEEN 1 AND 50),
    DROP COLUMN distance_m,
    DROP COLUMN duration_s;
ALTER TABLE exercises
    DROP CONSTRAINT exercises_measure_engine_check,
    DROP COLUMN measure;
