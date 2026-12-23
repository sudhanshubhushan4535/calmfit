package seed

import (
	"encoding/json"
	"os"
	"testing"
)

// D78: newly added exercises rest 3:00 on the big compound lifts and 1:30 on everything else.
func TestCatalogRestDefaults(t *testing.T) {
	b, err := os.ReadFile("../../seed/exercises.json")
	if err != nil {
		t.Fatal(err)
	}
	var exs []Exercise
	if err := json.Unmarshal(b, &exs); err != nil {
		t.Fatal(err)
	}
	rest := map[string]int{}
	for _, e := range exs {
		rest[e.ID] = e.DefaultRestS
	}
	for _, id := range []string{"Barbell_Squat", "Hack_Squat", "Barbell_Deadlift", "Romanian_Deadlift", "Barbell_Hip_Thrust",
		"Leg_Press", "Barbell_Bench_Press", "Incline_Dumbbell_Press", "Dumbbell_Shoulder_Press", "Bent_Over_Barbell_Row",
		"Pull-Up", "Chin-Up", "Chest_Dip", "Triceps_Dip"} {
		if rest[id] != 180 {
			t.Errorf("%s rests %d s, want 180 (big compound)", id, rest[id])
		}
	}
	for _, id := range []string{"Seated_Cable_Rows", "Seated_Machine_Row", "T-Bar_Row", "Close-Grip_Front_Lat_Pulldown",
		"Wide-Grip_Lat_Pulldown", "Leg_Extensions", "Hammer_Curls", "Cable_Crunch", "Seated_Calf_Raise", "Plank", "Farmers_Carry",
		"Leg_Press_Calf_Raise", "Goblet_Squat"} {
		if rest[id] != 90 {
			t.Errorf("%s rests %d s, want 90", id, rest[id])
		}
	}
	long := 0
	for _, r := range rest {
		switch r {
		case 180:
			long++
		case 90:
		default:
			t.Errorf("a rest of %d s: only 90 or 180 are defaults", r)
		}
	}
	if long != 32 {
		t.Errorf("%d exercises rest 3:00, want 32", long)
	}
}
