package workout_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/routine"
)

const hammer = "Hammer_Curls"

// D79: build-up caps every slot's sets by round. A round is as many logged workouts in the routine
// as it has days (here 2), counted since build-up was turned on; skipped days don't count. Rounds
// 1–2 give 2 sets, rounds 3–4 give 3, round 5 gives the routine's full sets. Off by default.
func TestBuildupCapsSetsByRound(t *testing.T) {
	e := setup(t)
	c := e.user(t, "buildup")
	days := fmt.Sprintf(`"days":[
		{"name":"Upper A","exercises":[{"exercise_id":%q,"auto_sets":4}]},
		{"name":"Upper B","exercises":[{"exercise_id":%q,"sets":4,"reps_low":8,"reps_high":12}]}]`, latPulldown, hammer)

	off := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", `{"name":"Off",`+days+`}`, http.StatusCreated))
	if off.Buildup != nil {
		t.Fatalf("build-up must be off by default: %+v", off.Buildup)
	}
	rt := decode[routine.Routine](t, e.must(t, c, "POST", "/routines", `{"name":"Upper Upper","buildup":true,`+days+`}`, http.StatusCreated))
	if b := rt.Buildup; b == nil || b.Round != 1 || b.MaxSets != 2 {
		t.Fatalf("new routine with build-up: %+v", b)
	}
	e.must(t, c, "POST", "/routines/"+rt.ID+"/activate", "", http.StatusOK)

	// workout n (1-based) → round, cap, planned sets for the day's slot (A: auto 4, B: custom 4).
	want := []struct{ round, sets int }{{1, 2}, {1, 2}, {2, 2}, {2, 2}, {3, 3}, {3, 3}, {4, 3}, {4, 3}, {5, 4}, {5, 4}}
	for i, w := range want {
		p := e.next(t, c)
		if p.Buildup == nil || p.Buildup.Round != w.round {
			t.Fatalf("workout %d: stage %+v, want round %d", i+1, p.Buildup, w.round)
		}
		if got := p.Exercises[0].PlannedSets; got != w.sets {
			t.Fatalf("workout %d (%s): preview plans %d sets, want %d", i+1, p.Day, got, w.sets)
		}
		_, wo := e.start(t, c)
		ex := wo.Exercises[0]
		if ex.PlannedSets != w.sets || (ex.Plan != nil && len(ex.Plan.Sets) != w.sets) {
			t.Fatalf("workout %d (%s): started with %d planned sets, want %d", i+1, wo.Day, ex.PlannedSets, w.sets)
		}
		// The custom slot keeps progressing through the cap changes: after the first time it never
		// restarts from "your last session".
		if wo.Day == "Upper B" && i > 1 && strings.HasPrefix(ex.Plan.Summary, "From your last session") {
			t.Fatalf("workout %d: custom slot restarted: %q", i+1, ex.Plan.Summary)
		}
		e.finish(t, c, wo)

		switch i {
		case 0: // a skipped day advances the rotation but logs nothing, so the round doesn't move
			e.must(t, c, "POST", "/workouts/skip", "", http.StatusOK)
			if p := e.next(t, c); p.Buildup.Round != 1 || p.Day != "Upper A" {
				t.Fatalf("after a skip: round %d, day %s", p.Buildup.Round, p.Day)
			}
			e.must(t, c, "POST", "/workouts/skip", "", http.StatusOK) // back to Upper B
		case 3: // saving the routine with build-up still on keeps its start
			e.must(t, c, "PUT", "/routines/"+rt.ID, `{"name":"Upper Upper","buildup":true,`+days+`}`, http.StatusOK)
		}
	}
	if b := e.next(t, c).Buildup; b == nil || !b.Done || b.MaxSets != 0 {
		t.Fatalf("after round 4: %+v", b)
	}

	// Turning it off removes the cap and the stage.
	got := decode[routine.Routine](t, e.must(t, c, "PUT", "/routines/"+rt.ID, `{"name":"Upper Upper",`+days+`}`, http.StatusOK))
	if got.Buildup != nil || e.next(t, c).Buildup != nil {
		t.Fatal("build-up still on after turning it off")
	}
}
