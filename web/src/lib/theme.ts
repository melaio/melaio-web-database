// The interface's light or dark look. The choice is kept in this browser and
// shared with the login page (public/login.html reads the same key before its
// first paint), so every signed-in user can pick the look they read best.
import { useSyncExternalStore } from "react";

export type Theme = "light" | "dark";

const KEY = "melaio.theme";
const LEGACY = "melaio.login.theme";

function read(): Theme {
  try {
    const v = localStorage.getItem(KEY) ?? localStorage.getItem(LEGACY);
    if (v === "light" || v === "dark") return v;
  } catch { /* storage off: the default */ }
  return "dark"; // the look this server has always had
}

let theme: Theme = read();
const subs = new Set<() => void>();

/** Puts the look on <html>; index.html and login.html do the same before their first paint. */
export function applyTheme(t: Theme = theme) {
  document.documentElement.dataset.theme = t;
}

/** Sets the look at once and for the next visit. */
export function setTheme(t: Theme) {
  theme = t;
  applyTheme(t);
  try { localStorage.setItem(KEY, t); } catch { /* private mode: this page only */ }
  subs.forEach((f) => f());
}

export function toggleTheme() {
  setTheme(theme === "dark" ? "light" : "dark");
}

const sub = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };

/** The look in use; a component using it redraws when it changes. */
export const useTheme = (): Theme => useSyncExternalStore(sub, () => theme);
