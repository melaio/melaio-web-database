// JSON as it is read: pretty-printed text with its keys, strings, numbers, booleans and null in their own colours.
// Tokens are rendered as text nodes (no innerHTML), so values from a database can't inject markup.
import { useMemo } from "react";
import { MASKED } from "../lib/share";

// A string (and the colon after it when it is a key), a literal, a number, or punctuation.
const TOKEN = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false)\b|\b(null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|([{}[\],])/g;
const MASKED_JSON = JSON.stringify(MASKED);

type Tok = { text: string; cls?: string; title?: string };

function tokens(src: string): Tok[] {
  const out: Tok[] = [];
  let last = 0;
  for (const m of src.matchAll(TOKEN)) {
    const at = m.index ?? 0;
    if (at > last) out.push({ text: src.slice(last, at) });
    if (m[1] !== undefined) {
      if (m[2] !== undefined) {
        out.push({ text: m[1], cls: "json-key" }, { text: m[2], cls: "json-punct" });
      } else if (m[1] === MASKED_JSON) {
        out.push({ text: m[1], cls: "json-masked", title: "Blurred by the sharer: its values were never sent" });
      } else {
        out.push({ text: m[1], cls: "json-str" });
      }
    } else if (m[3] !== undefined) out.push({ text: m[3], cls: "json-bool" });
    else if (m[4] !== undefined) out.push({ text: m[4], cls: "json-null" });
    else if (m[5] !== undefined) out.push({ text: m[5], cls: "json-num" });
    else out.push({ text: m[6], cls: "json-punct" });
    last = at + m[0].length;
  }
  if (last < src.length) out.push({ text: src.slice(last) });
  return out;
}

/** text: JSON already pretty-printed (JSON.stringify(v, null, 2)). */
export function JsonView({ text, className = "dbx-text" }: { text: string; className?: string }) {
  const toks = useMemo(() => tokens(text), [text]);
  return (
    <pre className={className + " json-view"}>
      {toks.map((t, i) => (t.cls ? <span key={i} className={t.cls} title={t.title}>{t.text}</span> : t.text))}
    </pre>
  );
}
