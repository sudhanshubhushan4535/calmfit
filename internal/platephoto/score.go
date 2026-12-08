// Package platephoto turns a photo of a plate into foods and macros with a hosted Claude model
// (D68): analysis, strict reply validation, the plate score, the daily limits and the routes.
package platephoto

import "math"

// Per-meal targets the score is measured against: about a third of a day's protein for an active
// adult, and a third of a day's fiber (~30 g/day). Reaching a target earns all its points.
const (
	ProteinTargetG = 30.0
	FiberTargetG   = 10.0
	proteinWeight  = 65.0 // protein matters most, as in the plate check
	fiberWeight    = 35.0
)

// Score rates a meal 0–100: 65 points for protein and 35 for fiber, each in proportion to its
// target and capped there. Missing fiber only lowers the score. Negative or non-finite input counts
// as zero.
func Score(proteinG, fiberG float64) int {
	part := func(g, target, weight float64) float64 {
		if !(g > 0) || math.IsInf(g, 0) { // also false for NaN
			return 0
		}
		return math.Min(g/target, 1) * weight
	}
	return int(math.Round(part(proteinG, ProteinTargetG, proteinWeight) + part(fiberG, FiberTargetG, fiberWeight)))
}
