-- +goose Up
-- An auto slot may give 2–6 sets (D77). Additive: NULL = the engine's default 3 sets, so every
-- existing routine slot and logged workout keeps its meaning, and `sets IS NULL` still marks an
-- auto slot. auto_sets only goes with an auto slot; a custom slot has its own sets.
-- Rollback note: old code validates stored plans as exactly 3 sets, so once a 2/4/5/6-set auto
-- session is logged, rolling back by image alone breaks that exercise's next plan.
ALTER TABLE routine_exercises
    ADD COLUMN auto_sets int CHECK (auto_sets BETWEEN 2 AND 6),
    ADD CONSTRAINT routine_exercises_auto_sets_check2 CHECK (auto_sets IS NULL OR sets IS NULL);

-- copied from the slot at start, like the prescription
ALTER TABLE workout_exercises
    ADD COLUMN auto_sets int CHECK (auto_sets BETWEEN 2 AND 6),
    ADD CONSTRAINT workout_exercises_auto_sets_check2 CHECK (auto_sets IS NULL OR sets IS NULL);

-- +goose Down
ALTER TABLE workout_exercises DROP COLUMN auto_sets;
ALTER TABLE routine_exercises DROP COLUMN auto_sets;
