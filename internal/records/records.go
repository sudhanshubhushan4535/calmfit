// Package records computes personal records and the weekly-target streak from logged data. Pure Go:
// no I/O, no clock. Only completed workouts are ever passed in, and a logged set is one the user
// confirmed, so nothing here is estimated or invented.
package records

import "sort"

// Set is one logged working set (grams, reps).
type Set struct {
	WeightG int `json:"weight_g"`
	Reps    int `json:"reps"`
}

// Session is one completed session of an exercise.
type Session struct {
	Date string `json:"date"` // local YYYY-MM-DD
	Sets []Set  `json:"sets"`
}

// Best is a record set and when it happened.
type Best struct {
	WeightG int    `json:"weight_g"`
	Reps    int    `json:"reps"`
	Date    string `json:"date"`
}

// Records are an exercise's all-time bests.
type Records struct {
	// Heaviest is the heaviest weight lifted (most reps at it as the tie-break); nil for no sessions.
	Heaviest *Best `json:"heaviest"`
	// MostReps is the most reps in one set at any weight.
	MostReps *Best `json:"most_reps"`
	// ByWeight is the best reps at each weight lifted, heaviest first.
	ByWeight []Best `json:"by_weight"`
}

// Compute returns the records over sessions (any order). The earliest date wins a tie.
func Compute(sessions []Session) Records {
	byW := map[int]Best{}
	var r Records
	for _, s := range sessions {
		for _, set := range s.Sets {
			if set.Reps <= 0 {
				continue
			}
			b := Best{WeightG: set.WeightG, Reps: set.Reps, Date: s.Date}
			if cur, ok := byW[set.WeightG]; !ok || set.Reps > cur.Reps || (set.Reps == cur.Reps && s.Date < cur.Date) {
				byW[set.WeightG] = b
			}
			if r.MostReps == nil || set.Reps > r.MostReps.Reps || (set.Reps == r.MostReps.Reps && better(b, *r.MostReps)) {
				c := b
				r.MostReps = &c
			}
		}
	}
	r.ByWeight = []Best{}
	for _, b := range byW {
		r.ByWeight = append(r.ByWeight, b)
	}
	sort.Slice(r.ByWeight, func(i, j int) bool { return r.ByWeight[i].WeightG > r.ByWeight[j].WeightG })
	if len(r.ByWeight) > 0 {
		h := r.ByWeight[0]
		r.Heaviest = &h
	}
	return r
}

// better breaks a most-reps tie: heavier, then earlier.
func better(a, b Best) bool {
	if a.WeightG != b.WeightG {
		return a.WeightG > b.WeightG
	}
	return a.Date < b.Date
}

// Kinds of new record.
const (
	KindHeaviest     = "heaviest"       // a weight never lifted before on this exercise
	KindRepsAtWeight = "reps_at_weight" // more reps than ever at a weight lifted before
)

// New is a record set in the current session.
type New struct {
	Kind     string `json:"kind"`
	WeightG  int    `json:"weight_g"`
	Reps     int    `json:"reps"`
	PrevBest *Set   `json:"prev_best"` // the previous best it beat: heaviest set, or best reps at this weight
}

// NewIn returns the records the current session set against every earlier session (at most one per
// exercise: a new heaviest weight, else the heaviest weight with more reps than before). The first
// ever session sets no records: there is nothing to beat.
func NewIn(earlier []Session, current []Set) *New {
	if len(earlier) == 0 || len(current) == 0 {
		return nil
	}
	prev := Compute(earlier)
	if prev.Heaviest == nil {
		return nil
	}
	cur := Compute([]Session{{Sets: current}})
	if h := cur.Heaviest; h != nil && h.WeightG > prev.Heaviest.WeightG {
		return &New{Kind: KindHeaviest, WeightG: h.WeightG, Reps: h.Reps,
			PrevBest: &Set{WeightG: prev.Heaviest.WeightG, Reps: prev.Heaviest.Reps}}
	}
	prevAt := map[int]int{}
	for _, b := range prev.ByWeight {
		prevAt[b.WeightG] = b.Reps
	}
	for _, b := range cur.ByWeight { // heaviest first
		if p, ok := prevAt[b.WeightG]; ok && b.Reps > p {
			return &New{Kind: KindRepsAtWeight, WeightG: b.WeightG, Reps: b.Reps, PrevBest: &Set{WeightG: b.WeightG, Reps: p}}
		}
	}
	return nil
}

// Week is one Mon–Sun week's completed workouts against the target.
type Week struct {
	Done   int
	Target int
}

// Streak counts consecutive weeks that met their target, newest first. weeks is oldest first and
// its last entry is the current week. The current week only adds once it is met; until then it
// never breaks the streak (the week isn't over). Missed days never matter, only the weekly count.
func Streak(weeks []Week) int {
	if len(weeks) == 0 {
		return 0
	}
	n := 0
	last := len(weeks) - 1
	if met(weeks[last]) {
		n++
	}
	for i := last - 1; i >= 0 && met(weeks[i]); i-- {
		n++
	}
	return n
}

func met(w Week) bool { return w.Target > 0 && w.Done >= w.Target }
