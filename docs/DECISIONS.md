# Decisions

Product questions the build spec doesn't answer. Each one takes the most conservative option;
revisit any of them by changing the code, tests and this file together.

## Day 3

### D1. Can "do later" move an exercise that already has logged sets?
- **Choice:** Yes. It only changes the order within today's workout.
- **Why:** Order has no effect on plans, sets or progression, so blocking it would protect nothing.

### D2. How is the new order stored?
- **Choice:** The moved exercise gets `max(position) + 1`, so positions can have gaps
  (the `0-based` comment in migration 00009 describes the initial order only).
- **Why:** Reads only `ORDER BY position`. Moving one row can't collide with the non-deferrable
  `UNIQUE (workout_id, position)`, and other rows are never rewritten.

### D3. Where do the plate-check weights and timezone live?
- **Choice:** `config/app.json` (path in `APP_CONFIG`, default `config/app.json`), validated at
  startup: unknown keys, an invalid timezone, non-positive points or a threshold outside 1–max all
  stop the server. Tests load the same file.
- **Why:** The spec says "config, not code". One reviewed file is the simplest config that can't
  silently drift from the tests.

### D4. Whose timezone is "the user's local date"?
- **Choice:** One app-wide zone from config (Asia/Kolkata). No per-user timezone column, and the
  client can't send its own offset.
- **Why:** The pilot is one gym in India. A per-user zone is a new feature, and trusting a client
  offset would let dates be gamed.

### D5. The spec's 5 example days (6/6/7/5/4 points)
- **Resolved:** `internal/plate/score_test.go` now uses the exact days from
  `docs/BUILD_SPEC.md`: protein ×3; both ×2 + nothing; protein ×3 + fiber ×1; fiber ×3 +
  protein ×1; protein ×2.

### D6. Which dates can be logged?
- **Choice:** Today and up to 7 days back (local). Future dates → 400. GET ranges are at most
  31 days and can't end in the future.
- **Why:** Lets people catch up on a missed day without allowing unlimited rewriting of history.

### D7. How do missing meals, percent and the streak work?
- **Choice:** A meal with no entry scores 0. Percent = points / max, rounded down (6/9 → 66%).
  The streak counts good days back from today. A day with **no plate entries at all is neutral**:
  it neither breaks nor extends the streak. Only a *logged* day under the good-day threshold
  breaks it, and today never breaks it while it's still in progress. Lookback is capped at 366 days.
  The weekly review's plate tip compares good days with *logged* days only, so a week with no
  entries gets no plate tip.
- **Why:** The spec says "Skipping a meal never resets the streak harshly; no guilt messaging" (user
  decision, Day 3). Rounding down never overstates.

### D8. What does "Protein ✓" mean on the plate check?
- **Choice:** The guide says to tick it for one protein-rich serving, or two moderate ones.
  Tier cut-offs (<5 g low, 5–10 g moderate, >10 g rich) are marked "verify before launch" like every other figure.
- **Why:** The spec names the tiers but not the rule. This is the simplest rule a gym member can apply at the table.

### D9. Is the protein guide public, and what else is on it?
- **Choice:** `GET /guide/protein` needs no sign-in. The wording follows the spec: isabgol is "a
  fiber supplement for days without fruit or vegetables, not a replacement for them", and "less
  gravy" gives the reason "most of the oil sits in the gravy". I added one line: "check with a
  doctor if you take regular medication".
- **Why:** It's static education with no user data. Psyllium can affect how medicines are absorbed,
  so the cautious wording is the safer default.

### D10. Where do exercise images and cues live, and who can see them?
- **Choice:** 2 JPEGs per exercise were downloaded once from free-exercise-db
  (github.com/yuhonas/free-exercise-db, Unlicense/public domain) into
  `internal/web/static/exercises/<id>/{0,1}.jpg`. They are embedded in the binary and served
  publicly at `/static/` with a 1-day cache. Seed validation rejects any other path, so nothing is
  hot-linked. `GET /exercises/{id}` needs sign-in.
- **Why:** Embedding means the server can't run with missing images. Images are public-domain demo
  pictures; the how-to endpoint sits behind auth like the rest of the API.

### D11. How are the cues marked as unreviewed?
- **Choice:** Exactly 2 cues per exercise (each at most 80 characters) in `seed/exercises.json`.
  The API returns `cues_status: "review"` for every exercise until a coach signs them off.
- **Why:** The spec says to mark cues "review". A per-exercise review flag would be a new
  workflow; one constant is the smallest honest marker.

### D12. What counts as "planned" for a past week?
- **Choice:** The user's *current* `days_per_week`, for every week shown.
- **Why:** v1 doesn't record when `days_per_week` changed. Storing that history would be a new feature.

### D13. How are workouts dated and bucketed in the progress charts?
- **Choice:** By `completed_at` in the config timezone; a week is Mon 00:00 to Sun 24:00 local.
  `GET /progress/{exerciseID}` returns set 1 of completed workouts only, the 50 most recent,
  oldest first. Weekly takes `weeks` 1–26 (default 8) ending with the current week. A user who
  isn't onboarded gets 409 `onboarding_required`.
- **Why:** In-progress sets aren't final. Bounded responses keep the test page and API cheap.

### D14. What counts as a lift that "went up"?
- **Choice:** The week's best set 1 (heaviest, then most reps) beats the last set 1 before the
  week: more weight, or the same weight for more reps. An exercise with no earlier set 1 isn't listed.
- **Why:** Set 1 is what the engine progresses on. A first-ever session isn't "up" from anything.

### D15. Where does "stalled" come from?
- **Choice:** For each exercise trained that week, the review runs `progression.Next` on history up
  to the end of Sunday and reports `Plan.Stalled`. The review never decides a stall on its own.
- **Why:** The spec says "flagged stalled by the engine". One source of truth, so the review can't
  disagree with the next workout.

### D16. Which tip is shown, and how is the plate scored for the week?
- **Choice:** One tip, the first rule that matches: no workouts → start with one; fewer than
  planned → consistency; any stall → "the plan has adjusted, focus on clean reps, sleep, protein";
  good plate days on fewer than half of the *logged* days → protein; otherwise "keep the same
  routine". Days with no plate entries are neutral (D7). The streak is as of
  Sunday for a past week, or today (unfinished) for the current one. Future dates → 400.
- **Why:** Showing up comes first. A stall tip never contradicts the engine's own fix. Counting
  days that haven't happened yet would punish a Tuesday review.

## Day 4

### D17. How do events leave the database?
- **Choice:** A transactional outbox. `outbox.Enqueue` takes a `pgx.Tx`, not a pool, so an event
  can only be written inside the transaction of the domain write it describes: `workout.logged`
  on the in_progress → completed transition, `plate.checked` on every plate upsert. A separate
  relay (`cmd/relay`) polls `SELECT … WHERE published_at IS NULL ORDER BY id LIMIT 100 FOR UPDATE
  SKIP LOCKED` every 500 ms, produces the batch synchronously (acks=all, idempotent producer),
  then sets `published_at` in the same transaction.
- **Why:** Writing to Postgres and Kafka separately (the dual-write problem) loses or invents
  events when one of the two fails. With the outbox, the event exists if and only if the write committed.
- **Trade-off:** At-least-once. If Kafka acks but the commit fails, the batch is published again.
  Consumers dedupe on `event_id`.

### D18. How many relays?
- **Choice:** Exactly one. Two are safe (`SKIP LOCKED` gives each row to one relay; tested), but
  they could publish one user's events out of order, because relay B can send row 150 before
  relay A sends row 50.
- **Why:** At pilot volume one relay has plenty of headroom, and per-user order comes for free.

### D19. Event shape
- **Choice:** The Kafka value is a JSON envelope `{event_id, type, version, user_id, occurred_at,
  data}` and the key is `user_id`. Types are `workout.logged` v1 (workout_id, day, completed_at,
  sets), `plate.checked` v1 (local_date, meal, protein, fiber) and `user.deleted` v1 (no data).
  The Day 3 hook comment said `workout.completed`; we use the spec's name.
- **Why:** The key keeps each user's events in one partition, in order. The version lets a payload
  change without breaking old consumers. Events carry facts only, never email or name.

### D20. Kafka setup
- **Choice:** One `apache/kafka:4.3.2` broker in KRaft mode, 512 MB heap, broker auto-create off.
  The host listener is **9094** (containers use `kafka:9092`). `make topics` creates
  `workout-events` (3 partitions) and `workout-events-dlq` (1 partition), both with
  `retention.ms=-1`. Client: franz-go (pure Go, explicit commits, admin API). Tests create and
  delete their own topics, and fail (never skip) when `TEST_KAFKA_BROKERS` is unset or unreachable.
- **Why:** 9094 avoids Postgres 5434, the API 8080, the old stack's 5433/6379, and the default
  9092. Infinite retention lets a full rebuild re-read from offset 0, and pilot volume is tiny.
  A DLQ record must not expire before someone looks at it.

### D21. Deleted users' events stay in Kafka (accepted for the pilot)
- **Choice:** With infinite retention, a deleted user's events (user_id plus training facts, no
  email or name) stay in `workout-events`. The worker skips events for deleted users, so their
  data is never rebuilt.
- **Why:** This is the simplest design that keeps replay working. It's pseudonymous data on a
  private broker for a 15–20 person pilot.
- **Future fix:** crypto-shredding (encrypt each payload with a per-user key and delete the key on
  account deletion), or a compacted design where a tombstone per key removes the data.

### D22. How long are published outbox rows kept?
- **Choice:** 7 days. The relay deletes `published_at < now() - 7 days` at most once a minute.
  Unpublished rows are never deleted. No index for this: at pilot volume the table holds about a
  week of rows.
- **Why:** Recent rows help debug "was it published?", and older ones are already in Kafka.

### D23. What does the worker build?
- **Choice:** One derived table, `weekly_stats` (user, Monday of the week in the config timezone,
  workouts, sets, volume_g = Σ weight_g × reps), built from `workout.logged`. `plate.checked` is
  validated and recorded as processed, with no projection (analytics come on Day 7).
  `user.deleted` deletes the user's `weekly_stats`. Nothing in the API reads `weekly_stats` yet.
- **Why:** This is the smallest projection that exercises the whole event path. Stall flags stay
  with the engine (D15), so the worker can't disagree with it.

### D24. How is each event applied exactly once?
- **Choice:** At-least-once delivery plus idempotent apply. In one DB transaction the worker
  (1) inserts `event_id` into `processed_events` with `ON CONFLICT DO NOTHING` (0 rows means a
  duplicate, so stop), (2) checks the user, (3) runs the handler. Kafka offsets are committed
  manually (`DisableAutoCommit`) only **after** that transaction commits. `BlockRebalanceOnPoll`
  keeps a polled batch's partitions until its offsets are committed.
- **Why:** Duplicates come from the relay (D17), a crash between the DB commit and the offset
  commit, and rebalances. `weekly_stats` increments on purpose, so a missing dedupe would show up
  as double counting. `TestDuplicateDeliveryIsAppliedOnce` covers a duplicate record and a
  simulated crash-then-redelivery.
- **Failures:** see D26 (bounded retries, then the DLQ).
- **Shutdown:** on SIGTERM the record in flight finishes and the batch so far is committed, then
  the worker leaves the group, so the other instance takes the partitions at once.

### D25. Events for deleted or unknown users
- **Choice:** Before the handler runs, the worker reads the user with `FOR SHARE`. If the user is
  missing or soft-deleted, the event is recorded in `processed_events` and skipped, with no error.
  `user.deleted` always runs, because it only removes rows.
- **Why:** The worker must never crash or rebuild data for a deleted user, including on a full
  replay. The row lock serializes the event with account deletion (which locks the user `FOR
  UPDATE`): either the stats are written first and the deletion removes them, or the deletion
  wins and the event is skipped.

### D26. What happens when an event keeps failing?
- **Choice:**
  - **Permanent errors** go to `workout-events-dlq` after 1 attempt. These are a bad envelope, an
    unknown type or version, or an invalid payload.
  - **Transient errors** (for example the DB) get **5 attempts** in place, with exponential backoff:
    waits of 200/400/800/1600 ms with jitter in [d/2, d), about 3 s at most. Then the record goes
    to the DLQ.
  - The DLQ record keeps the original key, value and headers, and adds `error`, `attempts`,
    `src-topic`, `src-partition`, `src-offset` and `failed-at`. The source offset is committed only
    after the DLQ produce is acknowledged.
  - **If the DLQ produce fails,** the worker commits nothing more and exits, so the record comes
    again after a restart.
  - A record that failed isn't written to `processed_events` (its transaction rolled back), so a
    replay can still apply it.
- **Why:** One poison message must not block its partition, and so every later event for that user.
  Bounded in-place retries ride out a DB blip without retry topics, and a ~3 s stall per bad record
  is fine at pilot volume. Retrying a permanent error is pointless.

### D27. How is the DLQ replayed?
- **Choice:**
  - `make dlq-replay` (`cmd/dlq-replay`) reads the DLQ in group `calmfit-dlq-replay`. It reads only
    up to the end offsets taken at start, so a record that fails again during the run isn't
    replayed in a loop.
  - Each record goes back to `workout-events` with its original key and value plus a
    `replayed-from-dlq` header (`<dlq>/<partition>@<offset>`). Its DLQ offset is committed only
    after the produce is acknowledged.
  - `ARGS=-dry-run` lists the records with their headers and changes nothing. `ARGS="-max N"`
    limits the run.
  - The command line was chosen over a UI, as the spec says.
- **Why:** Replay is a deliberate step after a fix, not automatic. At-least-once is safe because the
  worker dedupes on `event_id`, so replaying the same record twice applies it once (tested).
  A record that is still bad lands in the DLQ again, tagged as replayed.

### D28. Full rebuild of derived data (procedure, no tooling)
Use this after fixing a bug in derived logic, when the existing `weekly_stats` are wrong (rather
than just missing):
1. Stop both workers (Ctrl-C; they leave the group).
2. In one transaction: `TRUNCATE weekly_stats, processed_events;`
3. `docker compose exec kafka /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server localhost:9092 --group calmfit-stats --topic workout-events --reset-offsets --to-earliest --execute`
4. Start the workers. They re-read the topic from offset 0. Infinite retention (D20) keeps the
   whole history there.

`processed_events` has to be cleared too, or every event would be skipped as a duplicate. Business
tables (workouts, sets, plate checks) are never touched. Deleted users' events are skipped again
(D25), so their data is never rebuilt. The rebuild drill ("stats match after rebuild") is part of
Day 6's failure drills.

### D29. What does account deletion do?
- **Choice:** `DELETE /me` (session user only) in **one transaction**:
  1. Lock the user row `FOR UPDATE`.
  2. Delete all sessions, which signs the user out on every device.
  3. Hard-delete `user_programs`, `workouts` (cascading to exercises and sets), `plate_checks`,
     `weekly_stats` and the user's outbox rows, published or not.
  4. Turn the users row into a tombstone: `deleted_at = now()`, `google_sub = NULL`, `email = ''`,
     `name = NULL`.
  5. Enqueue `user.deleted`, which is then the user's only outbox row.

  The response is 204 and clears the cookie. Migration 00014 adds
  `CHECK ((deleted_at IS NULL) = (google_sub IS NOT NULL))`, so a tombstone can never match a
  login. **The same Google account can sign up again as a brand-new user** with a new id and no
  old data. The Day 1 "account deleted" 403 branch and `ErrUserDeleted` are gone.
- **Why (user decision, Day 4):** The spec says "soft-delete + anonymise". We keep only a
  tombstone, which has no personal data. It means foreign keys never dangle, and the worker can
  tell "deleted" from "unknown" (D25). The training rows are deleted, not kept under a
  pseudonymous id, because an erasure request should erase. Taking the row lock serialises
  deletion with the worker, so a late event can't recreate stats.
- **Limits:** The deleted user's already-published events stay in Kafka (D21). The down migration
  for 00014 fails once any tombstone exists, because the original sub is gone by design.

### D30. What does the export contain?
- **Choice:** `GET /me/export` returns one JSON document as an attachment (`Cache-Control:
  no-store`), read in one REPEATABLE READ, read-only transaction so all sections are from the same
  moment. Sections:
  - `user` (id, email, name, created_at);
  - `program`;
  - `workouts`, each with its exercises, their plan snapshots and their sets;
  - `plate_checks`;
  - `weekly_stats`;
  - `sessions`: created and expiry times only.

  The session token hash is **never** exported. Every table is listed in exactly one of
  `account.ExportedTables`, `InternalTables` (outbox, processed_events, goose_db_version) or
  `ReferenceTables` (exercises, templates). A test fails if a new table is in none of them, or if
  an exported table isn't checked by the deletion test.
- **Why:** The outbox duplicates data that is already exported, and processed_events holds only
  event ids. Reference data isn't the user's. Building the JSON in SQL keeps the export to one
  query per section.

## Day 5

### D31. How does a voice parse become sets?
- **Choice:** The parser returns per-set `{weight | null, reps}`, an optional exercise and a unit.
  `voice.Resolve` (pure Go) then:
  1. **Exercise.** Uses the exercise that was said. If none was said, it uses the one open on screen
     (with a warning). It must be in today's open workout. If its usual-weight question isn't
     answered yet, see step 7.
  2. **Set numbers.** Sets are numbered from the first unlogged set, so "9 10" after set 1 is
     logged becomes sets 2 and 3. More sets than are left → `too_many_sets`.
  3. **Weights.** A set with no weight said takes the last weight said before it in the same phrase,
     so "bench 60, 8 8 7" logs all three at 60. A set before any weight was said takes the plan's
     target for that set, after in-session adjustment (R10). Each set says where its weight came
     from (`said` / `plan`).
  4. **Units.** No unit means kg. kg is kept to the gram. lb is converted and rounded to 0.1 kg,
     with a warning.
  5. **Ranges.** The same as tap logging: reps 1–50, weight > 0 and at most 1000 kg
     (`progression.MaxWeightG`, which now holds the cap `workout` used before).
  6. **Another day's exercise** (added in C5). If an exercise was named but isn't in today's
     workout ("squat 60, 5" on push day), the parser sets `other_exercise` and Resolve rejects
     the parse with `exercise_not_in_workout`. The open exercise never stands in for it.
     Otherwise squat's numbers could be offered as incline-press sets.
  7. **First time on an exercise** (UX fix after C5). If the usual-weight (cold-start) question
     isn't answered yet:
     - **Set 1's weight said** ("hammer curl 10, 12 10 8"): it becomes the proposed usual weight
       (`usual_weight_g`), and the sets are filled from what was said, using the carry-forward rule.
       There's no plan to fall back on.
     - **Set 1's weight not said:** the answer stays `needs_usual_weight`. That includes "12, 40 for 10", where the weight starts at set 2.
     - **Still read-only:** the parse saves nothing. On Confirm the client first calls the existing
       `POST .../exercises/{id}/cold-start` with `usual_kg` = set 1's confirmed weight, then logs
       the sets. If the user corrected set 1 on the confirm screen, the corrected value is used,
       because it replaces what was misheard.
     - **Same result as tapping:** a test checks that this stores the same plan and emits the same
       `workout.logged` sets as a user who answered the question with that weight and tapped the
       same sets.
- **Why (user decision, Day 5):** The program uses ascending weights per set, so the spec's single
  `weight` can't describe most sessions. Carrying a spoken weight forward matches how people talk.
  Falling back to the plan means "12 10 8" alone logs the prescribed session. The confirm screen
  shows every set's weight, and the user can edit any of them before saving, so a wrong guess is
  never saved silently.

### D32. What voice data is kept or sent out?
- **Choice:** Nothing new is stored: no transcript, parse or audio table. Audio never leaves the
  browser (Web Speech API). The LLM receives only the transcript and today's exercises (id, name,
  aliases), never a user id, email or name.
- **Why:** With nothing stored, account deletion and export (D29, D30) need no changes. The eval set
  (Day 5, C5) is a reviewed file in the repo, not harvested user speech.

### D33. Which LLM parses voice, and how is it called?
- **Choice:**
  - **Model:** Claude Haiku 5.5 (`claude-haiku-5-5`, set in `config/app.json` → `voice.model`), called
    with the official Go SDK (`anthropic-sdk-go/v2`).
  - **Request settings:** thinking disabled, effort `low`, `max_tokens` 512. JSON-schema structured
    output (`output_config.format`): `exercise_id` is an enum of today's exercise ids plus `""`, and
    each set's `weight` is a number or null. `understood: false` marks text that isn't a set log.
  - **Request contents:** a fixed system prompt, today's exercises (id, name, aliases) and the
    transcript, which is wrapped in tags and treated as data.
  - **Timeouts:** one **6 s deadline** covers the whole parse. Each attempt gets the smaller of
    5 s and the time left. There is at most one retry, and only for a retryable failure (the attempt
    timed out, a network error, 408/409/429/5xx). It happens only if at least 2 s remain after a
    200 ms backoff. The SDK's own retries are off, because it can't see the deadline. In practice a
    fast 5xx gets a second try, and a first attempt that times out at 5 s doesn't. A caller that
    disconnects is never retried.
  - **Isolation:** the client ignores environment defaults (`WithoutEnvironmentDefaults`), so
    `ANTHROPIC_BASE_URL` or a local profile can't redirect it.
  - **Outcomes:** a refusal, a `max_tokens` cut-off or `understood: false` is `could_not_parse`
    (the user says it again or taps). A failed call, or a reply that breaks the schema (re-checked
    in Go), is a provider error (502).
  - **Key:** `ANTHROPIC_API_KEY` lives only in `.env`. The API refuses to start with
    `voice.enabled: true` and no key. Tests use a fake server and never call the real API.
- **Why (user decision, Day 5):** The spec asks for a small, cheap model. Extraction needs no
  reasoning, so thinking off cuts latency and cost. The enum makes an exercise outside today's
  workout impossible. There are three different enums, one per PPL day; each schema is compiled
  once and then cached for 24 h.
- **Cost estimate (to be replaced by measured numbers):** about 1.5k input and 150 output
  tokens a call at $0.10 / $0.50 per MTok is about $0.0002 a call. 20 users × 10 calls × 30 days
  is about $1–2 a month.
- **Spending cap (manual step):** set a monthly limit for the key's workspace in the Anthropic
  Console before turning the flag on. The per-user daily limit (D34) bounds normal use, and the
  cap bounds everything else.

### D34. How is voice rate-limited?
- **Choice:**
  - **Limit:** `ratelimit.Daily` allows `voice.daily_limit` (30) parses per user per local
    calendar day (the config timezone, D4).
  - **Mechanism:** one `MULTI` runs `INCR <prefix>:<user>:<local date>` plus a `PEXPIRE` until the
    next local midnight. Because the expiry is relative, it isn't affected by clock skew between
    the API and Redis. Every attempt counts, including refused ones. INCR is atomic, so concurrent
    calls can't get past the limit (tested with 50 at once).
  - **Fails closed:** Redis is reached with 500 ms timeouts and no client retries. Any Redis error
    is `ErrUnavailable`, and the caller must refuse (503). Tap logging never touches Redis.
  - **Redis setup:** `redis:7.4` on host port 6380 with `maxmemory 200mb` and `noeviction`, so a
    full Redis refuses writes instead of silently dropping counters. There's no persistence.
- **Why (user decision, Day 5):** The spec says Redis is for rate limiting only. Failing closed
  means an outage can't remove the cost guard. Voice is optional, because every set can still be
  tapped.
- **Accepted:** restarting Redis resets that day's counters. That gives each user at most one more
  day's allowance (about $0.006). The provider spending cap (D33) bounds the rest.
- **Account deletion and export:** the key holds only a count and a pseudonymous user id, and
  expires by local midnight. `DELETE /me` doesn't touch Redis, and the export doesn't include it.

### D35. The voice endpoint
- **Choice:** `POST /workouts/{id}/voice/parse` takes `{transcript, exercise_id?}` and returns
  `{exercise_id, exercise_name, sets[{set_number, weight_g, reps, weight_source}], warnings}`.
  `exercise_id` is the exercise open on screen. It is used only when no exercise was said.
  - **Request checks, in order:**
    1. The route exists only when `voice.enabled` is true and the API was given a parser and a
       limiter (`server.WithVoice`). Otherwise it's a 404.
    2. Sign-in (401).
    3. Body: the transcript must be 1–200 characters after trimming, and unknown fields are rejected (400).
    4. The workout must belong to the user (another user's workout is the same 404 as a missing one).
    5. The workout must be open (409 `workout_completed`).
    6. Rate limit: 429 `voice_daily_limit`, or 503 `voice_unavailable` while Redis is down.
    7. Then the parser and `Resolve`.

    A request that fails one of steps 1–5 never reaches the limiter, so it doesn't use up the allowance.
  - **Errors after the checks:** 422 `{error, message}` for parses the user can fix (codes in
    `internal/voice`), 502 `voice_parser_unavailable` for a provider failure, and 500 for anything else.
  - **Read-only:** the handler reads the workout with `loadWorkout` and never opens a write
    transaction. The test page's Confirm sends each set to the existing `POST /workouts/{id}/sets`
    (an idempotent upsert). If a request fails, a retry continues from the first set that wasn't saved.
- **Why (user decision, Day 5):** A single write path means voice can't break set validation, the
  "set n−1 first" rule, in-session adjustment or the `workout.logged` outbox event. Tests check that
  a voice-confirmed workout emits the same event sets as a tapped one, and that parsing leaves every
  user row (workouts, exercises, sets, outbox, program) byte-for-byte unchanged. The trade-off is
  that a three-set confirm is three requests and not atomic. A partial save is visible and can be
  retried, and nothing is lost.
- **API startup:** with the flag on, `ANTHROPIC_API_KEY` and `REDIS_URL` are required. Redis isn't
  pinged at startup, because the API runs without it and only voice fails closed.

### D36. How is voice logging evaluated, and when does the flag go on?
- **Choice:**
  - **Extraction.** `make voice-eval` runs `eval/voice/phrases.jsonl` through the real
    `APIParser` and `Resolve`, one case at a time. Without `-yes` it only prints the case count and
    an estimated cost, and calls nothing. Each case names a PPL day (whose exercises are the
    candidates), an optional open exercise, sets already logged, and either the expected resolved
    sets or `expect_reject`. Every exercise is planned at a synthetic 10 / 12.5 / 15 kg, so
    plan-filled weights are stable.
  - **What the report shows:**
    - exact match over all cases;
    - for set logs: exercise, reps and weights accuracy;
    - for rejections: the share correctly rejected (any 422 counts);
    - provider errors (counted as wrong);
    - p50/p95 latency;
    - measured tokens and cost per call (`-usd-in`, `-usd-out`, `-inr-per-usd`);
    - a list of every wrong case.
  - **Speech-to-text, measured separately.** The test page's capture mode shows each phrase. You
    read it aloud on the phone under test, and it records the browser transcript. The download
    (`stt.jsonl`) is scored with `make voice-eval ARGS="-stt <file>"` for normalised exact match
    and word error rate. Normalising lowercases, drops punctuation, turns English number words
    into digits and unifies kg/lb spellings, because "20" for a spoken "twenty" is correct.
    Hindi number words aren't converted.
  - **Phrase sources.** The 43 cases in the repo are `source: drafted`, written by us to cover each
    exercise, number words, lb, Hinglish, "3 sets of 10", open-exercise and resume cases, and 7
    rejections. A test checks that a perfect parser scores 100% on them, so the file, `Resolve` and
    the scorer agree.
- **Bar for turning `voice.enabled` on (proposal, fixed before measuring):**
  - at least 100 `real` phrases from gym members;
  - extraction exact match ≥ 90%;
  - rejections ≥ 95% correct;
  - p95 latency ≤ 3 s;
  - STT WER measured on at least one real Android phone and one iPhone, and reported (no bar,
    because the LLM absorbs much of it).
- **Why:** The spec asks to measure STT and extraction separately, with latency and cost, and to
  put only measured numbers on the resume. Drafted phrases test the pipeline but say nothing about
  real speech, so the report flags a run with no real cases. Fixing the bar first means a bar can't
  be chosen afterwards to fit the result.
- **Measured results:** none yet. Fill in after a run on real phrases: date, model, cases (real),
  exact %, reject %, p50/p95, $ and ₹ per call, and STT WER per device.

## Day 6

### Hosting
Oracle A1 obtained (2 OCPU / 12 GB after resize), no hosting fallback needed.

### D37. Where are metrics exposed?
- **Choice:** On a separate listener, `METRICS_ADDR`: the API uses `:9101` and the workers use
  `:9102` / `:9103`. Nothing is served on the public API port 8080. The metrics are:
  - **API:**
    - `calmfit_http_request_duration_seconds{route,method,code}`. `route` is the ServeMux pattern,
      or `unmatched`. `code` is the class (`2xx`/`4xx`/`5xx`). Buckets run from 5 ms to 5 s.
    - `calmfit_outbox_unpublished` and `calmfit_outbox_oldest_unpublished_seconds`, read from the
      DB at scrape time.
  - **Worker:**
    - `calmfit_worker_events_total{outcome}` and `calmfit_worker_retries_total`.
    - `calmfit_kafka_consumer_lag{partition}` (end − committed, or end − log start when nothing is
      committed) and `calmfit_kafka_dlq_records` (Σ end − start), read from the broker at scrape
      time. Both workers report the same group-wide numbers, so the dashboard takes `max`.
  - **Errors:** a failed DB or broker read reports `*_scrape_ok 0` and doesn't fail the scrape.
- **Why:** nginx will proxy 8080 to the internet on the VM. Metrics reveal traffic and internals,
  so they stay on a port nginx never proxies. The route pattern keeps label cardinality fixed (an
  id in the path can't create series). The status class is enough for an error rate.

### D38. How is the uptime alert delivered?
- **Choice:** One Prometheus rule, `CalmFitAPIDown` (`up{job="api"} == 0` or absent, for 1m).
  There is no Alertmanager: the alert shows in Prometheus (`/alerts`) and next to the dashboard.
  Prometheus (`127.0.0.1:9095`) and Grafana (`127.0.0.1:3001`) run only with `make obs-up`
  (compose profile `obs`) and are bound to loopback. The Grafana admin password comes from `.env`.
- **Why:** The spec asks for "an uptime alert" and no dashboard polishing. A notification channel
  (email, Telegram, …) needs a decision about who gets paged during the pilot. That's a Day 7
  deployment choice, not a code change.
- **Measured (local Mac):** after the API stopped, the alert was pending at the next scrape
  (≤ 15 s) and firing ~90 s after the stop. It cleared after the restart.

### D39. How do load tests sign in, and how is that kept out of production?
- **Choice:** `auth.TestVerifier` wraps the Google verifier. When it's on, it accepts the credential
  `test:<sub>` on the normal `POST /auth/google`, and only for subs matching `^synthetic-\d{1,6}$`.
  Those are the users `make seed-synthetic` creates. Every other credential goes to Google
  unchanged, so a test login runs the real upsert and session code.
  - **When it's on:** only with `TEST_AUTH=1` **and** `APP_ENV=dev` exactly.
  - **When the API refuses to start:**
    - `TEST_AUTH` set with `APP_ENV=production`;
    - `TEST_AUTH` set with `APP_ENV` unset or unknown;
    - `TEST_AUTH` set to anything but `1`.
  - **Order:** the check runs first in `cmd/api`, before the DB or any port is opened.
  - **Proof:** `TestCheckTestAuth` and a run of the binary (`APP_ENV=production TEST_AUTH=1` →
    "refusing to start", exit 1).
- **Why:** The spec says it must be impossible to enable in production. Requiring an explicit
  `dev` (rather than "anything but production") means a missing variable can't turn it on. The
  synthetic-only pattern means that even a misconfigured dev server can't sign into a real
  person's account. Reusing the login route adds no new endpoint to secure.
- **Day 7 note:** a benchmark against the VM needs a temporary `APP_ENV=dev TEST_AUTH=1` run
  before any pilot user signs up. After that, the VM runs `APP_ENV=production`.

### D40. How is synthetic data written, and what does it skip?
- **Choice:** `make seed-synthetic` (`cmd/seed-synthetic`, `internal/synthetic`) generates users
  `synthetic-00000…` and COPYs them in **one transaction** (all or nothing), 250 users per batch,
  then runs ANALYZE. It writes users, user_programs, workouts, workout_exercises (with the plan
  snapshot), workout_sets and plate_checks.
  - **What it skips:** no outbox rows, so no Kafka events and no `weekly_stats` for synthetic users.
  - **How plans are made:** every plan comes from the real engine (`progression.Next` on the last
    two sessions, `AdjustInSession` for each set's target). Reps come from a simple strength model:
    an Epley 1RM per exercise that grows quickly and then tapers, with set fatigue and ±1 rep of
    noise. About 3% of exercises are skipped and 3% are cut short. Tests check that the engine
    accepts every generated history and that the real router serves next workout and the weekly
    review for a heavy synthetic user.
  - **Determinism:** user i comes from its own PCG stream seeded by `(seed, i)`, including its
    UUIDs. The same `-seed`, `-anchor` and `-users` give identical rows (tested).
  - **Re-running:** it refuses while synthetic users exist. `ARGS=-reset` deletes only subs
    matching `^synthetic-[0-9]{5}$`, plus their outbox rows.
- **Why:** The brief says to bypass the outbox. Since `weekly_stats` is defined as derived from
  events (D23), synthetic users correctly have none, and a replay can't disagree with them.
  Generating with the engine keeps the plan snapshots and the `history()` input realistic, which is
  what the benchmarked queries read.

### D41. How big is the synthetic data set, and why?
- **Choice:** 4,000 users (seed 42). History length: 40% 1–3 months, 40% 3–9 months, 20% 1–2
  years. Users train 3–5 days a week at 75–95% attendance.
- **Measured** (local Mac, anchor 2026-11-12):

  | Table | Rows | Size |
  | --- | --- | --- |
  | workouts | 394,743 | 81 MB |
  | workout_exercises | 2,105,287 | 1,536 MB |
  | workout_sets | 6,034,122 | 980 MB |
  | plate_checks | 1,352,819 | 197 MB |

  The database is **2,803 MB** (budget ~3 GB). Generation took 4 s; the COPY and ANALYZE took 3 min 12 s.
- **Workouts per user:** the heaviest synthetic user has 483 workouts, and 616 users have more than 250.
- **Why:** Every benchmarked query is per user, so the per-user row counts decide the plan shapes,
  not a headline total. The total (2.8 GB) is about 20× `shared_buffers` (128 MB), so a random user's
  rows aren't all cached and the latency includes real reads. The plan jsonb (~765 bytes per
  row with indexes) dominates the size, so more users would hit the 3 GB budget before adding any
  new query shape.
- **Size guard:** an estimate from the measured per-row sizes. It refuses if the current size
  plus the estimate exceeds 3 GB.

### D42. How does the Redis drill exercise voice without the real LLM?
- **Choice:** `bin/drill redis` builds the real router in-process with the real DB and the real
  Redis limiter, plus `voice.FakeParser`. It uses its own key prefix (`drill-voice`), so dev
  counters aren't touched, and signs in a synthetic user through `auth.TestVerifier`. The
  production API binary gets no fake-parser mode and no new flag.
- **Why:** The spec says load tests and drills never call the real API. A fake-parser switch in
  `cmd/api` would be one more thing that must never be on in production. The drill still
  exercises the same handler, limiter and Redis client code as production.

### D43. Which pg_dump/pg_restore do backups use?
- **Choice:** The `postgres:16` Docker image by default, run as a throwaway container on the host
  network (`docker run --rm -i --network host postgres:16 pg_dump …`). The dump streams to stdout
  into `backups/`, and the restore streams from stdin. `PG_BIN` switches to local binaries and
  `PG_IMAGE` to another image.
  - **Snapshot:** `make backup` dumps with `--snapshot` from a REPEATABLE READ transaction that
    also counts every table, so the manifest matches the dump exactly.
  - **Restore check:** `make restore-test` restores into a fresh `calmfit_restore_check`,
    compares every table's count, and drops it on PASS.
- **Why (user decision, Day 6):** The client then matches the server's major version (16) on the
  Mac and on the VM. The Mac has pg_dump 18 installed. A newer pg_dump is supported against an
  older server, but an archive from it isn't guaranteed to restore into 16 with `--exit-on-error`.
  Host networking means the same `DATABASE_URL` works for the host tools and the container, with
  no URL rewriting.
- **Measured (local Mac):**
  - backup: 2.8 GB database → 130 MB dump in 30.5 s;
  - restore: 70.1 s;
  - check: 14/14 tables, 9,933,365 rows → PASS.

## Day 7

### D44. What does the service worker cache?
- **Choice:** The app shell only: `/app`, the manifest, `/static/pwa.js` and the four icons
  (`web.ShellPaths`). The worker answers only same-origin GETs on those exact paths. Pages are
  network-first (the cached copy is the offline fallback); the other shell files are cache-first.
  Every other request, including every API call and every POST, gets no `respondWith`, so it goes
  to the network as if there were no worker.
  - The cache name carries a hash of every embedded shell source plus the client ID. Any change
    gives a new cache, and old ones are deleted on activate. `/sw.js` and the manifest are served
    `no-cache`, so a deploy reaches phones on their next visit.
  - Defense in depth: every JSON response now carries `Cache-Control: no-store`.
  - The test page moved from `/` to `/app` (the manifest's `start_url` and `id`); `/` belongs to
    the landing page. Scope is `/`.
- **Why:** The spec requires "every set saved immediately; refresh never loses data". Sets are
  saved by `POST /workouts/{id}/sets` the moment they are logged, and a cached API response could
  only ever show stale data, never save any. Offline sync is out of v1. Tests check that every
  shell path is public and not JSON, and that the API paths are not in the shell and are `no-store`.
- **Not pilot-ready:** `/app` is still the manual-test page (D-A, Day 7). The PWA only makes it
  installable; a pilot-ready UI is separate work.

### D45. What is on the landing page?
- **Choice:** One embedded HTML page at `/`, rendered once at startup, with inline CSS, system fonts,
  no third-party script, stylesheet or font, and no JS beyond the shared `pwa.js`. Copy comes only
  from the build spec: the tagline, the aha line, the "why this weight" examples, Push → Pull → Legs,
  the plate check, the three onboarding steps and the install guide. "Start with Google" links to `/app`.
  `/` joins the precached shell. Rendered size: 5,310 bytes (a test caps it at 16 KB).
- **Why:** The spec's design lives on "the CalmFit canvas", which isn't in the repo. Writing only
  the spec's own words avoids claims nobody measured (no user counts, no testimonials).

### D46. How is the weekly share card made?
- **Choice:** In the browser: `static/sharecard.js` turns `GET /review/weekly` into a model and
  paints a 1080×1920 `<canvas>`. `toBlob` gives a PNG. **Share** uses `navigator.share({files})`
  and appears only when `navigator.canShare` accepts the file. **Download** is always there
  (`<a download>`). Nothing is uploaded and there's no new endpoint.
  - Content: workouts done/planned; plate score = good plate days of the *logged* days (D16; a
    dash when none were logged, never 0); "strength gained" = the lifts that went up (D14). Up to
    3 lifts are listed, sorted by weight gained, then reps, then name, plus "+N more". A week with
    none says "Building strength", with no guilt line.
  - All text sits between y=250 and y=1670, outside what Instagram covers with its own story UI.
    Long names shrink, then get an ellipsis.
  - Tests: `node --test` (run by `make test`) checks the model and that every drawn text stays
    inside the card and the safe zone, using a fake 2D context.
- **Why:** This is the simplest approach. A Go renderer would need embedded fonts and text layout
  for one image a week. The browser already has both, and the review endpoint already has the
  data. The spec's cut order lists the share card first, so it got the cheapest design.

### D47. Workout-day reminders: who, when, what, and how
- **When to ask:** Only after a completed workout, and only while the browser hasn't been asked
  (`Notification.permission === 'default'`) and the user hasn't tapped "Not now". The system
  prompt opens only from the user's tap. On iPhone outside the home-screen app there is no Web
  Push, so the app says to add it to the Home Screen first.
- **Who is due (user decision D-B, Day 7):** onboarded, active, subscribed, not reminded today,
  no workout started today, and at least `max(1, floor(7 / days_per_week))` local days since the
  last completed workout. That gives 2/wk → every 3 days, 3/wk → every 2 days, 4–6/wk → daily.
  A user with no completed workout is due. Workouts aren't tied to weekdays (spec), so there's no
  weekday setting.
- **When:** `cmd/reminders` runs once a day from cron at 07:30 Asia/Kolkata. The `reminder_log`
  row (user, local date) is written *before* sending, so a reminder goes out at most once per day
  even if two runs overlap. A failed send isn't retried that day (no spam beats no miss).
- **What:** "Pull day today. Beat 45 kg on the lat pulldown." Pull = the next workout's day. 45 kg
  = the engine's set-1 target for the day's first exercise that has a plan, from `workout.Next`,
  the same function behind `GET /workouts/next`, so a reminder can't disagree with the app. The
  exercise name drops its "(…)" detail and is lowercased. With no plan yet it says "Pull day
  today. Your plan is ready."
- **How:** `github.com/SherClockHolmes/webpush-go` (MIT) for VAPID (RFC 8292) and aes128gcm
  encryption (RFC 8291); user decision D-C, Day 7. TTL 12 h. A 404/410 from the push service
  deletes that subscription. Errors log only the push service host, never the endpoint (it works
  like a password for that browser).
  - **Keys:** `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT` come from env only;
    `make vapid-keys` prints a pair and writes nothing. Without the public key the API has no
    `/push/*` routes.
- **Subscriptions:** one row per endpoint (one browser). The latest user to subscribe from that
  browser owns it. Only https endpoints on known push services (`fcm.googleapis.com`,
  `*.push.services.mozilla.com`, `*.push.apple.com`, `*.notify.windows.com`) on the default port
  are accepted: the server POSTs to that URL, so anything else would be an SSRF hole. Keys must
  decode to a 65-byte uncompressed P-256 point and a 16-byte secret. DELETE only removes the
  caller's own row and always answers 204.
- **Account deletion and export:** both tables are user data: deleted with the account, and
  exported (subscriptions without their keys).
- **Tested:** an integration test sends through the real `WebPush` sender to a fake push service,
  decrypts the RFC 8291 body with a browser-style key pair, and checks the payload text, the VAPID
  header, the 410 cleanup and that a second run the same day sends nothing.

### D48. How are analytics events stored, and how are the pilot metrics computed?
- **Choice:** One table, `analytics_events` (user, name, occurred_at). A CHECK allows only the six
  spec events. No third-party tracker and no props column.
  - **Server-side, in the same transaction as the write:**
    - `signup_completed` on the first insert of a user (`xmax = 0`). Signing in again isn't a signup.
    - `workout_completed` on every in-progress → completed transition, plus
      `first_`/`second_workout_completed` when it's the user's 1st/2nd completed workout. Repeating
      `/complete` adds nothing.
    - `plate_checked` on every successful plate PUT.
  - **Client-side:** `next_target_viewed` only, through `POST /events`, which accepts that one name.
    The app sends it when the "next time" screen or the next-workout preview is shown. Emitting it
    server-side on `GET /workouts/next` would add a write to a k6-benchmarked read path.
  - **Account deletion:** deletes the user's events (privacy first); the export includes them. A
    deleted pilot user therefore leaves every metric.
  - **Not backfilled:** users who signed up before migration 00016 have no `signup_completed`, so
    they're never in a pilot cohort. Synthetic users have no events.
- **Pilot metrics (`docs/PILOT_METRICS.sql`):** psql variables `pilot_start`, `pilot_end` (cohort
  = signups in that window) and `as_of`. Every window is measured from the user's own signup time
  in exact hours. A user is counted only once their window has fully ended by `as_of`, so a
  reported number never changes later:
  - activation = first workout within 24 h;
  - second workout = within 7 days of the first, among activated users;
  - week-2 = a workout in [signup + 7 d, signup + 14 d), among activated users;
  - week 4 = a workout in [signup + 21 d, signup + 28 d), among all cohort users, target ≥ 5 people.
- **Why:** The spec forbids a third-party tracker and says only workout activity counts as
  retention. Writing events in the business transaction means an event exists if and only if the
  thing it describes committed. A Go test runs every query in the SQL file against a hand-built
  cohort with known answers, including boundary cases (exactly 48 h, exactly at `as_of`, a second
  workout 8 days later).

### D49. How are the images built?
- **Choice:** One `Dockerfile`. A single build stage runs on the build machine's own platform
  (`--platform=$BUILDPLATFORM`) and cross-compiles static binaries (`CGO_ENABLED=0`,
  `GOARCH=$TARGETARCH`, `-tags timetzdata`), so building arm64 needs no QEMU. Targets:
  - `api` (with `migrate`, `seed`, `reminders`, `migrations/`, `seed/`, `config/`), `worker`,
    `relay`: on `gcr.io/distroless/static-debian12:nonroot` (CA certs, no shell, non-root);
  - `backup` (`cmd/backup` + `cmd/restore-test` on `postgres:16`, `PG_BIN` set), so nightly
    backups run the same tested code as `make backup` (D43).
  - `make images` builds every target for `linux/arm64` only, one target at a time, with Go
    compiles capped at `-p 2`, and loads them locally as `calmfit/<target>:<git sha>`. Nothing is
    pushed. `IMAGE_PLATFORMS=linux/amd64,linux/arm64` still works on a builder with more memory.
  - **Why arm64 only (user decision, Day 7):** the first attempt built amd64 + arm64 at once with
    unbounded parallelism. After 52 minutes it got every container in the Mac's 3.8 GB Docker VM
    OOM-killed (exit 137) and crashed the Docker engine. The VM is arm64, and the Mac has 8 GB of
    RAM, so Docker's memory can't be raised. `.dockerignore` is an allowlist, so `.env`,
    backups and test files never enter the build context.
- **Measured (Mac, arm64, Docker VM 3.8 GB, dev Postgres + Redis + Kafka running):** `make images`
  took 1 min 53 s for all four targets. The Go compile of 8 binaries took 68.2 s at `-p 2`; only
  the module download was cached from the failed first attempt. No container was OOM-killed.
  Image sizes (`docker images`): api 126 MB, worker 38.5 MB, relay 24.1 MB, backup 684 MB
  (`postgres:16` base).
- **Why:** The VM is Ampere A1 (arm64) and the Mac builds natively for arm64 too. Static binaries
  on distroless keep the images small. The zone database is embedded so Asia/Kolkata can't depend
  on the base image.

### D50. What does the production compose file decide?
- **Choice:** `docker-compose.prod.yml`: nginx, api, worker-1, worker-2, relay, postgres, kafka
  (heap 512 MB), redis, one-shot `migrate` → `seed` and `kafka-init` (topics) that the services
  wait for, cron tools `reminders` and `backup` (profile `tools`), and Prometheus + Grafana
  (profile `obs`, targets `api:9101`, `worker-1:9102`, `worker-2:9102`).
  - **Ports:** only nginx publishes ports (80/443). Postgres and Grafana bind to `127.0.0.1`
    (SSH tunnel; user decision Day 7). Prometheus has no host port.
  - **Secrets:** each service gets only the variables it uses from `.env.prod`. For example, only
    `reminders` sees the VAPID private key. `APP_ENV=production` is fixed in the file, so test
    sign-in can't be turned on (D39).
  - **Memory limits** (budgets, not measurements), long-running total 5,056 MiB of 12 GB. `make
    prod-check` enforces a 6,144 MiB cap, a limit on every service, and no port beyond loopback
    except nginx:

    | Service | Limit | Notes |
    | --- | --- | --- |
    | Postgres | 2,048 MiB | shared_buffers 512 MB |
    | Kafka | 1,280 MiB | the dev broker with the same 512 MB heap measured 700 MiB resident |
    | Prometheus | 512 MiB | |
    | API | 256 MiB | |
    | Redis | 256 MiB | maxmemory 200 MB |
    | Grafana | 256 MiB | |
    | Workers ×2, relay | 128 MiB each | |
    | nginx | 64 MiB | |

    Go services get `GOMEMLIMIT` at about 80% of their limit. CPU limits are caps (Postgres 1.5,
    API and Kafka 1.0, the rest 0.5).
  - **nginx:** an HTTP template (ACME webroot + proxy) and an HTTPS template, switched by
    `NGINX_MODE`. `Host` is passed through, so the session cookie is `Secure` on the real domain.
  - **Nightly backup:** `scripts/backup-nightly.sh` from cron at 02:15 IST runs the `backup`
    image into `BACKUP_DIR` and keeps 7 days. Older files are deleted only after a successful dump,
    and never the newest.
- **Why:** The spec's memory budget (Kafka ~1 GB, Postgres 1–2 GB, Redis ~200 MB, Go services
  ~100 MB) plus headroom. Leaving about 7 GB to the OS page cache helps Postgres more than a
  larger `shared_buffers` would. One-shot init services make a fresh VM come up with one command,
  in the right order.
- **Local smoke test (Mac, project `calmfit-smoke`, HTTP on :8088, images `c6`):**
  - The whole stack started in 31 s, in order: migrate → seed → api, and kafka-init → relay +
    workers. The two workers split the 3 partitions 2 + 1.
  - Through nginx: `/`, `/app` (real `GOOGLE_CLIENT_ID` injected), `/sw.js`, the manifest, the
    icons and the protein guide all return 200. API paths without a session return 401 with
    `no-store`. `/metrics` returns 404 (it lives only on :9101).
  - A `test:synthetic-…` credential returns 401. `api` with `TEST_AUTH=1` exits 1 with
    "refusing to start: TEST_AUTH is set while APP_ENV=production".
  - The Prometheus targets `api:9101`, `worker-1:9102` and `worker-2:9102` all serve metrics on
    the compose network.
  - `scripts/backup-nightly.sh` (with `ENV_FILE`/`COMPOSE_PROJECT` overrides) dumped the seeded
    DB. Rotation removed only a dump older than 7 days. `restore-test` in the backup image
    passed 17/17 tables. `reminders -dry-run` ran.
  - Idle memory, about 2 min after start: Kafka 530 MiB, Postgres 86 MiB, Redis 11 MiB, nginx
    7 MiB, api 7 MiB, workers 6 MiB each, relay 3 MiB, about 657 MiB in total, with every limit
    enforced. The DB was empty, so these say nothing about load.
  - **Not covered:** a real Google sign-in (needs the deployed HTTPS origin), HTTPS/certificates,
    and the obs profile containers (configs checked by `prod-check`, not run).
- **Open for deploy (part B):** certificate method and domain (D-E), off-VM backup copies, how
  images reach the VM (build on the VM vs `docker save | ssh docker load` vs a registry), and the
  alert channel (D38).

## Pilot UI

### D51. How is the pilot app built, and where does the dev page go?
- **Choice:** `/app` is a small app shell (`app.html`) plus vanilla ES modules under
  `/static/app/`. No framework, no build step, no third-party code except Google sign-in.
  - **Routing:** hash routes (`#/today`, `#/workout`, `#/next`, `#/plate`, `#/progress`,
    `#/account`) and a bottom tab bar. Sign-in, onboarding, the workout and "next time" are
    full-screen.
  - **Data:** each view re-fetches what it shows (the server is the source of truth). `api.js`
    turns `{"error": code}` into an `ApiError`; a 401 anywhere shows sign-in.
  - **Caching:** every file under `static/app/` joins the service worker shell automatically
    (`appFiles()`). Scripts and styles are served `no-cache`, so the browser never mixes old and
    new modules after a deploy.
  - **Design:** simple English (user decision), light + dark via `prefers-color-scheme`, tap
    targets ≥ 48 px. Logging needs no keyboard.
  - **Dev page:** the old test page moved to `/dev` (user decision): unlinked and `noindex`. It
    stays in production because the voice STT eval (D36) needs HTTPS on real phones; its API
    calls still need a session.
  - **Voice:** `GET /me` now reports `voice_enabled` (true only when the voice route exists). The
    app shows the mic only then, so turning the flag on needs no UI deploy.
- **Why:** The spec says no heavy libraries. The screens are few and mostly forms around existing
  endpoints. Pure logic (formatting, steppers, routing, the pending-set queue) lives in DOM-free
  modules tested with `node --test`.

### D52. How does the app keep a logged set when the request fails?
- **Choice:** Every ✓ first writes the set to a per-workout queue in `localStorage`
  (`calmfit.pending.<workout id>`), then the queue is flushed **in order** to
  `POST /workouts/{id}/sets`.
  - A set leaves the queue only when the server confirms it.
  - No answer (offline) or a 5xx keeps it and every set after it. The app shows "Not saved yet ·
    Tap to retry", retries on tap, on the browser's `online` event, and on the next load.
  - A 4xx (the server rejected the set) drops it and says why.
  - "Finish" is disabled while anything is queued.
  - If `localStorage` throws (private mode), the queue lives in memory for that page.
  - An app opened offline shows "Can't reach CalmFit · Try again", never the sign-in screen.
    The service worker serves the shell, and the queued sets go out first once it's back.
- **Why:** The spec says "every set saved immediately; refresh or a failed request never loses
  logged data", while offline sync is out of v1. The server only accepts set n after set n−1 and
  upserts by set number. So sending in order is required, and re-sending is always safe. This is
  a retry queue for single sets, not offline sync: starting or finishing a workout still needs the
  network.
- **Tested:** `node --test` covers order, stop-on-retryable, drop-on-4xx and the storage fallback.
  A headless-Chrome run went offline mid-set, reloaded, came back online and saw the set saved and
  the queue empty.

### D53. What does the Account screen allow?
- **Choice:**
  - **Gym days per week:** re-runs `POST /onboarding`, which changes only `days_per_week` and
    never resets progress. The current value isn't shown: no endpoint returns it, and adding one
    isn't worth it for a v1 setting.
  - **Reminders:** off ("Turn off" unsubscribes this browser on the server and in the browser),
    or on again. "Turn on" appears only after the post-workout offer was declined or reminders were
    turned off. Before the first workout it says the offer comes then, so the spec's "ask only
    after the first completed workout" holds. iPhone outside the home-screen app and blocked
    notifications get an explanation instead of a button.
  - **Data:** "Download my data" is a plain link to `GET /me/export` (attachment).
  - **Log out:** ends the server session and disables Google auto-select. Sets still waiting to
    be saved (D52) stay on the phone.
  - **Delete account:** behind a disclosure, with an explanation. The button is enabled only after
    typing DELETE. On success all `calmfit.*` local data is cleared, and the sign-in screen says the
    account was deleted.
- **Why:** Account deletion and export are spec requirements. Typing a word is the one place the
  app asks for the keyboard, because deletion is irreversible.

### D54. How does the installed app sign in (and sign in again after logging out)?
- **Choice:** In standalone display mode (`display-mode: standalone` or `navigator.standalone`),
  the Google button uses `ux_mode: 'redirect'` with `login_uri` = `/auth/google/redirect`. Google
  POSTs the ID token there as a form; the server checks that the `g_csrf_token` field matches the
  `g_csrf_token` cookie (Google's double-submit check), runs the same sign-in as
  `POST /auth/google`, and always answers `303 /app`. A failed check sets no cookie, logs why, and
  lands on the sign-in screen again. Browser tabs keep the popup + callback flow; One Tap always
  uses the callback.
- **Why:** Logging out worked (session deleted, cookie cleared, sign-in screen shown), but the
  button's popup can't return the credential to an installed app: it opens outside the app
  window, and Google requires redirect mode on iOS (ITP). Users had to sign in in the browser and
  reopen or reinstall the app. Redirect mode navigates the app's own window, so the user stays in
  the app.
- **Setup:** add `https://<host>/auth/google/redirect` (and `http://localhost:8080/auth/google/redirect`
  for dev) to the OAuth client's **Authorized redirect URIs**; otherwise Google answers
  `redirect_uri_mismatch`.

## Routines, library and workout experience

### D55. How do custom routines, the exercise library and custom exercises work?
- **Choice:**
  - **Routines:** the built-in Push/Pull/Legs routine stays in `user_programs`: same template, same
    `last_completed_index`, so every existing user keeps their position. Custom routines live in
    `routines` → `routine_days` → `routine_exercises`, and each keeps its own `last_completed_index`.
    `user_programs.active_routine_id` picks the active one (NULL = built-in). Rotation is the same
    sequential `NextDayIndex` for both, with no calendar. Switching changes only `active_routine_id`.
  - A workout stores `routine_id` and a `routine_name` copy, and each `workout_exercises` row copies
    its slot's prescription (sets, rep range, rest). Editing or deleting a routine never changes
    logged history. A completed workout advances the routine it belongs to, even if another one
    became active meanwhile.
  - **Prescriptions:** a slot is *CalmFit auto* (NULL sets: the engine, R1–R17) or straight sets in
    a rep range (R18). Auto is only offered for exercises with an engine config.
  - **Library:** `seed/exercises.json` has 125 hand-written exercises
    (`seed/build_catalog.py`), with no runtime API. The 16 original ids and texts are unchanged.
    Equipment barbell/dumbbell/machine/cable gets an engine config; bodyweight, kettlebell, EZ bar
    and bands don't. The seed upserts by id (the existing one-shot `seed` service), so re-running
    never duplicates. Only the 16 originals have photos; the app draws a muscle-group tile for the
    rest. `GET /exercises` searches name and aliases (ILIKE; no index for ~150 rows), filters by
    group and equipment, and pages 20 at a time.
  - **Custom exercises:** `POST /exercises` needs only a name. The id is `custom_<16 hex>` and
    `owner_id` is the user; only the owner sees it. It never gets an engine config (a CHECK
    enforces it), so it gets logging and history but no invented progression. Duplicates across
    users are accepted.
  - **Identity:** a standard exercise has one id in every routine, so history and engine state are
    shared. Different movements are different ids.
  - **Schema safety:** migration 00017 is additive. Engine columns become nullable, behind an
    all-or-nothing CHECK. `workout_sets` allows set 1–10 and 0 kg (bodyweight); the worker accepts
    0 kg. The FKs to `exercises` are deferred to commit, so hard-deleting a user cascades cleanly
    while deleting an exercise with history is still refused. Account deletion and export include
    routines and own exercises.
  - **New users** pick their first workout (`start_day`; default Push). It only applies when the
    program row is created, so re-onboarding never moves anyone.
- **Why:** The pilot asked for user-built programs without losing anything already logged. Keeping
  the template path untouched means existing users and the engine behave exactly as before, and
  the new tables only add.

### D56. How are exercise history, records, the weekly target and the rest timer computed?
- **Choice:** everything is read from completed workouts and the sets the user logged. There is no
  new table and no background job; `internal/records` is pure and tested.
  - **History:** `GET /exercises/{id}/history` lists completed sessions of one exercise id from every
    routine (newest first, 30 shown) with routine and day, plus all-time records. It is available
    mid-workout; the open workout isn't in it.
  - **Records:** heaviest weight (most reps at it as the tie-break), most reps in a set, and best
    reps at each weight. A workout's new record is at most one per exercise: a weight never lifted
    before, else the heaviest weight with more reps than ever. A first session sets none, because
    there is nothing to beat. `GET /records` lists each trained exercise's heaviest set.
  - **Completion summary:** `POST /workouts/{id}/complete` now also returns volume, sets done/planned,
    total reps, duration (start → finish), completion %, new records and the week's target. Partial
    workouts are still allowed, with the confirmation for skipped exercises.
  - **Weekly target:** the target is `days_per_week`. `GET /week` returns this week's done/target and
    the streak: consecutive Mon–Sun weeks that met the target (52-week look-back). The current week
    adds once met and never breaks the streak while it is still running. Missed days don't matter;
    only the weekly count does. The copy never says "missed" or "broke".
  - **Rest timer:** client-only (`timer.js`), a deadline rather than a counter. It starts after each
    logged set with the slot's rest; Skip and ±15 s are available. It needs no API call. Every
    library exercise (and a user's own) defaults to **3 min** rest (user decision); a custom
    routine can still set its own. **Skipping** a running timer turns it off for that exercise for
    the rest of the session (kept in sessionStorage, so a reload keeps it); the next exercise has
    its timer again.
  - **Duration estimate:** per exercise, 1 min setup + 40 s per set + the slot's rest between sets,
    rounded to 5 min (`estimateMinutes`).
- **Why:** These need only the existing tables. At pilot scale, computing on read stays well
  inside the request budget, and it is consistent with the data by construction, with nothing to
  replay.

### D57. How is the app redesigned for phones?
- **Choice:** same vanilla ES modules and hash router (D51); no framework, no new dependency.
  - **Navigation:** a floating tab bar, Home · Workout · Nutrition · Progress. Profile and settings
    open from the avatar on Home. Full-screen flows (overview, workout, completion, routine editor)
    hide the tab bar.
  - **Screens:**
    - Home: greeting, the next-workout hero (start is the one obvious action), the weekly
      target ring with its streak, the last workout, plate status and quick actions.
    - Workout overview: time estimate, exercises, sets, equipment, per-exercise target, history
      and how-to.
    - Active workout: elapsed time, progress bar, last time's numbers, why, history and how-to
      sheets, and a rest-timer dock.
    - Completion summary: volume, stats, records, the week, then "next time".
    - Workout tab: active routine, switch, create/edit, exercise library.
    - Routine editor: presets including Push/Pull/Legs A + B, auto or custom sets × reps, rest,
      reorder.
    - Progress: target, review, strength chart for any trained lift, records, recent workouts,
      share card.
  - **Identity:** deep forest green with a lime accent, light and dark modes, one inline SVG icon
    set. Exercises without photos get a muscle-group tile; nothing is invented.
  - **Phone details:** safe-area insets, ≥ 48 px targets, 16 px inputs (no iOS zoom), bottom
    sheets with Escape/backdrop close, no keyboard except naming routines and searching.
- **Why:** The pilot asked for a polished, premium feel benchmarked on AnatolyFit's visual quality
  without copying its identity, and for a simpler product than it. Checked at 390 × 844 in headless
  Chrome in both colour schemes.

### D58. Per-set progression, and "vs last time"
- **Choice:**
  - **Engine:** CalmFit auto now progresses **each set on its own** from what was actually lifted
    on that set last session. Each set has a rep range (10–12 / 8–10 / 6–8, high-rep 15–18 / 12–15
    / 9–12):
    - top of the range → +1 step, aiming for the bottom;
    - inside the range → same weight, one more rep;
    - below it → same weight; below it twice at the same weight → −1 step.

    No set is more than one step above the one before it. In-session, for every exercise, a set
    that missed its reps never leads to a heavier next set. A stall (3 sessions without progress)
    resets every set one step lighter. This replaces "set 1 decides, sets ascend one step each" and
    the building/shifted/capped phases (`docs/progression.md` R1–R16). Old stored plans stay valid
    history.
  - **Feedback:** each set's strength score is its estimated one-rep max (Epley,
    w × (1 + r/30); bodyweight sets score by reps), compared **set by set** (set 1 with set 1, over
    the sets done in both) with the previous session of that exercise from any routine. Every
    compared set at least as good and one better is "up"; the reverse is "down"; a mix goes by the
    change in the summed scores, ±1.5% "same". The percent shown is that summed change.
    - *Amended (audit, Dec 2026):* this first compared only each session's single best set, so
      17.5×10 · 20×8 · 22.5×6 → 17.5×11 · 20×9 · 22.5×6 read "Same as last time" (the best set,
      22.5×6, didn't move), a lost rep on a lighter set was invisible, and the live chip compared
      today's first set with last time's heaviest set ("↓ 11% · off day" after a better set 1).
      PRs and the strength index still use the best set: they measure the top lift, not the session.
    - *Superseded by D75* for how sets are matched, classified and shown.
    - **Display (user decision: strength leads, nothing crowded):** the completion screen's
      headline is the strength result ("2 lifts stronger" + the biggest gain, "Strength held", "A
      lighter day", or "Baseline set"), then only duration · sets · volume as small stats, records
      when set, the week, and per exercise a ↑/=/↓ chip with the next targets and why.
    - The completion summary shows it per exercise, plus a day roll-up (stronger / same / lower
      count, and volume vs the last workout of the same routine day) over the exercises done in
      both, with set counts when they differ.
    - The workout card shows it live once a set is logged. The history sheet shows the trend over
      the last 4 sessions.
    - Drops are worded kindly and never as failure.
- **Why:** The pilot user logged 27.5×10 · 27.5×7 · 25×10 and was told 27.5 · 30 · 32.5: sets 2–3
  ignored what happened, and the fixed ascent prescribed weights never lifted. They also had no way
  to tell whether a session was a gain, a hold or an off day. Per-set double progression is what
  lifters do by hand. A one-rep-max estimate makes different weight × rep sets comparable, where
  volume alone would reward simply doing more sets.

### D59. One brand look from the landing page to the app
- **Choice:** the app uses the landing page's palette and shapes: warm cream background, forest
  green for brand and primary actions, lime for the one main action per screen, pastel surfaces
  (mint, butter, peach, lavender) for cards with a single job. Changes are CSS tokens, classes and
  markup only; no API, data, routing, progression or sign-in logic changed.
  - **Light only.** The automatic dark theme (D57, from the phone's setting) is removed: it was never
    a user choice, and the brief asked for one brand direction. A forest strip fills the iPhone
    safe area so the installed app's white status-bar text stays readable on cream.
  - **Sign-in:** a consistency-first message ("Tired of starting over?"), a Workout → Progress →
    Consistency strip, and the unchanged Google button (same GIS options, redirect mode, One Tap).
  - **Home** adds a "Today's step" line from /workouts/next. **Nutrition** colours each meal and
    shows the Protein + Fiber rule. **Progress** puts charts on a soft panel with a real legend.
- **Why:** the landing page set a distinctive identity; the product should feel like the same thing
  from the first tap. If gym-floor glare makes dark mode missed, it comes back as an explicit
  setting, not an automatic switch.

### D62. Progress dashboard: one Push / Pull / Legs strength index
- **Choice:** `#/dashboard` (linked from Progress) is a single screen to screenshot: workouts in
  the chosen range, one strength-index line each for Push, Pull and Legs, and where each line ends.
  Ranges: 30 days (default), 3 / 6 months, 1 year, custom. A "clean view" hides the controls.
  - `GET /progress/strength` computes the lines on request from logged sets (no new table or
    migration). Per set, Epley e1RM = weight × (1 + reps/30); sets above 20 reps are skipped.
    Per workout, an exercise counts once (its best set).
  - Baseline = the exercise's first session ever, per group (Push / Pull / Legs from the day name).
    It is all-time, so changing the date range never resets it to 100.
  - A workout's index is 100 + the mean % change of the exercises in it that already have a
    baseline. A first session only sets a baseline, never counts as 0 %, so a new exercise cannot
    drag a line down. A later workout with nothing comparable gets no point, and rest days get none.
  - Body weight isn't recorded anywhere in v1, so the dashboard doesn't show it.
- **Why:** the earlier per-exercise dashboard (D61) was rolled back. This is one picture of
  "am I getting stronger?" across the program, honest about what it measures (strength, not muscle).

### D63. Sets climb; short sessions don't distort the plan
- **Choice:** three engine changes (docs/progression.md R3, R8, R9, R11, R12, R14):
  - **Read lightest first (R3).** A logged session's sets are sorted by weight before the engine
    reads them. Starting too heavy and dropping the weight is common; the weights are the truth, the
    order isn't a plan. Custom slots (R18) do the same.
  - **The sets climb (R9).** A set is never lighter than the set before it. A set that comes out
    lighter brings the earlier sets down to its weight; nothing is raised to make the shape. Progress
    leads from the last set. The old "at most one step above the set before" cap is gone: with
    sorted sets, R14 (at most one step above what was lifted on that set) already bounds every jump.
  - **Short sessions (R8, R11, R12).** A set not done repeats its own last target, so one heavy set on
    a 1-set day can't raise the plan. Only sets done in both sessions are compared for progress, and
    a short session neither counts towards a stall nor resets it.
- **Why:** the pilot user asked for set 1 → 2 → 3 to always go up, and asked what happens on days
  they do 1–2 sets, sometimes heavier. Before, 65×8 · 62.5×9 · 60×11 gave 65×10 · 62.5×10 · 62.5×6
  (set 1 asked for reps it never got), and a single 70×8 set pulled every set to 70.
- **Trade-off:** a set 1 that tops out waits until set 2 has caught up. It's conservative, but it
  never prescribes a weight that wasn't earned.

### D64. Gym-floor fixes: swap, skip a day, rest stopwatch, no duplicate exercises, a shorter Progress tab
- **Swap** (`POST /workouts/{id}/exercises/{exerciseID}/swap`): replace an exercise for today only,
  before any of its sets are logged. The new one gets its own plan from its own history, and the
  routine is unchanged. Reuses `planned_exercise_id` (00018); swapping back clears it. A user's own
  exercise in an auto slot gets 3 × 8–12. Unlike D60 there's no editing of finished workouts.
- **Skip a day** (`POST /workouts/skip`): the rotation moves on as if the day were done; nothing is
  logged, so progression, records, the week target and the strength index don't change. An empty
  started workout is dropped; one with sets must be finished.
- **Rest stopwatch:** the countdown dock is replaced by a small pill that counts up from the last
  logged set. The next set of the same exercise records the gap in `workout_sets.rest_s` (00019,
  additive), measured on the phone at tap time. Not recorded: set 1, another exercise in between, a
  gap over 10 min (a break; the pill stops too). An edit keeps the first measurement.
- **Own exercises** stay private to their owner. Creating one whose name (any case) matches a
  library name or alias, or one of the user's own, returns that one instead.
- **Progress tab:** the strength dashboard link, this week, records and recent workouts. The weekly
  review card, the set-1 chart (per-exercise charts stay in the history sheet), the workouts-per-week
  chart and the story-card maker are removed from the screen. Their endpoints stay.
- **Why:** the pilot user's requests from training: busy machines, days to skip, a timer that
  doesn't take over the screen, and a Progress tab with less on it.

### D65. The Progress tab is the strength dashboard; one control per job
- **Choice:** Progress opens the strength dashboard (D62) directly. Under it, two tiles open sheets:
  **Personal records** and **Workout history**. History is one card per workout (date, day, and
  each exercise's sets), newest first, swiped sideways. The weekly target left Progress; it's on Home.
  `#/dashboard` stays as an alias.
- **Duplicates removed:** exercise card **How to** (the photo opens it) and **History** (the
  "Last time" row opens it, and now also holds the "vs last time" chip); the "Auto progression" label
  (only a user's own exercise is labelled); the workout header %; Home's quick-action row (each repeated a tab or the hero's routine pill). Home's Last workout
  tile opens the history cards. The rest time shows inside the next set's card ("Rest 1:22 · usual
  1:30" with a bar, lime when ready) instead of a floating pill that could cover the log button; the
  header clock stays the workout's elapsed time.
  Each measured rest sits as a small clock chip on the line between the two sets ("⏱ 1:44"; 3 sets, 2 rests). The set card no longer repeats the
  per-set reason (its target says what to lift), and the last-time row drops the "Last time" word:
  the history icon says it.
  The plan's green reason box became one short line, the engine summary's first clause, shown only
  when the weight changes (or a stall / top-of-range note); hold and "add a rep" plans show nothing. The "Exercise 1 · 3 × 12/10/8" line above
  the name is gone mid-workout (the n/3 badge and each set's target say it); Preview keeps it.
- **Home wording:** the "Today's step: Pull" line stays; the hero no longer says "Your next workout"
  (it read as not-today), and a one-day routine's label says "Today" rather than "Next up".
- **Why:** the pilot user asked for fewer repeats and for Progress to be the graph they share.

### D66. A personal record is the best set by estimated 1-rep max
- **Choice:** one PR per exercise: the set with the highest estimated 1RM (Epley, as D58/D62),
  shown as the real set ("10 kg × 12"). Sets over 20 reps don't count (as the strength index) unless
  there is nothing else, then most reps; bodyweight is most reps. Ties: heavier, then earlier.
  `records.BetterPR` is the one rule for `GET /records`, the history sheet and the after-workout
  "New PR" (which replaces the heaviest / reps-at-weight kinds of D-records). The list is ordered by
  when the PR was set, with NEW for the last 7 days.
- **Why:** "heaviest weight" crowned 12.5 kg × 2 over 10 kg × 12. One rule that matches the strength
  graph is easier to trust than several record kinds.

### D67. The cold-start question opens on a sensible weight
- **Choice:** "What weight do you usually lift for 10–12 reps?" is prefilled from a per-exercise table
  (`static/app/starter.js`): a common working weight for someone a few months in (squat 40 kg, lateral
  raise 5 kg per hand, leg press 80 kg), rounded to the step and never under the empty bar. Fallback by
  equipment and compound/isolation for exercises added later. Dumbbells say "kg per hand".
- **Not changed:** the engine (R13). It's only the prefill the user confirms; "I don't know" still
  starts at the lightest option.
- **Why:** one step (2.5 kg) for every exercise looked broken to a new user and cost many taps.

### D68. Plate photo → macros, with hard cost limits in Postgres
- **Choice:** one photo (resized in the app to 1024 px, JPEG 0.8) goes to Claude (`CLAUDE_MODEL`,
  default `claude-haiku-5-5`) through the official SDK: structured JSON output, thinking off, effort
  low, max_tokens 800, 30 s per attempt and one retry on 5xx/529 only. Go validates the reply strictly
  (all fields, no extras, numbers in range) and recomputes totals from the items. The plate score is
  `platephoto.Score`: 65 points for protein (30 g target), 35 for fiber (10 g); no fiber only lowers it.
  The app mirrors it to rescale when the user edits a portion; the server recomputes on save.
- **Limits:** 3 successful analyses per user per IST day, 300 per day in all, one request per 15 s
  (env). Reserve runs under a transaction-scoped advisory lock (check + insert a pending row), so
  concurrent uploads can't overshoot; the lock is never held during the model call. Failed and
  not-food results don't count; a pending row stops counting after 3 minutes (a crashed request).
- **Stored:** a `plate_photos` row per request (status, model, tokens) and the user's final meal JSON.
  The image is never stored or logged. The photo is the only content sent; no user id or name.
- **No key:** the API starts anyway and the routes answer 503 `photo_unavailable`.
- **Edge:** nginx allows 6 MB and 75 s on `/plate/photo` only; the handler extends the server's
  15 s read/write deadlines for that request.
- **Why:** the pilot wanted macros without typing; the limits cap the worst-case spend at a few
  dollars a day.

### D69. Quick add: one tap for whey
- **Choice:** a "Quick add" card on the Nutrition tab: one chip per food (tap adds a serving, a long press or the 5 s "Undo" removes one; today's protein in the header) so 8–12 foods fit in 2–3 rows. First food: "1 scoop whey"
  (30 g: 24 g protein, 120 kcal, fixed in `platephoto.QuickFoods`). Each tap is a `quick_adds` row
  (user, IST day, food); − removes today's latest. No AI, no daily limit beyond 20 taps per food.
- **Why:** a photo can't tell a protein shake from kheer (the pilot's first try); a tap is exact and
  free. More foods only when asked.

### D70. Delete a workout from history
- **Choice:** a trash button on each Workout history card; a confirm names the day, date and set
  count. `DELETE /workouts/{id}` removes a completed workout (exercises and sets cascade) and
  answers 204; an in-progress one is 409 `workout_in_progress`, someone else's 404.
- **Follows at once:** records, the strength index, history and the engine's next weights are all
  read from what's left. The Progress screen reloads when the sheet closes.
- **Derived stats:** the same transaction writes a `workout.deleted` event with the sets at deletion;
  the worker subtracts them from that week's `weekly_stats`, never below zero.
- **Not changed:** the routine's next day isn't rewound (the user may have trained since; Skip and
  the day switcher already fix the rotation). Analytics counts stay as they were.
- **Why:** the pilot logged a test workout they never did, and it inflated their charts and next
  weights.

### D71. Strength index by body part, not by workout name
- **Choice:** the Progress chart's lines are body parts from each exercise's `muscle_group`: Chest,
  Back, Shoulders, Arms (biceps, triceps, forearms) and Legs (quads, hamstrings, glutes, calves).
  Core, full-body and uncategorised exercises have no line. Everything else in D62 stays: Epley
  e1RM, best set per exercise per workout, 100 = each exercise's first session, first sessions only
  set a baseline. An exercise now has one baseline, whatever day it's trained on.
- **Readable:** at most 3 lines at once. By default the parts with the most sessions in the chosen
  range; chips let the user pick (adding a 4th drops the earliest chosen; one always stays). The
  tiles below show the shown lines and double as the legend in the screenshot view.
- **Why:** D62 grouped by day name ("push", "pull", "leg"), so a custom routine ("Upper", "Day A")
  drew nothing. Per-exercise lines would clutter; one full-body line says too little. Per-exercise
  detail stays in each exercise's own history.

### D72. An Overall strength line
- **Choice:** one more line, `overall`, built like a body part over every exercise that has one:
  a workout's point is 100 + the mean % change of all its comparable exercises (each exercise once,
  so a part with more exercises weighs more). It is drawn in ink, a little thicker, and is on by
  default with the 2 most-trained body parts (still 3 lines at most). Chest moved to a lighter green
  so the two don't look alike.
- **Why:** the pilot wanted one "am I getting stronger overall?" line next to the body parts.

### D73. Search finds gym names; the overview says skip, swap and build your own
- **Choice:** exercise search also matches word by word: each query word (lower case, letters and
  digits, trailing "s" dropped, 3+ characters) must appear in the name plus muscle group, or in one
  alias, normalized the same way. Plain substring matching still applies. Aliases are added only for
  different words (hyperextension, RDL, OHP, military press, butterfly…), in `seed/build_catalog.py`.
  The workout overview gets one line ("swap or skip any exercise once you start; skipped ones come
  back next time") and a link to build your own routine (or edit it, if it's already yours).
- **Why:** pilot feedback: people thought every listed exercise was mandatory, never saw swap or
  custom routines (so "why 3 sets?"), and said many exercises were missing. Prod showed 8 of 11
  users never finished a workout and the one self-made exercise was "hyperextension machine", which
  the library has as Back Extension; "pull ups", "skull crusher" and "seated row" found nothing.
  Time-based exercises (plank, carries) need a schema change and stay out of v1.

### D74. Holds and carries, explicit skip, and routines people can find
- **Choice:** `exercises.measure` (reps | time | distance) and `workout_sets.duration_s` /
  `distance_m` (migration 00022, additive). A timed or distance set keeps `reps` NOT NULL at 0, with a
  CHECK that a set has exactly one measure. The previous image still reads every row, so a rollback
  needs only the image. R19 gives them last time's numbers, with no progression. Strength, records,
  the review and volume filter to reps sets. The library adds Plank, Side Plank, Dead Hang, Wall Sit
  and Farmer's Carry (weight + metres), plus aliases (crunches, farmer walk, lunges, press up).
  Search ranks an exact name or alias first, then prefix matches. A user's own exercise can be
  counted in reps, time or distance.
  UI changes:
  - Holds get a seconds stepper and an optional stopwatch; carries get kg + metres steppers.
  - Every exercise card has "Skip today" with Undo. It is client-side only: a skipped exercise has
    no sets and the routine brings it back.
  - The overview says "not every exercise is compulsory" above the list.
  - The Workout tab shows "Build your own routine" right under the active routine.
  - The built-in routine gets "Customise a copy"; the built-in routine itself stays read-only.
- **Why:** the same pilot feedback as D73. "Not everyone does strength training." Skipping was
  implicit (finish without logging), and the create card was below the routine list. Keeping `reps`
  NOT NULL with 0 avoids touching every reader and keeps rollback by image. Comparing a 60 s plank
  with a 60 kg bench makes no sense, so these never enter strength numbers.

### D75. "vs last time": per-set classes, plain verdicts, facts instead of percentages
- **Choice (user decision after the Dec 2026 audit; replaces the comparison rule in D58):**
  - **Actual vs actual.** Today's logged sets against the previous session's logged sets of the
    same exercise (any routine). Planned targets never enter it.
  - **Matching.** Both sessions are ranked lightest first, fewest reps first within a weight (the
    engine's order, R3), and paired in that order. With unequal set counts the leftover sets are the
    ones that fit worst (order-preserving, least total weight then rep difference), so a lighter
    back-off set or a set not reached yet doesn't shift the other pairs. Leftovers are "extra"
    (today only) or "not done" (last time only) and count neither way.
  - **Per set.** Neither weight nor reps lower and one higher: better (reverse: worse; both equal:
    even); no estimate needed. A trade-off (weight up and reps down, or the reverse) goes by the
    Epley estimate with ±2.5% even (about one rep at 8–10 reps). Across bodyweight and added
    weight the weight decides, since body weight isn't recorded (0×12 → 5 kg×8 is better).
  - **Verdict.** Better (some better, none worse), Lighter (the reverse), Same, or Mixed (both),
    with "higher/lower overall" when the pairs' summed estimate moves beyond ±1.5%.
  - **Display.** The chip says ↑ Better / = Same as last time / ↓ Lighter / ↕ Mixed; the completion
    screen adds one fact line per exercise ("+1 rep on sets 1 and 2", "Set 1: 7.5 kg × 8 (was 10 kg
    × 6)", "+1 extra set", "2 sets not done"). No percentages: `strength_pct` stays in the API
    only to rank lifts for the headline. Volume stays a stat; the Progress e1RM graph is unchanged.
  - The rule is implemented twice (Go `records.Compare` for the summary, `format.js compareSets`
    for the live chip and history sheet); both run `internal/records/testdata/compare_cases.json`.
- **Why:** best-set comparison hid gains and losses on other sets, and an exact per-set comparison
  let a 1% Epley difference decide the verdict ("↓ 1% · off day" for 60×10 → 62.5×8). A
  percentage from an estimate looked like a measurement. Volume punishes the engine's own weight
  bumps (20×10 ×3 → 22.5×8 ×3 is −10% volume and better on every set).
- **Known limits:** a fact line describes matched pairs, so when equal-weight sets are reordered
  "set 3" may be matched with a different set than last time's set 3. A set whose weight jumps past
  another set at the same weight (45×2 · 45×10 → 47.5×2 · 45×10) shifts the pairs and can read Mixed.

### D76. Custom slots keep each set's weight
- **Choice (user decision after the Dec 2026 audit; amends D55/R18):** a custom prescription slot
  logged under the same prescription last time plans each set at the weight lifted on that set
  (sets read lightest first, R3; rounded down to the step; sets beyond those logged use the last
  logged weight). The rep rules are unchanged: +1 rep inside the range, hold at the low end when set
  1 missed it, and +1 step on every set only when every prescribed set reached the top. A first
  session, another prescription and bodyweight slots still use one weight for every set.
- **Why:** R18 used one weight W (the lightest set) for every set. A user who lifted 17.5×11 · 20×9
  · 22.5×6 was told 17.5 × 12/10/7: sets 2–3 silently dropped 2.5 and 5 kg while labelled "Same
  weight as set 1", and set 3's 7 reps came from a 22.5 kg set. R3 (D58/D63) already said a set's
  next weight comes from what was lifted on that set; custom slots only got the ordering, not the
  weights.

### D77. Auto slots give 2–6 sets; custom slots read their own last session
- **Choice (user decision, Dec 2026; amends R1, R11, R12, R15, R18):** a CalmFit auto slot may give
  2–6 sets (`routine_exercises.auto_sets`, copied to `workout_exercises.auto_sets`; NULL = 3, so
  `sets IS NULL` still marks auto and every existing row keeps its meaning). The three R1 ranges are
  spread over the sets: 2 = 12/10, 4 = 12/10/8/8, 5 = 12/10/10/8/8, 6 = 12/12/10/10/8/8 (high_rep
  18/15/12 the same way); 3 sets are unchanged. Across sessions with different counts each set is
  read from last time's set in the same rep range (the heaviest when there were more, the last again
  when fewer; a missing range copies the set before). A custom slot builds on the latest session
  logged under its own prescription, from any routine, and only falls back to the latest session of
  any kind.
- **Why:** the engine had `SetsPerExercise = 3` everywhere and "auto" was stored as "no sets", so
  more sets meant leaving auto. The user runs Lat Pulldown at 4 sets on Upper A and 3 on Upper B;
  pairing by rep range keeps the first three sets progressing exactly as a 3-set routine would, with
  set 4 following set 3, so a count change is never a miss, a short session or a stall. Separately,
  the custom slot of an exercise that is auto on another day always read the auto session ("another
  prescription": every set at its set 1 weight, aim for the bottom) and never progressed.
- **Rollback:** old code accepts only 3-set stored plans, so after a 2/4/5/6-set session is logged a
  rollback by image alone breaks that exercise's next plan; roll forward instead.


### D78. Rest: 3:00 for big compound lifts, 1:30 for the rest
- **Choice (user decision, Dec 2026; replaces "3 min for every exercise"):** a newly added exercise
  rests 3:00 if it is a squat (barbell, front, hack, Smith), a deadlift (incl. sumo, trap bar,
  kettlebell and every Romanian deadlift), a hip thrust, the leg press, a bench, incline or shoulder
  press (barbell, dumbbell, machine, Smith, close-grip, neutral-grip, Arnold, landmine), a barbell
  row, a pull-up or chin-up, or a chest or triceps dip: 32 exercises (`LONG_REST` in
  `seed/build_catalog.py`). Everything else rests 1:30: cable and machine rows (incl. T-bar),
  pulldowns, isolation, core, calves, holds and carries, goblet and split squats, lunges, bench dips.
  A new own exercise defaults to 1:30; existing own exercises keep theirs.
- **Why:** 3:00 on curls and calf raises made sessions long for no benefit. Saved routines and
  started workouts store their own rest per slot, so they don't change; the built-in Push/Pull/Legs
  reads the library default, so its rest changes after the re-seed (accepted).

### D79. Optional build-up, counted in logged workouts; same rep range = same prescription
- **Choice (user decision, Dec 2026):** a routine may turn on a build-up (`routines.buildup_started_at`,
  NULL = off, the default). Rounds 1–2 cap every slot (auto and custom) at 2 sets, rounds 3–4 at 3,
  round 5+ is full. A round is as many completed workouts in that routine as it has days, since
  build-up was turned on; skipped days log nothing and don't count. The stage
  (`progression.Buildup`) is on the routine and the next-workout preview, and the app shows
  "Build-up: round 1 of 4". A custom slot's "same prescription" is now the same rep range, whatever
  the set count, and "every set at the top" is judged against that session's own set count.
- **Why:** calendar weeks punish missed weeks and reward none; counting logged workouts matches how
  the rotation already works ("missed days never reset it"). Comparing the full prescription would
  restart a custom slot's progression each time the cap changed (2 → 3 → 4 sets).


### D80. The builder shows sets per day and weekly direct sets per muscle
- **Choice (user decision, Dec 2026):** each day in the routine builder shows its total sets, and a
  "Weekly direct sets" card shows ≈ sets per muscle: every slot's sets (custom sets, or CalmFit
  auto's 2–6) count for its primary muscle group only, shrugs count as traps (not back), and one
  pass through the routine is scaled to the user's workouts per week (`GET /week` target), rounded.
  Computed in the app (`format.js weeklyDirectSets`), live while editing; build-up caps are ignored
  (it shows the routine's full design).
- **Why:** a rotation isn't a calendar week, so the number is an estimate ("≈"), and secondary muscles
  are left out to keep it a plain count. Checked against the user's Upper Lower Upper at 3 days a
  week: 23/24/23 sets per day, 70 a week; chest 10, back 10, traps 3, shoulders 12, biceps 5,
  triceps 3, quads 8, hamstrings 7, calves 6, core 6.

### D81. Comeback: lighter after time off, per exercise
- **Choice (Dec 2026; adds R21):** the plan looks at the days since each exercise was last done. From 14
  days it repeats last time, from 28 it is about 10% lighter, from 56 about 20% lighter with one set
  fewer. Home says so before the workout ("You're coming back, so today starts lighter") and offers "Use my
  old weights" for that workout (`?weights=usual` on `GET /workouts/next` and `POST /workouts/start`).
- **Why:** the engine ignored dates. The pilot user's squat, last done 28 days before, was told to go **up**
  to 67.5 kg, while the landing page promises "resume easily after a break". Per exercise, not per
  workout, because a skipped exercise can be weeks older than the day it belongs to.
- **Not a schema change:** the plan JSON gains an optional `comeback`; older plans read as nil. With one set
  fewer, the workout stores the smaller set count, like a build-up cap (D79).

### D82. Reps before a big weight jump
- **Choice (Dec 2026; adds R22, amends R5, R7 and R12):** a set earns the next weight with the reps that
  match it by the Epley estimate, up to 8 past the usual top. Its range starts one rep_step lower, and a
  stalled light lift eases off by reps instead of weight.
- **Why:** one step is 25% of a 10 kg lateral raise. In a 60-session simulation of a lifter gaining 0.3% a
  session, the old rule raised that lift 35 times and dropped it 33 times; the new one never drops it.
  A 60 kg squat is unchanged. Without the stall change, the step-down in R12 undid the gains.
- **Trade-off:** light lifts change weight less often. The exercise card shows the reps still to earn.

### D83. "Next time" on the exercise card; time from your own workouts
- **Choice (Dec 2026):** when an exercise's last planned set is logged, its card shows the next targets at
  once (`exercises[].next`, the same plan the completion screen shows). The estimated time uses the median of
  the user's last 3 workouts of that day (`usual_min`, workouts over 4 hours ignored) once there are 3.
- **Why:** the result of a set is most interesting right after it. The formula said ~35 min for a Legs
  day that took 71, 74 and 97.

### D84. The in-session cap doesn't touch a set done as planned (amends R10)
- **Choice (Dec 2026):** the "at most one step above the last set" cap applies only after a set that was
  lighter than planned or missed its reps.
- **Why:** plans follow what was lifted on each set, so 65 / 75 / 80 is a normal plan. Doing set 1 exactly
  as planned still cut set 2 to 67.5, and next time's plan was then built on the cut set. On a comeback
  (57.5 / 67.5 / 72.5) it eased the later sets twice.
- **Safety:** each set is still at most one step above what was lifted on that same set last time (R14).
