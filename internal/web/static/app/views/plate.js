// Plate check (spec "Plate check"): after each of 3 meals, tap Protein ✓ and Fiber ✓. Shown as a
// daily score %, with the streak of good plate days. No grams, no calories, no guilt.
import { api, ApiError } from '../api.js';
import { el, screen, showError, ring, sheet, toast, busy } from '../ui.js';
import { icon } from '../icons.js';
import { weekday, friendly } from '../format.js';
import { scaleItem, totals, fitSize } from '../photo.js';

const MEALS = [['breakfast', 'Breakfast', 'sun'], ['lunch', 'Lunch', 'bowl'], ['dinner', 'Dinner', 'moon']];

let st = null; // {summary, quota, quick}

function toggle(meal, field) {
  const today = st.summary.today;
  const before = today.meals[meal] || { protein: false, fiber: false };
  const after = { ...before, [field]: !before[field] };
  today.meals[meal] = after; // show the tap at once
  render();
  api('PUT', `/plate/${today.date}/${meal}`, after)
    .then(async () => { st.summary = await api('GET', '/plate'); render(); }) // score + streak from the server
    .catch(e => { today.meals[meal] = before; render(); showError(e); });
}

function mealRow([meal, label, ic]) {
  const m = st.summary.today.meals[meal] || { protein: false, fiber: false };
  const btn = (field, text) => el('button', { type: 'button', class: `check ${field}` + (m[field] ? ' on' : ''),
    'aria-pressed': String(!!m[field]), 'aria-label': `${text} at ${label.toLowerCase()}`, onclick: () => toggle(meal, field) }, m[field] ? icon('check', 16) : null, text);
  return el('div', { class: 'meal m-' + meal }, el('span', { class: 'meal-name' }, el('span', { class: 'meal-ico', 'aria-hidden': 'true' }, icon(ic, 18)), label),
    el('div', { class: 'meal-checks' }, btn('protein', 'Protein'), btn('fiber', 'Fiber')));
}

function render() {
  if (!st || document.body.dataset.route !== 'plate') return;
  const { today, streak, days, good_day_min } = st.summary;
  screen(
    el('header', { class: 'page-head' }, el('h1', {}, 'Nutrition'), el('p', { class: 'muted' }, 'One question after each meal: protein and fiber on the plate?')),
    el('div', { class: 'rule', 'aria-label': 'The food rule: protein plus fiber, no calories, no grams' },
      el('span', { class: 'rule-chip' }, el('span', { class: 'chk' }, icon('check', 14)), 'Protein'),
      el('span', { class: 'rule-chip f' }, el('span', { class: 'chk' }, icon('check', 14)), 'Fiber'),
      el('s', {}, 'Calories'), el('s', {}, 'Grams')),
    el('section', { class: 'card plate-card' },
      el('div', { class: 'plate-top' },
        ring(today.logged ? today.percent / 100 : 0, 96, el('div', { class: 'ring-num' }, today.logged ? today.percent + '%' : '–'), el('div', { class: 'ring-of' }, 'today')),
        el('div', {},
          el('div', { class: 'label' }, 'Plate check'),
          el('div', { class: 'plate-state' }, today.good ? 'Good plate day ✓' : today.logged ? 'Keep going' : 'Tap after each meal'),
          el('div', { class: 'muted tiny' }, `Protein matters most: ${good_day_min} of ${today.max} points makes a good plate day.`))),
      MEALS.map(mealRow)),
    photoCard(),
    quickCard(),
    el('section', { class: 'card' },
      el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Your week'),
        streak > 0 ? el('div', { class: 'streak on' }, icon('flame', 16), `${streak} good ${streak === 1 ? 'day' : 'days'} in a row`) : null),
      el('div', { class: 'dots' }, days.map(d => el('div', { class: 'dot' + (d.good ? ' good' : d.logged ? ' logged' : '') },
        el('span', { class: 'dot-day' }, weekday(d.date)),
        el('span', { class: 'dot-val' }, d.logged ? d.percent + '%' : '·')))),
      el('p', { class: 'muted small' }, 'A day you skip doesn\'t break your streak.')),
    el('a', { class: 'card lib-card p-lav', href: '/guide/protein' },
      el('span', { class: 'quick-ico' }, icon('book', 20)),
      el('div', {}, el('strong', {}, 'Veg protein guide'), el('div', { class: 'muted small' }, 'What counts as protein? Paneer, soya, dal, curd and whey: practical portions.')),
      icon('next', 20)));
}

export default async function plate() {
  const [summary, quota, quick] = await Promise.all([api('GET', '/plate'),
    api('GET', '/plate/photo/quota').catch(() => null), api('GET', '/plate/quick').catch(() => null)]);
  st = { summary, quota, quick };
  render();
}

// ---- Quick add (D69): chips, one tap per serving, no photo ----

let quickBusy = false;
let lastAdd = null; // {food, timer}: the "Undo" line under the chips
function quickStep(food, n) {
  const f = st.quick.foods.find(x => x.id === food);
  if (quickBusy || (n < 0 && f.count === 0)) return;
  quickBusy = true;
  f.count += n; // show the tap at once
  clearTimeout(lastAdd && lastAdd.timer);
  lastAdd = n > 0 ? { food, timer: setTimeout(() => { lastAdd = null; render(); }, 5000) } : null;
  render();
  api(n > 0 ? 'POST' : 'DELETE', `/plate/quick/${food}`)
    .then(d => { st.quick = d; })
    .catch(e => { f.count -= n; lastAdd = null; showError(e); })
    .finally(() => { quickBusy = false; render(); });
}

// chip: tap adds one; a long press (or right click) removes one.
function quickChip(f) {
  let held = null, longPressed = false;
  const start = () => { longPressed = false; held = setTimeout(() => { longPressed = true; quickStep(f.id, -1); }, 550); };
  const stop = () => clearTimeout(held);
  return el('button', { type: 'button', class: 'qchip' + (f.count ? ' on' : ''),
    'aria-label': `${f.name}: ${f.count} today. Tap to add ${f.unit}; long press to remove one.`,
    onpointerdown: start, onpointerup: stop, onpointerleave: stop, onpointercancel: stop,
    oncontextmenu: e => { e.preventDefault(); },
    onclick: () => { if (!longPressed) quickStep(f.id, 1); } },
    f.count ? null : el('span', { class: 'qchip-plus', 'aria-hidden': 'true' }, '+'),
    f.short || f.name, f.count ? el('span', { class: 'qchip-n' }, '×' + f.count) : null);
}

function quickCard() {
  const q = st.quick;
  if (!q || !q.foods.length) return null;
  const f = lastAdd && q.foods.find(x => x.id === lastAdd.food);
  return el('section', { class: 'card quick-card' },
    el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Quick add'),
      q.totals.protein_g > 0 ? el('div', { class: 'quick-total' }, `Today ${fmt(q.totals.protein_g)} g protein`) : null),
    el('div', { class: 'qchips' }, q.foods.map(quickChip)),
    f ? el('div', { class: 'quick-undo', role: 'status' },
      el('span', {}, `Added ${f.unit} ${f.short ? f.short.toLowerCase() : ''}: +${fmt(f.per.protein_g)} g protein`),
      el('button', { type: 'button', class: 'ghost', onclick: () => quickStep(f.id, -1) }, 'Undo'))
      : el('div', { class: 'muted tiny' }, 'Tap to add one serving. Long press to remove one.'));
}

// ---- Plate photo → macros (D68) ----

function quotaLine(q) {
  if (!q || !q.enabled) return 'Not available right now';
  return q.left > 0 ? `${q.left} of ${q.limit} photos left today` : 'No photos left today. More tomorrow.';
}

function photoCard() {
  const q = st.quota;
  if (!q) return null; // quota didn't load: hide the card rather than offer something that may fail
  const input = el('input', { type: 'file', accept: 'image/jpeg,image/png,image/webp,image/*', capture: 'environment', hidden: true,
    onchange: () => { const f = input.files && input.files[0]; input.value = ''; if (f) analyse(f); } });
  const off = !q.enabled || q.left <= 0;
  return [input, el('button', { type: 'button', class: 'card lib-card photo-card' + (off ? ' off' : ''), 'aria-disabled': String(off),
    onclick: () => (off ? toast(q.enabled ? friendly({ code: 'photo_daily_limit' }) : friendly({ code: 'photo_unavailable' })) : input.click()) },
    el('span', { class: 'quick-ico' }, icon('camera', 22)),
    el('div', {}, el('strong', {}, 'Snap your plate'),
      el('div', { class: 'muted small' }, 'Protein, fiber and calories from one photo.'),
      el('div', { class: 'photo-left' }, quotaLine(q))),
    icon('next', 20))];
}

// shrink draws the photo at most 1024 px on its long edge and encodes it as JPEG 0.8 (~100–200 KB).
async function shrink(file) {
  let src;
  try {
    src = await createImageBitmap(file, { imageOrientation: 'from-image' });
  } catch {
    src = await new Promise((ok, bad) => {
      const img = new Image();
      img.onload = () => ok(img);
      img.onerror = () => bad(new ApiError(415, 'unsupported_image'));
      img.src = URL.createObjectURL(file);
    });
  }
  const { w, h } = fitSize(src.width, src.height);
  const c = document.createElement('canvas');
  c.width = w; c.height = h;
  c.getContext('2d').drawImage(src, 0, 0, w, h);
  if (src.close) src.close();
  const blob = await new Promise(ok => c.toBlob(ok, 'image/jpeg', 0.8));
  if (!blob) throw new ApiError(415, 'unsupported_image');
  return blob;
}

// upload posts the image as the raw body; errors carry the server's code (and quota / note).
async function upload(blob) {
  let r;
  try {
    r = await fetch('/plate/photo', { method: 'POST', headers: { 'Content-Type': 'image/jpeg' }, body: blob, credentials: 'same-origin' });
  } catch {
    throw new ApiError(0, 'network', 'network error');
  }
  const data = await r.json().catch(() => ({}));
  if (data && data.quota) st.quota = data.quota;
  if (!r.ok) {
    if (r.status === 401) window.dispatchEvent(new Event('calmfit:signedout'));
    const e = new ApiError(r.status, data.error || 'http_' + r.status);
    e.note = data.note;
    throw e;
  }
  return data;
}

async function analyse(file) {
  const preview = URL.createObjectURL(file); // shown while waiting; never leaves the phone except the upload
  const s = sheet('Your plate', el('div', { class: 'photo-wait' },
    el('img', { class: 'photo-prev', src: preview, alt: 'Your plate photo' }),
    el('div', { class: 'spinner', 'aria-hidden': 'true' }),
    el('p', { class: 'muted', role: 'status' }, 'Reading your plate… this takes a few seconds.')), { onClose: () => URL.revokeObjectURL(preview) });
  try {
    const res = await upload(await shrink(file));
    render();
    s.body.replaceChildren(resultView(res, s));
  } catch (e) {
    console.warn(e);
    render(); // the quota line may have changed
    const msg = e.code === 'not_food' ? friendly(e) + (e.note ? ` (${e.note})` : '') : friendly(e);
    s.body.replaceChildren(el('div', { class: 'photo-wait' },
      el('img', { class: 'photo-prev dim', src: preview, alt: '' }),
      el('p', { class: 'photo-err', role: 'alert' }, msg),
      st.quota && st.quota.enabled ? el('p', { class: 'muted small' }, quotaLine(st.quota)) : null,
      el('button', { type: 'button', class: 'btn-secondary', onclick: s.close }, 'OK')));
  }
}

// resultView: macros up top (protein and fiber biggest), then each item with editable name and grams.
function resultView(res, s) {
  const base = res.result.items.map(it => ({ ...it }));
  const edits = base.map(it => ({ name: it.name, grams: it.grams }));
  const current = () => base.map((b, i) => scaleItem(b, edits[i].grams, edits[i].name));
  const summary = el('div');
  const paint = () => {
    const t = totals(current().filter(it => it.grams > 0));
    summary.replaceChildren(
      el('div', { class: 'photo-top' },
        ring(t.score / 100, 84, el('div', { class: 'ring-num' }, String(t.score)), el('div', { class: 'ring-of' }, 'score')),
        el('div', { class: 'macro-big' },
          el('div', { class: 'mb p' }, el('span', { class: 'mb-v' }, fmt(t.protein_g) + ' g'), el('span', { class: 'mb-l' }, 'Protein')),
          el('div', { class: 'mb f' }, el('span', { class: 'mb-v' }, fmt(t.fiber_g) + ' g'), el('span', { class: 'mb-l' }, 'Fiber')))),
      el('div', { class: 'macro-small' }, `${Math.round(t.calories)} kcal · Carbs ${fmt(t.carbs_g)} g · Fat ${fmt(t.fat_g)} g`));
    const cur = current();
    rows.forEach((r, i) => { r.line.textContent = itemLine(cur[i]); r.portion.textContent = cur[i].portion; r.row.classList.toggle('gone', !(edits[i].grams > 0)); });
  };
  const rows = base.map((b, i) => {
    const line = el('div', { class: 'muted tiny' });
    const portion = el('span', { class: 'pi-portion' }, b.portion);
    const row = el('div', { class: 'photo-item' },
      el('input', { type: 'text', class: 'pi-name', value: b.name, maxlength: '80', 'aria-label': 'Food name',
        oninput: e => { edits[i].name = e.target.value; } }),
      el('label', { class: 'pi-g' },
        el('input', { type: 'number', inputmode: 'decimal', min: '0', max: '3000', step: '5', value: String(b.grams), 'aria-label': `Grams of ${b.name}`,
          oninput: e => { edits[i].grams = Number(e.target.value) || 0; paint(); } }), 'g'),
      el('div', { class: 'pi-meta' }, portion, line),
      el('button', { type: 'button', class: 'icon-btn pi-del', 'aria-label': `Remove ${b.name}`,
        onclick: () => { edits[i].grams = 0; row.querySelector('input[type=number]').value = '0'; paint(); } }, icon('trash', 18)));
    return { row, line, portion };
  });
  paint();
  const conf = res.result.confidence;
  const save = el('button', { type: 'button', class: 'btn-primary photo-save', onclick: e => busy(e.currentTarget, async () => {
    const items = current().filter(it => it.grams > 0);
    if (!items.length) { toast('Keep at least one item.'); return; }
    try {
      await api('PUT', `/plate/photo/${res.id}`, { items });
      toast('Meal saved');
      s.close();
    } catch (err) { showError(err); }
  }) }, 'Save meal');
  return el('div', { class: 'photo-result' },
    summary,
    el('p', { class: 'photo-disc' }, 'Estimates from photo, may be ±20–30%. Edit if needed.'),
    el('div', { class: 'label' }, 'On your plate', conf ? el('span', { class: 'conf c-' + conf }, conf + ' confidence') : null),
    rows.map(r => r.row),
    res.result.note ? el('p', { class: 'photo-note' }, icon('leaf', 16), res.result.note) : null,
    el('p', { class: 'muted tiny' }, quotaLine(st.quota)),
    save);
}

const fmt = v => String(Math.round(v * 10) / 10);
const itemLine = it => `${Math.round(it.calories)} kcal · P ${fmt(it.protein_g)} · F ${fmt(it.fiber_g)} · C ${fmt(it.carbs_g)} · Fat ${fmt(it.fat_g)}`;
