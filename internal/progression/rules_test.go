package progression

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

// R1: each set has a rep range; the top is the scheme's target, the bottom is top − rep_step.
func TestR1_TargetsAndRanges(t *testing.T) {
	tests := []struct {
		scheme  RepScheme
		step    int
		want    []int
		wantErr error
	}{
		{Standard, 2, []int{12, 10, 8}, nil},
		{HighRep, 3, []int{18, 15, 12}, nil},
		{Standard, 3, nil, ErrConfig}, // rep_step must match the scheme
		{HighRep, 2, nil, ErrConfig},
		{"pyramid", 2, nil, ErrConfig},
	}
	for _, tt := range tests {
		got, err := Targets(tt.scheme, tt.step, false)
		if !errors.Is(err, tt.wantErr) || !slices.Equal(got, tt.want) {
			t.Errorf("Targets(%s, %d) = %v, %v; want %v, %v", tt.scheme, tt.step, got, err, tt.want, tt.wantErr)
		}
	}
	for _, c := range []struct {
		cfg              Config
		wantTop, wantBot []int
	}{{squat, []int{12, 10, 8}, []int{10, 8, 6}}, {calf, []int{18, 15, 12}, []int{15, 12, 9}}} {
		r, _ := c.cfg.rules()
		top, bot := r.ranges(SetsPerExercise)
		if !slices.Equal(top, c.wantTop) || !slices.Equal(bot, c.wantBot) {
			t.Errorf("%s ranges = %v/%v, want %v/%v", c.cfg.ExerciseID, top, bot, c.wantTop, c.wantBot)
		}
	}
}

// R2: the weight step comes from the exercise config; the lightest option from the equipment.
func TestR2_WeightStep(t *testing.T) {
	odd := squat
	odd.WeightStepG = g(1.25)
	runRuleTable(t, []ruleCase{
		{name: "configured step 1.25 kg", cfg: odd, cold: usual(60), steps: steps(lifted(s(60, 12), s(60, 10), s(60, 8))),
			want: want{weights: []float64{61.25, 61.25, 61.25}, reps: []int{10, 8, 6}}},
		{name: "barbell lightest is the 20 kg bar", cfg: squat, cold: dontKnow, want: want{weights: []float64{20, 20, 20}}},
		{name: "dumbbell lightest is one step", cfg: lateral, cold: dontKnow, want: want{weights: []float64{2.5, 2.5, 2.5}}},
		{name: "machine lightest is one step", cfg: calf, cold: dontKnow, want: want{weights: []float64{5, 5, 5}, reps: []int{18, 15, 12}}},
	})
}

// R3: each set's next weight comes from what was lifted on that set last time. The real case that
// prompted the change: 27.5×10 · 27.5×7 · 25×10 must not lead to 27.5 / 30 / 32.5.
func TestR3_PerSetAnchoring(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "incline press after 27.5×10 · 27.5×7 · 25×10", cfg: incline, cold: usual(25),
			steps: steps(lifted(s(25, 12)), lifted(s(27.5, 10), s(27.5, 7), s(25, 10))),
			want:  want{weights: []float64{25, 27.5, 27.5}, reps: []int{11, 11, 8}}},
		{name: "incline press after 25×12 · 27.5×10 · 25×5", cfg: incline, cold: usual(25),
			steps: steps(lifted(s(27.5, 10), s(27.5, 7), s(25, 10)), lifted(s(25, 12), s(27.5, 10), s(25, 5))),
			want:  want{weights: []float64{25, 25, 30}, reps: []int{13, 6, 6}}},
		{name: "a lighter last set is read as set 1", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(60, 11), s(60, 9), s(50, 7))),
			want:  want{weights: []float64{50, 62.5, 62.5}, reps: []int{10, 8, 6}}},
	})
}

// R4: warm-ups, compound only.
func TestR4_Warmups(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		set1 float64
		want []float64 // warm-up weights, kg; each is 2 reps
	}{
		{"barbell 60 → 30, 45", squat, 60, []float64{30, 45}},
		{"barbell 20: nothing below the empty bar", squat, 20, nil},
		{"barbell 22.5: both round to the bar, merged", squat, 22.5, []float64{20}},
		{"cable 25: 12.5 ties down to 10, 18.75 rounds to 20", pulldown, 25, []float64{10, 20}},
		{"dumbbell 10 → 5, 7.5", shoulder, 10, []float64{5, 7.5}},
		{"dumbbell 5: both round to 2.5, merged", shoulder, 5, []float64{2.5}},
		{"dumbbell 2.5: none below set 1", shoulder, 2.5, nil},
		{"isolation exercise: no warm-ups", lateral, 20, nil},
		{"isolation big muscle: no warm-ups", calf, 60, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := tt.cfg.rules()
			if err != nil {
				t.Fatal(err)
			}
			ws := r.warmups(g(tt.set1))
			var got []float64
			for _, w := range ws {
				if w.Reps != WarmupReps {
					t.Fatalf("warm-up reps = %d, want %d", w.Reps, WarmupReps)
				}
				got = append(got, float64(w.WeightG)/1000)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("warm-ups = %v kg, want %v", got, tt.want)
			}
		})
	}

	// And they come through Next: compound gets them, isolation gets an empty (non-nil) list.
	if p := mustNext(t, squat, nil, usual(60)); len(p.Warmups) != 2 {
		t.Errorf("squat plan warm-ups = %v, want 2", p.Warmups)
	}
	if p := mustNext(t, lateral, nil, usual(10)); p.Warmups == nil || len(p.Warmups) != 0 {
		t.Errorf("lateral raise plan warm-ups = %#v, want empty", p.Warmups)
	}
}

// R5: a set at the top of its range goes up one step, aiming for the bottom of the range.
func TestR5_Increase(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "every set at the top", cfg: squat, cold: usual(60), steps: steps(reps(12, 10, 8)),
			want: want{weights: []float64{62.5, 62.5, 62.5}, reps: []int{10, 8, 6}, why: "+2.5 kg on sets 1, 2 and 3"}},
		{name: "only set 3 at the top", cfg: squat, cold: usual(60), steps: steps(reps(11, 9, 8)),
			want: want{weights: []float64{60, 60, 62.5}, reps: []int{12, 10, 6}, why: "+2.5 kg on set 3"}},
		{name: "above the top counts", cfg: lateral, cold: usual(5), steps: steps(reps(15, 9, 7)),
			want: want{weights: []float64{5, 5, 5}, reps: []int{16, 10, 8}}}, // 7.5 kg is a big jump: more reps first (R22)
		{name: "high-rep machine", cfg: calf, cold: usual(40), steps: steps(reps(18, 14, 12)),
			want: want{weights: []float64{40, 40, 40}, reps: []int{19, 15, 13}, why: "build reps first"}},
	})
}

// R6: inside the range, same weight and one more rep (never above the top).
func TestR6_AddARep(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "10 · 8 · 6 → 11 · 9 · 7", cfg: squat, cold: usual(60), steps: steps(reps(10, 8, 6)),
			want: want{weights: []float64{60, 60, 60}, reps: []int{11, 9, 7}, why: "Same weights: add a rep on each set"}},
		{name: "11 · 9 · 7 → 12 · 10 · 8", cfg: squat, cold: usual(60), steps: steps(steady),
			want: want{reps: []int{12, 10, 8}}},
	})
}

// R7: below the range holds; twice in a row at the same weight drops one step (not below lightest).
func TestR7_Failure(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "once: hold, aim for the bottom", cfg: squat, cold: usual(60), steps: steps(reps(8, 6, 4)),
			want: want{weights: []float64{60, 60, 60}, reps: []int{10, 8, 6}, why: "a tough session"}},
		{name: "twice at the same weight: drop that set", cfg: squat, cold: usual(60), steps: steps(reps(8, 9, 7), reps(8, 9, 7)),
			want: want{weights: []float64{57.5, 60, 60}, reps: []int{10, 10, 8}, why: "-2.5 kg on set 1"}},
		{name: "twice but at different weights: hold", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(62.5, 8), s(62.5, 9), s(62.5, 7)), lifted(s(60, 8), s(60, 9), s(60, 7))),
			want:  want{weights: []float64{60, 60, 60}, reps: []int{10, 10, 8}}},
		{name: "never below the lightest option", cfg: squat, cold: dontKnow, steps: steps(reps(5, 5, 5), reps(5, 5, 5)),
			want: want{weights: []float64{20, 20, 20}}},
	})
}

// R8: a set not logged last time repeats last time's target for that set (R9 still caps it).
func TestR8_MissingSet(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "only set 1 logged: sets 2 and 3 keep their targets", cfg: incline, cold: usual(25), steps: steps(lifted(s(25, 12))),
			want: want{weights: []float64{25, 25, 25}, reps: []int{13, 10, 8}}}, // 27.5 kg needs 14 reps first (R22)
		{name: "one heavy set doesn't move the sets not done", cfg: squat, cold: usual(60), steps: steps(steady, lifted(s(70, 8))),
			want: want{weights: []float64{60, 60, 60}, reps: []int{12, 10, 8}}},
	})
}

// R3: sets are read lightest first, so a heavy set 1 followed by lighter sets counts as climbing.
func TestR3_Ordering(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "65 · 62.5 · 60 is read as 60 · 62.5 · 65", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(65, 8), s(62.5, 9), s(60, 11))),
			want:  want{weights: []float64{60, 62.5, 67.5}, reps: []int{12, 10, 6}}},
		{name: "same as logging them in order", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(60, 11), s(62.5, 9), s(65, 8))),
			want:  want{weights: []float64{60, 62.5, 67.5}, reps: []int{12, 10, 6}}},
	})
}

// R9: the sets climb: a set is never lighter than the set before it; earlier sets come down.
func TestR9_Shape(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "a heavier set 3 goes up on its own", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(50, 11), s(50, 9), s(55, 8))),
			want:  want{weights: []float64{50, 50, 57.5}, reps: []int{12, 10, 6}}},
		{name: "set 2 waits for set 3", cfg: squat, cold: usual(60),
			steps: steps(lifted(s(60, 11), s(60, 10), s(60, 7))),
			want:  want{weights: []float64{60, 60, 60}, reps: []int{12, 10, 8}}},
	})
}

// R10: in-session: a missed set never leads to a heavier next set; never more than one step above
// a set that was lighter than planned. All exercises.
func TestR10_InSession(t *testing.T) {
	plan := Plan{Phase: PhaseNormal, Sets: []Target{{WeightG: g(27.5), Reps: 12, Why: "a"}, {WeightG: g(30), Reps: 10, Why: "b"}, {WeightG: g(32.5), Reps: 8, Why: "c"}}}
	// D84: the lifter's own sets can be more than one step apart; doing them as planned keeps them.
	wide := Plan{Phase: PhaseNormal, Sets: []Target{{WeightG: g(57.5), Reps: 12}, {WeightG: g(67.5), Reps: 10}, {WeightG: g(72.5), Reps: 8}}}
	for _, tt := range []struct {
		done []Set
		want []int
	}{
		{nil, []int{g(57.5), g(67.5), g(72.5)}},
		{[]Set{s(57.5, 12)}, []int{g(67.5), g(72.5)}},
		{[]Set{s(60, 12)}, []int{g(67.5), g(72.5)}},
		{[]Set{s(55, 12)}, []int{g(57.5), g(60)}},
		{[]Set{s(57.5, 11)}, []int{g(57.5), g(60)}},
	} {
		got, err := AdjustInSession(squat, wide, tt.done)
		if err != nil {
			t.Fatal(err)
		}
		var ws []int
		for _, st := range got {
			ws = append(ws, st.WeightG)
		}
		if !slices.Equal(ws, tt.want) {
			t.Errorf("wide plan after %v: %v, want %v", tt.done, ws, tt.want)
		}
	}
	tests := []struct {
		name string
		cfg  Config
		done []Set
		want []float64
	}{
		{"nothing done: plan as is", incline, nil, []float64{27.5, 30, 32.5}},
		{"set 1 hit at the planned weight: unchanged", incline, []Set{s(27.5, 12)}, []float64{30, 32.5}},
		{"set 1 lighter but hit: one step above what was lifted", incline, []Set{s(25, 12)}, []float64{27.5, 30}},
		{"set 1 missed: set 2 not heavier than set 1", incline, []Set{s(27.5, 9)}, []float64{27.5, 30}},
		{"set 2 missed: set 3 not heavier than set 2", squat, []Set{s(27.5, 12), s(30, 7)}, []float64{30}},
	}
	for _, tt := range tests {
		got, err := AdjustInSession(tt.cfg, plan, tt.done)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		var kgs []float64
		for _, st := range got {
			kgs = append(kgs, float64(st.WeightG)/1000)
		}
		if !slices.Equal(kgs, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, kgs, tt.want)
		}
	}
}

// R11: progress means heavier sets (none lighter), or the same weights with more total reps.
func TestR11_Progress(t *testing.T) {
	ss := func(sets ...Set) Session {
		return Session{Plan: Plan{Sets: make([]Target, SetsPerExercise)}, Done: sets}
	}
	tests := []struct {
		name      string
		cur, prev Session
		want      bool
	}{
		{"heavier set 3", ss(s(60, 10), s(60, 8), s(62.5, 6)), ss(s(60, 10), s(60, 8), s(60, 8)), true},
		{"same weights, more reps", ss(s(60, 11), s(60, 9)), ss(s(60, 10), s(60, 9)), true},
		{"same weights, same reps", ss(s(60, 10)), ss(s(60, 10)), false},
		{"lighter", ss(s(57.5, 12)), ss(s(60, 10)), false},
		{"mixed weights: total reps decide", ss(s(62.5, 8), s(57.5, 12)), ss(s(60, 10), s(60, 9)), true},
		{"fewer sets: only sets done in both count", ss(s(60, 11)), ss(s(60, 10), s(60, 9), s(60, 7)), true},
	}
	for _, tt := range tests {
		if got := progressed(tt.cur, tt.prev); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

// R12: three sessions without progress: stalled, one step lighter on every set.
func TestR12_Stall(t *testing.T) {
	same := lifted(s(60, 10), s(60, 8), s(60, 6)) // inside every range, never more reps
	runRuleTable(t, []ruleCase{
		{name: "two sessions without progress: not yet", cfg: squat, cold: usual(60), steps: steps(same, same, same),
			want: want{weights: []float64{60, 60, 60}}},
		{name: "three: reset one step lighter", cfg: squat, cold: usual(60), steps: steps(same, same, same, same),
			want: want{weights: []float64{57.5, 57.5, 57.5}, reps: []int{12, 10, 8}, stalled: true, why: "Stalled 3 sessions"}},
		{name: "a short session neither stalls nor resets", cfg: squat, cold: usual(60), steps: steps(same, same, same, lifted(s(60, 10))),
			want: want{weights: []float64{60, 60, 60}}},
		{name: "the count carries on after it", cfg: squat, cold: usual(60), steps: steps(same, same, same, lifted(s(60, 10)), same),
			want: want{weights: []float64{57.5, 57.5, 57.5}, stalled: true}},
	})
}

// R13: cold start: every set at the usual weight (or the lightest option), aiming for the top.
func TestR13_ColdStart(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "usual weight", cfg: squat, cold: usual(60),
			want: want{phase: PhaseCalibration, weights: []float64{60, 60, 60}, reps: []int{12, 10, 8}, why: "Start at your usual weight: 60 kg"}},
		{name: "rounds down to the step", cfg: squat, cold: usual(61.2),
			want: want{weights: []float64{60, 60, 60}, why: "rounded down to the 2.5 kg step"}},
		{name: "below the bar starts at the bar", cfg: squat, cold: usual(15),
			want: want{weights: []float64{20, 20, 20}, why: "the lightest option"}},
		{name: "don't know", cfg: squat, cold: dontKnow, want: want{weights: []float64{20, 20, 20}, why: "Start light: 20 kg"}},
	})
	hist, _ := simulate(t, squat, usual(60), steady)
	assertPlan(t, mustNext(t, squat, hist, usual(100)), want{weights: []float64{60, 60, 60}})
}

// R14: whatever was lifted, each set next time is within one step of it (checkInvariants on every
// plan), and logged weights are the truth.
func TestR14_Safety(t *testing.T) {
	_, p := simulate(t, squat, usual(60), steady, lifted(s(80, 15), s(82.5, 12), s(85, 10)))
	assertPlan(t, p, want{weights: []float64{82.5, 85, 87.5}, reps: []int{10, 8, 6}})
}

// R15: invalid input is rejected.
func TestR15_Validation(t *testing.T) {
	valid, _ := simulate(t, squat, usual(60), steady, reps(12, 10, 8))
	mutate := func(f func(h []Session)) []Session {
		h := make([]Session, len(valid))
		for i, ss := range valid {
			ss.Done = slices.Clone(ss.Done)
			h[i] = ss
		}
		f(h)
		return h
	}
	tests := []struct {
		name    string
		cfg     Config
		hist    []Session
		cold    ColdStart
		wantErr error
	}{
		{"unknown equipment", Config{Equipment: "kettlebells", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 2500}, nil, usual(10), ErrConfig},
		{"unknown scheme", Config{Equipment: "barbell", Size: Big, Movement: Compound, Scheme: "pyramid", RepStep: 2, WeightStepG: 2500}, nil, usual(10), ErrConfig},
		{"rep_step does not match scheme", Config{Equipment: "barbell", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 3, WeightStepG: 2500}, nil, usual(10), ErrConfig},
		{"unknown size", Config{Equipment: "barbell", Size: "medium", Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: 2500}, nil, usual(10), ErrConfig},
		{"unknown movement", Config{Equipment: "barbell", Size: Big, Scheme: Standard, RepStep: 2, WeightStepG: 2500}, nil, usual(10), ErrConfig},
		{"weight step 0", Config{Equipment: "barbell", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2}, nil, usual(10), ErrConfig},
		{"negative weight step", Config{Equipment: "cable", Size: Big, Movement: Compound, Scheme: Standard, RepStep: 2, WeightStepG: -5000}, nil, usual(10), ErrConfig},
		{"cold start without weight or don't know", squat, nil, ColdStart{}, ErrInvalidInput},
		{"cold start with negative weight", squat, nil, usual(-5), ErrInvalidInput},
		{"weight 0", squat, mutate(func(h []Session) { h[1].Done[0].WeightG = 0 }), ColdStart{}, ErrInvalidInput},
		{"negative weight", squat, mutate(func(h []Session) { h[1].Done[2].WeightG = -2500 }), ColdStart{}, ErrInvalidInput},
		{"0 reps", squat, mutate(func(h []Session) { h[1].Done[1].Reps = 0 }), ColdStart{}, ErrInvalidInput},
		{"51 reps", squat, mutate(func(h []Session) { h[0].Done[0].Reps = 51 }), ColdStart{}, ErrInvalidInput},
		{"no sets logged", squat, mutate(func(h []Session) { h[1].Done = nil }), ColdStart{}, ErrInvalidInput},
		{"4 sets logged", squat, mutate(func(h []Session) { h[1].Done = append(h[1].Done, s(65, 8)) }), ColdStart{}, ErrInvalidInput},
		{"dates out of order", squat, mutate(func(h []Session) { h[1].Date = h[0].Date.AddDate(0, 0, -1) }), ColdStart{}, ErrInvalidInput},
		{"missing date", squat, mutate(func(h []Session) { h[0].Date = time.Time{} }), ColdStart{}, ErrInvalidInput},
		{"missing prescribed plan", squat, mutate(func(h []Session) { h[1].Plan = Plan{} }), ColdStart{}, ErrInvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Next(tt.cfg, tt.hist, tt.cold); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}

	// Boundaries that must be accepted: 1 and 50 reps, same-day sessions.
	ok := mutate(func(h []Session) {
		h[0].Done[0].Reps = 1
		h[1].Done[0].Reps = 50
		h[1].Date = h[0].Date
	})
	if _, err := Next(squat, ok, ColdStart{}); err != nil {
		t.Fatalf("boundary input rejected: %v", err)
	}
}

// R16: every set has a why, and the summary leads with drops, then increases.
func TestR16_Why(t *testing.T) {
	if got := kg(62500); got != "62.5" {
		t.Errorf("kg = %q", got)
	}
	_, p := simulate(t, squat, usual(60), reps(8, 9, 8), reps(8, 9, 8))
	if p.Summary != "-2.5 kg on set 1: under range twice; +2.5 kg on set 3: you hit the top of the range; same weight, one more rep on the rest" {
		t.Errorf("summary = %q", p.Summary)
	}
	if p.Sets[0].Why != "-2.5 kg: under 10 reps two sessions in a row" || p.Sets[1].Why != "Same weight: 9 last time, aim for 10" {
		t.Errorf("per-set whys = %q / %q / %q", p.Sets[0].Why, p.Sets[1].Why, p.Sets[2].Why)
	}
}

// R17: deterministic, and inputs are not mutated.
func TestR17_Deterministic(t *testing.T) {
	hist, _ := simulate(t, lateral, usual(5), steady, reps(13, 10, 8), lifted(s(7.5, 11), s(7.5, 7), s(5, 9)))
	snapshot := make([]Session, len(hist))
	for i, ss := range hist {
		ss.Done = slices.Clone(ss.Done)
		ss.Plan.Sets = slices.Clone(ss.Plan.Sets)
		snapshot[i] = ss
	}
	a, errA := Next(lateral, hist, ColdStart{})
	b, errB := Next(lateral, hist, ColdStart{})
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("two calls differ:\n%+v\n%+v", a, b)
	}
	if !reflect.DeepEqual(hist, snapshot) {
		t.Fatal("Next mutated its history input")
	}
}
