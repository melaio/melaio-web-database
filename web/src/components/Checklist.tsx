import { useState, type ReactNode } from "react";

/** Checkboxes over names, with a filter, All and None; picked undefined = all of them. In a form, none of it submits. */
export function Checklist({ names, picked, onChange, extra, autoFocus = true }: { names: string[]; picked?: string[]; onChange(next?: string[]): void; extra?: ReactNode; autoFocus?: boolean }) {
  const [q, setQ] = useState("");
  const on = new Set(picked ?? names);
  const shown = q ? names.filter((n) => n.toLowerCase().includes(q.trim().toLowerCase())) : names;
  const put = (next: Set<string>) => onChange(next.size === names.length && names.every((n) => next.has(n)) ? undefined : names.filter((n) => next.has(n)));
  const toggle = (n: string) => { const s = new Set(on); if (s.has(n)) s.delete(n); else s.add(n); put(s); };
  return (
    <>
      <input className="input" autoFocus={autoFocus} value={q} placeholder="Filter…" spellCheck={false} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} />
      <div className="dbx-pop-acts">
        <button type="button" className="btn ghost xs" onClick={() => put(new Set([...on, ...shown]))}>{q ? "Check shown" : "All"}</button>
        <button type="button" className="btn ghost xs" onClick={() => put(new Set([...on].filter((n) => !shown.includes(n))))}>{q ? "Uncheck shown" : "None"}</button>
        {extra}
      </div>
      <div className="dbx-pop-list">
        {shown.map((n) => <label key={n} className="dbx-pop-row"><input type="checkbox" checked={on.has(n)} onChange={() => toggle(n)} /><span className="ellipsis">{n}</span></label>)}
        {!shown.length && <div className="faint">No match.</div>}
      </div>
    </>
  );
}
