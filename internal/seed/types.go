// Package seed holds the seed data model and pure validation rules (no DB access).
package seed

// Exercise is one catalog entry in seed/exercises.json.
type Exercise struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Aliases        []string `json:"aliases"`
	Equipment      *string  `json:"equipment"` // nullable in the dataset (body-only exercises)
	PrimaryMuscles []string `json:"primary_muscles"`
	TargetMuscle   string   `json:"target_muscle"`
	MovementType   string   `json:"movement_type"`
	// Engine config (R1, R2): all three set, or all empty (null) for exercises without automatic
	// progression (bodyweight, kettlebell, EZ bar, bands; D55).
	MuscleSize  string `json:"muscle_size"`
	RepScheme   string `json:"rep_scheme"`
	RepStep     int    `json:"rep_step"`
	WeightStepG int    `json:"weight_step_g"` // grams per weight change (R2); 0/null = no weights (bodyweight)
	// ImagePaths is empty or exactly ImagesPerExercise local images; the app draws a fallback otherwise.
	ImagePaths       []string `json:"image_paths"`
	Instructions     []string `json:"instructions"`
	Cues             []string `json:"cues"` // short coaching cues, pending coach review
	MuscleGroup      string   `json:"muscle_group"`
	SecondaryMuscles []string `json:"secondary_muscles"`
	DefaultRestS     int      `json:"default_rest_s"`
	// Measure is what a set records (R19): "reps" (the default when omitted), "time" or "distance".
	Measure string `json:"measure,omitempty"`
}

// HasEngine reports whether the engine (R1–R17) can run on this exercise.
func (e Exercise) HasEngine() bool { return e.RepScheme != "" }

// TemplateExercise is one slot; its position is its index among same-day slots.
type TemplateExercise struct {
	Day        string `json:"day"`
	ExerciseID string `json:"exercise_id"`
}

// Template is one entry in seed/templates.json.
type Template struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Days      []string           `json:"days"`
	Exercises []TemplateExercise `json:"exercises"`
}
