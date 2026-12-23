package progression

import "fmt"

// Comeback thresholds (R21), in whole days since the exercise was last done.
const (
	ComebackRepeatDays = 14 // from here: last time's weights again, no increase
	ComebackEaseDays   = 28 // from here: about 10% lighter
	ComebackLongDays   = 56 // from here: about 20% lighter and one set fewer
)

// Comeback marks a plan eased after time off (R21). It is stored with the plan, so the next session
// knows this one was a restart and not a failure to progress.
type Comeback struct {
	Days       int  `json:"days"`       // whole days since the exercise was last done
	EasePct    int  `json:"ease_pct"`   // 0 = same weights as last time; 10 or 20 = lighter
	FewerSets  bool `json:"fewer_sets"` // one set was taken off
	FromWeight int  `json:"from_g"`     // set 1's weight last time
}

// easing returns the weight cut for a gap; ok=false when the gap changes nothing.
func easing(days int) (pct int, ok bool) {
	switch {
	case days >= ComebackLongDays:
		return 20, true
	case days >= ComebackEaseDays:
		return 10, true
	case days >= ComebackRepeatDays:
		return 0, true
	}
	return 0, false
}

// EaseBack applies R21 to an auto plan of NextSets: last is the session the plan was built on.
// Fewer than ComebackRepeatDays days off returns the plan unchanged.
func EaseBack(cfg Config, plan Plan, last Session, days int) (Plan, error) {
	r, err := cfg.rules()
	if err != nil {
		return Plan{}, err
	}
	n := len(plan.Sets)
	if _, err := rangesOf(n); err != nil {
		return Plan{}, err
	}
	last = ordered(last)
	from := make([]Set, n)
	low, high := make([]int, n), make([]int, n)
	top, _ := r.ranges(n)
	for k := range from {
		from[k], _ = doneAt(last, counterpart(n, k, len(last.Plan.Sets)))
		low[k], high[k] = r.span(n, k, from[k].WeightG)
	}
	p := easeBack(plan, from, low, high, top, days, r.step, r.lightest, MinAutoSets)
	if p.Comeback != nil {
		p.Warmups = r.warmups(p.Sets[0].WeightG)
	}
	return p, nil
}

// EaseBackCustom applies R21 to a custom plan of NextCustom (R18).
func EaseBackCustom(rx Prescription, plan Plan, stepG int, equipment string, lastDone []Set, days int) Plan {
	lastDone = ascending(lastDone)
	n := len(plan.Sets)
	from := make([]Set, n)
	low, high := make([]int, n), make([]int, n)
	for k := range from {
		if len(lastDone) > 0 {
			from[k] = lastDone[min(k, len(lastDone)-1)]
		}
		low[k], high[k] = rx.RepsLow, rx.RepsHigh
	}
	lightest := 0
	if stepG > 0 {
		lightest = lightestFor(equipment, stepG)
	}
	return easeBack(plan, from, low, high, high, days, stepG, lightest, 1)
}

// easeBack lowers a plan for a comeback. from[k] is what was lifted on set k last time (zero when it
// wasn't logged: the plan's own target is used). A lighter weight aims for full[k] reps; a weight
// that rounds back to the same one aims for the bottom of the range instead, so it is still easier.
func easeBack(plan Plan, from []Set, low, high, full []int, days, step, lightest, minSets int) Plan {
	pct, ok := easing(days)
	if !ok || len(plan.Sets) == 0 {
		return plan
	}
	out := plan
	out.Sets = make([]Target, len(plan.Sets))
	for k, t := range plan.Sets {
		w, reps := from[k].WeightG, from[k].Reps
		if reps == 0 {
			w, reps = t.WeightG, t.Reps
		}
		reps = min(max(reps, low[k]), high[k])
		why := "Same as last time: a gentle restart"
		if pct > 0 {
			eased := nearestStep(w*(100-pct)/100, step, lightest)
			if eased < w {
				w, reps, why = eased, full[k], fmt.Sprintf("About %d%% lighter after time off", pct)
			} else {
				reps, why = low[k], "Same weight, fewer reps after time off"
			}
		}
		out.Sets[k] = Target{WeightG: w, Reps: reps, Why: why}
	}
	// R9: a set is never lighter than the one before it.
	for k := len(out.Sets) - 1; k > 0; k-- {
		out.Sets[k-1].WeightG = min(out.Sets[k-1].WeightG, out.Sets[k].WeightG)
	}
	c := Comeback{Days: days, EasePct: pct, FromWeight: from[0].WeightG}
	if days >= ComebackLongDays && len(out.Sets) > minSets {
		out.Sets = out.Sets[:len(out.Sets)-1]
		c.FewerSets = true
	}
	out.Comeback = &c
	out.Stalled, out.NoProgress, out.FailStreak = false, 0, 0
	switch {
	case pct == 0:
		out.Summary = fmt.Sprintf("Welcome back: %d days off, so the same weights as last time", days)
	default:
		out.Summary = fmt.Sprintf("Welcome back: %d days off, so about %d%% lighter today", days, pct)
	}
	return out
}

// nearestStep rounds g to the nearest multiple of step (ties down), never below lightest. A
// bodyweight exercise (step 0) stays at 0.
func nearestStep(g, step, lightest int) int {
	if step <= 0 {
		return 0
	}
	w := g / step * step
	if 2*(g-w) > step {
		w += step
	}
	return max(w, lightest)
}
