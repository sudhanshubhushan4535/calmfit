package progression

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// Seed-like configs covering every equipment type, both sizes, both movements and both schemes.
var (
	incline  = Config{ExerciseID: "Incline_Dumbbell_Press", Equipment: "dumbbell", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 2500}
	squat    = Config{ExerciseID: "Barbell_Squat", Equipment: "barbell", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 2500}
	calf     = Config{ExerciseID: "Seated_Calf_Raise", Equipment: "machine", Size: Big, Movement: Isolation, Scheme: HighRep, RepStep: 3, WeightStepG: 5000}
	pulldown = Config{ExerciseID: "Close-Grip_Front_Lat_Pulldown", Equipment: "cable", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 5000}
	lateral  = Config{ExerciseID: "Side_Lateral_Raise", Equipment: "dumbbell", Size: Small, Movement: Isolation, Scheme: Standard, RepStep: 2, WeightStepG: 2500}
	shoulder = Config{ExerciseID: "Dumbbell_Shoulder_Press", Equipment: "dumbbell", Size: Small, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 2500}
)

var day0 = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

// g converts kg to grams.
func g(kgs float64) int { return int(math.Round(kgs * 1000)) }

func s(kgs float64, reps int) Set { return Set{WeightG: g(kgs), Reps: reps} }

func usual(kgs float64) ColdStart { return ColdStart{UsualWeightG: g(kgs)} }

var dontKnow = ColdStart{DontKnow: true}

// step logs a session given the plan that was prescribed for it.
type step func(p Plan) []Set

// reps follows the prescribed weights and logs these reps (fewer values = fewer sets logged).
func reps(rs ...int) step {
	return func(p Plan) []Set {
		out := make([]Set, len(rs))
		for i, r := range rs {
			out[i] = Set{WeightG: p.Sets[i].WeightG, Reps: r}
		}
		return out
	}
}

// lifted logs exactly these sets, whatever was prescribed.
func lifted(ss ...Set) step { return func(Plan) []Set { return ss } }

// steady is a session inside every set's range (no increase, no failure).
var steady = reps(11, 9, 7)

// simulate runs Next once per step, logging each session, and returns the final Next plan.
// Every plan is checked against the invariants that must always hold.
func simulate(t *testing.T, cfg Config, cold ColdStart, steps ...step) ([]Session, Plan) {
	t.Helper()
	var hist []Session
	for i, st := range steps {
		p := mustNext(t, cfg, hist, cold)
		hist = append(hist, Session{Date: day0.AddDate(0, 0, 2*i), Plan: p, Done: st(p)})
	}
	return hist, mustNext(t, cfg, hist, cold)
}

func mustNext(t *testing.T, cfg Config, hist []Session, cold ColdStart) Plan {
	t.Helper()
	p, err := Next(cfg, hist, cold)
	if err != nil {
		t.Fatalf("Next after %d sessions: %v", len(hist), err)
	}
	checkInvariants(t, cfg, hist, p)
	return p
}

// checkInvariants enforces R1/R9/R14/R16 on every plan the engine produces.
func checkInvariants(t *testing.T, cfg Config, hist []Session, p Plan) {
	t.Helper()
	r, err := cfg.rules()
	if err != nil {
		t.Fatal(err)
	}
	n := len(p.Sets)
	if n < MinAutoSets || n > MaxAutoSets {
		t.Fatalf("plan has %d sets, want %d–%d", n, MinAutoSets, MaxAutoSets)
	}
	if p.Summary == "" {
		t.Fatalf("plan has no summary: %+v", p)
	}
	for i, st := range p.Sets {
		low, high := r.span(n, i, st.WeightG) // R1, or R22's wider range before a big jump
		if st.Why == "" {
			t.Fatalf("set %d has no why: %+v", i+1, p)
		}
		if st.Reps < low || st.Reps > high {
			t.Fatalf("set %d targets %d reps, outside its range %d–%d (R1): %+v", i+1, st.Reps, low, high, p.Sets)
		}
		if i > 0 && st.WeightG < p.Sets[i-1].WeightG {
			t.Fatalf("set %d is lighter than set %d: the sets must climb (R9): %+v", i+1, i, p.Sets)
		}
	}
	if len(hist) > 0 {
		// R3: the logged sets are read lightest first. R14: never more than one step above what was
		// lifted; lighter is allowed (R9 brings earlier sets down so the sets climb).
		// With another set count last time, "the set" is the one in the same rep range (D77).
		last := ordered(hist[len(hist)-1])
		for k := range p.Sets {
			done, ok := doneAt(last, counterpart(n, k, len(last.Plan.Sets)))
			if !ok {
				continue
			}
			if d := p.Sets[k].WeightG - done.WeightG; d > r.step {
				t.Fatalf("set %d moved %d g from the %d g lifted on it; max one step %d (R14)", k+1, d, done.WeightG, r.step)
			}
		}
	}
}

// want describes the expected plan; zero-valued fields are not checked except stalled.
type want struct {
	phase   Phase
	weights []float64 // kg per set
	reps    []int
	why     string // substring of Summary
	stalled bool
}

func assertPlan(t *testing.T, p Plan, w want) {
	t.Helper()
	if w.phase != "" && p.Phase != w.phase {
		t.Errorf("phase = %s, want %s (summary %q)", p.Phase, w.phase, p.Summary)
	}
	if w.weights != nil {
		got := make([]float64, len(p.Sets))
		for i, st := range p.Sets {
			got[i] = float64(st.WeightG) / 1000
		}
		if !slices.Equal(got, w.weights) {
			t.Errorf("weights = %v kg, want %v (summary %q)", got, w.weights, p.Summary)
		}
	}
	if w.reps != nil {
		got := make([]int, len(p.Sets))
		for i, st := range p.Sets {
			got[i] = st.Reps
		}
		if !slices.Equal(got, w.reps) {
			t.Errorf("reps = %v, want %v (summary %q)", got, w.reps, p.Summary)
		}
	}
	if w.why != "" && !strings.Contains(p.Summary, w.why) {
		t.Errorf("summary = %q, want it to contain %q", p.Summary, w.why)
	}
	if p.Stalled != w.stalled {
		t.Errorf("stalled = %v, want %v (summary %q)", p.Stalled, w.stalled, p.Summary)
	}
}

// ruleCase is one row of a rule table: run these sessions, then expect this plan.
type ruleCase struct {
	name  string
	cfg   Config
	cold  ColdStart
	steps []step
	want  want
}

func runRuleTable(t *testing.T, cases []ruleCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := simulate(t, tc.cfg, tc.cold, tc.steps...)
			assertPlan(t, p, tc.want)
		})
	}
}

func steps(ss ...step) []step { return ss }

func repeat(n int, st step) []step {
	out := make([]step, n)
	for i := range out {
		out[i] = st
	}
	return out
}
