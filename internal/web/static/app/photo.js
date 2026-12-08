// Plate photo → macros (D68): the pure parts, so node --test can check them. The server is the
// authority (it recomputes totals and score on save); this only keeps the sheet live while editing.

// Mirrors platephoto.Score: 65 points for protein (30 g target), 35 for fiber (10 g target).
export const PROTEIN_TARGET_G = 30;
export const FIBER_TARGET_G = 10;

export function plateScore(proteinG, fiberG) {
  const part = (g, target, weight) => (g > 0 && Number.isFinite(g) ? Math.min(g / target, 1) * weight : 0);
  return Math.round(part(proteinG, PROTEIN_TARGET_G, 65) + part(fiberG, FIBER_TARGET_G, 35));
}

const round1 = v => Math.round(v * 10) / 10;
const MACROS = ['calories', 'protein_g', 'carbs_g', 'fat_g', 'fiber_g'];

// scaleItem returns base (the model's item) at a new weight: every macro scales by grams / base.grams.
// The portion text becomes "N g" once the weight differs from the estimate.
export function scaleItem(base, grams, name = base.name) {
  const g = Math.max(0, Math.min(3000, Number(grams) || 0));
  const f = base.grams > 0 ? g / base.grams : 0;
  const out = { name: String(name).trim() || base.name, portion: g === base.grams ? base.portion : `${round1(g)} g`, grams: round1(g) };
  for (const k of MACROS) out[k] = round1(base[k] * f);
  return out;
}

// totals sums the items (rounded like the server) and adds the score.
export function totals(items) {
  const t = Object.fromEntries(MACROS.map(k => [k, 0]));
  for (const it of items) for (const k of MACROS) t[k] += it[k] || 0;
  for (const k of MACROS) t[k] = round1(t[k]);
  return { ...t, score: plateScore(t.protein_g, t.fiber_g) };
}

// fitSize is the canvas size for a photo: the long edge at most max px, aspect kept, never upscaled.
export function fitSize(w, h, max = 1024) {
  const s = Math.min(1, max / Math.max(w, h));
  return { w: Math.max(1, Math.round(w * s)), h: Math.max(1, Math.round(h * s)) };
}
