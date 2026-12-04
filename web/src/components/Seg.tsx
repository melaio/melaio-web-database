import type { ReactNode } from "react";

/** A small segmented control: one option on at a time. */
export function Seg<T extends string>({ value, options, onChange }: { value: T; options: { v: T; label: ReactNode; title?: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="seg">
      {options.map((o) => <button type="button" key={o.v} className={o.v === value ? "on" : ""} title={o.title} onClick={() => onChange(o.v)}>{o.label}</button>)}
    </div>
  );
}
