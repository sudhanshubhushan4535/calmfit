package platephoto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

var (
	// ErrNotFood: the model says the photo isn't a meal. Not counted toward the daily limit.
	ErrNotFood = errors.New("platephoto: not food")
	// ErrBadReply: the reply was missing, truncated, refused or off-schema. Not counted either.
	ErrBadReply = errors.New("platephoto: unreadable reply")
)

// Bounds for one item; anything outside is a broken reply (or a broken edit), not a meal.
const (
	MaxItems      = 20
	maxNameLen    = 80
	maxPortionLen = 60
	maxNoteLen    = 300
	maxGrams      = 3000
	maxCalories   = 5000
	maxMacroG     = 500
)

// Item is one food on the plate, with its estimated portion and macros.
type Item struct {
	Name     string  `json:"name"`
	Portion  string  `json:"portion"`
	Grams    float64 `json:"grams"`
	Calories float64 `json:"calories"`
	ProteinG float64 `json:"protein_g"`
	CarbsG   float64 `json:"carbs_g"`
	FatG     float64 `json:"fat_g"`
	FiberG   float64 `json:"fiber_g"`
}

// Totals are the sums over the items.
type Totals struct {
	Calories float64 `json:"calories"`
	ProteinG float64 `json:"protein_g"`
	CarbsG   float64 `json:"carbs_g"`
	FatG     float64 `json:"fat_g"`
	FiberG   float64 `json:"fiber_g"`
}

// Result is an analysed (or user-edited) meal.
type Result struct {
	IsFood     bool   `json:"is_food"`
	Items      []Item `json:"items"`
	Totals     Totals `json:"totals"`
	Confidence string `json:"confidence"`
	Note       string `json:"note"`
	Score      int    `json:"score"`
}

// ParseReply decodes and validates the model's JSON strictly: every field present, nothing extra,
// sane numbers. Totals are recomputed from the items (the model's own sums are not trusted) and the
// score is added. is_food false returns ErrNotFood with the note; anything malformed, ErrBadReply.
func ParseReply(text string) (Result, error) {
	text = strings.TrimSpace(text)
	// Structured output sends bare JSON; tolerate a fenced block anyway.
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```")
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "```"))
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(text)))
	dec.DisallowUnknownFields()
	var raw struct {
		IsFood     *bool   `json:"is_food"`
		Items      *[]Item `json:"items"`
		Totals     *Totals `json:"totals"`
		Confidence *string `json:"confidence"`
		Note       *string `json:"note"`
	}
	if err := dec.Decode(&raw); err != nil {
		return Result{}, fmt.Errorf("%w: not the expected JSON: %v", ErrBadReply, err)
	}
	if dec.More() {
		return Result{}, fmt.Errorf("%w: trailing data after the JSON", ErrBadReply)
	}
	if raw.IsFood == nil || raw.Items == nil || raw.Totals == nil || raw.Confidence == nil || raw.Note == nil {
		return Result{}, fmt.Errorf("%w: a required field is missing", ErrBadReply)
	}
	note := strings.TrimSpace(*raw.Note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		note = string([]rune(note)[:maxNoteLen])
	}
	if !*raw.IsFood {
		return Result{IsFood: false, Items: []Item{}, Note: note}, ErrNotFood
	}
	switch *raw.Confidence {
	case "low", "medium", "high":
	default:
		return Result{}, fmt.Errorf("%w: confidence %q", ErrBadReply, *raw.Confidence)
	}
	// Text from the model is tidied, not rejected: an empty name becomes "Food item" and long
	// names or portions are cut to fit. Numbers stay strict (CleanItems).
	for i := range *raw.Items {
		it := &(*raw.Items)[i]
		it.Name = clip(strings.TrimSpace(it.Name), maxNameLen)
		it.Portion = clip(strings.TrimSpace(it.Portion), maxPortionLen)
		if it.Name == "" {
			it.Name = "Food item"
		}
	}
	items, err := CleanItems(*raw.Items)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrBadReply, err)
	}
	if len(items) == 0 {
		return Result{}, fmt.Errorf("%w: food with no items", ErrBadReply)
	}
	return Finish(Result{IsFood: true, Items: items, Confidence: *raw.Confidence, Note: note}), nil
}

// CleanItems validates items (from the model or from the user's edit) and rounds their numbers to
// one decimal. An item with 0 g is the user removing it and is dropped.
func CleanItems(in []Item) ([]Item, error) {
	if len(in) > MaxItems {
		return nil, fmt.Errorf("at most %d items", MaxItems)
	}
	out := make([]Item, 0, len(in))
	for i, it := range in {
		it.Name = strings.TrimSpace(it.Name)
		it.Portion = strings.TrimSpace(it.Portion)
		switch {
		case it.Name == "" || utf8.RuneCountInString(it.Name) > maxNameLen:
			return nil, fmt.Errorf("item %d: name must be 1–%d characters", i+1, maxNameLen)
		case utf8.RuneCountInString(it.Portion) > maxPortionLen:
			return nil, fmt.Errorf("item %d: portion is longer than %d characters", i+1, maxPortionLen)
		case !within(it.Grams, maxGrams) || !within(it.Calories, maxCalories) || !within(it.ProteinG, maxMacroG) ||
			!within(it.CarbsG, maxMacroG) || !within(it.FatG, maxMacroG) || !within(it.FiberG, maxMacroG):
			return nil, fmt.Errorf("item %d: a number is negative or out of range", i+1)
		}
		if it.Grams == 0 {
			continue
		}
		it.Grams, it.Calories = round1(it.Grams), round1(it.Calories)
		it.ProteinG, it.CarbsG, it.FatG, it.FiberG = round1(it.ProteinG), round1(it.CarbsG), round1(it.FatG), round1(it.FiberG)
		out = append(out, it)
	}
	return out, nil
}

// Finish fills in the totals from the items and the score from the totals.
func Finish(r Result) Result {
	var t Totals
	for _, it := range r.Items {
		t.Calories += it.Calories
		t.ProteinG += it.ProteinG
		t.CarbsG += it.CarbsG
		t.FatG += it.FatG
		t.FiberG += it.FiberG
	}
	r.Totals = Totals{round1(t.Calories), round1(t.ProteinG), round1(t.CarbsG), round1(t.FatG), round1(t.FiberG)}
	r.Score = Score(r.Totals.ProteinG, r.Totals.FiberG)
	return r
}

func within(v, max float64) bool { return v >= 0 && v <= max } // false for NaN

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// clip cuts s to at most n characters, ending with "…" when it was longer.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}
