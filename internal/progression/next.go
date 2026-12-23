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

// Next returns the targets for the next session of the default 3 sets (R1). history is this
// exercise's logged sessions in date order (only the last two are read); cold is used only when
// history is empty.
func Next(cfg Config, history []Session, cold ColdStart) (Plan, error) {
	return NextSets(cfg, SetsPerExercise, history, cold)
}

// NextSets is Next for an auto prescription of n sets (2–6, D77). The history may have been logged
// under other set counts: each set is read from last time's set in the same rep range.
func NextSets(cfg Config, n int, history []Session, cold ColdStart) (Plan, error) {
	r, err := cfg.rules()
	if err != nil {
		return Plan{}, err
	}
	if _, err := rangesOf(n); err != nil {
		return Plan{}, err
	}
	if err := validateHistory(history); err != nil {
		return Plan{}, err
	}
	if len(history) == 0 {
		return r.coldStart(cold, n)
	}
	last := ordered(history[len(history)-1])
	var prev *Session
	if len(history) >= 2 {
		p := ordered(history[len(history)-2])
		prev = &p
	}
	return r.next(last, prev, n), nil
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
func (r rules) ranges(n int) (top, bottom []int) {
	top = r.targets(false, n)
	bottom = make([]int, len(top))
	for i, t := range top {
		bottom[i] = t - r.repStep
	}
	return top, bottom
}

// coldStart: every set at the usual weight (or the lightest option), aiming for the top (R13).
func (r rules) coldStart(c ColdStart, n int) (Plan, error) {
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
	top, _ := r.ranges(n)
	sets := make([]Target, n)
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
// Last time may have had another set count (D77): set k is read from last time's set in the same rep
// range, and a set with no such set copies the set before it.
func (r rules) next(last Session, prev *Session, n int) Plan {
	top, bottom := r.ranges(n)
	noProgress := 0
	switch {
	case len(last.Done) < len(last.Plan.Sets): // R12: a short session neither stalls nor resets
		noProgress = last.Plan.NoProgress
	case prev != nil && !progressed(last, *prev):
		noProgress = last.Plan.NoProgress + 1
	}

	from := make([]int, n) // last session's set in set k's rep range, -1 if none
	for k := range from {
		from[k] = counterpart(n, k, len(last.Plan.Sets))
	}
	sets := make([]Target, n)
	outs := make([]setOutcome, n)

	// R12: three sessions without progress: one step lighter on every set, build back up.
	if noProgress >= 3 {
		for k := range sets {
			w := sets[max(k-1, 0)].WeightG
			if d, ok := doneAt(last, from[k]); ok {
				w = d.WeightG
			}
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
		d, ok := doneAt(last, from[k])
		if !ok {
			// R8: not logged last time: repeat last time's target for this set. D77: a set that last
			// time's layout didn't have copies the set before it.
			t, why := sets[max(k-1, 0)], fmt.Sprintf("New set: same as set %d", k)
			if from[k] >= 0 {
				t, why = last.Plan.Sets[from[k]], "Not done last time: same target again"
			}
			sets[k] = Target{WeightG: t.WeightG, Reps: min(max(t.Reps, bottom[k]), top[k]), Why: why}
			outs[k] = outNew
			continue
		}
		w, got := d.WeightG, d.Reps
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
			twice := false
			if prev != nil {
				p, ok := doneAt(*prev, counterpart(n, k, len(prev.Plan.Sets)))
				twice = ok && p.WeightG == w && p.Reps < bottom[k]
			}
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
			if got, ok := doneAt(last, from[j]); ok { // reps from what was done on this set at this weight
				switch {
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

// doneAt is set j as logged in s, if j is a set of s's layout and it was logged.
func doneAt(s Session, j int) (Set, bool) {
	if j < 0 || j >= len(s.Done) {
		return Set{}, false
	}
	return s.Done[j], true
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
// none lighter, or the same weights and more total reps, counting only sets logged in both. With
// different set counts (D77), "the same set" is the set in the same rep range, over the layout with
// fewer sets, so an extra or missing set never counts either way.
func progressed(cur, prev Session) bool {
	heavier, lighter := false, false
	curReps, prevReps := 0, 0
	nc, np := len(cur.Plan.Sets), len(prev.Plan.Sets)
	for k := range min(nc, np) {
		ci, pi := k, k
		if nc < np {
			pi = counterpart(nc, k, np)
		} else {
			ci = counterpart(np, k, nc)
		}
		c, okc := doneAt(cur, ci)
		p, okp := doneAt(prev, pi)
		if !okc || !okp {
			continue
		}
		switch {
		case c.WeightG > p.WeightG:
			heavier = true
		case c.WeightG < p.WeightG:
			lighter = true
		}
		curReps += c.Reps
		prevReps += p.Reps
	}
	if heavier && !lighter {
		return true
	}
	if lighter && !heavier {
		return false
	}
	return curReps > prevReps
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
		if _, err := rangesOf(len(s.Plan.Sets)); err != nil || !s.Plan.Phase.valid() {
			return fmt.Errorf("%w: session %d has no valid prescribed plan", ErrInvalidInput, n)
		}
		if len(s.Done) < 1 || len(s.Done) > len(s.Plan.Sets) {
			return fmt.Errorf("%w: session %d must log 1–%d sets, got %d", ErrInvalidInput, n, len(s.Plan.Sets), len(s.Done))
		}
		for j, set := range s.Done {
			if err := validateSet(fmt.Sprintf("session %d set %d", n, j+1), set); err != nil {
				return err
			}
		}
	}
	return nil
}
