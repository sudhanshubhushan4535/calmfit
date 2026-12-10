package progression

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Phase is where an exercise is in the progression cycle (R17).
type Phase string

// Phases.
const (
	PhaseCalibration Phase = "calibration" // first session after a cold start (R13)
	PhaseNormal      Phase = "normal"
	PhaseBuilding    Phase = "building" // after an increase (R5)
	PhaseShifted     Phase = "shifted"  // targets lowered by rep_step (R8, R12)
	PhaseCapped      Phase = "capped"   // small muscles: set 3 at set 2's weight (R9)
)

func (p Phase) valid() bool {
	switch p {
	case PhaseCalibration, PhaseNormal, PhaseBuilding, PhaseShifted, PhaseCapped:
		return true
	}
	return false
}

// Set is one logged set (weights in grams).
type Set struct {
	WeightG int `json:"weight_g"`
	Reps    int `json:"reps"`
	// A timed or distance set (R19) has reps 0 and one of these; a rep set has neither.
	DurationS int `json:"duration_s,omitempty"`
	DistanceM int `json:"distance_m,omitempty"`
}

// Target is one prescribed set with its one-line reason (R16).
type Target struct {
	WeightG   int    `json:"weight_g"`
	Reps      int    `json:"reps"`
	DurationS int    `json:"duration_s,omitempty"` // timed exercises (R19)
	DistanceM int    `json:"distance_m,omitempty"` // distance exercises (R19)
	Why       string `json:"why"`
}

// Plan is the engine's output for one session. It is also stored with the logged session as the
// snapshot of what was prescribed (R17), which is where the streak counters live.
type Plan struct {
	Phase   Phase    `json:"phase"`
	Sets    []Target `json:"sets"`
	Warmups []Set    `json:"warmups"`
	Summary string   `json:"summary"`
	Stalled bool     `json:"stalled"`
	// FailStreak counts consecutive failed sessions before this one (R7).
	FailStreak int `json:"fail_streak"`
	// NoProgress counts consecutive sessions without progress before this one (R12).
	NoProgress int `json:"no_progress"`
}

// Session is one logged session of this exercise: what was prescribed and what was done.
type Session struct {
	Date time.Time `json:"date"`
	Plan Plan      `json:"plan"`
	Done []Set     `json:"done"`
}

// ColdStart is the user's answer when an exercise has no history (R13).
type ColdStart struct {
	UsualWeightG int  // the user's usual set-1 weight, grams
	DontKnow     bool // start at the lightest option instead
}

// Next returns the targets for the next session. history is this exercise's logged sessions in
// date order (only the last two are read); cold is used only when history is empty.
func Next(cfg Config, history []Session, cold ColdStart) (Plan, error) {
	r, err := cfg.rules()
	if err != nil {
		return Plan{}, err
	}
	if err := validateHistory(history); err != nil {
		return Plan{}, err
	}
	if len(history) == 0 {
		return r.coldStart(cold)
	}
	last := ordered(history[len(history)-1])
	var prev *Session
	if len(history) >= 2 {
		p := ordered(history[len(history)-2])
		prev = &p
	}
	return r.next(last, prev), nil
}

// ascending returns a copy of sets from lightest to heaviest; equal weights keep their logged order
// (R3). A heavy first set followed by lighter ones is read as if the sets had climbed.
func ascending(sets []Set) []Set {
	out := slices.Clone(sets)
	slices.SortStableFunc(out, func(a, b Set) int { return cmp.Compare(a.WeightG, b.WeightG) })
	return out
}

func ordered(s Session) Session {
	s.Done = ascending(s.Done)
	return s
}

// ranges are each set's rep range (R1): top is the scheme's target, bottom is top − rep_step.
func (r rules) ranges() (top, bottom []int) {
	top = r.targets(false)
	bottom = make([]int, len(top))
	for i, t := range top {
		bottom[i] = t - r.repStep
	}
	return top, bottom
}

// coldStart: every set at the usual weight (or the lightest option), aiming for the top (R13).
func (r rules) coldStart(c ColdStart) (Plan, error) {
	var w int
	var why string
	switch {
	case c.DontKnow:
		w = r.lightest
		why = fmt.Sprintf("Start light: %s kg is the lightest option", kg(w))
	case c.UsualWeightG <= 0:
		return Plan{}, fmt.Errorf("%w: cold start needs a usual weight > 0 or \"don't know\"", ErrInvalidInput)
	default:
		w = c.UsualWeightG / r.step * r.step
		why = fmt.Sprintf("Start at your usual weight: %s kg", kg(w))
		switch {
		case w < r.lightest:
			w = r.lightest
			why = fmt.Sprintf("Start at %s kg: the lightest option", kg(w))
		case w != c.UsualWeightG:
			why = fmt.Sprintf("Start at %s kg: your usual %s kg rounded down to the %s kg step", kg(w), kg(c.UsualWeightG), kg(r.step))
		}
	}
	top, _ := r.ranges()
	sets := make([]Target, SetsPerExercise)
	for i := range sets {
		sets[i] = Target{WeightG: w, Reps: top[i], Why: why}
	}
	return Plan{Phase: PhaseCalibration, Sets: sets, Warmups: r.warmups(w), Summary: why}, nil
}

// setOutcome is what happened to one set and what comes next for it.
type setOutcome int

const (
	outHold setOutcome = iota // inside the range: same weight, one more rep (R6)
	outUp                     // top of the range: one step up (R5)
	outFail                   // below the range: same weight (R7)
	outDrop                   // below the range twice at the same weight: one step down (R7)
	outNew                    // not logged last time: same target again (R8)
)

// next applies R3–R14: each set's next weight comes from what was lifted on that set last time.
func (r rules) next(last Session, prev *Session) Plan {
	top, bottom := r.ranges()
	noProgress := 0
	switch {
	case len(last.Done) < SetsPerExercise: // R12: a short session neither stalls nor resets
		noProgress = last.Plan.NoProgress
	case prev != nil && !progressed(last, *prev):
		noProgress = last.Plan.NoProgress + 1
	}

	sets := make([]Target, SetsPerExercise)
	outs := make([]setOutcome, SetsPerExercise)

	// R12: three sessions without progress: one step lighter on every set, build back up.
	if noProgress >= 3 {
		for k := range sets {
			w := r.liftedOn(last, sets, k)
			nw := max(w-r.step, r.lightest)
			if nw > w {
				nw = w
			}
			sets[k] = Target{WeightG: nw, Reps: top[k], Why: "Reset: one step lighter, build back up"}
		}
		why := fmt.Sprintf("Stalled 3 sessions: -%s kg on every set, then build back up", kg(r.step))
		return Plan{Phase: PhaseNormal, Sets: sets, Warmups: r.warmups(sets[0].WeightG), Summary: why, Stalled: true}
	}

	for k := range sets {
		if k >= len(last.Done) { // R8: not logged last time: repeat last time's target for this set
			t := last.Plan.Sets[k]
			sets[k] = Target{WeightG: t.WeightG, Reps: min(max(t.Reps, bottom[k]), top[k]), Why: "Not done last time: same target again"}
			outs[k] = outNew
			continue
		}
		w, got := last.Done[k].WeightG, last.Done[k].Reps
		var t Target
		switch {
		case got >= top[k]: // R5
			t = Target{WeightG: w + r.step, Reps: bottom[k],
				Why: fmt.Sprintf("+%s kg: %d reps hit the top of %d–%d", kg(r.step), got, bottom[k], top[k])}
			outs[k] = outUp
		case got >= bottom[k]: // R6
			t = Target{WeightG: w, Reps: min(top[k], got+1), Why: fmt.Sprintf("Same weight: %d last time, aim for %d", got, min(top[k], got+1))}
			outs[k] = outHold
		default: // R7
			twice := prev != nil && k < len(prev.Done) && prev.Done[k].WeightG == w && prev.Done[k].Reps < bottom[k]
			if twice && w-r.step >= r.lightest {
				t = Target{WeightG: w - r.step, Reps: bottom[k],
					Why: fmt.Sprintf("-%s kg: under %d reps two sessions in a row", kg(r.step), bottom[k])}
				outs[k] = outDrop
			} else {
				t = Target{WeightG: w, Reps: bottom[k], Why: fmt.Sprintf("Same weight: %d last time, aim for %d", got, bottom[k])}
				outs[k] = outFail
			}
		}
		sets[k] = t
	}
	// R9: the sets climb. A set that came out lighter than the one before it brings the earlier
	// sets down to its weight; nothing is ever raised to make the shape.
	for k := len(sets) - 1; k > 0; k-- {
		if w := sets[k].WeightG; sets[k-1].WeightG > w {
			j := k - 1
			t := Target{WeightG: w, Reps: sets[j].Reps, Why: fmt.Sprintf("%s kg: set %d is never heavier than set %d", kg(w), k, k+1)}
			if j < len(last.Done) { // reps from what was done on this set at this weight
				switch got := last.Done[j]; {
				case got.WeightG == w:
					t.Reps = min(top[j], got.Reps+1)
				case got.WeightG > w:
					t.Reps = top[j]
				}
			}
			sets[j] = t
			if outs[j] == outUp {
				outs[j] = outHold
			}
		}
	}
	return Plan{Phase: PhaseNormal, Sets: sets, Warmups: r.warmups(sets[0].WeightG), Summary: summarize(r, outs), NoProgress: noProgress}
}

// liftedOn is the weight lifted on set k last time, or the set before it if k wasn't logged.
func (r rules) liftedOn(last Session, sets []Target, k int) int {
	if k < len(last.Done) {
		return last.Done[k].WeightG
	}
	return sets[k-1].WeightG
}

// summarize is the plan's one-line why (R16): drops first, then increases, then holds.
func summarize(r rules, outs []setOutcome) string {
	pick := func(o setOutcome) []int {
		var ks []int
		for k, x := range outs {
			if x == o {
				ks = append(ks, k+1)
			}
		}
		return ks
	}
	var parts []string
	if d := pick(outDrop); len(d) > 0 {
		parts = append(parts, fmt.Sprintf("-%s kg on %s: under range twice", kg(r.step), setList(d)))
	}
	if u := pick(outUp); len(u) > 0 {
		parts = append(parts, fmt.Sprintf("+%s kg on %s: you hit the top of the range", kg(r.step), setList(u)))
	}
	if len(parts) == 0 {
		if len(pick(outFail)) == len(outs) {
			return "Same weights: a tough session, aim for the bottom of each range"
		}
		return "Same weights: add a rep on each set"
	}
	if len(pick(outHold))+len(pick(outFail)) > 0 {
		parts = append(parts, "same weight, one more rep on the rest")
	}
	return strings.Join(parts, "; ")
}

func setList(ks []int) string {
	if len(ks) == 1 {
		return fmt.Sprintf("set %d", ks[0])
	}
	s := make([]string, len(ks))
	for i, k := range ks {
		s[i] = strconv.Itoa(k)
	}
	return "sets " + strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// progressed reports whether cur beat prev (R11): any set heavier than the same set last time with
// none lighter, or the same weights and more total reps, counting only sets logged in both.
func progressed(cur, prev Session) bool {
	heavier, lighter := false, false
	n := min(len(cur.Done), len(prev.Done))
	for k := range n {
		switch {
		case cur.Done[k].WeightG > prev.Done[k].WeightG:
			heavier = true
		case cur.Done[k].WeightG < prev.Done[k].WeightG:
			lighter = true
		}
	}
	if heavier && !lighter {
		return true
	}
	if lighter && !heavier {
		return false
	}
	return totalReps(cur.Done[:n]) > totalReps(prev.Done[:n])
}

func totalReps(sets []Set) int {
	n := 0
	for _, s := range sets {
		n += s.Reps
	}
	return n
}

func validateSet(where string, s Set) error {
	if s.WeightG <= 0 {
		return fmt.Errorf("%w: %s: weight must be > 0, got %d g", ErrInvalidInput, where, s.WeightG)
	}
	if s.Reps < MinReps || s.Reps > MaxReps {
		return fmt.Errorf("%w: %s: reps must be %d–%d, got %d", ErrInvalidInput, where, MinReps, MaxReps, s.Reps)
	}
	return nil
}

func validateHistory(h []Session) error {
	for i, s := range h {
		n := i + 1
		if s.Date.IsZero() {
			return fmt.Errorf("%w: session %d has no date", ErrInvalidInput, n)
		}
		if i > 0 && s.Date.Before(h[i-1].Date) {
			return fmt.Errorf("%w: session %d is dated before session %d", ErrInvalidInput, n, i)
		}
		if len(s.Plan.Sets) != SetsPerExercise || !s.Plan.Phase.valid() {
			return fmt.Errorf("%w: session %d has no valid prescribed plan", ErrInvalidInput, n)
		}
		if len(s.Done) < 1 || len(s.Done) > SetsPerExercise {
			return fmt.Errorf("%w: session %d must log 1–%d sets, got %d", ErrInvalidInput, n, SetsPerExercise, len(s.Done))
		}
		for j, set := range s.Done {
			if err := validateSet(fmt.Sprintf("session %d set %d", n, j+1), set); err != nil {
				return err
			}
		}
	}
	return nil
}
