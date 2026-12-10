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

// R3 applies to custom slots too: a heavy first set followed by lighter ones starts from the lightest.
func TestR18OrdersSetsLightestFirst(t *testing.T) {
	rx := Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12}
	last := &LastSession{SameRx: true, Done: []Set{{WeightG: 30000, Reps: 8}, {WeightG: 25000, Reps: 10}, {WeightG: 25000, Reps: 9}}}
	p, err := NextCustom(rx, 2500, "dumbbell", last, ColdStart{})
	if err != nil {
		t.Fatal(err)
	}
	if w, r := weightsReps(p); !eqInts(w, []int{25000, 25000, 25000}) || !eqInts(r, []int{11, 10, 9}) {
		t.Fatalf("weights %v reps %v, want 25 kg × 11/10/9", w, r)
	}
}
