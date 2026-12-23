package progression

import (
	"slices"
	"testing"
)

// D79: a round is as many logged workouts as the routine has days. Rounds 1–2 cap at 2 sets,
// rounds 3–4 at 3, round 5+ is full.
func TestD79_BuildupRounds(t *testing.T) {
	tests := []struct {
		done, days int
		want       BuildupStage
	}{
		{0, 3, BuildupStage{Round: 1, Rounds: 4, MaxSets: 2}},
		{2, 3, BuildupStage{Round: 1, Rounds: 4, MaxSets: 2}},
		{3, 3, BuildupStage{Round: 2, Rounds: 4, MaxSets: 2}},
		{5, 3, BuildupStage{Round: 2, Rounds: 4, MaxSets: 2}},
		{6, 3, BuildupStage{Round: 3, Rounds: 4, MaxSets: 3}},
		{11, 3, BuildupStage{Round: 4, Rounds: 4, MaxSets: 3}},
		{12, 3, BuildupStage{Round: 5, Rounds: 4, Done: true}},
		{40, 3, BuildupStage{Round: 14, Rounds: 4, Done: true}},
		{1, 1, BuildupStage{Round: 2, Rounds: 4, MaxSets: 2}}, // a one-day routine: one workout per round
		{4, 1, BuildupStage{Round: 5, Rounds: 4, Done: true}},
		{0, 0, BuildupStage{Round: 1, Rounds: 4, MaxSets: 2}}, // never divides by zero
	}
	for _, tt := range tests {
		if got := Buildup(tt.done, tt.days); got != tt.want {
			t.Errorf("Buildup(%d done, %d days) = %+v, want %+v", tt.done, tt.days, got, tt.want)
		}
	}
	caps := []struct{ stage, n, want int }{{0, 4, 2}, {0, 2, 2}, {0, 1, 1}, {6, 5, 3}, {6, 3, 3}, {12, 6, 6}}
	for _, c := range caps {
		if got := Buildup(c.stage, 3).Cap(c.n); got != c.want {
			t.Errorf("after %d workouts, %d sets cap to %d, want %d", c.stage, c.n, got, c.want)
		}
	}
}

// D79: a custom slot keeps progressing when the build-up cap changes its set count: the same rep
// range is the same prescription, and "every set at the top" means every set that session had.
func TestD79_CustomSlotThroughBuildup(t *testing.T) {
	rx := Prescription{Sets: 3, RepsLow: 8, RepsHigh: 12} // the routine's 4 × 8–12 in round 3 (cap 3)
	// Round 2 (cap 2): both sets at the top → +2.5 kg on each set, the new set 3 included.
	last := &LastSession{Done: []Set{s(20, 12), s(20, 12)}, SameRx: true, Sets: 2}
	p, err := NextCustom(rx, 2500, "dumbbell", last, ColdStart{})
	if err != nil {
		t.Fatal(err)
	}
	if ws, rs := weightsReps(p); !slices.Equal(ws, []int{22500, 22500, 22500}) || !slices.Equal(rs, []int{8, 8, 8}) {
		t.Fatalf("2 sets at the top, then 3: %v × %v, want 22.5 kg × 8 ×3", ws, rs)
	}
	// Inside the range: each set holds its weight, one more rep; the new set aims for the bottom.
	last = &LastSession{Done: []Set{s(20, 10), s(20, 9)}, SameRx: true, Sets: 2}
	p, _ = NextCustom(rx, 2500, "dumbbell", last, ColdStart{})
	if ws, rs := weightsReps(p); !slices.Equal(ws, []int{20000, 20000, 20000}) || !slices.Equal(rs, []int{11, 10, 8}) {
		t.Fatalf("2 sets inside the range, then 3: %v × %v, want 20 kg × 11/10/8", ws, rs)
	}
	if p.Summary == "" || p.Summary[:4] == "From" {
		t.Fatalf("summary %q: the cap change must not restart the progression", p.Summary)
	}
}
