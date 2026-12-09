// A drag handle on a right panel's left edge: dragging it resizes the panel (double-click: back to its default).
// The width is a CSS variable on :root (--w-<name>-panel), so every panel of one kind shares it; it is kept in localStorage.
import type React from "react";
import { useEffect } from "react";
import { clamp, dragX, loadNum, saveNum } from "../lib/resize";

const MIN = 260;
const ROOM = 240; // what the content next to the panel keeps
const varOf = (name: string) => `--w-${name}-panel`;
const keyOf = (name: string) => `dbs:w-${name}-panel`;

function apply(name: string, w?: number) {
  const s = document.documentElement.style;
  if (w === undefined) s.removeProperty(varOf(name));
  else s.setProperty(varOf(name), Math.round(w) + "px");
}

const maxOf = (panel: HTMLElement) => Math.max(MIN, (panel.parentElement?.clientWidth ?? window.innerWidth) - ROOM);

export function PanelEdge({ name }: { name: string }) {
  useEffect(() => {
    const w = loadNum(keyOf(name), 0);
    if (w > 0) apply(name, w);
  }, [name]);
  const start = (e: React.PointerEvent<HTMLDivElement>) => {
    const panel = e.currentTarget.parentElement;
    if (!panel) return;
    const w0 = panel.getBoundingClientRect().width, max = maxOf(panel);
    let w = w0, moved = false;
    dragX(e, (dx) => { if (dx !== 0) moved = true; w = clamp(w0 - dx, MIN, max); apply(name, w); }, () => { if (moved) saveNum(keyOf(name), w); });
  };
  const reset = () => {
    apply(name);
    try { localStorage.removeItem(keyOf(name)); } catch { /* storage unavailable */ }
  };
  const onKey = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const panel = e.currentTarget.parentElement;
    if (!panel) return;
    if (e.key === "Home") { e.preventDefault(); reset(); return; }
    const by = e.key === "ArrowLeft" ? 24 : e.key === "ArrowRight" ? -24 : 0;
    if (!by) return;
    e.preventDefault();
    const w = clamp(panel.getBoundingClientRect().width + by, MIN, maxOf(panel));
    apply(name, w);
    saveNum(keyOf(name), w);
  };
  return (
    <div className="panel-edge" role="separator" aria-orientation="vertical" aria-label="Resize the panel" tabIndex={0}
      title="Drag to resize — double-click resets" onPointerDown={start} onDoubleClick={reset} onKeyDown={onKey} />
  );
}
