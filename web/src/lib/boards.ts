// SCR-DBW-BOARDS (spec P3, FR-P3.3): the dashboard screen's pure helpers — the
// filter values a tile runs with, the grid's bounds and the time filter's format.
// Kept apart from screens/Boards.tsx so scripts/test-boards.mjs can load them.
import type { DBBoardFilter, DBBoardTile } from "./types";

export type Values = Record<string, string>;

/** The grid's columns (the server checks the same: internal/api/boards.go). */
export const COLS = 12;

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** A time filter's value as the Scripts get it ("2026-12-14 09:30:00"), and back for the input. */
export const timeOut = (v: string) => (/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(v) ? v.replace("T", " ") + ":00" : v.replace("T", " "));
export const timeIn = (v: string) => v.replace(" ", "T").slice(0, 16);

/** A filter's value now: the one the viewer set, else the dashboard's. */
export const valueOf = (f: DBBoardFilter, values: Values) => values[f.name] ?? f.value ?? "";

/** The filters a tile's Script uses, with their values: the tile runs again only when this changes (US-P3.3.2 AC3). */
export function paramsKey(t: DBBoardTile, filters: DBBoardFilter[], values: Values): string {
  const out: Values = {};
  for (const p of t.params ?? []) {
    const f = filters.find((x) => x.name === p);
    if (f) { const v = valueOf(f, values); out[p] = f.kind === "time" ? timeOut(v) : v; }
  }
  return JSON.stringify(out);
}

/** A tile kept on the grid: at least 1×1, inside the 12 columns. */
export function fitTile(t: DBBoardTile): DBBoardTile {
  const w = clamp(t.w, 1, COLS);
  return { ...t, w, x: clamp(t.x, 0, COLS - w), h: clamp(t.h, 1, 12), y: clamp(t.y, 0, 200) };
}

/** Where a new tile goes: under all the others, half the width. */
export const nextPlace = (tiles: DBBoardTile[]) => ({ x: 0, y: tiles.reduce((m, t) => Math.max(m, t.y + t.h), 0), w: 6, h: 4 });
