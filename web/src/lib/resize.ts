// Drag-to-resize helpers: panel widths (sidebar, right panel) and the
// side-by-side diff split. A panel's size is kept in Settings.layout2.sizes (US-P60.2.4/AC2); the
// other sizes persist per viewer in localStorage.
import type React from "react";
import type { PanelWs } from "./workspaces";

export function dragX(e: React.PointerEvent, onMove: (dx: number) => void, onEnd?: () => void, axis: "x" | "y" = "x") {
  if (e.button !== 0) return;
  e.preventDefault();
  e.stopPropagation();
  const x0 = axis === "x" ? e.clientX : e.clientY;
  document.body.classList.add("resizing", axis === "x" ? "resizing-x" : "resizing-y");
  const move = (ev: PointerEvent) => onMove((axis === "x" ? ev.clientX : ev.clientY) - x0);
  const up = () => {
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    document.body.classList.remove("resizing", "resizing-x", "resizing-y");
    onEnd?.();
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", up);
}

export const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

export function loadNum(key: string, def: number): number {
  try { const v = Number(localStorage.getItem(key)); return Number.isFinite(v) && v > 0 ? v : def; } catch { return def; }
}
export function saveNum(key: string, v: number) {
  try { localStorage.setItem(key, String(Math.round(v * 1000) / 1000)); } catch { /* storage unavailable */ }
}

// ---------- panel widths (CSS vars on :root) ----------
export const PANELS = {
  side: { key: "gitmama:w-side", cssVar: "--w-side", def: 280, min: 180, max: 560 },
  ctx: { key: "gitmama:w-ctx", cssVar: "--w-ctx", def: 380, min: 260, max: 2400 },
  // Portrait layout: the right panel docks below the content; this is its height.
  ctxh: { key: "gitmama:h-ctx", cssVar: "--h-ctx", def: 380, min: 140, max: 1400 },
  // The AI workspace keeps its own, narrower panels: the chat is the point there.
  aiSide: { key: "gitmama:w-ai-side", cssVar: "--w-ai-side", def: 200, min: 160, max: 480 },
  aiCtx: { key: "gitmama:w-ai-ctx", cssVar: "--w-ai-ctx", def: 280, min: 220, max: 2400 },
  codeSide: { key: "gitmama:w-code-side", cssVar: "--w-code-side", def: 280, min: 180, max: 560 },
  codeCtx: { key: "gitmama:w-code-ctx", cssVar: "--w-code-ctx", def: 380, min: 260, max: 2400 },
  testSide: { key: "gitmama:w-test-side", cssVar: "--w-test-side", def: 280, min: 180, max: 560 },
  testCtx: { key: "gitmama:w-test-ctx", cssVar: "--w-test-ctx", def: 380, min: 260, max: 2400 },
  docsSide: { key: "gitmama:w-docs-side", cssVar: "--w-docs-side", def: 280, min: 180, max: 560 },
  docsCtx: { key: "gitmama:w-docs-ctx", cssVar: "--w-docs-ctx", def: 380, min: 260, max: 2400 },
  gitSide: { key: "gitmama:w-git-side", cssVar: "--w-git-side", def: 280, min: 180, max: 560 },
  gitCtx: { key: "gitmama:w-git-ctx", cssVar: "--w-git-ctx", def: 380, min: 260, max: 2400 },
} as const;
export type Panel = keyof typeof PANELS;

/** Default size when the user hasn't dragged the edge: proportional to the window, within sensible bounds. */
function autoSize(p: Panel): number {
  const w = window.innerWidth;
  // ~227px on a 14" laptop (1512px), 200px at 1280px, up to 320px on a big display.
  if (p === "side") return clamp(Math.round(w * 0.15), 200, 320);
  // ~302px on a 14" laptop, up to 420px on a big display: the content stays the focus.
  if (p === "ctx") return clamp(Math.round(w * 0.2), 280, 420);
  // ~181px / ~272px on a 14" laptop.
  if (p === "aiSide") return clamp(Math.round(w * 0.12), 170, 240);
  if (p === "aiCtx") return clamp(Math.round(w * 0.18), 240, 340);
  // Every other workspace's sidebar and right panel start where the shared ones do.
  if (p.endsWith("Side")) return clamp(Math.round(w * 0.15), 200, 320);
  if (p.endsWith("Ctx")) return clamp(Math.round(w * 0.2), 280, 420);
  return PANELS[p].def;
}
/** Each panel's key in Settings.layout2.sizes. */
const SIZE_KEY: Record<Panel, string> = {
  side: "sidebar", ctx: "right", ctxh: "bottom", aiSide: "ai.sidebar", aiCtx: "ai.right",
  codeSide: "code.sidebar", codeCtx: "code.right", testSide: "test.sidebar", testCtx: "test.right",
  docsSide: "docs.sidebar", docsCtx: "docs.right", gitSide: "git.sidebar", gitCtx: "git.right",
};
/** The sidebar a right panel leaves room for (P93): its workspace's own, or the shared one. */
const SIDE_OF: Partial<Record<Panel, Panel>> = { ctx: "side", aiCtx: "aiSide", codeCtx: "codeSide", testCtx: "testSide", docsCtx: "docsSide", gitCtx: "gitSide" };
/** The panel a workspace's sidebar or right panel is sized as (P93); a screen outside one uses the shared pair. */
export const sidePanel = (ws?: PanelWs): Panel => (ws ? `${ws}Side` as Panel : "side");
export const ctxPanel = (ws?: PanelWs): Panel => (ws ? `${ws}Ctx` as Panel : "ctx");
const ALL = Object.keys(PANELS) as Panel[];
// The sizes the settings keep, once they are loaded (followSizes). Until then localStorage's copy of them from the
// last run sizes the panels, so they don't jump when the app opens.
let saved: Record<string, number> | undefined;
let write: ((key: string, share: number | null) => void) | undefined;
const cached = (p: Panel): number | undefined => {
  try { const raw = localStorage.getItem(PANELS[p].key), v = Number(raw); return raw !== null && Number.isFinite(v) && v > 0 ? v : undefined; } catch { return undefined; }
};
const cache = (p: Panel, share: number | undefined) => {
  try { if (share === undefined) localStorage.removeItem(PANELS[p].key); else localStorage.setItem(PANELS[p].key, String(share)); } catch { /* storage unavailable */ }
};
/** A panel's kept size: the settings', or before they load localStorage's copy. */
const kept = (p: Panel): number | undefined => (saved ? saved[SIZE_KEY[p]] : cached(p));
// A dragged size is saved as a share of the window (its height for the bottom panel), so a panel
// sized on a maximised window keeps its proportion when the app next opens in a smaller one.
const extent = (p: Panel) => (p === "ctxh" ? window.innerHeight : window.innerWidth);
function storedSize(p: Panel): number {
  const v = kept(p) ?? PANELS[p].def;
  return v <= 1 ? v * extent(p) : v; // above 1: pixels saved by an older build
}
export function panelWidth(p: Panel): number { return kept(p) === undefined ? autoSize(p) : storedSize(p); }
/** Keeps a panel's size (a share of the window; undefined: the app sizes it again) — in the settings, and in localStorage's copy. */
function keepSize(p: Panel, share: number | undefined) {
  const v = share === undefined ? undefined : Math.round(share * 10000) / 10000; // fine enough to give back the same pixel
  cache(p, v);
  if (saved) { saved = { ...saved }; if (v === undefined) delete saved[SIZE_KEY[p]]; else saved[SIZE_KEY[p]] = v; }
  write?.(SIZE_KEY[p], v ?? null);
}
/** The panels follow Settings.layout2.sizes (lib/layout calls this when the settings load and when the sizes change);
 *  to: where a dragged size is saved. The first time, with settings that keep no size yet, the sizes an older build
 *  kept in localStorage are returned, for the caller to save: they move into the settings. */
export function followSizes(sizes: Record<string, number> | undefined, to: (key: string, share: number | null) => void): Record<string, number> | undefined {
  write = to;
  if (!saved && !sizes) {
    const old: Record<string, number> = {};
    for (const p of ALL) {
      const v = cached(p);
      const share = v === undefined ? 0 : Math.round((v <= 1 ? v : v / extent(p)) * 1000) / 1000;
      if (share > 0 && share < 1) old[SIZE_KEY[p]] = share;
    }
    if (Object.keys(old).length) { saved = old; return old; }
  }
  saved = { ...sizes };
  for (const p of ALL) cache(p, saved[SIZE_KEY[p]]);
  applyPanelWidths();
  return undefined;
}
export function setPanelWidth(p: Panel, w: number, persist = false) {
  const c = PANELS[p];
  const v = clamp(Math.round(w), c.min, c.max);
  document.documentElement.style.setProperty(c.cssVar, v + "px");
  if (persist && extent(p) > 0) keepSize(p, v / extent(p));
  return v;
}
export function applyPanelWidths() {
  setPanelWidth("side", panelWidth("side"));
  setPanelWidth("ctx", panelWidth("ctx"));
  setPanelWidth("ctxh", panelWidth("ctxh"));
  setPanelWidth("aiSide", panelWidth("aiSide"));
  setPanelWidth("aiCtx", panelWidth("aiCtx"));
  for (const p of ["codeSide", "codeCtx", "testSide", "testCtx", "docsSide", "docsCtx", "gitSide", "gitCtx"] as const) setPanelWidth(p, panelWidth(p));
}
// Every panel follows the window (1280px laptop … 2560px display): an unsized one by autoSize,
// a dragged one by its saved share.
let rt = 0;
window.addEventListener("resize", () => { clearTimeout(rt); rt = window.setTimeout(applyPanelWidths, 100); });

/** Pointer handler for a panel edge. `dir` is +1 when dragging right grows the panel. */
export function startPanelDrag(e: React.PointerEvent, p: Panel, dir: 1 | -1) {
  const w0 = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue(PANELS[p].cssVar)) || panelWidth(p);
  let last = w0;
  // Keep at least 160px for the content above a bottom panel.
  // Keep room for the content next to a side panel (the right one can take most of the window).
  const sideOf = SIDE_OF[p];
  const side = () => (sideOf && !document.querySelector(".window.side-hidden") ? Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue(PANELS[sideOf].cssVar)) || 0 : 0);
  const max = p === "ctxh" ? () => window.innerHeight - 38 - 44 - 24 - 160 : sideOf ? () => window.innerWidth - side() - 240 : () => Infinity;
  // A click on the edge without moving it isn't a resize: don't save a width for it.
  let moved = false;
  dragX(e, (dx) => { if (dx !== 0) moved = true; last = setPanelWidth(p, Math.min(w0 + dir * dx, max())); }, () => { if (moved) setPanelWidth(p, last, true); }, p === "ctxh" ? "y" : "x");
}
/** A panel wider (or taller) by `by` pixels, kept like a dragged edge: the keyboard's way to resize (US-P60.2.4/AC3). */
export function nudgePanel(p: Panel, by: number) {
  const now = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue(PANELS[p].cssVar)) || panelWidth(p);
  return setPanelWidth(p, Math.min(now + by, extent(p) - 240), true);
}
export function resetPanel(p: Panel) {
  keepSize(p, undefined);
  setPanelWidth(p, autoSize(p));
}
