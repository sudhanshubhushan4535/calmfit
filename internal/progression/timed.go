package progression

import "fmt"

// Measure is what one set of an exercise records (R19). Weight is separate: an exercise with a
// weight step also records a weight (a farmer's carry is weight + distance).
type Measure string

// Measures.
const (
	MeasureReps     Measure = "reps"     // weight × reps or bodyweight reps (R1–R18)
	MeasureTime     Measure = "time"     // a hold: plank, dead hang, wall sit
	MeasureDistance Measure = "distance" // a carry or a push, in metres
)

// Limits and first-time targets for timed and distance sets (R19).
const (
	MaxDurationS   = 3600
	MaxDistanceM   = 10000
	StartDurationS = 30
	StartDistanceM = 20
)

// PhaseTimed marks a timed or distance plan: no automatic progression (R19).
const PhaseTimed Phase = "timed"

// Valid reports whether m is a known measure.
func (m Measure) Valid() bool {
	return m == MeasureReps || m == MeasureTime || m == MeasureDistance
}

// TimedPlan is the plan for a timed or distance exercise (R19). There is no automatic progression:
// each set's target is what was done on that set last time (the last logged set repeats for sets
// beyond it), or 30 s / 20 m at 0 kg the first time. Nothing is invented and nothing is compared
// with weight × reps.
func TimedPlan(sets int, m Measure, last []Set) (Plan, error) {
	if m != MeasureTime && m != MeasureDistance {
		return Plan{}, fmt.Errorf("%w: TimedPlan needs a time or distance measure, got %q", ErrInvalidInput, m)
	}
	if sets < 1 || sets > MaxCustomSets {
		return Plan{}, fmt.Errorf("%w: sets must be 1–%d", ErrInvalidInput, MaxCustomSets)
	}
	var prev []Set // last time's sets of this measure only
	for _, s := range last {
		if (m == MeasureTime && s.DurationS > 0) || (m == MeasureDistance && s.DistanceM > 0) {
			prev = append(prev, s)
		}
	}
	summary := "Same as last time is filled in. Go a little longer when it feels easy."
	if m == MeasureDistance {
		summary = "Same as last time is filled in. Go a little further when it feels easy."
	}
	if len(prev) == 0 {
		summary = "First time: start easy and log what you did."
	}
	out := make([]Target, sets)
	for i := range out {
		t := Target{Why: summary}
		switch {
		case len(prev) > 0:
			s := prev[min(i, len(prev)-1)]
			t.WeightG, t.DurationS, t.DistanceM = s.WeightG, s.DurationS, s.DistanceM
		case m == MeasureTime:
			t.DurationS = StartDurationS
		default:
			t.DistanceM = StartDistanceM
		}
		out[i] = t
	}
	return Plan{Phase: PhaseTimed, Sets: out, Warmups: []Set{}, Summary: summary}, nil
}
