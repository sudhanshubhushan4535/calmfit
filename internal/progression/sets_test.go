package progression

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// D77: auto slots give 2–6 sets; every set stays inside the three R1 ranges.
func TestD77_TargetsFor(t *testing.T) {
	tests := []struct {
		scheme  RepScheme
		step    int
		shifted bool
		n       int
		want    []int
	}{
		{Standard, 2, false, 2, []int{12, 10}},
		{Standard, 2, false, 3, []int{12, 10, 8}},
		{Standard, 2, false, 4, []int{12, 10, 8, 8}},
		{Standard, 2, false, 5, []int{12, 10, 10, 8, 8}},
		{Standard, 2, false, 6, []int{12, 12, 10, 10, 8, 8}},
		{HighRep, 3, false, 2, []int{18, 15}},
		{HighRep, 3, false, 4, []int{18, 15, 12, 12}},
		{HighRep, 3, false, 5, []int{18, 15, 15, 12, 12}},
		{HighRep, 3, false, 6, []int{18, 18, 15, 15, 12, 12}},
		{Standard, 2, true, 3, []int{10, 8, 6}},
		{Standard, 2, true, 4, []int{10, 8, 6, 6}}, // lowered targets extend the same way
	}
	for _, tt := range tests {
		got, err := TargetsFor(tt.scheme, tt.step, tt.shifted, tt.n)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("TargetsFor(%s, %d sets, shifted %v) = %v, %v; want %v", tt.scheme, tt.n, tt.shifted, got, err, tt.want)
		}
	}
	for _, n := range []int{0, 1, 7} {
		if _, err := TargetsFor(Standard, 2, false, n); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("TargetsFor(%d sets): err = %v, want ErrInvalidInput", n, err)
		}
		if _, err := NextSets(squat, n, nil, usual(60)); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("NextSets(%d sets): err = %v, want ErrInvalidInput", n, err)
		}
	}
}

// D77: a cold start gives every set the same weight, at the top of each set's range.
func TestD77_ColdStart(t *testing.T) {
	p, err := NextSets(squat, 5, nil, usual(60))
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, squat, nil, p)
	assertPlan(t, p, want{phase: PhaseCalibration, weights: []float64{60, 60, 60, 60, 60}, reps: []int{12, 10, 10, 8, 8}})
}

// nextN is NextSets with the invariants checked.
func nextN(t *testing.T, cfg Config, n int, hist []Session, cold ColdStart) Plan {
	t.Helper()
	p, err := NextSets(cfg, n, hist, cold)
	if err != nil {
		t.Fatalf("NextSets(%d) after %d sessions: %v", n, len(hist), err)
	}
	checkInvariants(t, cfg, hist, p)
	return p
}

// asPlanned logs every set exactly as prescribed.
func asPlanned(p Plan) []Set {
	out := make([]Set, len(p.Sets))
	for i, t := range p.Sets {
		out[i] = Set{WeightG: t.WeightG, Reps: t.Reps}
	}
	return out
}

// D77: Lat Pulldown on auto 4 sets on Upper A and auto 3 sets on Upper B. Alternating 4/3/4/3 must
// never count as a miss, a short session or a stall, and never lower a weight by itself: the
// first three sets progress exactly as they would in a plain 3-set routine, and set 4 follows set 3.
func TestD77_Alternate4And3SetsLatPulldown(t *testing.T) {
	const sessions = 16
	var alt, plain []Session
	for i := range sessions {
		n := 4
		if i%2 == 1 {
			n = 3
		}
		pa := nextN(t, pulldown, n, alt, usual(50))
		pp := nextN(t, pulldown, 3, plain, usual(50))
		if pa.Stalled || pa.NoProgress != 0 {
			t.Fatalf("session %d (%d sets): stalled %v, no-progress %d: a set count change counted against progress", i+1, n, pa.Stalled, pa.NoProgress)
		}
		for k, st := range pa.Sets {
			if strings.Contains(st.Why, "Not done") || strings.Contains(st.Why, "under") || strings.HasPrefix(st.Why, "-") {
				t.Fatalf("session %d set %d: %q: a set count change read as a missed or short set", i+1, k+1, st.Why)
			}
		}
		if !slices.Equal(pa.Sets[:3], pp.Sets[:3]) && i > 0 {
			t.Fatalf("session %d: sets 1–3 %v differ from a plain 3-set routine %v", i+1, pa.Sets[:3], pp.Sets[:3])
		}
		if n == 4 && (pa.Sets[3].WeightG < pa.Sets[2].WeightG || pa.Sets[3].Reps != pa.Sets[2].Reps) {
			t.Fatalf("session %d: set 4 %+v should follow set 3 %+v", i+1, pa.Sets[3], pa.Sets[2])
		}
		date := day0.AddDate(0, 0, 2*i)
		alt = append(alt, Session{Date: date, Plan: pa, Done: asPlanned(pa)})
		plain = append(plain, Session{Date: date, Plan: pp, Done: asPlanned(pp)})
	}
	// It did progress: set 1 went up from 50 kg.
	if last := alt[len(alt)-1].Plan.Sets[0].WeightG; last <= g(50) {
		t.Fatalf("set 1 never progressed: %d g", last)
	}
}

// D77: changing the set count reads each set from last time's set in the same rep range.
func TestD77_SetCountChanges(t *testing.T) {
	three := Session{Date: day0, Plan: mustNext(t, squat, nil, usual(60)), Done: []Set{s(60, 11), s(62.5, 9), s(65, 7)}}
	p := nextN(t, squat, 4, []Session{three}, ColdStart{})
	// 3 → 4: set 4 is in set 3's range, so it gets set 3's next target.
	assertPlan(t, p, want{weights: []float64{60, 62.5, 65, 65}, reps: []int{12, 10, 8, 8}})

	plan4, _ := NextSets(squat, 4, nil, usual(60))
	four := Session{Date: day0, Plan: plan4, Done: []Set{s(60, 11), s(60, 9), s(60, 7), s(62.5, 7)}}
	// 4 → 3: set 3 reads the heavier of the two 6–8 sets (62.5 × 7), never the lighter one.
	p = nextN(t, squat, 3, []Session{four}, ColdStart{})
	assertPlan(t, p, want{weights: []float64{60, 60, 62.5}, reps: []int{12, 10, 8}})
	if p.NoProgress != 0 {
		t.Fatalf("no-progress %d after a full 4-set session", p.NoProgress)
	}

	plan2, _ := NextSets(squat, 2, nil, usual(60))
	two := Session{Date: day0, Plan: plan2, Done: []Set{s(60, 11), s(60, 9)}}
	// 2 → 3: last time had no 6–8 set, so set 3 copies set 2's next target, kept inside 6–8.
	p = nextN(t, squat, 3, []Session{two}, ColdStart{})
	assertPlan(t, p, want{weights: []float64{60, 60, 60}, reps: []int{12, 10, 8}})
	if p.Sets[2].Why != "New set: same as set 2" {
		t.Errorf("set 3 why = %q", p.Sets[2].Why)
	}

	// A genuinely short 4-set session (2 of 4 logged) is still short (R8, R12).
	short := Session{Date: day0, Plan: plan4, Done: []Set{s(60, 11), s(60, 9)}}
	p = nextN(t, squat, 4, []Session{short}, ColdStart{})
	if p.Sets[2].Why != "Not done last time: same target again" {
		t.Errorf("set 3 why = %q, want the R8 repeat", p.Sets[2].Why)
	}
}

// D77 / R15: a stored plan must have 2–6 sets and at most that many logged.
func TestD77_Validation(t *testing.T) {
	plan4, _ := NextSets(squat, 4, nil, usual(60))
	ok := Session{Date: day0, Plan: plan4, Done: []Set{s(60, 12), s(60, 10), s(60, 8), s(60, 8)}}
	if _, err := NextSets(squat, 3, []Session{ok}, ColdStart{}); err != nil {
		t.Fatalf("4 logged of 4: %v", err)
	}
	tooMany := ok
	tooMany.Done = append(slices.Clone(ok.Done), s(60, 8))
	if _, err := NextSets(squat, 4, []Session{tooMany}, ColdStart{}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("5 logged of 4: err = %v, want ErrInvalidInput", err)
	}
	seven := ok
	seven.Plan.Sets = make([]Target, 7)
	if _, err := NextSets(squat, 4, []Session{seven}, ColdStart{}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("7-set plan: err = %v, want ErrInvalidInput", err)
	}
}
