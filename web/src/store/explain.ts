// The Explain tool's plan: pasted there, or run from a Database query tab
// (Explain). Kept across restarts.
import { create } from "zustand";
import type { Dbms } from "../lib/explain";
import { isWebRuntime } from "../lib/util";
import { useApp } from "./shell";

/** Where a plan came from: a Database query tab's statement. */
export interface ExplainFrom { conn: string; sql: string; analyze?: boolean }

interface ExplainState {
  /** The tab stays in the tab bar once opened, until it's closed. */
  open: boolean;
  dbms: Dbms;
  text: string;
  from?: ExplainFrom;
  set(p: Partial<Pick<ExplainState, "open" | "dbms" | "text" | "from">>): void;
  /** Shows a plan in the Explain tool. */
  show(dbms: Dbms, text: string, from?: ExplainFrom): void;
}

const KEY = "melaio:explain";
type Kept = Partial<Pick<ExplainState, "open" | "dbms" | "text" | "from">>;
const kept: Kept = (() => { try { return JSON.parse(localStorage.getItem(KEY) || "{}") as Kept; } catch { return {}; } })();

export const useExplain = create<ExplainState>((set) => ({
  open: !!kept.open,
  dbms: kept.dbms ?? "postgres",
  text: kept.text ?? "",
  from: kept.from,
  set: (p) => set(p),
  show(dbms, text, from) {
    // The Explain screen is the desktop app's; here the plan stays in its result.
    if (isWebRuntime()) {
      useApp.getState().notify("The Explain map is only in the Melaio desktop app — the plan stays in this result.");
      return;
    }
    set({ open: true, dbms, text, from });
    useApp.getState().go({ kind: "explain" });
  },
}));

useExplain.subscribe((s, p) => {
  if (s.open === p.open && s.dbms === p.dbms && s.text === p.text && s.from === p.from) return;
  // a huge plan stays for the session only
  try { localStorage.setItem(KEY, JSON.stringify({ open: s.open, dbms: s.dbms, text: s.text.length > 1_000_000 ? "" : s.text, from: s.from } satisfies Kept)); } catch { /* storage full */ }
});
