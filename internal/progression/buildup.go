package progression

// Build-up (D79): an optional routine setting that eases into training by capping every slot's sets.
// A round is as many logged workouts in the routine as it has days, counted since build-up was
// turned on (skipped days log nothing, so they don't count).
const (
	BuildupRounds = 4 // rounds 1–2 cap at 2 sets, rounds 3–4 at 3, round 5+ is uncapped
)

// BuildupStage is where a routine is in its build-up.
type BuildupStage struct {
	Round   int  `json:"round"`    // 1-based; above BuildupRounds once it is done
	Rounds  int  `json:"rounds"`   // BuildupRounds
	MaxSets int  `json:"max_sets"` // the cap on every slot's sets this round; 0 = none
	Done    bool `json:"done"`     // past the last capped round: full sets
}

// Buildup returns the stage after done logged workouts in a routine of days days.
func Buildup(done, days int) BuildupStage {
	days = max(days, 1)
	round := max(done, 0)/days + 1
	b := BuildupStage{Round: round, Rounds: BuildupRounds}
	switch {
	case round <= 2:
		b.MaxSets = 2
	case round <= BuildupRounds:
		b.MaxSets = 3
	default:
		b.Done = true
	}
	return b
}

// Cap is n sets limited to this round's cap.
func (b BuildupStage) Cap(n int) int {
	if b.MaxSets > 0 && n > b.MaxSets {
		return b.MaxSets
	}
	return n
}
