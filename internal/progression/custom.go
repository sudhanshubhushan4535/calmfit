package progression

import "fmt"

// Phases outside the engine cycle (R18). They are never fed back into Next: the workout package
// only gives Next sessions logged with the engine's own prescription.
const (
	PhaseCustom Phase = "custom" // straight sets in the routine's rep range, weights from R18
	PhaseManual Phase = "manual" // no progression: last session's numbers, or the range, as a starting point
)

// MaxCustomSets caps a custom prescription (routine_exercises.sets).
const MaxCustomSets = 10

// Prescription is a custom routine slot: Sets straight sets aiming for RepsLow–RepsHigh reps (R18).
type Prescription struct {
	Sets     int `json:"sets"`
	RepsLow  int `json:"reps_low"`
	RepsHigh int `json:"reps_high"`
}

// Validate checks the prescription's ranges.
func (p Prescription) Validate() error {
	if p.Sets < 1 || p.Sets > MaxCustomSets || p.RepsLow < MinReps || p.RepsHigh > MaxReps || p.RepsLow > p.RepsHigh {
		return fmt.Errorf("%w: sets must be 1–%d and reps %d ≤ low ≤ high ≤ %d", ErrInvalidInput, MaxCustomSets, MinReps, MaxReps)
	}
	return nil
}

// LastSession is the most recent completed session of an exercise, from any routine (shared history).
type LastSession struct {
	Done []Set
	// SameRx is true when that session used this rep range (any set count, D79), so its reps can be
	// judged against it. Otherwise it only supplies a starting weight.
	SameRx bool
	// Sets is how many sets that session prescribed; 0 = as many as this prescription.
	Sets int
}

// NextCustom returns the plan for a custom prescription (R18). stepG is the exercise's weight step;
// 0 means a bodyweight exercise (weights stay 0, only reps progress). last is nil when the exercise
// has never been done; then cold picks the start weight, exactly like R13's question.
func NextCustom(rx Prescription, stepG int, equipment string, last *LastSession, cold ColdStart) (Plan, error) {
	if err := rx.Validate(); err != nil {
		return Plan{}, err
	}
	if stepG < 0 {
		return Plan{}, fmt.Errorf("%w: weight step must be ≥ 0", ErrConfig)
	}
	if last != nil { // R3: read the last session lightest set first
		l := *last
		l.Done = ascending(l.Done)
		last = &l
	}
	lightest := 0
	if stepG > 0 {
		lightest = lightestFor(equipment, stepG)
	}
	floor := func(w int) int {
		if stepG == 0 {
			return 0
		}
		return max(lightest, w/stepG*stepG)
	}
	reps := make([]int, rx.Sets)
	fill := func(n int) {
		for i := range reps {
			reps[i] = n
		}
	}
	rng := fmt.Sprintf("%d–%d", rx.RepsLow, rx.RepsHigh)
	// One weight for every set, except after a session under this same prescription: then each set
	// keeps the weight lifted on that set last time (R3), and sets beyond those logged use the last
	// logged set's weight.
	weights := make([]int, rx.Sets)
	one := func(w int) {
		for i := range weights {
			weights[i] = w
		}
	}
	perSet := func(add int) {
		for i := range weights {
			w := last.Done[min(i, len(last.Done)-1)].WeightG
			weights[i] = floor(w) + add
			if add > 0 && w < lightest {
				weights[i] = lightest
			}
		}
	}
	var summary, rest string // rest: the why on sets after the first; "" = the summary

	switch {
	case last == nil || len(last.Done) == 0:
		fill(rx.RepsLow)
		rest = "Same weight as set 1"
		switch {
		case stepG == 0:
			summary = fmt.Sprintf("First time: aim for %s reps", rng)
		case cold.DontKnow:
			one(lightest)
			summary = "First time: starting light at " + kg(lightest) + " kg"
		case cold.UsualWeightG > 0:
			one(floor(cold.UsualWeightG))
			summary = "First time: your usual " + kg(weights[0]) + " kg"
		default:
			return Plan{}, fmt.Errorf("%w: no history: give a usual weight or don't know", ErrInvalidInput)
		}
	case !last.SameRx:
		// Different prescription (or the engine's): start from what was actually lifted (R14), at
		// the bottom of this range. No increase is carried over from another rep range.
		one(floor(last.Done[0].WeightG))
		fill(rx.RepsLow)
		rest = "Same weight as set 1"
		summary = fmt.Sprintf("From your last session: %s kg, aim for %s reps", kg(weights[0]), rng)
	default:
		planned := rx.Sets // "every set" is every set that session prescribed (D79)
		if last.Sets > 0 {
			planned = last.Sets
		}
		allTop := len(last.Done) >= planned
		for _, s := range last.Done {
			if s.Reps < rx.RepsHigh {
				allTop = false
			}
		}
		switch {
		case allTop && stepG > 0:
			perSet(stepG)
			fill(rx.RepsLow)
			summary = fmt.Sprintf("+%s kg: every set hit %d last time", kg(stepG), rx.RepsHigh)
		case allTop:
			perSet(0)
			fill(rx.RepsHigh)
			summary = "Top of the range on every set: slow the reps down or add load"
		case last.Done[0].Reps < rx.RepsLow:
			perSet(0)
			fill(rx.RepsLow)
			rest = "Same weight as last time"
			summary = fmt.Sprintf("Hold: set 1 got %d, aim for %d", last.Done[0].Reps, rx.RepsLow)
		default:
			// Same weight on each set, one more rep, inside the range (double progression).
			perSet(0)
			for i := range reps {
				r := rx.RepsLow
				if i < len(last.Done) {
					r = max(rx.RepsLow, min(rx.RepsHigh, last.Done[i].Reps+1))
				}
				reps[i] = r
			}
			rest = "Same weight as last time"
			summary = fmt.Sprintf("Same weight: add a rep; at %d on every set it goes up", rx.RepsHigh)
		}
	}
	sets := make([]Target, rx.Sets)
	for i := range sets {
		why := summary
		if i > 0 && rest != "" {
			why = rest
		}
		sets[i] = Target{WeightG: weights[i], Reps: reps[i], Why: why}
	}
	return Plan{Phase: PhaseCustom, Sets: sets, Warmups: []Set{}, Summary: summary}, nil
}

// ManualPlan is the plan for an exercise with no progression metadata (a user's own exercise): the
// last session's sets as a starting point, or the rep range at 0 kg. Nothing is invented (R18).
func ManualPlan(rx Prescription, last []Set) Plan {
	sets := make([]Target, rx.Sets)
	summary := "Your own exercise: no auto-progression. Last time's numbers are filled in."
	if len(last) == 0 {
		summary = fmt.Sprintf("Your own exercise: aim for %d–%d reps at a weight you choose.", rx.RepsLow, rx.RepsHigh)
	}
	for i := range sets {
		t := Target{Reps: rx.RepsLow, Why: summary}
		if len(last) > 0 {
			s := last[min(i, len(last)-1)]
			t.WeightG, t.Reps = s.WeightG, s.Reps
		}
		sets[i] = t
	}
	return Plan{Phase: PhaseManual, Sets: sets, Warmups: []Set{}, Summary: summary}
}
