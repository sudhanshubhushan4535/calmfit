// Progress (spec steps 7, 8 and the charts; D56): the weekly target and streak, the weekly review
// with the share card, strength over time for any trained lift, personal records, recent workouts
// and workouts per week. Everything comes from logged data; empty states say so.
import { api } from '../api.js';
import { el, screen, showError, busy, ring, thumb, empty } from '../ui.js';
import { change, shiftDate, weekLine, streakLine, shortDate, volume, duration, dayName, setLabel } from '../format.js';
import { setOneChart, weeksChart } from '../charts.js';
import { icon } from '../icons.js';
import { historySheet } from './sheets.js';

const RECENT_PAGE = 10;
let st = null; // {date, currentStart, review, weeks, week, lifts, lift, liftData, records, recent, card, openWorkout}

function stat(value, label) {
  return el('div', { class: 'stat' }, el('div', { class: 'stat-val' }, value), el('div', { class: 'muted tiny' }, label));
}

// shareSection draws the story image (sharecard.js, D46) and offers Share and Download. The made
// card lives in st.card, so re-rendering (e.g. picking another lift) keeps it.
function shareSection(rv) {
  const c = st.card;
  const make = el('button', { type: 'button', class: 'btn-secondary wide', onclick: ev => busy(ev.currentTarget, async () => {
    const C = window.CalmFitCard;
    const canvas = document.createElement('canvas');
    canvas.width = C.W;
    canvas.height = C.H;
    C.drawCard(canvas.getContext('2d'), C.cardModel(rv));
    const blob = await new Promise(res => canvas.toBlob(res, 'image/png'));
    const name = `calmfit-week-${rv.week_start}.png`;
    const file = new File([blob], name, { type: 'image/png' });
    dropCard();
    st.card = { url: URL.createObjectURL(blob), file, name, canShare: !!(navigator.canShare && navigator.canShare({ files: [file] })) };
    render();
  }) }, c ? 'Make it again' : 'Make my weekly story card');
  return el('section', { class: 'card' }, el('div', { class: 'label section-label' }, 'Share your week'),
    el('p', { class: 'muted small' }, 'An Instagram story image of this week. Made on your phone; nothing is uploaded.'),
    c ? [el('img', { src: c.url, alt: 'Your weekly CalmFit card', class: 'share-img' }),
      el('div', { class: 'row center-row' },
        c.canShare ? el('button', { type: 'button', class: 'btn-primary', onclick: async () => {
          try { await navigator.share({ files: [c.file], title: 'My CalmFit week' }); }
          catch (e) { if (e.name !== 'AbortError') showError(e); }
        } }, 'Share') : null,
        el('a', { class: 'btn-secondary btnlink', href: c.url, download: c.name }, 'Download'))] : null,
    make);
}

function dropCard() {
  if (st.card) URL.revokeObjectURL(st.card.url);
  st.card = null;
}

function weekCard() {
  const w = st.week;
  if (!w) return null;
  return el('section', { class: 'card week-card p-mint' },
    ring(w.target ? Math.min(1, w.done / w.target) : 0, 84, el('div', { class: 'ring-num' }, String(w.done)), el('div', { class: 'ring-of' }, `of ${w.target}`)),
    el('div', { class: 'week-text' },
      el('div', { class: 'label' }, 'Weekly target'),
      el('p', { class: 'week-line' }, weekLine(w)),
      el('div', { class: 'streak' + (w.streak ? ' on' : '') }, icon('flame', 16), streakLine(w.streak))));
}

function reviewSection() {
  const rv = st.review;
  const label = window.CalmFitCard ? window.CalmFitCard.weekLabel(rv.week_start, rv.week_end) : rv.week_start;
  const isCurrent = rv.week_start === st.currentStart;
  return el('section', { class: 'card' },
    el('div', { class: 'week-nav' },
      el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'previous week', onclick: () => go(shiftDate(rv.week_start, -1)) }, icon('back', 20)),
      el('div', { class: 'center' }, el('div', { class: 'label' }, isCurrent ? 'This week' : 'Week'), el('div', { class: 'week-title' }, label)),
      el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'next week', disabled: isCurrent,
        onclick: () => { const d = shiftDate(rv.week_end, 1); go(d >= st.currentStart ? null : d); } }, icon('next', 20))),
    el('div', { class: 'stats' },
      stat(`${rv.done}/${rv.planned}`, 'workouts'),
      stat(rv.plate.days ? `${rv.plate.good_days}/${rv.plate.days}` : '–', 'good plate days'),
      stat(String(rv.went_up.length), rv.went_up.length === 1 ? 'lift went up' : 'lifts went up')),
    rv.went_up.length ? [el('div', { class: 'label section-label' }, 'Went up'), el('ul', { class: 'plain' }, rv.went_up.map(c => el('li', { class: 'up-line' }, icon('up', 16), change(c))))] : null,
    rv.stalled.length ? [el('div', { class: 'label section-label' }, 'Stalled'), el('ul', { class: 'plain' }, rv.stalled.map(s => el('li', {}, s.name))),
      el('p', { class: 'muted small' }, 'The plan has already adjusted these targets.')] : null,
    el('p', { class: 'explainer' }, rv.tip));
}

function strengthSection() {
  if (!st.lifts.length) {
    return el('section', { class: 'card' }, el('div', { class: 'label section-label' }, 'Strength over time'),
      empty('chart', 'No lifts yet', 'Finish a workout and your strength chart starts here.'));
  }
  const picker = el('div', { class: 'chips' }, st.lifts.map(l => el('button', { type: 'button',
    class: 'chip' + (l.id === st.lift ? ' on' : ''), 'aria-pressed': String(l.id === st.lift),
    onclick: async () => { st.lift = l.id; st.liftData = null; render(); await loadLift(); } }, l.name)));
  const cur = st.lifts.find(l => l.id === st.lift);
  return el('section', { class: 'card' },
    el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Set 1 weight over time'),
      cur ? el('button', { type: 'button', class: 'link small', onclick: () => historySheet(cur) }, icon('history', 14), 'History') : null),
    picker,
    el('div', { class: 'chart-wrap' }, st.liftData ? setOneChart(st.liftData) : el('div', { class: 'skel chart-skel' })),
    el('p', { class: 'muted tiny' }, 'Each point is one session; ×12 means 12 reps on set 1.'));
}

function recordsSection() {
  const list = st.records;
  return el('section', { class: 'card', id: 'records' },
    el('div', { class: 'label section-label' }, icon('trophy', 14), 'Personal records'),
    list.length ? el('ul', { class: 'pr-list' }, list.slice(0, st.allRecords ? list.length : 6).map(r => el('li', {},
      el('button', { type: 'button', class: 'pr-row', onclick: () => historySheet({ id: r.exercise_id, name: r.name }) },
        thumb({ id: r.exercise_id, name: r.name, muscle_group: r.muscle_group }, 40),
        el('div', { class: 'pr-main' }, el('div', { class: 'pr-name' }, r.name),
          el('div', { class: 'muted tiny' }, `${r.sessions} session${r.sessions === 1 ? '' : 's'} · set ${shortDate(r.date)}`)),
        el('div', { class: 'pr-val' }, setLabel(r)))))) : empty('trophy', 'No records yet', 'Records come from sets you actually log. Your second session of an exercise can set the first one.'),
    list.length > 6 && !st.allRecords ? el('button', { type: 'button', class: 'link', onclick: () => { st.allRecords = true; render(); } }, `Show all ${list.length}`) : null);
}

function recentSection() {
  const ws = st.recent;
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('history', 14), 'Recent workouts'),
    ws.length ? el('ul', { class: 'recent' }, ws.map(w => {
      const open = st.openWorkout === w.id;
      return el('li', { class: 'recent-item' + (open ? ' open' : '') },
        el('button', { type: 'button', class: 'recent-head', 'aria-expanded': String(open), onclick: () => { st.openWorkout = open ? null : w.id; render(); } },
          el('div', { class: 'recent-date' }, el('strong', {}, shortDate(w.date).split(' ')[1]), el('span', {}, shortDate(w.date).split(' ')[0])),
          el('div', { class: 'recent-main' }, el('div', { class: 'pr-name' }, dayName(w.day)),
            el('div', { class: 'muted tiny' }, `${w.routine_name} · ${duration(w.duration_s)} · ${w.sets} sets · ${volume(w.volume_g)}`)),
          icon(open ? 'up' : 'down', 18)),
        open ? el('ul', { class: 'recent-ex' }, w.exercises.map(x => el('li', {},
          el('button', { type: 'button', class: 'recent-ex-row', onclick: () => historySheet({ id: x.id, name: x.name }) },
            el('span', { class: 'pr-name' }, x.name, x.planned_name ? el('span', { class: 'swap-note block' }, 'Instead of ' + x.planned_name) : x.added ? el('span', { class: 'swap-note block' }, 'Added') : null),
            el('span', { class: 'muted small' }, x.sets.map(setLabel).join(' · ')), icon('next', 16))))) : null,
        open ? el('div', { class: 'recent-edit' }, el('button', { type: 'button', class: 'act', onclick: () => st.app.go('edit', w.id) }, icon('edit', 16), 'Edit workout')) : null);
    })) : empty('calendar', 'No workouts yet', 'Your finished workouts show up here.'),
    st.recentMore ? el('button', { type: 'button', class: 'link', onclick: ev => busy(ev.currentTarget, loadMoreRecent) }, 'Show older workouts') : null);
}

// loadMoreRecent appends the next page of finished workouts, so every one can be opened and edited.
async function loadMoreRecent() {
  try {
    const page = await api('GET', `/workouts/recent?limit=${RECENT_PAGE}&offset=${st.recent.length}`);
    st.recent.push(...page.workouts);
    st.recentMore = page.workouts.length === RECENT_PAGE;
    render();
  } catch (e) { showError(e); }
}

function render() {
  if (!st || document.body.dataset.route !== 'progress') return;
  const y = window.scrollY;
  screen(
    el('header', { class: 'page-head' }, el('h1', {}, 'Progress'), el('p', { class: 'muted' }, 'Every number here comes from sets you logged.')),
    weekCard(),
    reviewSection(),
    strengthSection(),
    recordsSection(),
    recentSection(),
    el('section', { class: 'card' }, el('div', { class: 'label section-label' }, 'Workouts per week'), el('div', { class: 'chart-wrap' }, weeksChart(st.weeks)),
      el('div', { class: 'legend' }, el('span', {}, el('i', { style: 'background:var(--brand-2)' }), 'Done'), el('span', {}, el('i', { style: 'background:#e4dcc6' }), 'Your target'))),
    shareSection(st.review));
  window.scrollTo(0, y);
}

async function loadLift() {
  if (!st.lift) return;
  try { st.liftData = await api('GET', '/progress/' + encodeURIComponent(st.lift)); }
  catch (e) { showError(e); }
  render();
}

// go shows the week containing date (null = this week).
async function go(date) {
  try {
    dropCard(); // the card belongs to the week it was made for
    st.date = date;
    st.review = await api('GET', '/review/weekly' + (date ? '?date=' + date : ''));
    render();
  } catch (e) { showError(e); }
}

export default async function progress(app) {
  const [review, weekly, week, recs, recent] = await Promise.all([
    api('GET', '/review/weekly'),
    api('GET', '/progress/weekly?weeks=8'),
    api('GET', '/week').catch(() => null),
    api('GET', '/records').catch(() => ({ records: [] })),
    api('GET', `/workouts/recent?limit=${RECENT_PAGE}`).catch(() => ({ workouts: [] })),
  ]);
  // Lifts to chart: this week's movers first, then every trained exercise (most recent first).
  const lifts = [];
  for (const l of [...review.went_up.map(c => ({ id: c.exercise_id, name: c.name })), ...review.stalled.map(s => ({ id: s.exercise_id, name: s.name })),
    ...recs.records.map(r => ({ id: r.exercise_id, name: r.name }))]) {
    if (!lifts.some(x => x.id === l.id)) lifts.push(l);
  }
  st = { date: null, currentStart: review.week_start, // the server's current week (Asia/Kolkata)
    review, weeks: weekly.weeks, week, lifts, lift: lifts[0] && lifts[0].id, liftData: null, card: null,
    records: recs.records, recent: recent.workouts, recentMore: recent.workouts.length === RECENT_PAGE, openWorkout: null, allRecords: false, app };
  render();
  if (app.progressFocus === 'records') {
    app.progressFocus = null;
    document.getElementById('records')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
  await loadLift();
}
