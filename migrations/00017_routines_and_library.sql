-- +goose Up
-- Custom routines, a larger exercise library with user-owned exercises, and per-slot prescriptions
-- (D55). Additive for existing data: every current row keeps its meaning. The built-in Push/Pull/Legs
-- routine stays in user_programs (its position is still user_programs.last_completed_index);
-- custom routines keep their own position, so switching never resets either one.

-- Library metadata. The engine columns become optional: bodyweight/kettlebell/band exercises and
-- user-made exercises have no engine config, so they get logging and history but no automatic
-- progression (R18 covers custom prescriptions on exercises with a weight step).
ALTER TABLE exercises
    -- NULL = standard library exercise; set = a user's own exercise, visible only to them
    ADD COLUMN owner_id uuid REFERENCES users (id) ON DELETE CASCADE,
    -- display grouping for browsing (chest, back, ...); NULL allowed for user-made exercises
    ADD COLUMN muscle_group text,
    ADD COLUMN secondary_muscles text[] NOT NULL DEFAULT '{}',
    -- suggested rest between sets, seconds
    ADD COLUMN default_rest_s int NOT NULL DEFAULT 90 CHECK (default_rest_s BETWEEN 0 AND 600),
    ALTER COLUMN target_muscle DROP NOT NULL,
    ALTER COLUMN movement_type DROP NOT NULL,
    ALTER COLUMN muscle_size DROP NOT NULL,
    ALTER COLUMN rep_scheme DROP NOT NULL,
    ALTER COLUMN rep_step DROP NOT NULL,
    ALTER COLUMN weight_step_g DROP NOT NULL,
    -- the engine config is all-or-nothing, and needs a weight step
    ADD CONSTRAINT exercises_engine_config_check CHECK (
        (muscle_size IS NULL) = (rep_scheme IS NULL) AND (rep_scheme IS NULL) = (rep_step IS NULL)
        AND (rep_scheme IS NULL OR weight_step_g IS NOT NULL)),
    -- user-made exercises never get the engine (no invented progression for them)
    ADD CONSTRAINT exercises_owner_no_engine_check CHECK (owner_id IS NULL OR (rep_scheme IS NULL AND weight_step_g IS NULL)),
    ADD CONSTRAINT exercises_muscle_group_check CHECK (muscle_group IN (
        'chest', 'back', 'shoulders', 'biceps', 'triceps', 'forearms', 'quads', 'hamstrings', 'glutes',
        'calves', 'core', 'full_body'));
-- "my exercises" lookups; partial, so the standard library adds nothing to it
CREATE INDEX exercises_owner_id_idx ON exercises (owner_id) WHERE owner_id IS NOT NULL;

-- workout_exercises pointed at exercises with RESTRICT. The same check, deferred to commit, still
-- stops an exercise with logged history from being deleted, but lets hard-deleting a user cascade
-- to their workouts and their own exercises in either order.
ALTER TABLE workout_exercises
    DROP CONSTRAINT workout_exercises_exercise_id_fkey,
    ADD CONSTRAINT workout_exercises_exercise_id_fkey FOREIGN KEY (exercise_id) REFERENCES exercises (id)
        DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE routines (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id               uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name                  text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    -- like user_programs: index of the last completed day, -1 = none yet; rotation is sequential
    last_completed_index  int  NOT NULL DEFAULT -1 CHECK (last_completed_index >= -1),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX routines_user_id_idx ON routines (user_id);

CREATE TABLE routine_days (
    routine_id  uuid NOT NULL REFERENCES routines (id) ON DELETE CASCADE,
    -- 0-based rotation order
    position    int  NOT NULL CHECK (position >= 0),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    PRIMARY KEY (routine_id, position)
);

CREATE TABLE routine_exercises (
    routine_id    uuid NOT NULL,
    day_position  int  NOT NULL,
    position      int  NOT NULL CHECK (position >= 0),
    -- deferred for the same reason as workout_exercises
    exercise_id   text NOT NULL REFERENCES exercises (id) DEFERRABLE INITIALLY DEFERRED,
    -- NULL sets = "CalmFit auto": the engine's prescription (R1); otherwise straight sets in a rep range (R18)
    sets          int  CHECK (sets BETWEEN 1 AND 10),
    reps_low      int  CHECK (reps_low BETWEEN 1 AND 50),
    reps_high     int  CHECK (reps_high BETWEEN 1 AND 50),
    rest_s        int  NOT NULL CHECK (rest_s BETWEEN 0 AND 600),
    CHECK ((sets IS NULL) = (reps_low IS NULL) AND (sets IS NULL) = (reps_high IS NULL)),
    CHECK (reps_low <= reps_high),
    PRIMARY KEY (routine_id, day_position, position),
    -- workout_exercises is keyed by (workout, exercise), so an exercise appears once per day
    UNIQUE (routine_id, day_position, exercise_id),
    FOREIGN KEY (routine_id, day_position) REFERENCES routine_days (routine_id, position) ON DELETE CASCADE
);

-- NULL = the built-in Push/Pull/Legs routine is active (every existing user stays on it)
ALTER TABLE user_programs
    ADD COLUMN active_routine_id uuid REFERENCES routines (id) ON DELETE SET NULL;

-- A workout now belongs to the template routine (template_id) or a custom routine (routine_id).
-- routine_name is copied at start, so history keeps its context if the routine is renamed or deleted.
ALTER TABLE workouts
    ALTER COLUMN template_id DROP NOT NULL,
    ADD COLUMN routine_id uuid REFERENCES routines (id) ON DELETE SET NULL,
    ADD COLUMN routine_name text,
    ADD CONSTRAINT workouts_routine_check CHECK (template_id IS NOT NULL OR routine_name IS NOT NULL);

-- The slot's prescription, copied at start. NULL sets = the engine's (existing rows).
ALTER TABLE workout_exercises
    ADD COLUMN sets      int CHECK (sets BETWEEN 1 AND 10),
    ADD COLUMN reps_low  int CHECK (reps_low BETWEEN 1 AND 50),
    ADD COLUMN reps_high int CHECK (reps_high BETWEEN 1 AND 50),
    ADD COLUMN rest_s    int CHECK (rest_s BETWEEN 0 AND 600),
    ADD CONSTRAINT workout_exercises_rx_check CHECK ((sets IS NULL) = (reps_low IS NULL) AND (sets IS NULL) = (reps_high IS NULL));

-- Custom prescriptions allow up to 10 sets; bodyweight sets are logged at 0 kg.
ALTER TABLE workout_sets
    DROP CONSTRAINT workout_sets_set_number_check,
    ADD CONSTRAINT workout_sets_set_number_check CHECK (set_number BETWEEN 1 AND 10),
    DROP CONSTRAINT workout_sets_weight_g_check,
    ADD CONSTRAINT workout_sets_weight_g_check CHECK (weight_g >= 0);

-- +goose Down
-- Fails if rows use the new ranges (sets > 3, 0 kg, custom routines): that data has no old shape.
ALTER TABLE workout_sets
    DROP CONSTRAINT workout_sets_weight_g_check,
    ADD CONSTRAINT workout_sets_weight_g_check CHECK (weight_g > 0),
    DROP CONSTRAINT workout_sets_set_number_check,
    ADD CONSTRAINT workout_sets_set_number_check CHECK (set_number BETWEEN 1 AND 3);
ALTER TABLE workout_exercises
    DROP CONSTRAINT workout_exercises_rx_check,
    DROP COLUMN rest_s, DROP COLUMN reps_high, DROP COLUMN reps_low, DROP COLUMN sets;
ALTER TABLE workouts
    DROP CONSTRAINT workouts_routine_check,
    DROP COLUMN routine_name, DROP COLUMN routine_id,
    ALTER COLUMN template_id SET NOT NULL;
ALTER TABLE user_programs DROP COLUMN active_routine_id;
DROP TABLE routine_exercises;
DROP TABLE routine_days;
DROP TABLE routines;
ALTER TABLE workout_exercises
    DROP CONSTRAINT workout_exercises_exercise_id_fkey,
    ADD CONSTRAINT workout_exercises_exercise_id_fkey FOREIGN KEY (exercise_id) REFERENCES exercises (id) ON DELETE RESTRICT;
DROP INDEX exercises_owner_id_idx;
DELETE FROM exercises WHERE owner_id IS NOT NULL OR rep_scheme IS NULL;
ALTER TABLE exercises
    DROP CONSTRAINT exercises_muscle_group_check,
    DROP CONSTRAINT exercises_owner_no_engine_check,
    DROP CONSTRAINT exercises_engine_config_check,
    ALTER COLUMN weight_step_g SET NOT NULL,
    ALTER COLUMN rep_step SET NOT NULL,
    ALTER COLUMN rep_scheme SET NOT NULL,
    ALTER COLUMN muscle_size SET NOT NULL,
    ALTER COLUMN movement_type SET NOT NULL,
    ALTER COLUMN target_muscle SET NOT NULL,
    DROP COLUMN default_rest_s,
    DROP COLUMN secondary_muscles,
    DROP COLUMN muscle_group,
    DROP COLUMN owner_id;
