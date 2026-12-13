// Display settings: the interface's text size and sidebar spacing, the result grid's font,
// line, row and widest column, the SQL editor's join suggestions (US-P113.2.1) and SQL suggestions (US-P113.4.1), and the account's own
// SQL snippets (US-P113.6.1). One dialog, opened from the account menu and from a grid's settings button. Everything is kept in this browser.
import { useEffect, useId, useState, type CSSProperties, type KeyboardEvent } from "react";
import { Dialog } from "../screens/ssh/parts";
import { DB_GRID_DEFAULT, dbGridConfig, useDB, type DBGridConfig } from "../store/db";
import { dropSnippet, putSnippet, snippetId, snippetProblem, suggestOf, type KeywordCase, type SqlSnippet } from "../lib/sqltables";
import { Seg } from "./Seg";
import {
  TEXT_SIZE_DEFAULT, TEXT_SIZE_MAX, TEXT_SIZE_MIN, TREE_SPACING_DEFAULT, TREE_SPACING_MAX, TREE_SPACING_MIN,
  applyTextSize, applyTreeSpacing, getTextSize, getTreeSpacing, setTextSize, setTreeSpacing,
} from "../lib/textsize";

/** One setting: a slider and the number beside it (typed values apply once they are in range). */
function Setting({ label, hint, value, min, max, step, unit = "px", onChange }: {
  label: string; hint?: string; value: number; min: number; max: number; step: number; unit?: string; onChange(v: number): void;
}) {
  const id = useId();
  const [text, setText] = useState(String(value));
  useEffect(() => { setText(String(value)); }, [value]);
  return (
    <div className="dispcfg-row">
      <label className="dispcfg-lbl" htmlFor={id}>{label}{hint && <small>{hint}</small>}</label>
      <input id={id} type="range" min={min} max={max} step={step} value={value} onChange={(e) => onChange(Number(e.target.value))} />
      <span className="dispcfg-num">
        <input className="input mono" type="number" aria-label={label} min={min} max={max} step={step} value={text}
          onChange={(e) => {
            const v = e.target.value, n = Number(v);
            setText(v);
            if (v !== "" && n >= min && n <= max) onChange(n);
          }}
          onBlur={() => setText(String(value))} />
        {unit}
      </span>
    </div>
  );
}

type GridVars = CSSProperties & Record<"--dbx-grid-font" | "--dbx-grid-line" | "--dbx-grid-row", string>;

/** My snippets (US-P113.6.1): the signed-in account's own SQL snippets, kept in this browser under that account. Saved as they change,
 *  apart from the dialog's Save: the SQL editor's next completion has them (a deleted one at once gone). */
function MySnippets() {
  const list = useDB((s) => s.snippets);
  const [form, setForm] = useState<SqlSnippet>();
  const save = (next: SqlSnippet[]) => useDB.getState().setSnippets(next);
  const put = (p: Partial<SqlSnippet>) => setForm((f) => f && { ...f, ...p });
  const problem = form ? snippetProblem(form, list, form.id) : undefined;
  const touched = !!form && !!(form.name || form.prefix || form.body);
  // Enter in a field doesn't submit the dialog
  const noSubmit = (e: KeyboardEvent) => { if (e.key === "Enter") e.preventDefault(); };
  return (
    <section className="dispcfg-sec" data-sql-snippets>
      <h4>My snippets</h4>
      <div className="dispcfg-lbl" style={{ marginBottom: 6 }}><small>Typed by their prefix in the SQL editor, before the built-in snippets; {"${name}"} marks a field Tab goes to. Kept in this browser for your account, saved as you change them.</small></div>
      {list.map((s) => (
        <div key={s.id} className="dispcfg-row" data-snippet={s.prefix}>
          <span className="dispcfg-lbl"><code>{s.prefix}</code><small>{s.name}</small></span>
          <div style={{ gridColumn: "2 / -1", display: "flex", gap: 6 }}>
            <button type="button" className="btn" onClick={() => setForm(s)}>Edit</button>
            <button type="button" className="btn" aria-label={`Delete ${s.name}`} onClick={() => { save(dropSnippet(list, s.id)); if (form?.id === s.id) setForm(undefined); }}>Delete</button>
          </div>
        </div>
      ))}
      {!list.length && !form && <div className="dispcfg-lbl"><small>None yet.</small></div>}
      {form ? (
        <div style={{ display: "grid", gap: 6 }} data-snippet-form>
          <div style={{ display: "flex", gap: 6 }}>
            <input className="input" style={{ flex: 1, minWidth: 0 }} placeholder="Name" aria-label="Snippet name" value={form.name} onKeyDown={noSubmit} onChange={(e) => put({ name: e.target.value })} />
            <input className="input mono" style={{ width: 140 }} placeholder="Prefix" aria-label="Snippet prefix" value={form.prefix} onKeyDown={noSubmit} onChange={(e) => put({ prefix: e.target.value.trim() })} />
          </div>
          <textarea className="input mono" rows={5} spellCheck={false} placeholder={"SELECT ${*}\nFROM ${table}"} aria-label="Snippet text" value={form.body} onChange={(e) => put({ body: e.target.value })} />
          {touched && problem && <div role="alert" style={{ color: "var(--danger, #d33)", fontSize: 12 }}>{problem}</div>}
          <div style={{ display: "flex", gap: 6 }}>
            <button type="button" className="btn primary" disabled={!!problem} onClick={() => { save(putSnippet(list, form)); setForm(undefined); }}>Save snippet</button>
            <button type="button" className="btn" onClick={() => setForm(undefined)}>Cancel</button>
          </div>
        </div>
      ) : <div><button type="button" className="btn" onClick={() => setForm({ id: snippetId(), name: "", prefix: "", body: "" })}>Add snippet</button></div>}
    </section>
  );
}

export function DisplaySettingsDialog({ onClose }: { onClose(): void }) {
  const [text, setText] = useState(getTextSize);
  const [tree, setTree] = useState(getTreeSpacing);
  const [grid, setGrid] = useState<Required<DBGridConfig>>(() => dbGridConfig(useDB.getState().config));
  const [join, setJoin] = useState(() => useDB.getState().config.sqlJoin !== false);
  const [sug, setSug] = useState(() => suggestOf(useDB.getState().config.sqlSuggest));
  // The interface shows the picks at once; closing puts back what is saved (Save has saved them first).
  useEffect(() => { applyTextSize(text); }, [text]);
  useEffect(() => { applyTreeSpacing(tree); }, [tree]);
  useEffect(() => () => { applyTextSize(); applyTreeSpacing(); }, []);

  const putGrid = (p: DBGridConfig) => setGrid((g) => dbGridConfig({ grid: { ...g, ...p } }));
  const save = () => {
    setTextSize(text);
    setTreeSpacing(tree);
    useDB.getState().setGridConfig(grid);
    useDB.getState().setSqlJoin(join);
    useDB.getState().setSqlSuggest(sug);
    onClose();
  };
  const reset = () => { setText(TEXT_SIZE_DEFAULT); setTree(TREE_SPACING_DEFAULT); setGrid(DB_GRID_DEFAULT); setJoin(true); setSug(suggestOf()); };
  const vars: GridVars = { "--dbx-grid-font": `${grid.fontSize}px`, "--dbx-grid-line": `${grid.lineHeight}px`, "--dbx-grid-row": `${grid.rowHeight}px` };

  return (
    <Dialog title="Display settings" sub="Text size and spacing, kept in this browser" plain className="dispcfg-dlg" onClose={onClose} onSubmit={save}
      foot={<><button type="button" className="btn ghost" onClick={reset}>Reset</button><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary">Save</button></>}>
      <div className="dispcfg">
        <section className="dispcfg-sec">
          <h4>Interface</h4>
          <Setting label="Text size" hint="Menus, sidebar, forms, editors" value={text} min={TEXT_SIZE_MIN} max={TEXT_SIZE_MAX} step={0.5} onChange={setText} />
          <Setting label="Sidebar spacing" hint="Above and below each tree row" value={tree} min={TREE_SPACING_MIN} max={TREE_SPACING_MAX} step={1} onChange={setTree} />
        </section>
        <section className="dispcfg-sec">
          <h4>Result grid</h4>
          <Setting label="Font size" value={grid.fontSize} min={10} max={20} step={0.5} onChange={(v) => putGrid({ fontSize: v })} />
          <Setting label="Line height" value={grid.lineHeight} min={16} max={32} step={1} onChange={(v) => putGrid({ lineHeight: v })} />
          <Setting label="Row height" hint="At least the line height + 10" value={grid.rowHeight} min={24} max={56} step={1} onChange={(v) => putGrid({ rowHeight: v })} />
          <Setting label="Max column width" hint="The widest a column opens at; drag its edge for more" value={grid.maxColWidth} min={160} max={1200} step={20} onChange={(v) => putGrid({ maxColWidth: v })} />
          <div className="dbx-gridcfg-preview" style={vars}>
            <div className="dbx-grid-wrap">
              <table className="dbx-grid fixed">
                <colgroup><col style={{ width: 52 }} /><col style={{ width: 116 }} /><col style={{ width: 164 }} /><col /></colgroup>
                <thead><tr><th className="rn">#</th><th>id</th><th>name</th><th className="fill" /></tr></thead>
                <tbody>
                  <tr><td className="rn">1</td><td className="num">1024</td><td>database_result</td><td className="fill" /></tr>
                  <tr><td className="rn">2</td><td className="num">1025</td><td>customer_events</td><td className="fill" /></tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>
        <section className="dispcfg-sec">
          <h4>SQL editor</h4>
          <label className="dispcfg-row">
            <span className="dispcfg-lbl">Join suggestions<small>Join conditions from foreign keys after ON / WHERE</small></span>
            <input type="checkbox" style={{ justifySelf: "start", accentColor: "var(--brand)" }} checked={join} onChange={(e) => setJoin(e.target.checked)} />
          </label>
          <label className="dispcfg-row">
            <span className="dispcfg-lbl">Auto-show<small>Suggestions open as you type; off: only with Ctrl+Space</small></span>
            <input type="checkbox" style={{ justifySelf: "start", accentColor: "var(--brand)" }} checked={sug.autoShow} onChange={(e) => setSug({ ...sug, autoShow: e.target.checked })} />
          </label>
          <div className="dispcfg-row">
            <span className="dispcfg-lbl">Keyword case<small>How inserted keywords are written</small></span>
            <div style={{ gridColumn: "2 / -1" }}>
              <Seg<KeywordCase> value={sug.keywordCase} onChange={(v) => setSug({ ...sug, keywordCase: v })}
                options={[{ v: "upper", label: "UPPER" }, { v: "lower", label: "lower" }, { v: "preserve", label: "As typed" }]} />
            </div>
          </div>
          <label className="dispcfg-row">
            <span className="dispcfg-lbl">Qualify table names<small>schema.table for a table outside the default schema</small></span>
            <input type="checkbox" style={{ justifySelf: "start", accentColor: "var(--brand)" }} checked={sug.qualify} onChange={(e) => setSug({ ...sug, qualify: e.target.checked })} />
          </label>
        </section>
        <MySnippets />
      </div>
    </Dialog>
  );
}
