// Focus mode: hides the frame around a table's rows (the breadcrumb bar, the
// table's page bar and its footer) so the rows take the window. The choice is
// kept in this browser, like the light or dark look (lib/theme.ts).
import { useSyncExternalStore } from "react";

const KEY = "melaio.focus";

function read(): boolean {
  try { return localStorage.getItem(KEY) === "on"; } catch { return false; }
}

let focus = read();
const subs = new Set<() => void>();

/** Marks <html> so the stylesheet hides the bars (styles/db-only.css). */
function apply() {
  if (focus) document.documentElement.dataset.focus = "on";
  else delete document.documentElement.dataset.focus;
}
apply();

export function setFocus(on: boolean) {
  focus = on;
  apply();
  try { localStorage.setItem(KEY, on ? "on" : "off"); } catch { /* private mode: this page only */ }
  subs.forEach((f) => f());
}

export const toggleFocus = () => setFocus(!focus);

const sub = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };

/** Whether focus mode is on; a component using it redraws when it changes. */
export const useFocus = (): boolean => useSyncExternalStore(sub, () => focus);
