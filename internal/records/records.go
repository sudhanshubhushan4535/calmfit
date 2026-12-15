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

// Strength comparison (D58, D75): today's logged sets against the previous session's logged sets,
// never against a planned target. A set's strength score is its estimated one-rep max (Epley:
// weight × (1 + reps/30)); bodyweight sets (0 kg) score by reps. The score is used for personal
// records and, in Compare, only where a set traded weight for reps.

// SameBandPct is the band treated as no change for a whole exercise's summed scores, in percent.
const SameBandPct = 1.5

// TradeOffBandPct is the band treated as "even" when one set traded weight for reps (or the
// reverse), in percent: about one rep's worth at 8–10 reps, the precision of an Epley estimate.
const TradeOffBandPct = 2.5

// Exercise verdicts (Change.Trend).
const (
	TrendUp    = "up"    // some set better, none worse
	TrendSame  = "same"  // no set better or worse
	TrendDown  = "down"  // some set worse, none better
	TrendMixed = "mixed" // some better, some worse; Change.Overall says which way it nets out
)

// Per-set classes (SetChange.Change).
const (
	SetBetter  = "better"
	SetEven    = "even"
	SetWorse   = "worse"
	SetExtra   = "extra"    // done today, not last time
	SetNotDone = "not_done" // done last time, not (yet) today: not a drop
)

// Overall directions of a mixed exercise (Change.Overall).
const (
	OverallHigher = "higher"
	OverallLower  = "lower"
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

// SetChange is one matched pair of sets.
type SetChange struct {
	Number int    `json:"number"`         // today's set number as logged; 0 for a set not done today
	Prev   *Set   `json:"prev,omitempty"` // nil for an extra set
	Cur    *Set   `json:"cur,omitempty"`  // nil for a set not done today
	Change string `json:"change"`         // SetBetter, SetEven, SetWorse, SetExtra or SetNotDone
}

// Change compares one exercise's session with its previous one.
type Change struct {
	PrevBest    Set         `json:"prev_best"`
	CurBest     Set         `json:"cur_best"`
	StrengthPct float64     `json:"strength_pct"` // change in the compared sets' summed score, percent, 1 decimal; for ranking, not shown
	VolumePct   float64     `json:"volume_pct"`
	Trend       string      `json:"trend"`             // TrendUp, TrendSame, TrendDown or TrendMixed
	Overall     string      `json:"overall,omitempty"` // a mixed exercise only: OverallHigher, OverallLower, or "" for about even
	Sets        []SetChange `json:"sets"`              // lightest first, then extra and not-done sets
}

// pct is the change from a to b in percent, rounded to 1 decimal (0 when a is 0).
func pct(a, b float64) float64 {
	if a <= 0 {
		return 0
	}
	return math.Round((b-a)/a*1000) / 10
}

// beyond reports whether b is more than band percent above a (1) or below it (-1), else 0. It is
// symmetric: swapping a and b flips the sign, so "previous" and "today" can trade places.
func beyond(a, b, band float64) int {
	r := 1 + band/100
	switch {
	case b > a*r:
		return 1
	case b*r < a:
		return -1
	}
	return 0
}

// ClassifySet compares one set with the set it is matched to last time.
//   - Clear-cut: neither weight nor reps lower and one higher is better; the reverse is worse; both
//     equal is even. No estimate is needed.
//   - Trade-off (weight up, reps down or the reverse), both weighted: by the estimated one-rep max,
//     within ±TradeOffBandPct even.
//   - Trade-off across bodyweight and added weight: body weight isn't recorded, so there is no fair
//     score; the weight decides (adding weight is better, dropping it is worse).
func ClassifySet(prev, cur Set) string {
	dw, dr := sign(cur.WeightG-prev.WeightG), sign(cur.Reps-prev.Reps)
	switch {
	case dw == 0 && dr == 0:
		return SetEven
	case dw >= 0 && dr >= 0:
		return SetBetter
	case dw <= 0 && dr <= 0:
		return SetWorse
	case prev.WeightG == 0 || cur.WeightG == 0:
		if dw > 0 {
			return SetBetter
		}
		return SetWorse
	}
	switch beyond(Score(prev), Score(cur), TradeOffBandPct) {
	case 1:
		return SetBetter
	case -1:
		return SetWorse
	}
	return SetEven
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

// lightestFirst returns the indices of sets ordered lightest first, as the progression engine
// reads a session (R3); equal weights go fewest reps first (then logged order), so both sessions
// are ranked easiest to hardest and one set improving can't pair the others crosswise.
func lightestFirst(sets []Set) []int {
	idx := make([]int, len(sets))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		x, y := sets[idx[a]], sets[idx[b]]
		return x.WeightG < y.WeightG || x.WeightG == y.WeightG && x.Reps < y.Reps
	})
	return idx
}

// pair is one step of an alignment: indices into the sorted prev and cur, -1 for none.
type pair struct{ p, c int }

// align matches two sessions' sets, both already lightest first, keeping that order. With equal
// counts it is plain lightest-first (set k with set k). When one side has more sets, the sets left
// over are the ones that fit worst: the order-preserving matching with the least total weight
// difference, then the least rep difference (ties go to matching the lighter sets), so a lighter
// back-off set or the heavy sets not reached yet don't shift every other pair. Costs are integers
// (grams, reps), so ties are exact and the JS mirror gets the same answer.
func align(prev, cur []Set) []pair {
	long, short, flip := prev, cur, false
	if len(cur) > len(prev) {
		long, short, flip = cur, prev, true
	}
	nL, nS := len(long), len(short)
	const inf = math.MaxInt
	f := make([][]int, nL+1) // f[i][j]: least cost matching long[i:] with all of short[j:]
	for i := range f {
		f[i] = make([]int, nS+1)
		for j := range f[i] {
			switch {
			case j == nS:
				f[i][j] = 0
			default:
				f[i][j] = inf
			}
		}
	}
	for i := nL - 1; i >= 0; i-- {
		for j := nS - 1; j >= 0; j-- {
			best := f[i+1][j] // leave long[i] unmatched
			if m := f[i+1][j+1]; m != inf {
				d := matchCost(long[i], short[j])
				if m+d <= best { // prefer matching on a tie
					best = m + d
				}
			}
			f[i][j] = best
		}
	}
	out := make([]pair, 0, nL)
	j := 0
	for i := range nL {
		pr := pair{i, -1}
		if j < nS && f[i+1][j+1] != inf {
			if f[i+1][j+1]+matchCost(long[i], short[j]) == f[i][j] {
				pr.c = j
				j++
			}
		}
		if flip {
			pr = pair{pr.c, pr.p}
		}
		out = append(out, pr)
	}
	return out
}

// matchCost is the cost of pairing two sets in align: any weight difference outweighs every rep
// difference (at most 50 reps × 10 sets < repScale).
func matchCost(a, b Set) int {
	return absInt(a.WeightG-b.WeightG)*repScale + absInt(a.Reps-b.Reps)
}

const repScale = 1024

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Compare returns today's logged sets (cur) against the previous session's logged sets (prev); nil if
// either has none. Planned targets play no part. Both sessions are put lightest first, as the
// engine reads them (R3), and matched by align; each pair is classified by ClassifySet. Sets left
// over are "extra" (today only) or "not done" (last time only) and count neither way, so a session
// in progress is never a drop. The verdict: some better and none worse is up; the reverse is down;
// both is mixed (Overall from the pairs' summed scores, ±SameBandPct about even); neither is same.
func Compare(prev, cur []Set) *Change {
	if len(prev) == 0 || len(cur) == 0 {
		return nil
	}
	pi, ci := lightestFirst(prev), lightestFirst(cur)
	ps, cs := make([]Set, len(pi)), make([]Set, len(ci))
	for k, i := range pi {
		ps[k] = prev[i]
	}
	for k, i := range ci {
		cs[k] = cur[i]
	}
	c := &Change{VolumePct: pct(Volume(prev), Volume(cur))}
	c.PrevBest, _ = BestSet(prev)
	c.CurBest, _ = BestSet(cur)
	var sp, sc float64 // summed scores of pairs on the same footing (both weighted or both bodyweight)
	better, worse := 0, 0
	for _, pr := range align(ps, cs) {
		var ch SetChange
		switch {
		case pr.c < 0:
			p := ps[pr.p]
			ch = SetChange{Prev: &p, Change: SetNotDone}
		case pr.p < 0:
			n := cs[pr.c]
			ch = SetChange{Number: ci[pr.c] + 1, Cur: &n, Change: SetExtra}
		default:
			p, n := ps[pr.p], cs[pr.c]
			ch = SetChange{Number: ci[pr.c] + 1, Prev: &p, Cur: &n, Change: ClassifySet(p, n)}
			if (p.WeightG > 0) == (n.WeightG > 0) {
				sp, sc = sp+Score(p), sc+Score(n)
			}
			switch ch.Change {
			case SetBetter:
				better++
			case SetWorse:
				worse++
			}
		}
		c.Sets = append(c.Sets, ch)
	}
	c.StrengthPct = pct(sp, sc)
	switch {
	case better > 0 && worse > 0:
		c.Trend = TrendMixed
		switch beyond(sp, sc, SameBandPct) {
		case 1:
			c.Overall = OverallHigher
		case -1:
			c.Overall = OverallLower
		}
	case better > 0:
		c.Trend = TrendUp
	case worse > 0:
		c.Trend = TrendDown
	default:
		c.Trend = TrendSame
	}
	return c
}
