// The connections this account may use: melaio-web-db's /api/connections, shown by
// the Database tool as its tree (kind "db").
import { create } from "zustand";
import { api } from "../lib/ipc";
import type { VaultChange, VaultEntry, VaultField, VaultKind } from "../lib/types";
import { useApp } from "./shell";

interface VaultState {
  list: VaultEntry[];
  loaded: boolean;
  load(): Promise<void>;
  save(entry: Partial<VaultEntry> & { kind: VaultKind }, change?: VaultChange): Promise<VaultEntry>;
  remove(id: string): Promise<void>;
}

export const useVault = create<VaultState>((set, get) => ({
  list: [],
  loaded: false,
  async load() {
    try {
      const list = await api.vaultList();
      set({ list, loaded: true });
    } catch (e) {
      set({ loaded: true });
      useApp.getState().fail(e);
    }
  },
  async save(entry, change = {}) {
    const out = await api.vaultSave({ entry, change });
    await get().load();
    return out;
  },
  async remove(id) {
    await api.vaultDelete(id);
    await get().load();
  },
}));

export const byKind = (l: VaultEntry[], k: VaultKind) => l.filter((e) => e.kind === k);

export const hostLabel = (e: { user?: string; host?: string; port?: number }) => `${e.user ? e.user + "@" : ""}${e.host ?? ""}${e.port && e.port !== 22 ? ":" + e.port : ""}`;

/** Copies (the browser's clipboard), saying so; a refusal is the app's error toast. */
export async function copyText(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text);
    useApp.getState().notify(`Copied ${what}`);
  } catch (e) {
    useApp.getState().fail(e);
  }
}

/** A fingerprint in a line: its start and end, the middle left out. */
export const shortPrint = (fp?: string) => (!fp ? "" : fp.length > 22 ? fp.slice(0, 13) + "…" + fp.slice(-4) : fp);

/** Copies a value, then clears the clipboard after 30 s (a secret doesn't stay there). */
export async function copyCleared(s: string, what: string) {
  try {
    await navigator.clipboard.writeText(s);
    useApp.getState().notify(`Copied ${what} — cleared from the clipboard in 30 s`);
    setTimeout(() => { void navigator.clipboard.writeText("").catch(() => undefined); }, 30_000);
  } catch (e) {
    useApp.getState().fail(e);
  }
}

/** Reads a secret from the server only to copy it: it never comes back into the page. */
export async function copySecret(id: string, field: VaultField, what: string, as: (s: string) => string = (s) => s) {
  try {
    await copyCleared(as(await api.vaultSecret(id, field)), what);
  } catch (e) {
    useApp.getState().fail(e);
  }
}
