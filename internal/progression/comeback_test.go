package progression

import (
	"slices"
	"testing"
)

// realSquat is the pilot user's squat session of 25 Nov 2026: 65 × 12 · 75 × 9 · 80 × 6.
func realSquat(t *testing.T) Session {
	return Session{Date: day0, Plan: mustNext(t, squat, nil, usual(65)), Done: []Set{s(65, 12), s(75, 9), s(80, 6)}}
}

func eased(t *testing.T, cfg Config, last Session, n, days int) Plan {
	t.Helper()
	p := nextN(t, cfg, n, []Session{last}, ColdStart{})
	p, err := EaseBack(cfg, p, last, days)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// R21: the thresholds, on the session that prompted the rule.
func TestR21_Comeback(t *testing.T) {
	last := realSquat(t)
	tests := []struct {
		name    string
		days    int
		weights []float64
		reps    []int
		pct     int
		on      bool
	}{
		{"13 days: the normal plan", 13, []float64{67.5, 75, 80}, []int{10, 10, 7}, 0, false},
		{"14 days: same as last time", 14, []float64{65, 75, 80}, []int{12, 9, 6}, 0, true},
		{"27 days: still the same", 27, []float64{65, 75, 80}, []int{12, 9, 6}, 0, true},
		{"28 days: about 10% lighter", 28, []float64{57.5, 67.5, 72.5}, []int{12, 10, 8}, 10, true},
		{"55 days: still 10%", 55, []float64{57.5, 67.5, 72.5}, []int{12, 10, 8}, 10, true},
		{"56 days: about 20% lighter, one set fewer", 56, []float64{52.5, 60}, []int{12, 10}, 20, true},
		{"a year: the same as 56 days", 365, []float64{52.5, 60}, []int{12, 10}, 20, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := eased(t, squat, last, 3, tt.days)
			assertPlan(t, p, want{weights: tt.weights, reps: tt.reps})
			if (p.Comeback != nil) != tt.on {
				t.Fatalf("comeback = %+v, want on=%v", p.Comeback, tt.on)
			}
			if tt.on && (p.Comeback.EasePct != tt.pct || p.Comeback.Days != tt.days || p.Comeback.FromWeight != g(65)) {
				t.Fatalf("comeback = %+v", *p.Comeback)
			}
		})
	}
}

// R21: never heavier than last time, never below the lightest option, and the sets still climb.
func TestR21_NeverHeavier(t *testing.T) {
	for _, cfg := range []Config{squat, incline, lateral, calf, pulldown} {
		r, err := cfg.rules()
		if err != nil {
			t.Fatal(err)
		}
		for w := r.lightest; w < g(120); w += r.step {
			for n := MinAutoSets; n <= MaxAutoSets; n++ {
				plan, err := NextSets(cfg, n, nil, ColdStart{UsualWeightG: w})
				if err != nil {
					t.Fatal(err)
				}
				last := Session{Date: day0, Plan: plan, Done: asPlanned(plan)}
				for _, days := range []int{14, 28, 56, 400} {
					p := eased(t, cfg, last, n, days)
					for k, st := range p.Sets {
						if st.WeightG > w || st.WeightG < r.lightest || st.WeightG%r.step != 0 || st.Reps < MinReps {
							t.Fatalf("%s %d g, %d sets, %d days: set %d is %+v", cfg.ExerciseID, w, n, days, k+1, st)
						}
						if k > 0 && st.WeightG < p.Sets[k-1].WeightG {
							t.Fatalf("sets don't climb: %+v", p.Sets)
						}
					}
					if len(p.Sets) < MinAutoSets {
						t.Fatalf("%d sets left", len(p.Sets))
					}
				}
			}
		}
	}
}

// R21: a light dumbbell can't drop 10%, so the reps ease off instead.
func TestR21_LightWeightEasesReps(t *testing.T) {
	last := Session{Date: day0, Plan: mustNext(t, lateral, nil, usual(10)), Done: []Set{s(10, 14), s(10, 12), s(10, 10)}}
	assertPlan(t, eased(t, lateral, last, 3, 30), want{weights: []float64{10, 10, 10}, reps: []int{8, 6, 6}})
}

// R21: the restart isn't a stall, and the next session builds up from what was lifted.
func TestR21_BuildsBackUp(t *testing.T) {
	last := realSquat(t)
	last.Plan.NoProgress = 2 // one more flat session would have been a stall
	p := eased(t, squat, last, 3, 28)
	if p.Stalled || p.NoProgress != 0 {
		t.Fatalf("comeback plan: stalled %v, no-progress %d", p.Stalled, p.NoProgress)
	}
	back := Session{Date: day0.AddDate(0, 0, 28), Plan: p, Done: asPlanned(p)}
	n := mustNext(t, squat, []Session{last, back}, ColdStart{})
	assertPlan(t, n, want{weights: []float64{60, 70, 75}, reps: []int{10, 8, 6}})
	if n.NoProgress != 0 {
		t.Fatalf("no-progress %d after a restart", n.NoProgress)
	}
}

// R21 on a custom prescription and a bodyweight exercise (R18).
func TestR21_Custom(t *testing.T) {
	rx := Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12}
	done := []Set{s(50, 12), s(50, 12), s(50, 12)}
	p, err := NextCustom(rx, 2500, "barbell", &LastSession{Done: done, SameRx: true}, ColdStart{})
	if err != nil {
		t.Fatal(err)
	}
	if got := EaseBackCustom(rx, p, 2500, "barbell", done, 13); got.Comeback != nil || got.Sets[0].WeightG != g(52.5) {
		t.Fatalf("13 days changed the plan: %+v", got)
	}
	assertPlan(t, EaseBackCustom(rx, p, 2500, "barbell", done, 14), want{weights: []float64{50, 50, 50}, reps: []int{12, 12, 12}})
	assertPlan(t, EaseBackCustom(rx, p, 2500, "barbell", done, 28), want{weights: []float64{45, 45, 45}, reps: []int{12, 12, 12}})
	assertPlan(t, EaseBackCustom(rx, p, 2500, "barbell", done, 60), want{weights: []float64{40, 40}, reps: []int{12, 12}})

	body := []Set{{Reps: 12}, {Reps: 11}, {Reps: 10}}
	p, _ = NextCustom(rx, 0, "", &LastSession{Done: body, SameRx: true}, ColdStart{})
	assertPlan(t, EaseBackCustom(rx, p, 0, "", body, 30), want{weights: []float64{0, 0, 0}, reps: []int{8, 8, 8}})
}

// R22: worked examples of the reps to earn before a big jump.
func TestR22_EarnTheJump(t *testing.T) {
	runRuleTable(t, []ruleCase{
		{name: "12 reps at 12.5 kg: 15 kg is 20% more, so 13 next", cfg: lateral, cold: usual(12.5), steps: steps(reps(12, 11, 9)),
			want: want{weights: []float64{12.5, 12.5, 12.5}, reps: []int{13, 12, 10}, why: "build reps first"}},
		{name: "18 · 16 · 14 earns 15 kg, landing at 8 · 6 · 6", cfg: lateral, cold: usual(12.5), steps: steps(reps(18, 16, 14)),
			want: want{weights: []float64{15, 15, 15}, reps: []int{8, 6, 6}, why: "+2.5 kg on sets 1, 2 and 3"}},
		{name: "8 reps after a jump is inside the range", cfg: lateral, cold: usual(12.5), steps: steps(reps(18, 16, 14), reps(8, 7, 6)),
			want: want{weights: []float64{15, 15, 15}, reps: []int{9, 8, 7}}},
	})
	p := func() Plan { _, p := simulate(t, lateral, usual(12.5), reps(12, 11, 9)); return p }()
	if got := []int{p.Sets[0].EarnReps, p.Sets[1].EarnReps, p.Sets[2].EarnReps}; !slices.Equal(got, []int{18, 16, 14}) || p.Sets[0].NextG != g(15) {
		t.Fatalf("earn reps %v, next %d g", got, p.Sets[0].NextG)
	}
}

// R22: a small step leaves R1's range alone.
func TestR22_SmallStepsUnchanged(t *testing.T) {
	_, p := simulate(t, squat, usual(60), steady)
	if p.Sets[0].EarnReps != 0 || p.Sets[0].NextG != 0 {
		t.Fatalf("squat at 60 kg: %+v", p.Sets[0])
	}
}

// R22 with R12: a flat light lift keeps its weight and eases off by reps.
func TestR22_StallKeepsTheWeight(t *testing.T) {
	_, p := simulate(t, lateral, usual(10), repeat(4, lifted(s(10, 12), s(10, 10), s(10, 8)))...)
	assertPlan(t, p, want{weights: []float64{10, 10, 10}, reps: []int{10, 8, 6}, why: "same weights", stalled: true})
}

// R22: a lifter gaining slowly never yo-yos between two weights (the bug this rule fixes).
func TestR22_NoYoYo(t *testing.T) {
	strength := float64(g(10)) * 1.4
	var hist []Session
	for i := range 60 {
		p := mustNext(t, lateral, hist, usual(10))
		var done []Set
		for k, st := range p.Sets {
			can := int(30*(strength*(1-0.04*float64(k))/float64(st.WeightG)-1) + 1e-6)
			done = append(done, Set{WeightG: st.WeightG, Reps: max(1, min(can, st.Reps))})
			if len(hist) > 0 && st.WeightG < hist[i-1].Done[k].WeightG {
				t.Fatalf("session %d set %d dropped to %d g", i+1, k+1, st.WeightG)
			}
		}
		hist = append(hist, Session{Date: day0.AddDate(0, 0, 7*i), Plan: p, Done: done})
		strength *= 1.003
	}
}
