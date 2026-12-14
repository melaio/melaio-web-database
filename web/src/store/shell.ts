// The app's own state, cut down to what the Database screen and the server's
// administration need: the screen on show, toasts and the yes/no dialog.
import { createContext } from "react";
import { create, type StoreApi } from "zustand";
import { pathOf, routeOf } from "../lib/route";

/** The screens this server has: the Database workspace and its administration. */
export type View =
  | { kind: "db"; conn?: string; tab?: string }
  | { kind: "dbadmin"; tab?: "users" | "roles" | "connections" | "transforms" | "audit" }
  | { kind: "boards"; id?: string }
  | { kind: "share"; token: string }
  | { kind: "shares" }
  | { kind: "explain" }
  | { kind: "net"; target?: string }
  | { kind: "settings"; section?: string }
  | { kind: "welcome" };

/** A button on a toast ("Show in Finder", "Open"…). */
export interface ToastAction { label: string; run(): void }
export interface Toast { msg: string; err?: boolean; error?: unknown; ms?: number; actions?: ToastAction[] }

/** An in-app yes/no; resolve(true) on the primary button. */
export interface ConfirmDialog {
  kind: "confirm"; title: string; body?: string | string[]; code?: string[]; ok: string; cancel?: string; danger?: boolean; above?: boolean; resolve(yes: boolean): void;
}
export interface ConfirmOptions { title: string; body?: string | string[]; code?: string[]; ok: string; cancel?: string; danger?: boolean; above?: boolean }

export interface AppState {
  view: View;
  toast?: Toast;
  dialog: ConfirmDialog | null;
  go(v: View): void;
  notify(msg: string, actions?: ToastAction[], ms?: number): void;
  fail(e: unknown): void;
  confirm(o: ConfirmOptions): Promise<boolean>;
  setDialog(d: ConfirmDialog | null): void;
  clearToast(): void;
}

const errText = (e: unknown): string => (e instanceof Error ? e.message : typeof e === "string" ? e : String(e ?? "Something went wrong."));

export const useApp = create<AppState>((set) => ({
  view: routeOf(location.pathname, location.hash),
  dialog: null,
  go: (view) => {
    set({ view });
    const path = pathOf(view);
    if (path && location.pathname + location.search + location.hash !== path) history.pushState(null, "", path);
  },
  notify: (msg, actions, ms) => set({ toast: { msg, actions, ms } }),
  fail: (e) => set({ toast: { msg: errText(e), err: true, error: e } }),
  // Answering closes the dialog: without this the overlay stays up and blocks what comes next (a typed name, the grid).
  confirm: (o) => new Promise<boolean>((resolve) => set({ dialog: { kind: "confirm", ...o, resolve: (yes) => { set({ dialog: null }); resolve(yes); } } })),
  setDialog: (dialog) => set({ dialog }),
  clearToast: () => set({ toast: undefined }),
}));

/** The Database tool's split panes: one pane here (nothing opens beside it). */
export const usePanes = create<{ stores: StoreApi<AppState>[]; focus: number; active?: string }>(() => ({ stores: [useApp], focus: 0 }));
export const PaneCtx = createContext<StoreApi<AppState> | null>(null);
