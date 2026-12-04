package records

import "math"

// Exercise progress (D61). Everything is derived from logged sets of one exercise id, so a swap or
// an edit (D60) moves progress to the exercise actually performed, and different exercises are
// never mixed. The strength estimate is the same Epley score as D58: e1RM = weight × (1 + reps/30).
// It is an estimate for comparing sets across rep ranges, never a tested maximum.

// Point is one session of an exercise, summarised.
type Point struct {
	Date string `json:"date"`
	// Weighted is true when any set had weight. Bodyweight sessions (all 0 kg) have no e1RM or
	// volume and are only compared with other bodyweight sessions.
	Weighted bool `json:"weighted"`
	BestSet  Set  `json:"best_set"` // highest score (e1RM, or reps for bodyweight); the first on a tie
	// E1RMKg is the best set's estimated one-rep max in kg (1 decimal); 0 for bodyweight sessions.
	E1RMKg    float64 `json:"e1rm_kg"`
	TopSet    Set     `json:"top_set"` // heaviest weight, most reps at it
	MostReps  int     `json:"most_reps"`
	TotalReps int     `json:"total_reps"`
	VolumeG   int64   `json:"volume_g"` // Σ weight × reps (grams·reps); bodyweight sets add nothing
	Sets      int     `json:"sets"`
}

// E1RMKg is Epley's estimate for a weighted set in kg, 1 decimal; 0 for a bodyweight set.
func E1RMKg(s Set) float64 {
	if s.WeightG <= 0 {
		return 0
	}
	return math.Round(Score(s)*10) / 10
}

// Summarize turns one session into a Point. A session without sets returns ok=false.
func Summarize(s Session) (Point, bool) {
	if len(s.Sets) == 0 {
		return Point{}, false
	}
	p := Point{Date: s.Date, Sets: len(s.Sets)}
	for _, set := range s.Sets {
		if set.WeightG > 0 {
			p.Weighted = true
		}
		p.TotalReps += set.Reps
		p.VolumeG += int64(set.WeightG) * int64(set.Reps)
		p.MostReps = max(p.MostReps, set.Reps)
		if set.WeightG > p.TopSet.WeightG || (set.WeightG == p.TopSet.WeightG && set.Reps > p.TopSet.Reps) {
			p.TopSet = set
		}
	}
	sets := s.Sets
	if p.Weighted { // a stray 0 kg set in a weighted session must not win on reps
		sets = nil
		for _, set := range s.Sets {
			if set.WeightG > 0 {
				sets = append(sets, set)
			}
		}
	}
	p.BestSet, _ = BestSet(sets)
	p.E1RMKg = E1RMKg(p.BestSet)
	return p, true
}

// Points summarises sessions in the order given, skipping empty ones.
func Points(sessions []Session) []Point {
	out := []Point{}
	for _, s := range sessions {
		if p, ok := Summarize(s); ok {
			out = append(out, p)
		}
	}
	return out
}

// score is the like-for-like strength of a point: e1RM when weighted, else reps of the best set.
func (p Point) score() float64 {
	if p.Weighted {
		return Score(p.BestSet)
	}
	return float64(p.BestSet.Reps)
}

// Dated is a record and when it was set.
type Dated struct {
	Set
	E1RMKg float64 `json:"e1rm_kg"` // 0 for bodyweight
	Date   string  `json:"date"`
}

// PRs are an exercise's personal records. Pointers are nil when no session qualifies.
type PRs struct {
	Heaviest *Dated `json:"heaviest"`  // heaviest weight (most reps at it); weighted sessions only
	BestSet  *Dated `json:"best_set"`  // highest e1RM (weighted) or most reps (bodyweight only)
	MostReps *Dated `json:"most_reps"` // most reps in one set, at any weight
}

// Bests returns the records over points (oldest first; the earliest wins a tie). The best set uses
// e1RM when the exercise has any weighted session, so bodyweight and weighted sets never compete.
func Bests(points []Point) PRs {
	var r PRs
	weighted := false
	for _, p := range points {
		weighted = weighted || p.Weighted
	}
	for _, p := range points {
		if p.Weighted && (r.Heaviest == nil || p.TopSet.WeightG > r.Heaviest.WeightG ||
			(p.TopSet.WeightG == r.Heaviest.WeightG && p.TopSet.Reps > r.Heaviest.Reps)) {
			r.Heaviest = &Dated{Set: p.TopSet, E1RMKg: E1RMKg(p.TopSet), Date: p.Date}
		}
		if p.Weighted == weighted && (r.BestSet == nil || p.score() > scoreOf(r.BestSet, weighted)) {
			r.BestSet = &Dated{Set: p.BestSet, E1RMKg: p.E1RMKg, Date: p.Date}
		}
		if r.MostReps == nil || p.MostReps > r.MostReps.Reps {
			r.MostReps = &Dated{Set: Set{WeightG: weightAtMostReps(p), Reps: p.MostReps}, Date: p.Date}
		}
	}
	return r
}

func scoreOf(d *Dated, weighted bool) float64 {
	if weighted {
		return Score(d.Set)
	}
	return float64(d.Reps)
}

// weightAtMostReps is the heaviest weight lifted for the session's most reps.
func weightAtMostReps(p Point) int {
	if p.BestSet.Reps == p.MostReps {
		return p.BestSet.WeightG
	}
	if p.TopSet.Reps == p.MostReps {
		return p.TopSet.WeightG
	}
	return 0 // shown as reps only
}

// SessionChange compares the latest session with the previous one.
type SessionChange struct {
	Previous Point `json:"previous"`
	Latest   Point `json:"latest"`
	// Comparable is false when one session is weighted and the other bodyweight: different work.
	Comparable bool    `json:"comparable"`
	Basis      string  `json:"basis"`       // "e1rm" or "reps"
	ChangePct  float64 `json:"change_pct"`  // best-set strength change, percent, 1 decimal
	Trend      string  `json:"trend"`       // up / same / down (±SameBandPct is same)
	VolumePct  float64 `json:"volume_pct"`  // weighted sessions only
	SetsChange int     `json:"sets_change"` // latest − previous
}

// Latest compares the last two points (oldest first input); nil with fewer than two.
func Latest(points []Point) *SessionChange {
	if len(points) < 2 {
		return nil
	}
	prev, cur := points[len(points)-2], points[len(points)-1]
	c := &SessionChange{Previous: prev, Latest: cur, SetsChange: cur.Sets - prev.Sets, Basis: "reps"}
	if prev.Weighted != cur.Weighted {
		return c
	}
	c.Comparable = true
	if cur.Weighted {
		c.Basis = "e1rm"
		c.VolumePct = pct(float64(prev.VolumeG), float64(cur.VolumeG))
	}
	c.ChangePct = pct(prev.score(), cur.score())
	c.Trend = TrendOf(c.ChangePct)
	return c
}

// Span compares the first and the last comparable point of a window (oldest first): the
// "is this exercise getting stronger" verdict. nil with fewer than two points of the latest kind.
func Span(points []Point) *SessionChange {
	if len(points) < 2 {
		return nil
	}
	last := points[len(points)-1]
	for _, p := range points[:len(points)-1] {
		if p.Weighted == last.Weighted {
			return Latest([]Point{p, last})
		}
	}
	return nil
}
