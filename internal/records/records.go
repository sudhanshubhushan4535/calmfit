// Package records computes personal records and the weekly-target streak from logged data. Pure Go:
// no I/O, no clock. Only completed workouts are ever passed in, and a logged set is one the user
// confirmed, so nothing here is estimated or invented.
package records

import (
	"math"
	"sort"
)

// Set is one logged working set (grams, reps).
type Set struct {
	WeightG int `json:"weight_g"`
	Reps    int `json:"reps"`
	// A timed or distance set (R19): reps 0 and one of these. Records skip it (Reps <= 0), so a hold is
	// never scored as a lift; it is carried only so history can show it.
	DurationS int `json:"duration_s,omitempty"`
	DistanceM int `json:"distance_m,omitempty"`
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
	// Best is the personal record (D66): the best set by BetterPR; nil for no sessions.
	Best *Best `json:"best"`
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
			if r.Best == nil || BetterPR(b, *r.Best) {
				c := b
				r.Best = &c
			}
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

// MaxPRReps is the most reps a set may have for its estimated 1-rep max to count, as in the
// strength index: past it the estimate is unreliable.
const MaxPRReps = 20

// prKey ranks a set for personal records: tier, then value. Tier 2 is a loaded set of at most
// MaxPRReps reps, valued by estimated 1-rep max; tier 1 a loaded set with more reps, valued by reps;
// tier 0 bodyweight, valued by reps.
func prKey(s Set) (int, float64) {
	switch {
	case s.WeightG > 0 && s.Reps <= MaxPRReps:
		return 2, Score(s)
	case s.WeightG > 0:
		return 1, float64(s.Reps)
	default:
		return 0, float64(s.Reps)
	}
}

// BetterPR says whether a beats b as a personal record (D66): the higher tier, then the higher value,
// then the heavier weight, then the earlier date (the record was set the first time).
func BetterPR(a, b Best) bool {
	ta, va := prKey(Set{WeightG: a.WeightG, Reps: a.Reps})
	tb, vb := prKey(Set{WeightG: b.WeightG, Reps: b.Reps})
	switch {
	case ta != tb:
		return ta > tb
	case math.Abs(va-vb) > 1e-9:
		return va > vb
	case a.WeightG != b.WeightG:
		return a.WeightG > b.WeightG
	default:
		return a.Date < b.Date
	}
}

// KindBest is the one kind of new record (D66): a set that beats the exercise's personal record.
const KindBest = "best"

// New is a record set in the current session.
type New struct {
	Kind     string `json:"kind"`
	WeightG  int    `json:"weight_g"`
	Reps     int    `json:"reps"`
	PrevBest *Set   `json:"prev_best"` // the personal record it beat
}

// NewIn returns the record the current session set against every earlier session: its best set, if
// that beats the previous personal record (a tie is not a record). The first ever session sets no
// records: there is nothing to beat.
func NewIn(earlier []Session, current []Set) *New {
	if len(earlier) == 0 || len(current) == 0 {
		return nil
	}
	prev, cur := Compute(earlier).Best, Compute([]Session{{Date: "~", Sets: current}}).Best
	if prev == nil || cur == nil || !BetterPR(*cur, Best{WeightG: prev.WeightG, Reps: prev.Reps, Date: "~"}) {
		return nil
	}
	return &New{Kind: KindBest, WeightG: cur.WeightG, Reps: cur.Reps, PrevBest: &Set{WeightG: prev.WeightG, Reps: prev.Reps}}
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

// Strength comparison (D58). A set's strength score is its estimated one-rep max (Epley:
// weight × (1 + reps/30)), so 25×12 and 27.5×10 compare fairly. Bodyweight sets (0 kg) score by
// reps. Sessions are compared set by set (see Compare).

// SameBandPct is the band treated as no change, in percent.
const SameBandPct = 1.5

// Trends.
const (
	TrendUp   = "up"
	TrendSame = "same"
	TrendDown = "down"
)

// Score is a set's strength score.
func Score(s Set) float64 {
	if s.WeightG <= 0 {
		return float64(s.Reps)
	}
	return float64(s.WeightG) / 1000 * (1 + float64(s.Reps)/30)
}

// Best is the set with the highest score (the first one on a tie).
func BestSet(sets []Set) (Set, float64) {
	var best Set
	score := -1.0
	for _, s := range sets {
		if sc := Score(s); sc > score {
			best, score = s, sc
		}
	}
	return best, score
}

// Volume is weight × reps summed, in kg·reps; an all-bodyweight session counts total reps.
func Volume(sets []Set) float64 {
	v, reps := 0.0, 0
	for _, s := range sets {
		v += float64(s.WeightG) / 1000 * float64(s.Reps)
		reps += s.Reps
	}
	if v == 0 {
		return float64(reps)
	}
	return v
}

// Change compares one exercise's session with its previous one.
type Change struct {
	PrevBest    Set     `json:"prev_best"`
	CurBest     Set     `json:"cur_best"`
	StrengthPct float64 `json:"strength_pct"` // change in the compared sets' summed score, percent, 1 decimal
	VolumePct   float64 `json:"volume_pct"`
	Trend       string  `json:"trend"` // of strength
}

// pct is the change from a to b in percent, rounded to 1 decimal (0 when a is 0).
func pct(a, b float64) float64 {
	if a <= 0 {
		return 0
	}
	return math.Round((b-a)/a*1000) / 10
}

// TrendOf classifies a percent change.
func TrendOf(p float64) string {
	switch {
	case p > SameBandPct:
		return TrendUp
	case p < -SameBandPct:
		return TrendDown
	}
	return TrendSame
}

// Compare returns cur against prev; nil if either has no sets. Sets are matched by set number
// (logged contiguously from 1, so index i is set i+1), over the sets done in both: a set not yet
// logged today is not a drop, and an extra set is not a gain (volume shows both). Each set is
// compared by score, so more reps at the same weight, or more weight at the same reps, is better.
// Every compared set at least as good and one better is "up"; the reverse is "down"; a mix (or no
// change) goes by the change in the sets' summed scores, with ±SameBandPct as "same".
// StrengthPct is that summed change, so it is positive for "up" and negative for "down".
func Compare(prev, cur []Set) *Change {
	if len(prev) == 0 || len(cur) == 0 {
		return nil
	}
	var ps, cs float64
	better, worse := 0, 0
	for i := range min(len(prev), len(cur)) {
		a, b := Score(prev[i]), Score(cur[i])
		ps, cs = ps+a, cs+b
		switch {
		case b > a+scoreEps:
			better++
		case b < a-scoreEps:
			worse++
		}
	}
	pb, _ := BestSet(prev)
	cb, _ := BestSet(cur)
	c := &Change{PrevBest: pb, CurBest: cb, StrengthPct: pct(ps, cs), VolumePct: pct(Volume(prev), Volume(cur))}
	switch {
	case better > 0 && worse == 0:
		c.Trend = TrendUp
	case worse > 0 && better == 0:
		c.Trend = TrendDown
	default:
		c.Trend = TrendOf(c.StrengthPct)
	}
	return c
}

// scoreEps absorbs float noise when two sets' scores are compared.
const scoreEps = 1e-9
