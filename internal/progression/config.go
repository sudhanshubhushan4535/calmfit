// Package progression is CalmFit's deterministic progression engine: given an exercise's config
// and its recent history it returns the next session's targets. Pure Go: no I/O, no clock, no LLM.
// The rules live in docs/progression.md (R1–R17); keep code, doc and tests in sync.
package progression

import (
	"errors"
	"fmt"
)

// Errors returned by the engine. ErrInvalidInput is the caller's/user's fault (map to 400);
// ErrConfig means the exercise config itself is wrong (a server-side bug).
var (
	ErrInvalidInput = errors.New("progression: invalid input")
	ErrConfig       = errors.New("progression: invalid exercise config")
)

// MuscleSize decides the post-increase rule (R8 big, R9 small).
type MuscleSize string

// Muscle sizes.
const (
	Big   MuscleSize = "big"
	Small MuscleSize = "small"
)

// Movement decides whether warm-ups are suggested (R4: compound only).
type Movement string

// Movement types.
const (
	Compound  Movement = "compound"
	Isolation Movement = "isolation"
)

// RepScheme picks the rep targets (R1).
type RepScheme string

// Rep schemes.
const (
	Standard RepScheme = "standard"
	HighRep  RepScheme = "high_rep"
)

// Limits (R1, R4, R15).
const (
	SetsPerExercise = 3 // the default auto prescription (R1)
	MinAutoSets     = 2 // an auto slot may give 2–6 sets (D77)
	MaxAutoSets     = 6
	MinReps         = 1
	MaxReps         = 50
	WarmupReps      = 2
	// Big weight jumps (R22): the most reps past the top of a range, and the lowest a range can start.
	maxStretch = 8
	minLow     = 6
	// MaxWeightG caps a logged weight at the API (1000 kg: far above any real lift, keeps grams
	// well inside int4). The engine itself only requires weight > 0.
	MaxWeightG = 1_000_000
)

// Config is one exercise's settings, as seeded in the exercises table.
type Config struct {
	ExerciseID string
	Equipment  string
	Size       MuscleSize
	Movement   Movement
	Scheme     RepScheme
	RepStep    int
	// WeightStepG is the exercise's weight step in grams, stored per exercise (R2).
	WeightStepG int
}

func knownEquipment(e string) bool {
	switch e {
	case "barbell", "dumbbell", "machine", "cable":
		return true
	}
	return false
}

// lightestFor is the "don't know" start and the floor for drops and warm-ups (R2).
func lightestFor(equipment string, step int) int {
	if equipment == "barbell" {
		return 20000 // empty Olympic bar
	}
	return step
}

func schemeParams(s RepScheme) (top, repStep int, err error) {
	switch s {
	case Standard:
		return 12, 2, nil
	case HighRep:
		return 18, 3, nil
	}
	return 0, 0, fmt.Errorf("%w: unknown rep scheme %q", ErrConfig, s)
}

// Targets returns the 3 per-set rep targets for a scheme (R1); shifted lowers them by repStep (R8, R12).
func Targets(s RepScheme, repStep int, shifted bool) ([]int, error) {
	top, want, err := schemeParams(s)
	if err != nil {
		return nil, err
	}
	if repStep != want {
		return nil, fmt.Errorf("%w: rep_step %d does not match %s scheme (want %d)", ErrConfig, repStep, s, want)
	}
	if shifted {
		top -= repStep
	}
	return []int{top, top - repStep, top - 2*repStep}, nil
}

// setRanges maps each set of an n-set auto prescription to one of the three rep ranges (R1):
// 0 = set 1's (10–12), 1 = set 2's (8–10), 2 = set 3's (6–8). Every set stays inside those ranges.
var setRanges = map[int][]int{
	2: {0, 1},
	3: {0, 1, 2},
	4: {0, 1, 2, 2},
	5: {0, 1, 1, 2, 2},
	6: {0, 0, 1, 1, 2, 2},
}

func rangesOf(n int) ([]int, error) {
	cls, ok := setRanges[n]
	if !ok {
		return nil, fmt.Errorf("%w: auto sets must be %d–%d, got %d", ErrInvalidInput, MinAutoSets, MaxAutoSets, n)
	}
	return cls, nil
}

// TargetsFor returns the per-set rep targets of an n-set auto prescription (R1): the three targets of
// Targets spread over n sets, so 4 sets are 12/10/8/8 (or 10/8/6/6 when shifted).
func TargetsFor(s RepScheme, repStep int, shifted bool, n int) ([]int, error) {
	t, err := Targets(s, repStep, shifted)
	if err != nil {
		return nil, err
	}
	cls, err := rangesOf(n)
	if err != nil {
		return nil, err
	}
	out := make([]int, n)
	for i, c := range cls {
		out[i] = t[c]
	}
	return out, nil
}

// counterpart returns the set of an m-set layout in the same rep range as set k of an n-set layout
// (D77), or -1 if the m-set layout has no set in that range. When the m-set layout has more sets in
// the range, the heaviest ones are used (sets are read lightest first, R3), so a lower set count
// never follows a lighter set; when it has fewer, its last set in the range is repeated.
func counterpart(n, k, m int) int {
	a, b := setRanges[n], setRanges[m]
	c := a[k]
	occ, na := 0, 0 // k's position among n's sets in range c, and how many there are
	for i, x := range a {
		if x == c {
			if i < k {
				occ++
			}
			na++
		}
	}
	var in []int // m's sets in range c
	for i, x := range b {
		if x == c {
			in = append(in, i)
		}
	}
	if len(in) == 0 {
		return -1
	}
	if na <= len(in) {
		return in[occ+len(in)-na]
	}
	return in[min(occ, len(in)-1)]
}

// rules is a validated Config with its derived numbers.
type rules struct {
	cfg      Config
	top      int // normal set-1 target
	repStep  int
	step     int // weight step, grams
	lightest int // grams
}

func (c Config) rules() (rules, error) {
	top, _, err := schemeParams(c.Scheme)
	if err != nil {
		return rules{}, err
	}
	if _, err := Targets(c.Scheme, c.RepStep, false); err != nil {
		return rules{}, err
	}
	if c.Size != Big && c.Size != Small {
		return rules{}, fmt.Errorf("%w: unknown muscle size %q", ErrConfig, c.Size)
	}
	if c.Movement != Compound && c.Movement != Isolation {
		return rules{}, fmt.Errorf("%w: unknown movement type %q", ErrConfig, c.Movement)
	}
	if !knownEquipment(c.Equipment) {
		return rules{}, fmt.Errorf("%w: unknown equipment %q", ErrConfig, c.Equipment)
	}
	if c.WeightStepG <= 0 {
		return rules{}, fmt.Errorf("%w: weight step must be > 0, got %d g", ErrConfig, c.WeightStepG)
	}
	step := c.WeightStepG
	return rules{cfg: c, top: top, repStep: c.RepStep, step: step, lightest: lightestFor(c.Equipment, step)}, nil
}

// targets is TargetsFor for an already-validated config and set count.
func (r rules) targets(shifted bool, n int) []int {
	t, _ := TargetsFor(r.cfg.Scheme, r.repStep, shifted, n)
	return t
}
