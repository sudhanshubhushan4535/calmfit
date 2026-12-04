-- +goose Up
-- Exercise swaps and editable workout history (D60). Additive: every existing row keeps its meaning
-- (planned_exercise_id NULL and added false = performed as the routine planned it), and code
-- without this migration's columns keeps working against the new schema, so the release can be
-- rolled back by image alone.
--
-- workout_exercises.exercise_id stays the exercise actually performed, so every set, history,
-- record, chart and engine query keeps reading the actual exercise and never the planned one.
ALTER TABLE workout_exercises
    -- the routine's exercise this row replaced (a swap); NULL = performed as planned, or an extra.
    -- Deferred like exercise_id, so hard-deleting a user cascades in either order.
    ADD COLUMN planned_exercise_id text REFERENCES exercises (id) DEFERRABLE INITIALLY DEFERRED,
    -- true = not in the routine: an extra exercise added to a finished workout
    ADD COLUMN added boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT workout_exercises_origin_check CHECK (
        NOT (added AND planned_exercise_id IS NOT NULL) AND planned_exercise_id <> exercise_id);

-- For the FK check when an exercise row is deleted (user hard-delete). Partial: swaps are rare,
-- so the index stays tiny. Nothing else reads by planned_exercise_id.
CREATE INDEX workout_exercises_planned_idx ON workout_exercises (planned_exercise_id)
    WHERE planned_exercise_id IS NOT NULL;

-- +goose Down
-- Loses only which exercise a swapped row replaced and the "added" mark. Every set stays on the
-- exercise actually performed, so history and progress are unchanged.
DROP INDEX workout_exercises_planned_idx;
ALTER TABLE workout_exercises
    DROP CONSTRAINT workout_exercises_origin_check,
    DROP COLUMN added,
    DROP COLUMN planned_exercise_id;
