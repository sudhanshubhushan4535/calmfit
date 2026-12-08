// Rest stopwatch (D64): pure clock arithmetic, no DOM and no API call, tested with node --test.
// Logging a set starts the count; logging the next set of the same exercise records the gap as its
// rest. The start time is kept, not a counter, so it stays right across re-renders, sleeps and reloads.

// MAX_REST_S: a longer gap is a break, not a rest. The stopwatch stops showing and nothing is recorded.
export const MAX_REST_S = 600;

// elapsed is the whole seconds since `since` (ms), never negative.
export function elapsed(since, now) {
  return Math.max(0, Math.floor((now - since) / 1000));
}

// running reports whether the rest pill shows: a set was logged, at most MAX_REST_S ago.
export function running(last, now) {
  return !!last && elapsed(last.at, now) <= MAX_REST_S;
}

// restFor is the rest to record on set n of an exercise, given the last set logged ({exerciseId,
// setNumber, at}); null when it isn't a rest between sets 1→2, 2→3…: set 1, another exercise or set
// in between, or a gap over MAX_REST_S.
export function restFor(last, exerciseId, n, now) {
  if (!last || n < 2 || last.exerciseId !== exerciseId || last.setNumber !== n - 1) return null;
  const s = elapsed(last.at, now);
  return s <= MAX_REST_S ? s : null;
}

// clock formats seconds as m:ss.
export function clock(s) {
  s = Math.max(0, Math.round(s));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}
