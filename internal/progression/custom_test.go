package progression

import (
	"errors"
	"testing"
)

func weightsReps(p Plan) ([]int, []int) {
	var w, r []int
	for _, s := range p.Sets {
		w, r = append(w, s.WeightG), append(r, s.Reps)
	}
	return w, r
}

func eqInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestR18CustomPrescription(t *testing.T) {
	rx := Prescription{Sets: 4, RepsLow: 8, RepsHigh: 12}
	done := func(w int, reps ...int) *LastSession {
		l := &LastSession{SameRx: true}
		for _, r := range reps {
			l.Done = append(l.Done, Set{WeightG: w, Reps: r})
		}
		return l
	}
	cases := []struct {
		name          string
		last          *LastSession
		cold          ColdStart
		step          int
		equip         string
		wantW, wantR  []int
		wantPhaseNote string
	}{
		{"cold start rounds the usual weight down", nil, ColdStart{UsualWeightG: 61000}, 2500, "barbell",
			[]int{60000, 60000, 60000, 60000}, []int{8, 8, 8, 8}, ""},
		{"don't know starts at the lightest option", nil, ColdStart{DontKnow: true}, 2500, "barbell",
			[]int{20000, 20000, 20000, 20000}, []int{8, 8, 8, 8}, ""},
		{"every set at the top goes up one step", done(60000, 12, 12, 12, 12), ColdStart{}, 2500, "barbell",
			[]int{62500, 62500, 62500, 62500}, []int{8, 8, 8, 8}, ""},
		{"a missing set means no increase", done(60000, 12, 12, 12), ColdStart{}, 2500, "barbell",
			[]int{60000, 60000, 60000, 60000}, []int{12, 12, 12, 8}, ""},
		{"inside the range adds a rep per set", done(60000, 10, 9, 8, 8), ColdStart{}, 2500, "barbell",
			[]int{60000, 60000, 60000, 60000}, []int{11, 10, 9, 9}, ""},
		{"set 1 below the range holds", done(60000, 6, 6, 5, 5), ColdStart{}, 2500, "barbell",
			[]int{60000, 60000, 60000, 60000}, []int{8, 8, 8, 8}, ""},
		{"bodyweight progresses reps only", done(0, 12, 12, 12, 12), ColdStart{}, 0, "",
			[]int{0, 0, 0, 0}, []int{12, 12, 12, 12}, ""},
		{"another prescription only supplies the start weight", &LastSession{Done: []Set{{WeightG: 50000, Reps: 13}, {WeightG: 52500, Reps: 11}, {WeightG: 55000, Reps: 8}}},
			ColdStart{}, 2500, "barbell", []int{50000, 50000, 50000, 50000}, []int{8, 8, 8, 8}, ""},
	}
	for _, c := range cases {
		p, err := NextCustom(rx, c.step, c.equip, c.last, c.cold)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		w, r := weightsReps(p)
		if !eqInts(w, c.wantW) || !eqInts(r, c.wantR) || p.Phase != PhaseCustom || p.Summary == "" {
			t.Errorf("%s: got %v × %v (%s, %q), want %v × %v", c.name, w, r, p.Phase, p.Summary, c.wantW, c.wantR)
		}
	}
	// Deterministic: the same input gives the same plan.
	a, _ := NextCustom(rx, 2500, "barbell", done(60000, 10, 9, 8, 8), ColdStart{})
	b, _ := NextCustom(rx, 2500, "barbell", done(60000, 10, 9, 8, 8), ColdStart{})
	if a.Summary != b.Summary || !eqInts(weightsReps2(a), weightsReps2(b)) {
		t.Fatal("NextCustom is not deterministic")
	}
	if _, err := NextCustom(rx, 2500, "barbell", nil, ColdStart{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no history and no cold answer: %v", err)
	}
	if _, err := NextCustom(Prescription{Sets: 0, RepsLow: 8, RepsHigh: 12}, 2500, "barbell", nil, ColdStart{DontKnow: true}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("0 sets: %v", err)
	}
	if _, err := NextCustom(Prescription{Sets: 3, RepsLow: 12, RepsHigh: 8}, 2500, "barbell", nil, ColdStart{DontKnow: true}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("low > high: %v", err)
	}
}

func weightsReps2(p Plan) []int { w, r := weightsReps(p); return append(w, r...) }

func TestR18ManualPlanNeverInvents(t *testing.T) {
	rx := Prescription{Sets: 3, RepsLow: 10, RepsHigh: 15}
	p := ManualPlan(rx, nil)
	if w, r := weightsReps(p); !eqInts(w, []int{0, 0, 0}) || !eqInts(r, []int{10, 10, 10}) || p.Phase != PhaseManual {
		t.Fatalf("no history: %v %v %s", w, r, p.Phase)
	}
	p = ManualPlan(rx, []Set{{WeightG: 20000, Reps: 12}, {WeightG: 22000, Reps: 10}})
	if w, r := weightsReps(p); !eqInts(w, []int{20000, 22000, 22000}) || !eqInts(r, []int{12, 10, 10}) {
		t.Fatalf("with history: %v %v", w, r)
	}
}

// R3 applies to custom slots too: a heavy first set followed by lighter ones is read lightest first,
// and each set keeps its own weight (the heavy set is not dropped to the lightest).
func TestR18OrdersSetsLightestFirst(t *testing.T) {
	rx := Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12}
	last := &LastSession{SameRx: true, Done: []Set{{WeightG: 30000, Reps: 8}, {WeightG: 25000, Reps: 10}, {WeightG: 25000, Reps: 9}}}
	p, err := NextCustom(rx, 2500, "dumbbell", last, ColdStart{})
	if err != nil {
		t.Fatal(err)
	}
	if w, r := weightsReps(p); !eqInts(w, []int{25000, 25000, 30000}) || !eqInts(r, []int{11, 10, 9}) {
		t.Fatalf("weights %v reps %v, want 25×11 · 25×10 · 30×9", w, r)
	}
}

// Same prescription: each set keeps the weight it was lifted at last time (rounded down to the
// step); reps follow the unchanged R18 rules. The audit case: 17.5×11 · 20×9 · 22.5×6 was planned
// as 17.5 kg on every set, with set 3's 7 reps taken from a 22.5 kg set.
func TestR18PerSetWeights(t *testing.T) {
	rx3 := Prescription{Sets: 3, RepsLow: 6, RepsHigh: 12}
	rx4 := Prescription{Sets: 4, RepsLow: 8, RepsHigh: 12}
	same := func(sets ...[2]int) *LastSession {
		l := &LastSession{SameRx: true}
		for _, s := range sets {
			l.Done = append(l.Done, Set{WeightG: s[0], Reps: s[1]})
		}
		return l
	}
	cases := []struct {
		name         string
		rx           Prescription
		last         *LastSession
		step         int
		equip        string
		wantW, wantR []int
		wantWhy2     string // the why on set 2
	}{
		{"ascending weights: the audit case", rx3, same([2]int{17500, 11}, [2]int{20000, 9}, [2]int{22500, 6}), 2500, "dumbbell",
			[]int{17500, 20000, 22500}, []int{12, 10, 7}, "Same weight as last time"},
		{"descending weights are read lightest first", rx3, same([2]int{22500, 6}, [2]int{20000, 9}, [2]int{17500, 11}), 2500, "dumbbell",
			[]int{17500, 20000, 22500}, []int{12, 10, 7}, "Same weight as last time"},
		{"reps stay inside the range", rx3, same([2]int{17500, 12}, [2]int{20000, 5}, [2]int{22500, 12}), 2500, "dumbbell",
			[]int{17500, 20000, 22500}, []int{12, 6, 12}, "Same weight as last time"},
		{"fewer sets logged: the rest use the last logged weight", rx4, same([2]int{60000, 10}, [2]int{62500, 9}), 2500, "barbell",
			[]int{60000, 62500, 62500, 62500}, []int{11, 10, 8, 8}, "Same weight as last time"},
		{"every set at the top: each set goes up one step", rx4, same([2]int{60000, 12}, [2]int{62500, 12}, [2]int{65000, 12}, [2]int{65000, 13}), 2500, "barbell",
			[]int{62500, 65000, 67500, 67500}, []int{8, 8, 8, 8}, "+2.5 kg: every set hit 12 last time"},
		{"set 1 below the range: each set holds its weight", rx4, same([2]int{60000, 6}, [2]int{62500, 7}, [2]int{65000, 9}, [2]int{65000, 8}), 2500, "barbell",
			[]int{60000, 62500, 65000, 65000}, []int{8, 8, 8, 8}, "Same weight as last time"},
		{"weights off the step round down per set", rx3, same([2]int{21000, 8}, [2]int{23900, 8}, [2]int{26000, 8}), 2500, "dumbbell",
			[]int{20000, 22500, 25000}, []int{9, 9, 9}, "Same weight as last time"},
		{"bodyweight progresses reps only, per set", rx3, same([2]int{0, 12}, [2]int{0, 10}, [2]int{0, 8}), 0, "",
			[]int{0, 0, 0}, []int{12, 11, 9}, "Same weight as last time"},
	}
	for _, c := range cases {
		p, err := NextCustom(c.rx, c.step, c.equip, c.last, ColdStart{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		w, r := weightsReps(p)
		if !eqInts(w, c.wantW) || !eqInts(r, c.wantR) || p.Phase != PhaseCustom {
			t.Errorf("%s: got %v × %v, want %v × %v", c.name, w, r, c.wantW, c.wantR)
		}
		if p.Sets[1].Why != c.wantWhy2 || p.Sets[0].Why != p.Summary {
			t.Errorf("%s: whys %q / %q (summary %q)", c.name, p.Sets[0].Why, p.Sets[1].Why, p.Summary)
		}
	}

	// Unchanged: another prescription still starts every set at the lightest lifted weight, at the
	// bottom of the range; so do the cold start and the first time on a bodyweight exercise.
	other := &LastSession{Done: []Set{{WeightG: 17500, Reps: 11}, {WeightG: 20000, Reps: 9}, {WeightG: 22500, Reps: 6}}}
	if p, _ := NextCustom(rx3, 2500, "dumbbell", other, ColdStart{}); !eqInts(weightsReps2(p), []int{17500, 17500, 17500, 6, 6, 6}) || p.Sets[1].Why != "Same weight as set 1" {
		t.Fatalf("another prescription: %+v", p.Sets)
	}
	if p, _ := NextCustom(rx3, 2500, "dumbbell", nil, ColdStart{UsualWeightG: 17500}); !eqInts(weightsReps2(p), []int{17500, 17500, 17500, 6, 6, 6}) {
		t.Fatalf("cold start: %+v", p.Sets)
	}
	if p, _ := NextCustom(rx3, 0, "", nil, ColdStart{}); !eqInts(weightsReps2(p), []int{0, 0, 0, 6, 6, 6}) {
		t.Fatalf("bodyweight first time: %+v", p.Sets)
	}
}
