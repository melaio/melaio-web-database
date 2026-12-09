// Display settings: the interface's text size and sidebar spacing, and the result grid's font,
// line, row and widest column. One dialog, opened from the account menu and from a grid's
// settings button. Everything is kept in this browser.
import { useEffect, useId, useState, type CSSProperties } from "react";
import { Dialog } from "../screens/ssh/parts";
import { DB_GRID_DEFAULT, dbGridConfig, useDB, type DBGridConfig } from "../store/db";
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

export function DisplaySettingsDialog({ onClose }: { onClose(): void }) {
  const [text, setText] = useState(getTextSize);
  const [tree, setTree] = useState(getTreeSpacing);
  const [grid, setGrid] = useState<Required<DBGridConfig>>(() => dbGridConfig(useDB.getState().config));
  // The interface shows the picks at once; closing puts back what is saved (Save has saved them first).
  useEffect(() => { applyTextSize(text); }, [text]);
  useEffect(() => { applyTreeSpacing(tree); }, [tree]);
  useEffect(() => () => { applyTextSize(); applyTreeSpacing(); }, []);

  const putGrid = (p: DBGridConfig) => setGrid((g) => dbGridConfig({ grid: { ...g, ...p } }));
  const save = () => {
    setTextSize(text);
    setTreeSpacing(tree);
    useDB.getState().setGridConfig(grid);
    onClose();
  };
  const reset = () => { setText(TEXT_SIZE_DEFAULT); setTree(TREE_SPACING_DEFAULT); setGrid(DB_GRID_DEFAULT); };
  const vars: GridVars = { "--dbx-grid-font": `${grid.fontSize}px`, "--dbx-grid-line": `${grid.lineHeight}px`, "--dbx-grid-row": `${grid.rowHeight}px` };

  return (
    <Dialog title="Display settings" sub="Text size and spacing, kept in this browser" plain onClose={onClose} onSubmit={save}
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
      </div>
    </Dialog>
  );
}
