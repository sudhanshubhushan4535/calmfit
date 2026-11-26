// Rest timer (D56): pure clock arithmetic, no DOM and no API call, tested with node --test. The
// timer is a deadline, not a counter, so it stays right across re-renders, sleeps and tab switches.

// start begins a rest of `seconds` at time `now` (ms).
export function start(seconds, now) {
  const total = Math.max(0, Math.round(seconds));
  return { total, endsAt: now + total * 1000 };
}

// remaining is the whole seconds left (never negative).
export function remaining(t, now) {
  if (!t) return 0;
  return Math.max(0, Math.ceil((t.endsAt - now) / 1000));
}

// adjust adds delta seconds (negative to shorten); the rest never drops below 0 or above 10 min.
export function adjust(t, delta, now) {
  const left = Math.min(600, Math.max(0, remaining(t, now) + delta));
  return { total: Math.max(t.total + delta, left, 1), endsAt: now + left * 1000 };
}

// progress is the fraction of the rest already done, 0–1 (for the ring).
export function progress(t, now) {
  if (!t || t.total <= 0) return 1;
  return Math.min(1, 1 - remaining(t, now) / t.total);
}

// clock formats seconds as m:ss.
export function clock(s) {
  s = Math.max(0, Math.round(s));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

// Skipping the rest turns the timer off for that exercise for the rest of the session; other
// exercises keep theirs. The list of exercise ids is kept per workout in sessionStorage.
export function turnOff(off, exerciseId) {
  return off.includes(exerciseId) ? off : [...off, exerciseId];
}
export function isOff(off, exerciseId) {
  return off.includes(exerciseId);
}
