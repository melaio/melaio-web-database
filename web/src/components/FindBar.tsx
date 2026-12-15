// The ⌘F bar shared by the Database result and a share link's page: matches highlighted in place (the CSS Custom
// Highlight API), ↵ / ⌘G the next, ⇧↵ / ⇧⌘G the one before; searched again as what is on screen changes.
import { useEffect, useRef, useState } from "react";
import { Icon } from "./Icon";
import { useHotkey } from "../lib/hotkeys";
import { findRanges, highlights, Highlight } from "../lib/search";

export type FindQ = { q: string; cs: boolean };
const MAX_HITS = 5000;

export function FindBar({ root, scope, within, skip, placeholder = "Find", f, set, focus }: {
  /** The element searched (looked up each time: it may change with scope). */
  root(): Element | null;
  /** When it changes (another tab, another view), the search starts again from the first match. */
  scope?: unknown;
  within?: string;
  skip?: string;
  placeholder?: string;
  f: FindQ;
  set(f?: FindQ): void;
  /** Bumped by ⌘F again: back to the box. */
  focus: number;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [hits, setHits] = useState<Range[]>([]);
  const [at, setAt] = useState(0);
  const [tick, setTick] = useState(0); // what is on screen changed
  const [nav, setNav] = useState(0);
  const jump = useRef(false); // scroll to the current match once found
  useEffect(() => { input.current?.focus(); input.current?.select(); }, [focus]);
  // Results load, pages turn, documents open, cells are edited: search again.
  useEffect(() => {
    const p = root();
    if (!p) return;
    let raf = 0;
    const mo = new MutationObserver(() => { cancelAnimationFrame(raf); raf = requestAnimationFrame(() => setTick((t) => t + 1)); });
    mo.observe(p, { childList: true, subtree: true, characterData: true });
    return () => { mo.disconnect(); cancelAnimationFrame(raf); };
  }, [scope]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { setAt(0); jump.current = true; }, [f.q, f.cs, scope]);
  useEffect(() => {
    const p = root();
    const list = p && f.q ? findRanges(p, f.q, { cs: f.cs, within, skip, max: MAX_HITS }) : [];
    setHits(list);
    setAt((a) => Math.min(a, Math.max(0, list.length - 1)));
  }, [f.q, f.cs, scope, tick]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const reg = highlights(), H = Highlight(), cur = hits[at];
    if (reg && H) {
      reg.set("dbx-find", new H(...hits));
      if (cur) { const c = new H(cur); c.priority = 1; reg.set("dbx-find-cur", c); } else reg.delete("dbx-find-cur");
    }
    if (cur && jump.current) { jump.current = false; cur.startContainer.parentElement?.scrollIntoView({ block: "center", inline: "nearest" }); }
  }, [hits, at, nav]);
  useEffect(() => () => { highlights()?.delete("dbx-find"); highlights()?.delete("dbx-find-cur"); }, []);
  const step = (d: 1 | -1) => {
    if (!hits.length) return;
    jump.current = true;
    setAt((a) => (a + d + hits.length) % hits.length);
    setNav((n) => n + 1);
  };
  useHotkey((k, ev) => {
    if (k !== "find-next" && k !== "find-prev") return;
    ev.preventDefault();
    step(k === "find-next" ? 1 : -1);
  });
  return (
    <div className="dbx-find">
      <Icon name="search" size={12} />
      <input ref={input} className="input" placeholder={placeholder} value={f.q} spellCheck={false}
        onChange={(e) => set({ ...f, q: e.target.value })}
        onKeyDown={(e) => {
          if (e.key === "Enter") { e.preventDefault(); step(e.shiftKey ? -1 : 1); }
          if (e.key === "Escape") { e.stopPropagation(); set(undefined); }
        }} />
      <span className="dbx-find-n">{!f.q ? "" : hits.length ? `${at + 1} of ${hits.length >= MAX_HITS ? MAX_HITS.toLocaleString() + "+" : hits.length.toLocaleString()}` : "No results"}</span>
      <button className={"btn ghost xs" + (f.cs ? " on" : "")} title="Match case" onClick={() => set({ ...f, cs: !f.cs })}>Aa</button>
      <button className="btn ghost xs icon" title="Previous match (⇧↵)" disabled={!hits.length} onClick={() => step(-1)}><Icon name="chevU" size={12} /></button>
      <button className="btn ghost xs icon" title="Next match (↵)" disabled={!hits.length} onClick={() => step(1)}><Icon name="chevD" size={12} /></button>
      <button className="btn ghost xs icon" title="Close (Esc)" onClick={() => set(undefined)}><Icon name="x" size={12} /></button>
    </div>
  );
}
