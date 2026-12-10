package progression

import (
	"errors"
	"testing"
)

func TestR19TimedPlan(t *testing.T) {
	// First time: 30 s holds, 20 m carries, at 0 kg, one target per set.
	p, err := TimedPlan(3, MeasureTime, nil)
	if err != nil || len(p.Sets) != 3 || p.Phase != PhaseTimed {
		t.Fatalf("first plank: %+v, %v", p, err)
	}
	for _, s := range p.Sets {
		if s.DurationS != StartDurationS || s.DistanceM != 0 || s.Reps != 0 || s.WeightG != 0 {
			t.Fatalf("first plank target %+v", s)
		}
	}
	p, _ = TimedPlan(2, MeasureDistance, nil)
	if p.Sets[0].DistanceM != StartDistanceM || p.Sets[1].DurationS != 0 {
		t.Fatalf("first carry %+v", p.Sets)
	}

	// Last time's sets, per set; the last one repeats for extra sets. Weight carries over.
	last := []Set{{WeightG: 24000, DistanceM: 30}, {WeightG: 24000, DistanceM: 25}}
	p, _ = TimedPlan(3, MeasureDistance, last)
	want := []int{30, 25, 25}
	for i, s := range p.Sets {
		if s.DistanceM != want[i] || s.WeightG != 24000 {
			t.Fatalf("carry set %d = %+v, want %d m at 24 kg", i+1, s, want[i])
		}
	}

	// Rep sets from another measure (a swap history) are never read as durations.
	p, _ = TimedPlan(1, MeasureTime, []Set{{WeightG: 0, Reps: 12}})
	if p.Sets[0].DurationS != StartDurationS || p.Sets[0].Reps != 0 {
		t.Fatalf("reps leaked into a timed target: %+v", p.Sets[0])
	}

	for _, bad := range []struct {
		sets int
		m    Measure
	}{{0, MeasureTime}, {11, MeasureTime}, {3, MeasureReps}, {3, "laps"}} {
		if _, err := TimedPlan(bad.sets, bad.m, nil); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("TimedPlan(%d, %q) err = %v, want ErrInvalidInput", bad.sets, bad.m, err)
		}
	}
}
