// Progress (D61): "am I getting stronger?" in three parts. Overview: workouts, volume, how many lifts
// improved, weekly consistency and volume, this week's review with the share card, and recent
// workouts (each editable, D60). Exercises: per exercise, best set / e1RM / weight / reps over time,
// latest vs previous session and personal records. Body: measurements, which CalmFit doesn't record.
// Everything is derived from logged sets of the exercise actually performed; empty states say so.
import { api } from '../api.js';
import { el, screen, showError, busy, thumb, empty } from '../ui.js';
import { change, shiftDate, shortDate, volume, duration, dayName, setLabel, kg } from '../format.js';
import { lineChart, barChart } from '../charts.js';
import { icon } from '../icons.js';
import { historySheet } from './sheets.js';

const RECENT_PAGE = 10;
let st = null; // {app, tab, ov, review, currentStart, records, recent, recentMore, openWorkout, card, ex, exData, metric, range, q}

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


// go shows the week containing date (null = this week).
async function go(date) {
  try {
    dropCard(); // the card belongs to the week it was made for
    st.date = date;
    st.review = await api('GET', '/review/weekly' + (date ? '?date=' + date : ''));
    render();
  } catch (e) { showError(e); }
}


// ---- Overview ----

const weekLabel = d => `${Number(d.slice(8))}/${Number(d.slice(5, 7))}`;
const pctText = p => `${p > 0 ? '+' : ''}${p}%`;
const kgText = v => `${Math.round(v * 10) / 10} kg`;

function tile(value, label, sub, cls = '') {
  return el('div', { class: 'ptile ' + cls }, el('div', { class: 'ptile-val' }, value), el('div', { class: 'ptile-label' }, label),
    sub ? el('div', { class: 'muted tiny' }, sub) : null);
}

function overviewTiles() {
  const o = st.ov;
  const compared = o.improved + o.held + o.lower;
  return el('div', { class: 'ptiles' },
    tile(String(o.total_workouts), o.total_workouts === 1 ? 'workout' : 'workouts', o.first_date ? 'since ' + dated(o.first_date) : 'none yet', 'p-mint'),
    tile(volume(o.total_volume_g), 'total volume', 'weight × reps, all time', 'p-butter'),
    tile(compared ? `${o.improved} of ${compared}` : '–', 'lifts improved', compared ? `last ${o.window_weeks} weeks` : 'needs 2 sessions of a lift', 'p-lav'),
    tile(o.active_weeks ? `${o.weeks_trained} of ${o.active_weeks}` : '–', 'weeks trained', o.active_weeks ? `last ${o.active_weeks} week${o.active_weeks === 1 ? '' : 's'}` : 'none yet', 'p-sky'));
}

// strengthCard answers the headline question with each lift's first vs latest session in the window.
function strengthCard() {
  const o = st.ov;
  const list = o.trends.slice(0, st.allTrends ? o.trends.length : 5);
  const title = !o.trends.length ? null
    : o.improved ? `Stronger on ${o.improved} of ${o.trends.length} lift${o.trends.length === 1 ? '' : 's'}`
      : o.lower ? 'Holding steady, a few lighter days' : 'Strength is holding';
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('up', 14), 'Am I getting stronger?'),
    o.trends.length ? [
      el('p', { class: 'p-headline' }, title),
      el('p', { class: 'muted tiny' }, `Each lift's first vs latest session in the last ${o.window_weeks} weeks, by best set.`),
      el('ul', { class: 'trend-list' }, list.map(t => el('li', {},
        el('button', { type: 'button', class: 'trend-item', onclick: () => openExercise(t.exercise_id) },
          el('div', { class: 'pr-main' }, el('div', { class: 'pr-name' }, t.name),
            el('div', { class: 'muted tiny' }, `${setLabel(t.previous.best_set)} → ${setLabel(t.latest.best_set)} · ${t.sessions} sessions`)),
          trendChip(t), icon('next', 16))))),
      o.trends.length > 5 && !st.allTrends ? el('button', { type: 'button', class: 'link', onclick: () => { st.allTrends = true; render(); } }, `Show all ${o.trends.length}`) : null]
      : empty('chart', 'No trend yet', 'Log the same exercise in two workouts and you will see whether it is going up.'));
}

function trendChip(c) {
  if (!c.comparable) return el('span', { class: 'trend-chip t-same' }, 'Not compared');
  const t = c.trend;
  return el('span', { class: 'trend-chip t-' + t }, t === 'up' ? '↑ ' + pctText(c.change_pct) : t === 'down' ? '↓ ' + Math.abs(c.change_pct) + '%' : '= Held');
}

function consistencyCard() {
  const o = st.ov;
  const weeks = o.weeks.slice(o.weeks.length - Math.max(o.active_weeks, 4));
  const total = weeks.reduce((a, w) => a + w.workouts, 0);
  const avg = o.active_weeks ? Math.round(o.weeks.slice(-o.active_weeks).reduce((a, w) => a + w.workouts, 0) / o.active_weeks * 10) / 10 : 0;
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('calendar', 14), 'Training consistency'),
    o.active_weeks ? el('p', { class: 'p-headline' }, `${avg} workouts a week`, el('span', { class: 'muted small' }, ` · target ${o.target}`)) : null,
    total ? el('div', { class: 'chart-wrap' }, barChart(weeks.map(w => ({
      label: weekLabel(w.week_start), value: w.workouts,
      tip: [`Week of ${shortDate(w.week_start)}`, `${w.workouts} workout${w.workouts === 1 ? '' : 's'} of ${w.target}`],
    })), { label: 'Workouts per week', ref: o.target, refLabel: 'target' })) : empty('calendar', 'No workouts yet', 'Finished workouts are counted per week here.'),
    total ? el('p', { class: 'muted tiny' }, 'Workouts per week. Every week stands on its own: a quiet week never resets anything.') : null);
}

function volumeCard() {
  const o = st.ov;
  const weeks = o.weeks.slice(o.weeks.length - Math.max(o.active_weeks, 4));
  if (!weeks.some(w => w.volume_g)) return null;
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('layers', 14), 'Weekly training volume'),
    el('div', { class: 'chart-wrap' }, barChart(weeks.map(w => ({
      label: weekLabel(w.week_start), value: w.volume_g / 1000,
      tip: [`Week of ${shortDate(w.week_start)}`, volume(w.volume_g), `${w.sets} sets`],
    })), { label: 'Training volume per week, kg', fmt: v => v >= 1000 ? `${Math.round(v / 100) / 10}k` : String(v) })),
    el('p', { class: 'muted tiny' }, 'Volume = weight × reps of every logged set. It shows how much work you did, not how strong you are.' +
      (o.bodyweight_sets ? ` Bodyweight sets (${o.bodyweight_sets}) count as sets but add no volume.` : '')));
}

// ---- Exercises ----

function exerciseList() {
  const q = st.q.trim().toLowerCase();
  const list = st.records.filter(r => !q || r.name.toLowerCase().includes(q));
  return el('section', { class: 'card', id: 'records' },
    el('div', { class: 'label section-label' }, icon('trophy', 14), 'Your exercises'),
    st.records.length > 8 ? el('div', { class: 'search-wrap' }, icon('search', 18),
      el('input', { type: 'search', class: 'search', placeholder: 'Find an exercise', value: st.q, 'aria-label': 'Find an exercise',
        oninput: e => { st.q = e.target.value; const pos = e.target.selectionStart; render(); const i = document.querySelector('#records input'); i.focus(); i.setSelectionRange(pos, pos); } })) : null,
    st.records.length ? el('ul', { class: 'pr-list' }, list.map(r => el('li', {},
      el('button', { type: 'button', class: 'pr-row', onclick: () => openExercise(r.exercise_id) },
        thumb({ id: r.exercise_id, name: r.name, muscle_group: r.muscle_group }, 40),
        el('div', { class: 'pr-main' }, el('div', { class: 'pr-name' }, r.name),
          el('div', { class: 'muted tiny' }, `${r.sessions} session${r.sessions === 1 ? '' : 's'} · last ${dated(r.last_date)}`)),
        el('div', { class: 'pr-val' }, setLabel(r)), icon('next', 16)))))
      : empty('trophy', 'No exercises yet', 'Finish a workout and every exercise you logged gets its own progress page.'),
    st.records.length && !list.length ? el('p', { class: 'muted small' }, 'No exercise matches.') : null);
}

const RANGES = [['1m', '1M', 30], ['3m', '3M', 91], ['6m', '6M', 182], ['all', 'All', 0]];
const METRICS_W = [['best', 'Best set'], ['e1rm', 'e1RM'], ['weight', 'Weight'], ['reps', 'Reps']];
const METRICS_BW = [['reps', 'Best set'], ['total', 'Total reps']];

function inRange(points) {
  const days = RANGES.find(r => r[0] === st.range)[2];
  if (!days) return points;
  const from = shiftDate(st.today, -days);
  return points.filter(p => p.date >= from);
}

// series maps sessions to the chosen metric. Bodyweight sessions only appear in the reps views.
function series(d) {
  const pts = inRange(d.points);
  const tipBase = p => [dated(p.date) + ' · ' + p.sets + ' set' + (p.sets === 1 ? '' : 's')];
  const best = d.records.best_set;
  if (!d.weighted || st.metric === 'reps' || st.metric === 'total') {
    if (st.metric === 'total') return pts.map(p => ({ date: p.date, value: p.total_reps, tip: [...tipBase(p), `${p.total_reps} reps in total`] }));
    if (d.weighted) { // reps at the heaviest weight of each weighted session: like for like
      return pts.filter(p => p.weighted).map(p => ({ date: p.date, value: p.top_set.reps, tip: [...tipBase(p), `${p.top_set.reps} reps at ${kg(p.top_set.weight_g)} kg (heaviest set)`] }));
    }
    return pts.map(p => ({ date: p.date, value: p.best_set.reps, tip: [...tipBase(p), `Best set: ${p.best_set.reps} reps`], mark: best && p.date === best.date }));
  }
  const w = pts.filter(p => p.weighted);
  if (st.metric === 'e1rm') return w.map(p => ({ date: p.date, value: p.e1rm_kg, tip: [...tipBase(p), `e1RM ${kgText(p.e1rm_kg)}`, `from ${setLabel(p.best_set)}`], mark: best && p.date === best.date }));
  if (st.metric === 'weight') return w.map(p => ({ date: p.date, value: p.top_set.weight_g / 1000, tip: [...tipBase(p), `Heaviest: ${setLabel(p.top_set)}`] }));
  return w.map(p => ({ date: p.date, value: p.best_set.weight_g / 1000, tip: [...tipBase(p), `Best set: ${setLabel(p.best_set)}`, `e1RM ${kgText(p.e1rm_kg)}`], mark: best && p.date === best.date }));
}

const METRIC_NOTE = {
  best: 'Your best set of each session (the one with the highest e1RM), plotted by its weight. Tap a point for its reps.',
  e1rm: 'Estimated one-rep max of each session\'s best set. Lets sets with different reps be compared.',
  weight: 'The heaviest weight you lifted in each session.',
  reps: 'Reps of your heaviest set in each session.',
  total: 'All reps of the session added up.',
};

function seg(options, value, onPick, label) {
  return el('div', { class: 'seg seg-' + options.length, role: 'group', 'aria-label': label }, options.map(([v, t]) =>
    el('button', { type: 'button', class: v === value ? 'on' : '', 'aria-pressed': String(v === value), onclick: () => onPick(v) }, t)));
}

function compareCard(d) {
  const c = d.latest;
  if (!c) {
    return el('section', { class: 'card' }, el('div', { class: 'label section-label' }, 'Latest vs previous'),
      el('p', { class: 'muted small' }, 'One session so far. Your next one will be compared with it.'));
  }
  const col = (title, p) => el('div', { class: 'cmp-col' }, el('div', { class: 'label' }, `${title} · ${dated(p.date)}`),
    el('div', { class: 'cmp-big' }, setLabel(p.best_set)),
    el('div', { class: 'muted tiny' }, p.weighted ? `e1RM ${kgText(p.e1rm_kg)} · ${p.sets} sets` : `${p.total_reps} reps · ${p.sets} sets`));
  const verdict = !c.comparable ? 'Bodyweight and weighted sessions are different work, so these two are not compared.'
    : c.trend === 'up' ? `Stronger: best set ${c.basis === 'e1rm' ? 'e1RM' : 'reps'} ${pctText(c.change_pct)}.`
      : c.trend === 'down' ? `A lighter session: ${Math.abs(c.change_pct)}% below the previous best set. One session is not a trend.`
        : 'About the same as last time (within ±1.5%).';
  return el('section', { class: 'card' },
    el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Latest vs previous'), trendChip(c)),
    el('div', { class: 'cmp-grid' }, col('Previous', c.previous), el('div', { class: 'cmp-arrow' }, icon('next', 18)), col('Latest', c.latest)),
    el('p', { class: 'small cmp-verdict' }, verdict));
}

function recordsCard(d) {
  const r = d.records;
  const rec = (label, val, date) => el('div', { class: 'rec-tile' }, el('div', { class: 'label' }, label),
    el('div', { class: 'rec-val' }, val || '–'), el('div', { class: 'muted tiny' }, date ? dated(date) : 'No sets yet'));
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('trophy', 14), 'Personal records'),
    el('div', { class: 'rec-grid' },
      d.weighted ? rec('Heaviest weight', r.heaviest && setLabel(r.heaviest), r.heaviest && r.heaviest.date) : null,
      rec('Best set', r.best_set && setLabel(r.best_set), r.best_set && r.best_set.date),
      d.weighted ? rec('Best e1RM', r.best_set && kgText(r.best_set.e1rm_kg), r.best_set && r.best_set.date) : null,
      rec('Most reps', r.most_reps && (r.most_reps.weight_g ? setLabel(r.most_reps) : `${r.most_reps.reps} reps`), r.most_reps && r.most_reps.date)));
}

function exerciseDetail() {
  const d = st.exData;
  const back = el('button', { type: 'button', class: 'link', onclick: () => { st.ex = null; st.exData = null; render(); } }, icon('back', 16), 'All exercises');
  if (!d) return [back, el('div', { class: 'skel chart-skel' })];
  const metrics = d.weighted ? METRICS_W : METRICS_BW;
  if (!metrics.some(m => m[0] === st.metric)) st.metric = metrics[0][0];
  const pts = series(d);
  const unit = st.metric === 'reps' || st.metric === 'total' ? 'reps' : 'kg';
  return [
    back,
    el('header', { class: 'ex-detail-head' }, thumb({ id: d.exercise_id, name: d.name, muscle_group: d.muscle_group, image: d.image }, 52),
      el('div', { class: 'pr-main' }, el('h2', {}, d.name),
        el('div', { class: 'muted tiny' }, `${d.points.length} session${d.points.length === 1 ? '' : 's'}` + (d.points.length ? ` · since ${dated(d.points[0].date)}` : ''))),
      el('button', { type: 'button', class: 'act', onclick: () => historySheet({ id: d.exercise_id, name: d.name }) }, icon('history', 16), 'History')),
    d.points.length ? [
      compareCard(d),
      el('section', { class: 'card' },
        seg(metrics, st.metric, v => { st.metric = v; render(); }, 'Chart metric'),
        el('div', { class: 'chips range' }, RANGES.map(([v, t]) => el('button', { type: 'button', class: 'chip small-chip' + (st.range === v ? ' on' : ''), 'aria-pressed': String(st.range === v),
          onclick: () => { st.range = v; render(); } }, t))),
        pts.length ? el('div', { class: 'chart-wrap' }, lineChart(pts, { label: `${d.name}: ${metrics.find(m => m[0] === st.metric)[1]} per session (${unit})` }))
          : el('p', { class: 'muted small center chart-empty' }, 'No sessions in this range.'),
        el('p', { class: 'muted tiny' }, METRIC_NOTE[st.metric] + (pts.length === 1 ? ' One more session draws a line.' : ''),
          unit === 'kg' ? ' Axis in kg.' : '')),
      recordsCard(d),
      d.weighted ? el('p', { class: 'muted tiny footnote' }, 'e1RM is an estimate, not a tested maximum: Epley, weight × (1 + reps ÷ 30), from your best set. It is most reliable for sets of about 10 reps or fewer.') : null,
    ] : el('section', { class: 'card' }, empty('chart', 'No sessions yet', 'Finished workouts with this exercise will show here.')),
  ];
}

async function openExercise(id) {
  st.tab = 'exercises';
  st.ex = id;
  st.exData = null;
  render();
  window.scrollTo(0, 0);
  try {
    const d = await api('GET', `/exercises/${encodeURIComponent(id)}/progress`);
    if (st.ex === id) { st.exData = d; render(); }
  } catch (e) { showError(e); }
}

// ---- Body ----

function bodyTab() {
  return el('section', { class: 'card' },
    empty('user', 'No body measurements', 'CalmFit doesn\'t record body weight, measurements or photos, so there is nothing to chart here. Your strength progress is in Overview and Exercises.'));
}

// ---- Screen ----

const TABS = [['overview', 'Overview'], ['exercises', 'Exercises'], ['body', 'Body']];

function render() {
  if (!st || document.body.dataset.route !== 'progress') return;
  const y = window.scrollY;
  const body = st.tab === 'overview' ? [overviewTiles(), strengthCard(), consistencyCard(), volumeCard(), reviewSection(), recentSection(), shareSection(st.review)]
    : st.tab === 'exercises' ? (st.ex ? exerciseDetail() : exerciseList())
      : bodyTab();
  screen(
    el('header', { class: 'page-head' }, el('h1', {}, 'Progress'), el('p', { class: 'muted' }, 'Every number here comes from sets you logged.')),
    el('div', { class: 'ptabs' }, seg(TABS, st.tab, v => { st.tab = v; render(); window.scrollTo(0, 0); }, 'Progress section')),
    body);
  window.scrollTo(0, y);
}

export default async function progress(app) {
  const [ov, review, recs, recent] = await Promise.all([
    api('GET', '/progress/overview'),
    api('GET', '/review/weekly'),
    api('GET', '/records').catch(() => ({ records: [] })),
    api('GET', `/workouts/recent?limit=${RECENT_PAGE}`).catch(() => ({ workouts: [] })),
  ]);
  st = { app, tab: 'overview', ov, review, date: null, currentStart: review.week_start, // the server's current week (Asia/Kolkata)
    today: todayLocal(), card: null,
    records: recs.records, recent: recent.workouts, recentMore: recent.workouts.length === RECENT_PAGE, openWorkout: null,
    allTrends: false, ex: null, exData: null, metric: 'best', range: 'all', q: '' };
  if (app.progressFocus === 'records') {
    app.progressFocus = null;
    st.tab = 'exercises';
  }
  render();
}

// dated is shortDate with the year added for dates outside the current year.
function dated(date) {
  return shortDate(date, Number(todayLocal().slice(0, 4)));
}

// todayLocal is today's date in the server's zone, for the chart ranges.
function todayLocal() {
  return new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' });
}
