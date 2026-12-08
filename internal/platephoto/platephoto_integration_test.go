package platephoto_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/platephoto"
	"github.com/sudhanshubhushan4535/calmfit/internal/server"
	"github.com/sudhanshubhushan4535/calmfit/internal/testutil"
)

// fakeAnalyzer stands in for Claude: the photo's bytes pick the outcome. No network calls.
type fakeAnalyzer struct {
	calls atomic.Int32
	delay time.Duration
}

func (f *fakeAnalyzer) Analyze(_ context.Context, img []byte, _ string) (platephoto.Result, platephoto.Usage, error) {
	f.calls.Add(1)
	time.Sleep(f.delay)
	u := platephoto.Usage{Model: "claude-haiku-5-5", InputTokens: 1500, OutputTokens: 300}
	switch {
	case bytes.Contains(img, []byte("notfood")):
		return platephoto.Result{Note: "A laptop."}, u, platephoto.ErrNotFood
	case bytes.Contains(img, []byte("broken")):
		return platephoto.Result{}, u, platephoto.ErrBadReply
	case bytes.Contains(img, []byte("down")):
		return platephoto.Result{}, platephoto.Usage{Model: "claude-haiku-5-5"}, platephoto.ErrProvider
	}
	return platephoto.Finish(platephoto.Result{IsFood: true, Confidence: "medium", Items: []platephoto.Item{
		{Name: "Roti", Portion: "2 roti", Grams: 80, Calories: 240, ProteinG: 8, CarbsG: 44, FatG: 4, FiberG: 6},
		{Name: "Dal", Portion: "1 katori", Grams: 150, Calories: 180, ProteinG: 9, CarbsG: 25, FatG: 5, FiberG: 4},
	}}), u, nil
}

// jpeg is a body whose first bytes sniff as image/jpeg; tag picks the fake's outcome.
func jpeg(tag string) []byte { return append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), tag...) }

type env struct {
	db     *pgxpool.Pool
	url    string
	fv     *testutil.FakeVerifier
	prefix string
	fake   *fakeAnalyzer
}

func setup(t *testing.T, a platephoto.Analyzer, l platephoto.Limits) *env {
	t.Helper()
	db := testutil.DB(t)
	cfg := testutil.Config(t)
	prefix := testutil.SubPrefix(t, db)
	fv := testutil.NewFakeVerifier()
	srv := httptest.NewServer(server.New(db, fv, "test-client-id", cfg, server.WithPlatePhoto(a, "claude-haiku-5-5", l)))
	t.Cleanup(srv.Close)
	f, _ := a.(*fakeAnalyzer)
	return &env{db: db, url: srv.URL, fv: fv, prefix: prefix, fake: f}
}

func send(t *testing.T, c *http.Client, method, url, ctype string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, bytes.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return resp.StatusCode, m
}

func left(m map[string]any) float64 { return m["quota"].(map[string]any)["left"].(float64) }

func TestPlatePhotoFlow(t *testing.T) {
	e := setup(t, &fakeAnalyzer{}, platephoto.Limits{UserDaily: 3, GlobalDaily: 300})
	c := testutil.Login(t, e.url, e.fv, e.prefix+"a")
	post := func(tag string) (int, map[string]any) {
		return send(t, c, "POST", e.url+"/plate/photo", "image/jpeg", jpeg(tag))
	}

	if s, m := send(t, c, "GET", e.url+"/plate/photo/quota", "", nil); s != 200 || m["enabled"] != true || m["left"] != 3.0 {
		t.Fatalf("quota: %d %v", s, m)
	}
	// Failed and not-food results don't count.
	if s, m := post("notfood"); s != 422 || m["error"] != "not_food" || m["note"] != "A laptop." || left(m) != 3 {
		t.Fatalf("not food: %d %v", s, m)
	}
	if s, m := post("broken"); s != 502 || m["error"] != "photo_unreadable" || left(m) != 3 {
		t.Fatalf("bad reply: %d %v", s, m)
	}
	if s, m := post("down"); s != 502 || m["error"] != "photo_analysis_failed" || left(m) != 3 {
		t.Fatalf("provider down: %d %v", s, m)
	}
	s, m := post("meal")
	if s != 200 || left(m) != 2 {
		t.Fatalf("analyse: %d %v", s, m)
	}
	res := m["result"].(map[string]any)
	if tot := res["totals"].(map[string]any); tot["protein_g"] != 17.0 || tot["fiber_g"] != 10.0 || res["score"] != 72.0 {
		t.Fatalf("result: %v", res)
	}
	id := m["id"].(string)

	// Every request is logged with its status and tokens; no image is stored anywhere.
	var statuses []string
	var tokens int
	rows, _ := e.db.Query(context.Background(), `
		SELECT p.status, coalesce(p.input_tokens, 0) FROM plate_photos p JOIN users u ON u.id = p.user_id
		WHERE u.google_sub = $1 ORDER BY p.created_at`, e.prefix+"a")
	for rows.Next() {
		var st string
		var in int
		_ = rows.Scan(&st, &in)
		statuses, tokens = append(statuses, st), tokens+in
	}
	if strings.Join(statuses, ",") != "not_food,failed,failed,ok" || tokens != 4500 {
		t.Fatalf("logged: %v, %d input tokens", statuses, tokens)
	}

	// Save the edited meal: dal doubled, roti removed (0 g). Totals and score come from the server.
	edit, _ := json.Marshal(map[string]any{"items": []map[string]any{
		{"name": "Roti", "portion": "2 roti", "grams": 0, "calories": 240, "protein_g": 8, "carbs_g": 44, "fat_g": 4, "fiber_g": 6},
		{"name": "Dal (2 katori)", "portion": "2 katori", "grams": 300, "calories": 360, "protein_g": 18, "carbs_g": 50, "fat_g": 10, "fiber_g": 8},
	}})
	s, m = send(t, c, "PUT", e.url+"/plate/photo/"+id, "application/json", edit)
	if s != 200 || len(m["items"].([]any)) != 1 || m["totals"].(map[string]any)["protein_g"] != 18.0 || m["score"] != float64(platephoto.Score(18, 8)) {
		t.Fatalf("save: %d %v", s, m)
	}
	var meal []byte
	var score int
	if err := e.db.QueryRow(context.Background(), `SELECT meal, score FROM plate_photos WHERE id = $1::uuid`, id).Scan(&meal, &score); err != nil ||
		!strings.Contains(string(meal), `"Dal (2 katori)"`) || score != platephoto.Score(18, 8) {
		t.Fatalf("stored meal: %s %d %v", meal, score, err)
	}
	// Someone else can't save onto it; a bad edit is refused.
	other := testutil.Login(t, e.url, e.fv, e.prefix+"b")
	if s, _ := send(t, other, "PUT", e.url+"/plate/photo/"+id, "application/json", edit); s != 404 {
		t.Fatalf("other user's save: %d", s)
	}
	if s, _ := send(t, c, "PUT", e.url+"/plate/photo/"+id, "application/json", []byte(`{"items":[{"name":"x","grams":-1}]}`)); s != 400 {
		t.Fatalf("negative grams: %d", s)
	}

	// Two more successes use up the day; the next is refused without calling the model.
	post("meal")
	if s, m := post("meal"); s != 200 || left(m) != 0 {
		t.Fatalf("third: %d %v", s, m)
	}
	before := e.fake.calls.Load()
	if s, m := post("meal"); s != 429 || m["error"] != "photo_daily_limit" || e.fake.calls.Load() != before {
		t.Fatalf("fourth: %d %v", s, m)
	}
}

func TestPlatePhotoRejectsBadUploads(t *testing.T) {
	e := setup(t, &fakeAnalyzer{}, platephoto.DefaultLimits)
	c := testutil.Login(t, e.url, e.fv, e.prefix+"u")
	cases := []struct {
		ctype string
		body  []byte
		want  int
	}{
		{"image/gif", []byte("GIF89a...."), 415},
		{"image/jpeg", []byte("<html>not an image</html>"), 415}, // the bytes must match the header
		{"image/png", jpeg("meal"), 415},
		{"text/plain", []byte("hi"), 415},
		{"image/jpeg", append(jpeg("meal"), make([]byte, platephoto.MaxImageBytes)...), 413},
	}
	for _, k := range cases {
		if s, m := send(t, c, "POST", e.url+"/plate/photo", k.ctype, k.body); s != k.want {
			t.Errorf("%s (%d bytes): %d %v", k.ctype, len(k.body), s, m)
		}
	}
	if e.fake.calls.Load() != 0 {
		t.Fatal("a rejected upload reached the model")
	}
	// Signed out: 401.
	if s, _ := send(t, http.DefaultClient, "POST", e.url+"/plate/photo", "image/jpeg", jpeg("meal")); s != 401 {
		t.Fatalf("signed out: %d", s)
	}
}

func TestPlatePhotoWithoutKey(t *testing.T) {
	e := setup(t, nil, platephoto.DefaultLimits)
	c := testutil.Login(t, e.url, e.fv, e.prefix+"k")
	if s, m := send(t, c, "POST", e.url+"/plate/photo", "image/jpeg", jpeg("meal")); s != 503 || m["error"] != "photo_unavailable" {
		t.Fatalf("no key: %d %v", s, m)
	}
	if s, m := send(t, c, "GET", e.url+"/plate/photo/quota", "", nil); s != 200 || m["enabled"] != false {
		t.Fatalf("quota without key: %d %v", s, m)
	}
	// The rest of the app is unaffected.
	if s, _ := send(t, c, "GET", e.url+"/plate", "", nil); s != 200 {
		t.Fatalf("plate check: %d", s)
	}
}

// Ten simultaneous photos from one user: exactly three are analysed, the rest refused.
func TestPlatePhotoConcurrentRequests(t *testing.T) {
	e := setup(t, &fakeAnalyzer{delay: 50 * time.Millisecond}, platephoto.Limits{UserDaily: 3, GlobalDaily: 300})
	c := testutil.Login(t, e.url, e.fv, e.prefix+"race")
	var ok, limited atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch s, _ := send(t, c, "POST", e.url+"/plate/photo", "image/jpeg", jpeg("meal")); s {
			case 200:
				ok.Add(1)
			case 429:
				limited.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 3 || limited.Load() != 7 || e.fake.calls.Load() != 3 {
		t.Fatalf("%d ok, %d limited, %d model calls", ok.Load(), limited.Load(), e.fake.calls.Load())
	}
}

// Reserve directly, on a day no other test uses, for the global limit, the cooldown and staleness.
func TestReserveLimits(t *testing.T) {
	db := testutil.DB(t)
	prefix := testutil.SubPrefix(t, db)
	ctx := context.Background()
	user := func(name string) string {
		var id string
		if err := db.QueryRow(ctx, `INSERT INTO users (google_sub, email) VALUES ($1, $1 || '@example.com') RETURNING id::text`,
			prefix+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	day := time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, rand.IntN(30000))
	t.Cleanup(func() { _, _ = db.Exec(ctx, `DELETE FROM plate_photos WHERE local_date = $1`, day) })
	a, b, c := user("a"), user("b"), user("c")

	// Global: 3 per day across everyone, concurrently.
	g := platephoto.Limits{UserDaily: 3, GlobalDaily: 3}
	var wg sync.WaitGroup
	var got, global atomic.Int32
	for _, u := range []string{a, a, b, b, c, c} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := platephoto.Reserve(ctx, db, u, day, "m", g)
			switch {
			case err == nil:
				got.Add(1)
			case errors.Is(err, platephoto.ErrGlobalLimit):
				global.Add(1)
			default:
				t.Errorf("reserve: %v", err)
			}
		}()
	}
	wg.Wait()
	if got.Load() != 3 || global.Load() != 3 {
		t.Fatalf("global: %d reserved, %d refused", got.Load(), global.Load())
	}

	// A failed request frees its place; a pending one older than the stale window does too.
	// (Which users got the 3 places is random, so use whichever rows exist.)
	var some string
	if err := db.QueryRow(ctx, `SELECT id::text FROM plate_photos WHERE local_date = $1 LIMIT 1`, day).Scan(&some); err != nil {
		t.Fatal(err)
	}
	if err := platephoto.Record(ctx, db, some, "failed", platephoto.Usage{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := platephoto.Reserve(ctx, db, c, day, "m", g); err != nil {
		t.Fatalf("after a failure: %v", err)
	}
	if _, _, err := platephoto.Reserve(ctx, db, c, day, "m", g); !errors.Is(err, platephoto.ErrGlobalLimit) {
		t.Fatalf("full again: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE plate_photos SET created_at = now() - interval '10 minutes'
		WHERE id = (SELECT id FROM plate_photos WHERE local_date = $1 AND status = 'pending' LIMIT 1)`, day); err != nil {
		t.Fatal(err)
	}
	if _, _, err := platephoto.Reserve(ctx, db, b, day, "m", g); err != nil {
		t.Fatalf("after stale pending rows: %v", err)
	}

	// Cooldown: a second request within 15 s is refused with the wait.
	cool := platephoto.Limits{UserDaily: 10, GlobalDaily: 100, Cooldown: 15 * time.Second}
	d := user("d")
	if _, _, err := platephoto.Reserve(ctx, db, d, day, "m", cool); err != nil {
		t.Fatal(err)
	}
	var ce *platephoto.CooldownError
	if _, _, err := platephoto.Reserve(ctx, db, d, day, "m", cool); !errors.As(err, &ce) || ce.Wait <= 10*time.Second || ce.Wait > 15*time.Second {
		t.Fatalf("cooldown: %v", err)
	}
}

// A per-user override (PLATE_PHOTO_USER_LIMITS) raises one account's limit; others keep the default.
func TestPlatePhotoPerUserLimit(t *testing.T) {
	per := map[string]int{}
	e := setup(t, &fakeAnalyzer{}, platephoto.Limits{UserDaily: 1, GlobalDaily: 300, PerUser: per})
	per[strings.ToLower(e.prefix)+"vip@example.com"] = 2 // Login gives sub@example.com
	vip := testutil.Login(t, e.url, e.fv, e.prefix+"vip")
	other := testutil.Login(t, e.url, e.fv, e.prefix+"other")
	post := func(c *http.Client) int {
		s, _ := send(t, c, "POST", e.url+"/plate/photo", "image/jpeg", jpeg("meal"))
		return s
	}
	if _, m := send(t, vip, "GET", e.url+"/plate/photo/quota", "", nil); m["limit"] != 2.0 || m["left"] != 2.0 {
		t.Fatalf("vip quota: %v", m)
	}
	if a, b, c := post(vip), post(vip), post(vip); a != 200 || b != 200 || c != 429 {
		t.Fatalf("vip: %d %d %d", a, b, c)
	}
	if a, b := post(other), post(other); a != 200 || b != 429 {
		t.Fatalf("other: %d %d", a, b)
	}
}

func TestQuickAddWhey(t *testing.T) {
	e := setup(t, nil, platephoto.DefaultLimits) // works without an API key
	c := testutil.Login(t, e.url, e.fv, e.prefix+"q")
	other := testutil.Login(t, e.url, e.fv, e.prefix+"q2")
	whey := func(m map[string]any) (float64, float64) {
		f := m["foods"].([]any)[0].(map[string]any)
		return f["count"].(float64), m["totals"].(map[string]any)["protein_g"].(float64)
	}
	if s, m := send(t, c, "GET", e.url+"/plate/quick", "", nil); s != 200 {
		t.Fatalf("get: %d %v", s, m)
	} else if n, p := whey(m); n != 0 || p != 0 {
		t.Fatalf("start: %v %v", n, p)
	}
	send(t, c, "POST", e.url+"/plate/quick/whey", "", nil)
	s, m := send(t, c, "POST", e.url+"/plate/quick/whey", "", nil)
	if n, p := whey(m); s != 200 || n != 2 || p != 48 {
		t.Fatalf("two scoops: %d %v %v", s, n, p)
	}
	s, m = send(t, c, "DELETE", e.url+"/plate/quick/whey", "", nil)
	if n, p := whey(m); s != 200 || n != 1 || p != 24 {
		t.Fatalf("undo: %d %v %v", s, n, p)
	}
	// Someone else's day is separate; unknown foods are refused; removing below 0 is a no-op.
	if _, m := send(t, other, "GET", e.url+"/plate/quick", "", nil); m["foods"].([]any)[0].(map[string]any)["count"] != 0.0 {
		t.Fatalf("other user: %v", m)
	}
	if s, _ := send(t, c, "POST", e.url+"/plate/quick/pizza", "", nil); s != 404 {
		t.Fatalf("unknown food: %d", s)
	}
	send(t, c, "DELETE", e.url+"/plate/quick/whey", "", nil)
	if s, m := send(t, c, "DELETE", e.url+"/plate/quick/whey", "", nil); s != 200 || m["foods"].([]any)[0].(map[string]any)["count"] != 0.0 {
		t.Fatalf("below zero: %d %v", s, m)
	}
	// Capped per day.
	for range 20 {
		send(t, c, "POST", e.url+"/plate/quick/whey", "", nil)
	}
	if s, m := send(t, c, "POST", e.url+"/plate/quick/whey", "", nil); s != 429 || m["error"] != "quick_limit" {
		t.Fatalf("cap: %d %v", s, m)
	}
	if s, _ := send(t, http.DefaultClient, "POST", e.url+"/plate/quick/whey", "", nil); s != 401 {
		t.Fatalf("signed out: %d", s)
	}
}
