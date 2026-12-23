package progression

import (
	"fmt"
	"slices"
)

// AdjustInSession returns the targets for the sets not yet done, given the sets done so far (R10).
// For every exercise: a set that missed its reps never leads to a heavier next set, and after a set
// lifted lighter than planned the next is at most one step above it. A set done as planned leaves the
// rest of the plan alone, even when its sets are more than one step apart (D84). Reps targets are
// unchanged.
func AdjustInSession(cfg Config, plan Plan, done []Set) ([]Target, error) {
	r, err := cfg.rules()
	if err != nil {
		return nil, err
	}
	if len(plan.Sets) < MinAutoSets || len(plan.Sets) > MaxAutoSets {
		return nil, fmt.Errorf("%w: plan must have %d–%d sets, got %d", ErrInvalidInput, MinAutoSets, MaxAutoSets, len(plan.Sets))
	}
	if len(done) > len(plan.Sets) {
		return nil, fmt.Errorf("%w: %d sets done but only %d planned", ErrInvalidInput, len(done), len(plan.Sets))
	}
	for i, s := range done {
		if err := validateSet(fmt.Sprintf("set %d", i+1), s); err != nil {
			return nil, err
		}
	}

	cur := slices.Clone(plan.Sets)
	for k := 1; k < len(cur); k++ {
		prevDone := k-1 < len(done)
		prevW := cur[k-1].WeightG
		if prevDone {
			prevW = done[k-1].WeightG // logged weight is the truth
		}
		switch {
		case prevDone && done[k-1].Reps < cur[k-1].Reps && cur[k].WeightG > prevW:
			cur[k].WeightG = prevW
			cur[k].Why = fmt.Sprintf("Not heavier: set %d missed its reps", k)
		case prevW < plan.Sets[k-1].WeightG && cur[k].WeightG > prevW+r.step:
			cur[k].WeightG = prevW + r.step
			cur[k].Why = fmt.Sprintf("At most one step (+%s kg) above set %d", kg(r.step), k)
		}
	}
	return cur[len(done):], nil
}
