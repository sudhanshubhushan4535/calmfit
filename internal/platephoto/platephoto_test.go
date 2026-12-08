package platephoto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

func TestScore(t *testing.T) {
	cases := []struct {
		protein, fiber float64
		want           int
	}{
		{0, 0, 0},
		{30, 10, 100}, // both targets met
		{60, 25, 100}, // capped at the targets
		{30, 0, 65},   // no fiber only lowers the score
		{0, 10, 35},   // fiber alone
		{15, 5, 50},   // half of each: 32.5 + 17.5
		{20, 4, 57},   // 43.33 + 14 = 57.3
		{-5, math.NaN(), 0},
		{math.Inf(1), 10, 35},
	}
	for _, c := range cases {
		if got := Score(c.protein, c.fiber); got != c.want {
			t.Errorf("Score(%v, %v) = %d, want %d", c.protein, c.fiber, got, c.want)
		}
	}
}

const goodReply = `{"is_food": true, "items": [
  {"name": "Roti", "portion": "2 roti", "grams": 80, "calories": 240, "protein_g": 8, "carbs_g": 44, "fat_g": 4, "fiber_g": 6},
  {"name": " Dal ", "portion": "1 katori", "grams": 150, "calories": 180.04, "protein_g": 9.04, "carbs_g": 25, "fat_g": 5, "fiber_g": 4}
 ], "totals": {"calories": 999, "protein_g": 1, "carbs_g": 1, "fat_g": 1, "fiber_g": 1},
 "confidence": "medium", "note": "Add curd or paneer for more protein."}`

func TestParseReply(t *testing.T) {
	r, err := ParseReply(goodReply)
	if err != nil {
		t.Fatal(err)
	}
	// Totals come from the items, not the model's sums; numbers are rounded to 0.1.
	want := Totals{Calories: 420, ProteinG: 17, CarbsG: 69, FatG: 9, FiberG: 10}
	if r.Totals != want || !r.IsFood || r.Confidence != "medium" || len(r.Items) != 2 || r.Items[1].Name != "Dal" {
		t.Fatalf("parsed: %+v", r)
	}
	if r.Score != Score(17, 10) || r.Score != 72 {
		t.Fatalf("score = %d", r.Score)
	}
	if fenced, err := ParseReply("```json\n" + goodReply + "\n```"); err != nil || fenced.Totals != want {
		t.Fatalf("fenced reply: %+v, %v", fenced, err)
	}

	nf, err := ParseReply(`{"is_food": false, "items": [], "totals": {"calories": 0, "protein_g": 0, "carbs_g": 0, "fat_g": 0, "fiber_g": 0}, "confidence": "low", "note": "A photo of a laptop."}`)
	if !errors.Is(err, ErrNotFood) || nf.Note != "A photo of a laptop." {
		t.Fatalf("not food: %+v, %v", nf, err)
	}

	// Names from the model are tidied, never a reason to fail.
	long := strings.Repeat("Whey protein powder scoop mixed ", 5)
	tidy, err := ParseReply(strings.Replace(strings.Replace(goodReply, `"Roti"`, `"  "`, 1), `" Dal "`, `"`+long+`"`, 1))
	if err != nil || tidy.Items[0].Name != "Food item" || len([]rune(tidy.Items[1].Name)) != maxNameLen || !strings.HasSuffix(tidy.Items[1].Name, "…") {
		t.Fatalf("tidy names: %+v, %v", tidy.Items, err)
	}

	bad := map[string]string{
		"not JSON":          `Here are the macros: lots of protein`,
		"missing field":     `{"is_food": true, "items": [], "totals": {"calories": 0, "protein_g": 0, "carbs_g": 0, "fat_g": 0, "fiber_g": 0}, "confidence": "low"}`,
		"unknown field":     strings.Replace(goodReply, `"note"`, `"extra": 1, "note"`, 1),
		"trailing data":     goodReply + ` {"is_food": true}`,
		"bad confidence":    strings.Replace(goodReply, `"medium"`, `"very"`, 1),
		"negative number":   strings.Replace(goodReply, `"protein_g": 8,`, `"protein_g": -8,`, 1),
		"absurd number":     strings.Replace(goodReply, `"grams": 80`, `"grams": 80000`, 1),
		"food with no item": `{"is_food": true, "items": [], "totals": {"calories": 0, "protein_g": 0, "carbs_g": 0, "fat_g": 0, "fiber_g": 0}, "confidence": "low", "note": ""}`,
		"number as string":  strings.Replace(goodReply, `"grams": 80`, `"grams": "80"`, 1),
	}
	for name, text := range bad {
		if _, err := ParseReply(text); !errors.Is(err, ErrBadReply) {
			t.Errorf("%s: err = %v, want ErrBadReply", name, err)
		}
	}
}

func TestCleanItemsDropsZeroGramsAndCapsCount(t *testing.T) {
	items, err := CleanItems([]Item{{Name: "Rice", Grams: 0}, {Name: "Curd", Grams: 100, ProteinG: 3.456}})
	if err != nil || len(items) != 1 || items[0].ProteinG != 3.5 {
		t.Fatalf("clean: %+v, %v", items, err)
	}
	many := make([]Item, MaxItems+1)
	for i := range many {
		many[i] = Item{Name: "x", Grams: 1}
	}
	if _, err := CleanItems(many); err == nil {
		t.Fatal("too many items accepted")
	}
}

// fakeAPI is a stand-in for the Messages API: it answers each call with the next scripted reply.
type fakeAPI struct {
	calls   atomic.Int32
	replies []func(w http.ResponseWriter)
	lastReq map[string]any
	lastKey string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := int(f.calls.Add(1)) - 1
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &f.lastReq)
	f.lastKey = r.Header.Get("Authorization")
	f.replies[min(n, len(f.replies)-1)](w)
}

func message(text, stop string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
			"content":     []any{map[string]any{"type": "text", "text": text}},
			"stop_reason": stop, "usage": map[string]any{"input_tokens": 1500, "output_tokens": 320},
		})
	}
}

func status(code int) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"type":"error","error":{"type":"api_error","message":"status %d"}}`, code)
	}
}

func analyzer(t *testing.T, f *fakeAPI) *ClaudeAnalyzer {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := NewClaudeAnalyzer("test-key", "claude-haiku-5-5", option.WithBaseURL(srv.URL))
	a.attempt, a.backoff = 5*time.Second, time.Millisecond
	return a
}

func TestClaudeAnalyzer(t *testing.T) {
	f := &fakeAPI{replies: []func(http.ResponseWriter){message(goodReply, "end_turn")}}
	r, u, err := analyzer(t, f).Analyze(context.Background(), []byte("jpegbytes"), "image/jpeg")
	if err != nil || r.Totals.ProteinG != 17 || u.InputTokens != 1500 || u.OutputTokens != 320 || u.Model != "claude-haiku-5-5" {
		t.Fatalf("analyze: %+v %+v %v", r, u, err)
	}
	// The request: configured model, 800 max tokens, one image (base64) and the key in a header only.
	req := f.lastReq
	content := req["messages"].([]any)[0].(map[string]any)["content"].([]any)
	img := content[0].(map[string]any)
	src := img["source"].(map[string]any)
	if req["model"] != "claude-haiku-5-5" || req["max_tokens"] != float64(800) || img["type"] != "image" ||
		src["media_type"] != "image/jpeg" || src["data"] != "anBlZ2J5dGVz" || f.lastKey != "Bearer test-key" {
		t.Fatalf("request: %v (key %q)", req, f.lastKey)
	}
	if strings.Contains(fmt.Sprint(req), "test-key") {
		t.Fatal("the API key is in the request body")
	}
}

func TestClaudeAnalyzerRetries(t *testing.T) {
	cases := []struct {
		name    string
		replies []func(http.ResponseWriter)
		calls   int32
		wantErr error
	}{
		{"529 then success: one retry", []func(http.ResponseWriter){status(529), message(goodReply, "end_turn")}, 2, nil},
		{"500 twice: gives up after one retry", []func(http.ResponseWriter){status(500), status(500), status(500)}, 2, ErrProvider},
		{"429 is not retried", []func(http.ResponseWriter){status(429), message(goodReply, "end_turn")}, 1, ErrProvider},
		{"400 is not retried", []func(http.ResponseWriter){status(400)}, 1, ErrProvider},
		{"truncated reply", []func(http.ResponseWriter){message(`{"is_food": tr`, "max_tokens")}, 1, ErrBadReply},
		{"refusal", []func(http.ResponseWriter){message("", "refusal")}, 1, ErrBadReply},
		{"not food", []func(http.ResponseWriter){message(`{"is_food": false, "items": [], "totals": {"calories": 0, "protein_g": 0, "carbs_g": 0, "fat_g": 0, "fiber_g": 0}, "confidence": "low", "note": "A cat."}`, "end_turn")}, 1, ErrNotFood},
	}
	for _, c := range cases {
		f := &fakeAPI{replies: c.replies}
		_, _, err := analyzer(t, f).Analyze(context.Background(), []byte("x"), "image/png")
		if f.calls.Load() != c.calls || (c.wantErr == nil) != (err == nil) || (c.wantErr != nil && !errors.Is(err, c.wantErr)) {
			t.Errorf("%s: %d calls, err %v", c.name, f.calls.Load(), err)
		}
	}
}
