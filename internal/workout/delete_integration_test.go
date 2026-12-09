package workout_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sudhanshubhushan4535/calmfit/internal/events"
)

// Deleting a completed workout (D70) removes it, its exercises and sets, writes one workout.deleted
// event in the same transaction, and leaves other workouts and other users alone. An in-progress
// workout answers 409; someone else's, a missing or a malformed id answers 404.
func TestDeleteWorkout(t *testing.T) {
	e := setup(t)
	c := e.user(t, "del")
	other := e.user(t, "del-other")
	sub := e.prefix + "del"

	finish := func(c *http.Client) string {
		_, w := e.start(t, c)
		e.finish(t, c, w)
		return w.ID
	}
	keep := finish(c)
	gone := finish(c)
	goneSets := e.count(t, `SELECT count(*) FROM workout_sets WHERE workout_id = $1::uuid`, gone)
	theirs := finish(other)

	// In progress: 409, nothing deleted.
	_, open := e.start(t, c)
	if status, b := e.do(t, c, http.MethodDelete, "/workouts/"+open.ID, ""); status != http.StatusConflict || errCode(t, b) != "workout_in_progress" {
		t.Fatalf("delete in-progress: %d %s", status, b)
	}
	for _, id := range []string{theirs, "00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if status, _ := e.do(t, c, http.MethodDelete, "/workouts/"+id, ""); status != http.StatusNotFound {
			t.Fatalf("delete %s: %d, want 404", id, status)
		}
	}

	if status, b := e.do(t, c, http.MethodDelete, "/workouts/"+gone, ""); status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", status, b)
	}
	if status, _ := e.do(t, c, http.MethodDelete, "/workouts/"+gone, ""); status != http.StatusNotFound {
		t.Fatalf("second delete: %d, want 404", status)
	}
	for _, q := range []string{
		`SELECT count(*) FROM workouts WHERE id = $1::uuid`,
		`SELECT count(*) FROM workout_exercises WHERE workout_id = $1::uuid`,
		`SELECT count(*) FROM workout_sets WHERE workout_id = $1::uuid`,
	} {
		if n := e.count(t, q, gone); n != 0 {
			t.Fatalf("%s: %d rows left", q, n)
		}
	}
	for _, id := range []string{keep, theirs} {
		if n := e.count(t, `SELECT count(*) FROM workout_sets WHERE workout_id = $1::uuid`, id); n == 0 {
			t.Fatalf("workout %s lost its sets", id)
		}
	}

	// History no longer lists it.
	status, b := e.do(t, c, http.MethodGet, "/workouts/recent?limit=20", "")
	var recent struct {
		Workouts []struct{ ID string } `json:"workouts"`
	}
	if status != http.StatusOK || json.Unmarshal(b, &recent) != nil || len(recent.Workouts) != 1 || recent.Workouts[0].ID != keep {
		t.Fatalf("recent after delete: %d %s", status, b)
	}

	// One workout.deleted event with the deleted sets.
	var payload []byte
	if err := e.db.QueryRow(context.Background(), `
		SELECT o.payload FROM outbox o JOIN users u ON u.id = o.user_id
		WHERE u.google_sub = $1 AND o.type = $2`, sub, events.TypeWorkoutDeleted).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var ev events.WorkoutDeleted
	if err := json.Unmarshal(payload, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.WorkoutID != gone || ev.CompletedAt.IsZero() || len(ev.Sets) != goneSets || goneSets == 0 {
		t.Fatalf("event: %+v", ev)
	}
}
