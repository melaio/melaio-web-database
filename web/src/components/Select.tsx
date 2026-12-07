// A select drawn by the app: a native <select> opens a plain system menu (on macOS)
// that matches nothing else here, so this is a button and a list of its own. Rows may
// carry an icon and a hint; a long list gets a filter at its top.
// Keyboard: ↑ ↓ to move, ↩ (Space too, without a filter) to pick, Esc or Tab to close.
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Icon } from "./Icon";

export interface SelectOption { value: string; label: string; icon?: ReactNode; hint?: string; disabled?: boolean; /** the row's tooltip */ title?: string }

/** Past this many options the list gets a filter. */
const FILTER_AT = 12;

type SelectProps = {
  value: string; options: SelectOption[]; onChange(value: string): void;
  disabled?: boolean; className?: string; style?: CSSProperties; title?: string; ariaLabel?: string; id?: string; sm?: boolean; autoFocus?: boolean;
  multi?: { values: string[]; onChange(values: string[]): void };
  /** A filter at the list's top however short it is; the label shown while no option has the value; open the list when it mounts. */
  filter?: boolean; placeholder?: string; autoOpen?: boolean;
};

/**
 * A Select of several values: a row toggles and the list stays open; the row whose
 * value is "" stands for none picked ("All …") and clears the others.
 */
export function MultiSelect({ values, onChange, ...rest }: Omit<SelectProps, "value" | "onChange" | "multi"> & { values: string[]; onChange(values: string[]): void }) {
  return <Select {...rest} value="" onChange={() => {}} multi={{ values, onChange }} />;
}

export function Select({ value, options, onChange, disabled, className, style, title, ariaLabel, id, sm, autoFocus, multi, filter: filterOn, placeholder, autoOpen }: SelectProps) {
  const [open, setOpen] = useState(false);
  const [cur, setCur] = useState(0);
  const [q, setQ] = useState("");
  const [at, setAt] = useState<{ left: number; top: number; width: number; up: boolean }>();
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const inp = useRef<HTMLInputElement>(null);
  const on = (v: string) => (multi ? (v === "" ? !multi.values.length : multi.values.includes(v)) : v === value);
  const picked = multi ? options.filter((o) => o.value !== "" && on(o.value)) : [];
  const sel = picked[0] ?? options.find((o) => on(o.value));
  const label = picked.length > 1 ? `${picked[0].label} +${picked.length - 1}` : sel?.label ?? (placeholder || value);
  const anyIcon = options.some((o) => o.icon != null);
  const filter = !!filterOn || options.length > FILTER_AT;
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const shown = words.length
    ? options.filter((o) => { const t = (o.label + " " + (o.hint ?? "")).toLowerCase(); return words.every((w) => t.includes(w)); })
    : options;

  const show = () => {
    const b = btn.current?.getBoundingClientRect();
    if (!b) return;
    const up = b.bottom + 260 > window.innerHeight && b.top > window.innerHeight - b.bottom;
    setAt({ left: b.left, top: up ? b.top - 4 : b.bottom + 4, width: b.width, up });
    setQ("");
    setCur(Math.max(0, options.findIndex((o) => on(o.value))));
    setOpen(true);
  };
  const close = () => { setOpen(false); btn.current?.focus(); };
  const pick = (o?: SelectOption) => {
    if (!o || o.disabled) return;
    if (multi && o.value !== "") { multi.onChange(on(o.value) ? multi.values.filter((v) => v !== o.value) : [...multi.values, o.value]); return; }
    close();
    if (multi) { if (multi.values.length) multi.onChange([]); return; }
    if (o.value !== value) onChange(o.value);
  };
  useEffect(() => {
    if (!open) return;
    const off = () => setOpen(false);
    const down = (e: MouseEvent) => { const t = e.target as Node; if (!pop.current?.contains(t) && !btn.current?.contains(t)) off(); };
    const scroll = (e: Event) => { if (!pop.current?.contains(e.target as Node)) off(); };
    window.addEventListener("mousedown", down, true);
    window.addEventListener("blur", off);
    window.addEventListener("resize", off);
    document.addEventListener("scroll", scroll, true);
    return () => {
      window.removeEventListener("mousedown", down, true);
      window.removeEventListener("blur", off);
      window.removeEventListener("resize", off);
      document.removeEventListener("scroll", scroll, true);
    };
  }, [open]);
  // The list opens from the button's left edge and may be wider than it: near the window's
  // right edge (a select in a popover or the right panel) it would run off screen — pull it back in.
  useLayoutEffect(() => {
    const m = pop.current;
    if (!open || !at || !m) return;
    const left = Math.max(8, Math.min(at.left, window.innerWidth - 8 - m.offsetWidth));
    if (left !== at.left) setAt({ ...at, left });
  }, [open, at]);
  useLayoutEffect(() => { if (open && filter) inp.current?.focus(); }, [open, filter]);
  useEffect(() => { if (autoOpen && !disabled) show(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => { if (open) pop.current?.querySelector(".cur")?.scrollIntoView({ block: "nearest" }); }, [open, cur]);

  const step = (d: number) => {
    if (!shown.length) return;
    let i = cur;
    for (let n = 0; n < shown.length; n++) { i = (i + d + shown.length) % shown.length; if (!shown[i].disabled) break; }
    setCur(i);
  };
  const onKey = (e: KeyboardEvent) => {
    if (!open) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter" || e.key === " ") { e.preventDefault(); show(); }
      return;
    }
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); step(1); }
    else if (e.key === "ArrowUp") { e.preventDefault(); step(-1); }
    else if (e.key === "Enter" || (e.key === " " && !filter)) { e.preventDefault(); e.stopPropagation(); pick(shown[cur]); }
    else if (e.key === "Tab") setOpen(false);
  };

  return (
    <>
      <button ref={btn} id={id} type="button" className={"input ui-select" + (sm ? " sm" : "") + (className ? " " + className : "")} style={style}
        disabled={disabled} title={title} aria-label={ariaLabel} aria-haspopup="listbox" aria-expanded={open} data-value={multi ? multi.values.join(",") : value} autoFocus={autoFocus}
        onClick={() => (open ? setOpen(false) : show())} onKeyDown={onKey}>
        {sel?.icon}
        <span className="ui-select-l ellipsis">{label}</span>
        <Icon name="chevD" size={10} />
      </button>
      {open && at && createPortal(
        // A popover holding the select closes on a mousedown outside it: the list (on the body) keeps its own to itself.
        <div ref={pop} className="ui-select-menu" role="listbox" tabIndex={-1} aria-label={ariaLabel} aria-multiselectable={multi ? true : undefined} onMouseDown={(e) => e.stopPropagation()}
          style={{ left: at.left, minWidth: at.width, ...(at.up ? { bottom: window.innerHeight - at.top } : { top: at.top }) }}>
          {filter && <input ref={inp} className="input sm ui-select-q" value={q} spellCheck={false} placeholder={`Filter ${options.length}…`}
            onChange={(e) => { setQ(e.target.value); setCur(0); }} onKeyDown={onKey} />}
          {shown.map((o, i) => (
            <button key={o.value} type="button" role="option" aria-selected={on(o.value)} disabled={o.disabled} data-value={o.value} title={o.title}
              className={(i === cur ? "cur" : "") + (on(o.value) ? " on" : "")}
              onMouseDown={(e) => e.preventDefault()} onMouseEnter={() => setCur(i)} onClick={() => pick(o)}>
              {o.icon ?? (anyIcon && <span className="ui-select-blank" />)}
              <span className="ellipsis">{o.label}</span>
              {o.hint && <span className="faint ui-select-h">{o.hint}</span>}
              {on(o.value) && <Icon name="check" size={11} />}
            </button>
          ))}
          {!shown.length && <div className="hint ui-select-none">Nothing matches.</div>}
        </div>, document.body)}
    </>
  );
}
