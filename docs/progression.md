# CalmFit progression rules

This file is the **single source of truth** for how CalmFit picks weights and reps. The engine in
`internal/progression` implements exactly these rules. Its tests are named after the rule IDs
below (R1–R22, D77), and every worked example here is also a test case. If you change a rule, change
this file, the code and the tests together.

The engine is a deterministic, pure function. It does no I/O, reads no clock (dates are passed
in) and uses no LLM. Given an exercise's config and its recent history, it returns the next
session's targets.

---

## R1. Sets and rep ranges
An auto slot has **3 working sets** by default, or **2–6** if the routine says so (D77). Each set has
its own **rep range**: the top is the scheme's target and the bottom is the top − rep_step.

| Scheme | rep_step | Set 1 | Set 2 | Set 3 |
|---|---|---|---|---|
| `standard` | 2 | 10–12 | 8–10 | 6–8 |
| `high_rep` | 3 | 15–18 | 12–15 | 9–12 |

Other set counts spread the same three ranges over the sets, so every set stays inside them (rep tops
shown; lowered targets such as 10/8/6 extend the same way, 4 sets = 10/8/6/6):

| Sets | `standard` | `high_rep` |
|---|---|---|
| 2 | 12 / 10 | 18 / 15 |
| 3 | 12 / 10 / 8 | 18 / 15 / 12 |
| 4 | 12 / 10 / 8 / 8 | 18 / 15 / 12 / 12 |
| 5 | 12 / 10 / 10 / 8 / 8 | 18 / 15 / 15 / 12 / 12 |
| 6 | 12 / 12 / 10 / 10 / 8 / 8 | 18 / 18 / 15 / 15 / 12 / 12 |

**Another set count last time (D77).** History is shared by exercise, so the last session may have
had a different count (4 sets on Upper A, 3 on Upper B). Each set is read from last time's set **in
the same rep range**: with more sets in that range last time, the heaviest ones (sets are read
lightest first, R3); with fewer, the last one again. A set whose range wasn't in last time's layout
(3 sets after 2) copies the next target of the set before it, kept inside its range. A change in set
count is never a missed set, a short session or a stall, and never lowers a weight by itself.
Example: 4 sets 60×11 · 60×9 · 60×7 · 62.5×7, then 3 sets → 60×12 · 60×10 · 62.5×8.

`rep_step` comes from the exercise config and must match its scheme; a mismatch is a config error.
`progression.Targets` holds the tops; `ranges()` derives the bottoms. Every target the engine gives
is inside its set's range (or R22's wider one, when the next weight is a big jump).

## R2. Weight step
Each exercise stores its step as `weight_step_g` (integer grams). The engine uses that value and
never guesses one; a step ≤ 0 is a config error. The seed fills it with these defaults:

| Equipment | Seeded step | Lightest option |
|---|---|---|
| barbell | 2.5 kg | 20 kg (empty bar) |
| dumbbell | 2.5 kg (per dumbbell) | one step |
| machine | 5 kg (one pin) | one step |
| cable | 5 kg (one pin) | one step |

Any other equipment is an error. Internally, weights are **integer grams**.

## R3. Each set progresses on its own (D58), read lightest first (D63)
A set's next weight comes from **what was actually lifted on that same set last session**, not
from set 1 plus fixed jumps. This replaced the earlier "set 1 decides, sets ascend one step each"
model, which prescribed weights the lifter had never done (27.5×10 · 27.5×7 · 25×10 led to
27.5 / 30 / 32.5).

Before a logged session is read, its sets are **put in order from lightest to heaviest** (equal
weights keep the order they were logged in). Starting too heavy and dropping the weight on later
sets is common; the weights are what was lifted, the order isn't a plan. So 65×8 · 62.5×9 · 60×11
is read as 60×11 · 62.5×9 · 65×8 and gives 60×12 · 62.5×10 · 67.5×6. Custom slots (R18) do the
same.

## R4. Warm-ups (suggested, not logged), compound exercises only
- Two warm-ups at about 50% and 75% of set 1's weight, **2 reps each**.
- Each is rounded to the nearest multiple of the step, with ties rounding down.
- No warm-up goes below the lightest option.
- A warm-up at or above set 1's weight is dropped, and duplicates are merged.
- Isolation exercises get no warm-ups.

Examples: barbell squat 60 kg → 30 kg × 2, 45 kg × 2. Dumbbell press 5 kg → 2.5 kg × 2. Barbell 20 kg → none.

## R5. Top of the range: one step up
A set that reached the **top** of its range (or more) goes up **one step** next session, aiming for
the **bottom** of its range. Example: set 1 at 60 kg × 12 → 62.5 kg × 10.

A set whose next weight is a **big jump** waits for more reps first (R22).

## R6. Inside the range: one more rep
A set inside its range keeps its weight and aims for **one more rep** (never above the top).
Example: 60 × 10 · 60 × 8 · 60 × 6 → 60 × 11 · 60 × 9 · 60 × 7.

## R7. Below the range
- A set below the bottom keeps its weight and aims for the bottom.
- Below the bottom **two sessions in a row at the same weight** on that set: **one step down**,
  aiming for the bottom. Never below the lightest option (it holds there instead).

## R8. A set not logged last time (D63)
It **repeats its own target from last time** (weight and reps, reps kept inside its range). A short
session (1 or 2 sets) moves only the sets that were done, so one heavy set on a short day can't
raise the sets that were skipped, and R9 then keeps the plan climbing. Example (squat, last full
session 60×11 · 60×9 · 60×7): a short day of one set at 70×8 gives 60×12 · 60×10 · 60×8.

## R9. Shape: the sets climb (D63)
A set is **never lighter than the set before it**. If a set comes out lighter than the one before,
the earlier sets come down to its weight (nothing is ever raised to make the shape); a set brought
down to a weight it was done at aims for one more rep (up to the top of its range). So progress
leads from the last set: set 3 can go up first, then set 2 and set 1 follow.
Example: 60×11 · 60×10 · 60×7 → set 2 earned +2.5 kg but set 3 holds at 60, so 60×12 · 60×10 · 60×8.

## R10. In-session adjustment (all exercises)
While the workout is open, after each logged set:
- if the set **missed its target reps**, later sets are **not heavier** than the weight just lifted;
- otherwise, if the set was **lighter than planned**, later sets are at most **one step above** the
  weight just lifted;
- a set done **as planned** changes nothing: sets the lifter really did more than one step apart
  (65 / 75 / 80) stay apart (D84). R14 still bounds each set by what was lifted on that set.

Reps targets don't change. Example (planned 27.5 / 30 / 32.5): set 1 = 25 × 12 → set 2 becomes 27.5;
set 1 = 27.5 × 9 → set 2 becomes 27.5.

## R11. Progress
A session **progressed** compared with the previous one on that exercise if some set is heavier
than the same set last time and none is lighter, or the weights are the same and the total reps
are higher. Mixed heavier/lighter sets are decided by total reps. Only sets logged in **both**
sessions are compared (D63), so a short session isn't "fewer reps". With different set counts, "the
same set" is the set in the same rep range (R1, D77), taken over the session with fewer sets.

## R12. Stall
Three sessions in a row without progress (needs 4 sessions of history): `stalled = true`, and every
set goes **one step lighter** (not below the lightest option) aiming for the top of its range, to
build back up. A light lift whose next step is a big jump keeps its weight and
eases off by reps instead (R22). The counter resets after any session that progressed. A **short session** (fewer
sets than that session prescribed) leaves the counter as it was: it neither counts as a stall nor resets it (D63).

## R13. Cold start (no history)
The user gives their **usual weight**. It is rounded down to the step and raised to the lightest
option if needed. "Don't know" uses the lightest option. All three sets start at that weight,
aiming for the top of each range (12/10/8); from the next session R3–R9 apply per set.

## R14. Safety
- Each set's next weight is at most **one step above** the weight actually lifted on that set
  (sets read lightest first, R3). Lighter is always allowed (R7, R9, R12).
- Within a session, after a set lighter than planned the next rises by at most one step (R10).
- **Logged weights are the truth.**

## R15. Input validation
These are rejected with an `ErrInvalidInput` error:
- weight ≤ 0;
- reps < 1 or > 50;
- a stored plan with other than 2–6 sets, or 0 or more logged sets than it prescribed (set 1 is
  required; a missing set uses R8);
- an auto set count other than 2–6;
- sessions out of date order (the same date is allowed);
- a session without its prescribed plan;
- a cold start with no usual weight and no "don't know".

The API (set logging, cold start, voice) also rejects a weight above `MaxWeightG` (1000 kg) before
the engine sees it.

A bad exercise config (unknown equipment, scheme, size or movement, or a rep_step that doesn't
match the scheme) returns an `ErrConfig` error.

## R16. Why
- Every target has a one-line **why**, and the plan has a summary.
- The summary leads with drops, then increases, then "one more rep on the rest".

Examples:
- "+2.5 kg on set 3: you hit the top of the range; same weight, one more rep on the rest"
- "-2.5 kg on set 1: under range twice"
- "Same weights: add a rep on each set"
- per set: "+2.5 kg: 10 reps hit the top of 6–8", "Same weight: 7 last time, aim for 8",
  "Not heavier: set 1 missed its reps" (in-session)

## R17. Determinism and state
- The engine never calls `time.Now()`. R21 is given the number of days off.
- Each logged session stores the plan it was given: phase, targets, failure streak and
  no-progress count. The engine reads only the **last two sessions**, so changing a rule later
  never reinterprets old sessions.
- The same input always gives the same output.

Phases: `calibration` (the cold-start session) → `normal`. Older stored plans may say `building`,
`shifted` or `capped` (the pre-D58 rules); they are still valid history.

---

## R18. Custom routine prescriptions (D55)
Custom routines can leave a slot on **CalmFit auto** or give it their own prescription: **straight sets**
(1–10) in a **rep range** (low–high, 1–50). Each kind keeps its own state.

- **Auto slots use R1–R17 unchanged.** The engine only reads sessions logged under its own
  prescription, from **any routine**. A standard exercise has one id everywhere, so the same history
  gives the same next targets whichever routine it appears in.
- **Custom slots** use their **own most recent session**: the latest session logged under the same
  prescription, from any routine. "The same prescription" means **the same rep range**, whatever
  the set count (D79), so a build-up cap or a change from 3 to 4 sets carries the progression on. Only without one do they use the exercise's **most recent session
  of any kind** (D77). So Lat Pulldown on auto on Upper A and on 4 × 8–12 on Upper B keeps both
  progressions; before D77 the custom slot always read Upper A's auto session and restarted every
  time (`progression.NextCustom`):

| Last session | Next session |
|---|---|
| None, exercise has a weight step | Ask the usual weight (R13's question). Round down to the step, at least the lightest option. Every set at that weight W, targets = low. |
| None, bodyweight (no step) | 0 kg, targets = low |
| Another prescription (or the engine's) | Every set at W = that session's **set 1** weight (R14: what was lifted, lightest first), targets = low. No increase carries over from another rep range. |
| Same prescription, **every** set that session prescribed logged at ≥ high | **Each set's own weight** + one step, targets = low. Bodyweight: hold at high ("slow the reps down or add load"). |
| Same prescription, set 1 < low | **Each set holds its own weight**, targets = low |
| Same prescription, otherwise | **Each set holds its own weight**, each set's target = its last reps + 1, kept inside low–high (double progression) |

  Under the same prescription, "its own weight" is the weight lifted on that set last time (sets
  read lightest first, R3), rounded down to the step and at least the lightest option; a set beyond
  those logged uses the last logged set's weight (D76). Weights are what was lifted, so no R9-style
  cap applies between sets.

Example (4 × 8–12, dumbbell bench 20 kg): 20 × 12/12/12/12 → 22.5 × 8 ×4; 20 × 10/9/8/8 → 20 × 11/10/9/9.
Per set (3 × 6–12, hammer curl): 17.5×11 · 20×9 · 22.5×6 → 17.5×12 · 20×10 · 22.5×7 (not 17.5 kg on every set).

## R19. Timed and distance exercises (D74)
An exercise measures **reps** (everything above), **time** (a hold: plank, side plank, dead hang,
wall sit) or **distance** (a carry, in metres). Weight is separate: an exercise with a weight step
also logs a weight, so a farmer's carry is weight + metres and a plank is seconds alone.

- **No automatic progression** (`progression.TimedPlan`). Each set's target is what was done on that
  set last time (from any routine); the last logged set repeats for extra sets. First time: 30 s or
  20 m at 0 kg. The summary suggests going a little longer or further when it feels easy; nothing
  is invented.
- Timed and distance exercises never have an engine config, so a routine gives them sets (1–10). The
  slot's rep range is stored but unused. In the workout, the next set starts from the set just done.
- A set stores `reps = 0` plus `duration_s` (1–3600) or `distance_m` (1–10000), never both. A reps
  exercise rejects a duration or a distance, and a timed one rejects reps.
- **Never compared with weight × reps:** records, the strength index, the weekly review, "vs last
  time" and volume read reps sets only. History, last time and the summary show the seconds or metres.

## R20. Build-up (D79)
A routine can turn on an optional **build-up** (off by default). It caps **every slot's sets**, auto
and custom alike, by round:

| Round | Sets per exercise |
|---|---|
| 1–2 | at most 2 |
| 3–4 | at most 3 |
| 5+ | the routine's full sets |

A **round** is as many logged workouts **in that routine** as it has days, counted since build-up was
turned on. Skipped days log nothing, so they don't count; a deleted workout no longer counts. Saving
the routine with build-up on keeps its start; turning it off and on again starts over. The capped set
count is what the workout prescribes, so the engine reads a capped session like any other count
(R1, D77) and custom slots keep their progression (same rep range, R18). The app shows the stage, e.g.
"Build-up: round 1 of 4 · up to 2 sets".

## R21. Comeback after time off (D81)
Counted **per exercise**, in whole days since it was last done in any routine:

| Days since the exercise | Next session |
|---|---|
| under 14 | the normal plan |
| 14–27 | the same weights and reps as last time, no increase |
| 28–55 | about **10%** lighter, aiming for the top of each range |
| 56 or more | about **20%** lighter, top of each range, and **one set fewer** (auto keeps at least 2) |

- Lighter weights round to the nearest step (ties down), never below the lightest option. If that is
  the same weight as last time (10% of a 10 kg dumbbell), the reps aim for the bottom of the range instead.
- It applies to auto (R1–R17) and custom slots (R18), not to timed exercises (R19) or a user's own.
- The plan stores `comeback` (days, percent, whether a set was taken off). A comeback session is neither
  a stall nor progress (R12): the counter starts again at 0. The next session builds up from what was lifted.
- The user can turn it off for one workout ("Use my old weights").

Example (squat, last done 65×12 · 75×9 · 80×6): 13 days → 67.5×10 · 75×10 · 80×7; 14 days →
65×12 · 75×9 · 80×6; 28 days → 57.5×12 · 67.5×10 · 72.5×8; 56 days → 52.5×12 · 60×10.

The cut-offs are a cautious product choice, not a published standard. A review of trained athletes
(McMaster et al., Sports Med 2013) found strength held for up to about 3 weeks without training and falling
faster after that; other apps ease off from about 10 days.

## R22. Earn a big jump (D82)
One step is 4% of a 60 kg squat but 25% of a 10 kg lateral raise. A set only goes up when it has the
reps that make the next weight manageable:

- **Reps to earn** = the reps at this weight that match the **bottom of the range at the next weight** by the
  Epley estimate: smallest r with `w × (30 + r) ≥ (w + step) × (30 + bottom)`. If that is no more than the
  top of the range, nothing changes (R5). Otherwise the range's top becomes r, at most **8 past** the usual top.
- Such a set's range also starts **one rep_step lower** (never below 6), and a raise lands there. So the
  first sessions at the new weight are inside the range, not a failure (R7).
- **Stall (R12):** a set like this keeps its weight and aims for rep_step fewer reps than last time.
- Each target carries `earn_reps` and `next_g`, so the app can show what the next weight is waiting for.
- Custom slots (R18) keep the user's own rep range and don't use this rule.

| Weight and step | Set 1 | Set 2 | Set 3 |
|---|---|---|---|
| squat 60 kg, 2.5 kg | 10–12 | 8–10 | 6–8 |
| dumbbell press 25 kg, 2.5 kg | 8–14 | 6–12 | 6–10 |
| lateral raise 12.5 kg, 2.5 kg | 8–18 | 6–16 | 6–14 |
| lateral raise 10 kg, 2.5 kg | 8–20 | 6–18 | 6–15 |

Example (lateral raise 12.5 kg): 12 · 11 · 9 → 12.5 × 13/12/10; 18 · 16 · 14 → 15 × 8/6/6.
