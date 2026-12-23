package progression

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// turn: expect this plan from Next, then log this session (nil = stop).
type turn struct {
	want want
	log  step
}

// play runs a whole history turn by turn, checking every plan along the way.
func play(t *testing.T, cfg Config, cold ColdStart, turns []turn) []Session {
	t.Helper()
	var hist []Session
	for i, tr := range turns {
		p := mustNext(t, cfg, hist, cold)
		t.Logf("session %d: %s %v — %s", i+1, p.Phase, kgList(p), p.Summary)
		assertPlan(t, p, tr.want)
		if t.Failed() {
			t.FailNow()
		}
		if tr.log == nil {
			break
		}
		hist = append(hist, Session{Date: day0.AddDate(0, 0, 2*i), Plan: p, Done: tr.log(p)})
	}
	return hist
}

func kgList(p Plan) []float64 {
	out := make([]float64, len(p.Sets))
	for i, st := range p.Sets {
		out[i] = float64(st.WeightG) / 1000
	}
	return out
}

// A lifter climbing a squat over several sessions: per-set double progression.
func TestScenario_DoubleProgressionClimb(t *testing.T) {
	play(t, squat, usual(60), []turn{
		{want{weights: []float64{60, 60, 60}, reps: []int{12, 10, 8}}, reps(12, 10, 8)},
		{want{weights: []float64{62.5, 62.5, 62.5}, reps: []int{10, 8, 6}}, reps(11, 9, 7)},
		{want{weights: []float64{62.5, 62.5, 62.5}, reps: []int{12, 10, 8}}, reps(12, 9, 8)},
		{want{weights: []float64{62.5, 62.5, 65}, reps: []int{12, 10, 6}}, reps(12, 10, 7)}, // set 3 leads (R9)
		{want{weights: []float64{65, 65, 65}, reps: []int{10, 8, 8}}, nil},
	})
}

// The real sessions that prompted the change, then what a bad day leads to.
func TestScenario_RealIncline(t *testing.T) {
	play(t, incline, usual(25), []turn{
		{want{weights: []float64{25, 25, 25}}, lifted(s(25, 12))},
		{want{weights: []float64{25, 25, 25}, reps: []int{13, 10, 8}}, lifted(s(27.5, 10), s(27.5, 7), s(25, 10))},
		{want{weights: []float64{25, 27.5, 27.5}, reps: []int{11, 11, 8}}, lifted(s(25, 12), s(27.5, 10), s(25, 5))},
		{want{weights: []float64{25, 25, 30}, reps: []int{13, 6, 6}}, nil},
	})
}

// Sanity: every rule test file references a rule documented in docs/progression.md.
func TestRuleIDsAreDocumented(t *testing.T) {
	ids := []string{"R1", "R2", "R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15", "R16", "R17", "R21", "R22"}
	doc := readDoc(t)
	for _, id := range ids {
		if !slices.ContainsFunc(doc, func(line string) bool { return strings.HasPrefix(line, "## "+id+". ") }) {
			t.Errorf("rule %s has a test but no '## %s.' heading in docs/progression.md", id, id)
		}
	}
}

func readDoc(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../docs/progression.md")
	if err != nil {
		t.Fatalf("read docs/progression.md: %v", err)
	}
	return strings.Split(string(b), "\n")
}
