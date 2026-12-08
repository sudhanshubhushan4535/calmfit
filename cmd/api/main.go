// Command api serves the CalmFit HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sudhanshubhushan4535/calmfit/internal/auth"
	"github.com/sudhanshubhushan4535/calmfit/internal/config"
	"github.com/sudhanshubhushan4535/calmfit/internal/metrics"
	"github.com/sudhanshubhushan4535/calmfit/internal/platephoto"
	"github.com/sudhanshubhushan4535/calmfit/internal/ratelimit"
	"github.com/sudhanshubhushan4535/calmfit/internal/server"
	"github.com/sudhanshubhushan4535/calmfit/internal/voice"
)

const (
	addr = ":8080"
	// defaultMetricsAddr is a separate listener so /metrics never sits on the public port (D37).
	defaultMetricsAddr = ":9101"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dsn, err := requireEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	clientID, err := requireEnv("GOOGLE_CLIENT_ID")
	if err != nil {
		return err
	}
	// Checked first, so a refused start never opens the DB or a port.
	testAuth, err := checkTestAuth(os.Getenv("APP_ENV"), os.Getenv("TEST_AUTH"))
	if err != nil {
		return err
	}
	var verifier auth.Verifier = auth.GoogleVerifier{ClientID: clientID}
	if testAuth {
		verifier = auth.TestVerifier{Next: verifier}
		log.Printf("WARNING: TEST AUTH ENABLED (APP_ENV=dev): \"test:synthetic-N\" credentials sign in without Google")
	}

	cfgPath := os.Getenv("APP_CONFIG")
	if cfgPath == "" {
		cfgPath = "config/app.json"
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	// Voice is optional. When it's on, a missing key or Redis URL fails here, not on the first request.
	var opts []server.Option
	if cfg.Voice.Enabled {
		key, err := requireEnv("ANTHROPIC_API_KEY")
		if err != nil {
			return fmt.Errorf("voice.enabled is true in %s: %w", cfgPath, err)
		}
		redisURL, err := requireEnv("REDIS_URL")
		if err != nil {
			return fmt.Errorf("voice.enabled is true in %s: %w", cfgPath, err)
		}
		rdb, err := ratelimit.NewClient(redisURL)
		if err != nil {
			return err
		}
		defer rdb.Close()
		// No startup ping: the limiter fails closed (503) while Redis is down, and the rest of the API
		// doesn't need Redis at all.
		limiter := ratelimit.NewDaily(rdb, "voice", cfg.Voice.DailyLimit, cfg)
		opts = append(opts, server.WithVoice(voice.NewAPIParser(key, cfg.Voice.Model), limiter))
		log.Printf("voice logging on (%s, %d parses per user per day)", cfg.Voice.Model, cfg.Voice.DailyLimit)
	}

	// Plate photo → macros (D68). Without ANTHROPIC_API_KEY the app still starts; the photo routes
	// answer 503 photo_unavailable. Bad limit values fail here.
	photoLimits, err := platePhotoLimits()
	if err != nil {
		return err
	}
	photoModel := envOr("CLAUDE_MODEL", "claude-haiku-5-5")
	var analyzer platephoto.Analyzer
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		analyzer = platephoto.NewClaudeAnalyzer(key, photoModel)
		log.Printf("plate photo on (%s; %d per user, %d in all per day; %s cooldown; %d per-user overrides)",
			photoModel, photoLimits.UserDaily, photoLimits.GlobalDaily, photoLimits.Cooldown, len(photoLimits.PerUser))
	} else {
		log.Printf("plate photo off: ANTHROPIC_API_KEY is not set")
	}
	opts = append(opts, server.WithPlatePhoto(analyzer, photoModel, photoLimits))

	// Reminders are optional: without a VAPID public key the push routes don't exist (D47).
	if key := os.Getenv("VAPID_PUBLIC_KEY"); key != "" {
		opts = append(opts, server.WithPush(key))
		log.Printf("web push on")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("db pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("db ping: %w", err)
	}

	reg := metrics.NewRegistry()
	httpMetrics := metrics.NewHTTP(reg)
	reg.MustRegister(metrics.NewOutboxCollector(pool))
	if _, err := metrics.Start(ctx, envOr("METRICS_ADDR", defaultMetricsAddr), reg); err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           httpMetrics.Wrap(server.New(pool, verifier, clientID, cfg, opts...)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		log.Printf("listening on http://localhost%s", addr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	log.Println("shutting down…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Println("stopped")
	return nil
}

func requireEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("%s is not set (see .env.example)", key)
	}
	return v, nil
}

// checkTestAuth decides whether load-test sign-in is on (D39). TEST_AUTH must be "1" or empty;
// "1" needs APP_ENV=dev exactly. Production with TEST_AUTH set refuses to start, and so does an
// unset or unknown APP_ENV, so a forgotten variable can never turn it on.
func checkTestAuth(appEnv, testAuth string) (bool, error) {
	if testAuth == "" {
		return false, nil
	}
	if testAuth != "1" {
		return false, fmt.Errorf("TEST_AUTH must be 1 or empty, got %q", testAuth)
	}
	switch appEnv {
	case "dev":
		return true, nil
	case "production":
		return false, errors.New("refusing to start: TEST_AUTH is set while APP_ENV=production")
	default:
		return false, fmt.Errorf("refusing to start: TEST_AUTH needs APP_ENV=dev, got APP_ENV=%q", appEnv)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// platePhotoLimits reads PLATE_PHOTO_USER_DAILY, PLATE_PHOTO_GLOBAL_DAILY and PLATE_PHOTO_COOLDOWN_S
// (defaults 3, 300, 15). Each must be a whole number: at least 1 (the cooldown may be 0).
func platePhotoLimits() (platephoto.Limits, error) {
	l := platephoto.DefaultLimits
	for _, v := range []struct {
		name string
		min  int
		set  func(int)
	}{
		{"PLATE_PHOTO_USER_DAILY", 1, func(n int) { l.UserDaily = n }},
		{"PLATE_PHOTO_GLOBAL_DAILY", 1, func(n int) { l.GlobalDaily = n }},
		{"PLATE_PHOTO_COOLDOWN_S", 0, func(n int) { l.Cooldown = time.Duration(n) * time.Second }},
	} {
		s := os.Getenv(v.name)
		if s == "" {
			continue
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < v.min {
			return l, fmt.Errorf("%s must be a whole number ≥ %d, got %q", v.name, v.min, s)
		}
		v.set(n)
	}
	// PLATE_PHOTO_USER_LIMITS="a@example.com=9,b@example.com=5": a different daily limit for some accounts.
	if s := strings.TrimSpace(os.Getenv("PLATE_PHOTO_USER_LIMITS")); s != "" {
		l.PerUser = map[string]int{}
		for _, pair := range strings.Split(s, ",") {
			email, num, ok := strings.Cut(strings.TrimSpace(pair), "=")
			n, err := strconv.Atoi(strings.TrimSpace(num))
			email = strings.ToLower(strings.TrimSpace(email))
			if !ok || err != nil || n < 1 || !strings.Contains(email, "@") {
				return l, fmt.Errorf("PLATE_PHOTO_USER_LIMITS: want email=N[,email=N], got %q", pair)
			}
			l.PerUser[email] = n
		}
	}
	return l, nil
}
