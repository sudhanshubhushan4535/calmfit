package seed

import (
	"errors"
	"fmt"
	"slices"
)

// Content limits for an exercise's how-to.
const (
	CuesPerExercise   = 2
	MaxCueLen         = 80 // cues are short, glanceable lines
	ImagesPerExercise = 2
)

// ImagePath is where an exercise's nth image is served from our own static folder (never hot-linked).
func ImagePath(id string, n int) string { return fmt.Sprintf("/static/exercises/%s/%d.jpg", id, n) }

// MuscleGroups are the library's browse groups (exercises_muscle_group_check).
var MuscleGroups = []string{"chest", "back", "shoulders", "biceps", "triceps", "forearms", "quads",
	"hamstrings", "glutes", "calves", "core", "full_body"}

// engineEquipment is the equipment the engine knows a lightest option for (R2).
var engineEquipment = []string{"barbell", "dumbbell", "machine", "cable"}

// MaxRestS caps a rest period, seconds.
const MaxRestS = 600

// ValidateExercise checks one catalog entry's own fields.
func ValidateExercise(e Exercise) error {
	var errs []error
	if e.WeightStepG < 0 {
		errs = append(errs, fmt.Errorf("exercise %s: weight_step_g must be > 0, got %d", e.ID, e.WeightStepG))
	}
	set := 0
	for _, ok := range []bool{e.MuscleSize != "", e.RepScheme != "", e.RepStep != 0} {
		if ok {
			set++
		}
	}
	if set != 0 && set != 3 {
		errs = append(errs, fmt.Errorf("exercise %s: muscle_size, rep_scheme and rep_step are all set or all empty", e.ID))
	}
	if e.HasEngine() {
		if e.WeightStepG <= 0 {
			errs = append(errs, fmt.Errorf("exercise %s: weight_step_g must be > 0, got %d", e.ID, e.WeightStepG))
		}
		if e.Equipment == nil || !slices.Contains(engineEquipment, *e.Equipment) {
			errs = append(errs, fmt.Errorf("exercise %s: the engine needs equipment %v", e.ID, engineEquipment))
		}
	}
	if e.Name == "" || e.TargetMuscle == "" || (e.MovementType != "compound" && e.MovementType != "isolation") {
		errs = append(errs, fmt.Errorf("exercise %s: name, target_muscle and movement_type (compound|isolation) are required", e.ID))
	}
	if !slices.Contains(MuscleGroups, e.MuscleGroup) {
		errs = append(errs, fmt.Errorf("exercise %s: muscle_group %q must be one of %v", e.ID, e.MuscleGroup, MuscleGroups))
	}
	switch e.Measure {
	case "", "reps":
	case "time", "distance":
		if e.HasEngine() {
			errs = append(errs, fmt.Errorf("exercise %s: a %s exercise has no engine config (R19)", e.ID, e.Measure))
		}
	default:
		errs = append(errs, fmt.Errorf("exercise %s: measure %q must be reps, time or distance", e.ID, e.Measure))
	}
	if e.DefaultRestS < 0 || e.DefaultRestS > MaxRestS {
		errs = append(errs, fmt.Errorf("exercise %s: default_rest_s must be 0–%d", e.ID, MaxRestS))
	}
	if len(e.Instructions) == 0 {
		errs = append(errs, fmt.Errorf("exercise %s: instructions are required", e.ID))
	}
	if len(e.Cues) != CuesPerExercise {
		errs = append(errs, fmt.Errorf("exercise %s: needs exactly %d cues, got %d", e.ID, CuesPerExercise, len(e.Cues)))
	}
	for _, c := range e.Cues {
		if c == "" || len(c) > MaxCueLen {
			errs = append(errs, fmt.Errorf("exercise %s: cue %q must be 1–%d characters", e.ID, c, MaxCueLen))
		}
	}
	want := []string{}
	for n := range ImagesPerExercise {
		want = append(want, ImagePath(e.ID, n))
	}
	if len(e.ImagePaths) > 0 && !slices.Equal(e.ImagePaths, want) {
		errs = append(errs, fmt.Errorf("exercise %s: image_paths must be %v, got %v", e.ID, want, e.ImagePaths))
	}
	return errors.Join(errs...)
}

// Validate checks a template against the catalog and returns every violation joined.
func Validate(t Template, catalog map[string]Exercise) error {
	var errs []error

	type key struct{ day, muscle, mtype string }
	seen := map[key]string{} // -> first exercise id holding that slot

	for _, te := range t.Exercises {
		if !slices.Contains(t.Days, te.Day) {
			errs = append(errs, fmt.Errorf("%s: exercise %s has day %q not in %v", t.ID, te.ExerciseID, te.Day, t.Days))
		}
		ex, ok := catalog[te.ExerciseID]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: exercise %s (day %q) is not in the exercise catalog", t.ID, te.ExerciseID, te.Day))
			continue
		}
		if !ex.HasEngine() {
			errs = append(errs, fmt.Errorf("%s: exercise %s has no engine config; templates use the engine", t.ID, te.ExerciseID))
			continue
		}
		k := key{te.Day, ex.TargetMuscle, ex.MovementType}
		if prev, dup := seen[k]; dup {
			errs = append(errs, fmt.Errorf("%s: day %q has two %s %s exercises: %s and %s",
				t.ID, te.Day, ex.MovementType, ex.TargetMuscle, prev, te.ExerciseID))
			continue
		}
		seen[k] = te.ExerciseID
	}
	return errors.Join(errs...)
}

// MuscleGroup maps a major muscle group to the fine-grained target_muscle tags that count for it.
type MuscleGroup struct {
	Name string
	Tags []string
}

// MajorMuscles is the coverage checklist, in report order.
var MajorMuscles = []MuscleGroup{
	{"chest", []string{"upper_chest", "mid_chest"}},
	{"shoulders", []string{"front_delt", "side_delt", "rear_delt"}},
	{"back", []string{"lats", "mid_back", "upper_traps"}},
	{"biceps", []string{"biceps", "brachialis"}},
	{"triceps", []string{"triceps"}},
	{"quads", []string{"quads"}},
	{"hamstrings", []string{"hamstrings"}},
	{"glutes", []string{"glutes"}},
	{"calves", []string{"calves"}},
	{"core", []string{"abs", "lower_back"}},
}

// Coverage returns the major muscle groups no exercise in the template targets across the cycle.
func Coverage(t Template, catalog map[string]Exercise) []string {
	hit := map[string]bool{}
	for _, te := range t.Exercises {
		if ex, ok := catalog[te.ExerciseID]; ok {
			hit[ex.TargetMuscle] = true
		}
	}
	var missing []string
	for _, g := range MajorMuscles {
		if !slices.ContainsFunc(g.Tags, func(tag string) bool { return hit[tag] }) {
			missing = append(missing, g.Name)
		}
	}
	return missing
}
