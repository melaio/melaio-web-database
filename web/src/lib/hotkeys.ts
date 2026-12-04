// Global keyboard shortcuts. Screens subscribe with useHotkey(); keys typed into
// inputs are ignored except for the ⌘ combos.
import { createContext, useContext, useEffect, useRef, useSyncExternalStore } from "react";
import { Events } from "@wailsio/runtime";

export type Hotkey =
  | "next-hunk" | "prev-hunk" | "next-file" | "prev-file" | "viewed" | "comment"
  | "trace" | "submit" | "escape" | "open" | "settings" | "refresh" | "sync" | "history" | "ws-ai" | "ws-code" | "ws-test" | "ws-git" | "ws-docs" | "doc-edit" | "back" | "forward"
  | "symbols" | "ws-symbols" | "commands" | "quick-open" | "branches" | "save" | "ask-ai" | "switch" | "find" | "find-next" | "find-prev" | "search-repo" | "close-tab" | "zoom-in" | "zoom-out" | "zoom-reset" | "toggle-side" | "terminal" | "open-file" | "new-file" | "new-tab" | "split" | "toggle-ctx" | "quick-note" | "next-tab" | "prev-tab" | "mei" | "open-scene"
  | "tree-copy" | "tree-cut" | "tree-paste" | "tree-rename" | "tree-open" | "reopen-tab" | "next-problem" | "prev-problem" | "quick-fix"
  | "pane-1" | "pane-2" | "pane-3" | "select-all" | "panel" | "explorer" | "tree-delete";

/** Where an action's keys work (US-P101.5.1): app (unset) everywhere; editor only while the focus is in the code
 *  editor (.cm-editor); terminal in a terminal (.xterm); tree in the Editor's file tree, which runs them itself
 *  (treeKeyOf). One key can do one thing in a context and another elsewhere: the context's own action wins. */
export type KeyContext = "app" | "editor" | "terminal" | "tree";
export const KEY_CONTEXTS: KeyContext[] = ["app", "editor", "terminal", "tree"];

/** One action and its key combos, like "mod+shift+t": mod is ⌘ on macOS and Ctrl elsewhere, cmd / ctrl only
 *  that key; then alt, shift, and the key last (a letter, a digit, "`", "enter", "arrowleft"…). Two combos
 *  with a space between are a chord: "mod+k v" is ⌘K then V, within CHORD_MS. */
export interface Binding {
  id: Hotkey; label: string; keys: string[];
  /** The keys in the VS Code preset (US-P101.5.3): those of specs/P101-editor-hoan-thien/keymap-vscode.md, which
   *  scripts/test-keymap-vscode.mjs keeps equal to these (US-P101.5.2). [] = None: VS Code has the key for something else. */
  vsKeys?: string[];
  menu?: boolean; /** unset: app */ scope?: KeyContext;
}

/** Every app shortcut, first match wins in a context. menu: an item of the app menu, which main.go builds from settings.keys. */
export const BINDINGS: Binding[] = [
  // Like VS Code (US-P101.5.2/AC5): ⌃` goes to the terminal (shown if hidden) and hides it from inside it; ⌘J shows / hides it.
  { id: "terminal", label: "Terminal: go to it (shown if hidden; from inside it, hide it)", keys: ["ctrl+`"], vsKeys: ["ctrl+`"] },
  { id: "panel", label: "Show / hide the terminal (a project's panel, else the Terminal tab)", keys: ["mod+j"], vsKeys: ["mod+j"] },
  // ⌘K starts VS Code's chords (⌘K W, ⌘K Z…): Search anything is ⌥⌘P there.
  { id: "switch", label: "Search anything", keys: ["mod+k"], vsKeys: ["mod+alt+p"] },
  { id: "quick-open", label: "Go to file (add :42 for a line)", keys: ["mod+p"], vsKeys: ["mod+p"] },
  { id: "commands", label: "Commands", keys: ["mod+shift+p"], vsKeys: ["mod+shift+p", "f1"] },
  // vsKeys [] (None): VS Code has the key for another command (⇧⌘N New Window, ⇧⌘M Problems…), see the table.
  { id: "quick-note", label: "Notes: jot something down (a new note, over any screen)", keys: ["mod+shift+n"], vsKeys: [] },
  { id: "mei", label: "Mei: the assistant (open / collapse)", keys: ["mod+shift+m"], vsKeys: [] },
  { id: "find", label: "Find in the diff, file, conversation or database result", keys: ["mod+f"], vsKeys: ["mod+f"] },
  { id: "find-next", label: "Next match", keys: ["mod+g"], vsKeys: ["mod+g"] },
  { id: "find-prev", label: "Previous match", keys: ["mod+shift+g"], vsKeys: ["mod+shift+g"] },
  { id: "search-repo", label: "Search in repository", keys: ["mod+shift+f"], vsKeys: ["mod+shift+f"] },
  { id: "open", label: "Open folder", keys: ["mod+o"], vsKeys: ["mod+alt+o"] },
  { id: "settings", label: "Settings", keys: ["mod+,"], vsKeys: ["mod+,"] },
  { id: "ws-ai", label: "AI workspace", keys: ["mod+1"], vsKeys: ["mod+1"] },
  { id: "ws-code", label: "Editor workspace", keys: ["mod+2"], vsKeys: ["mod+2"] },
  { id: "ws-test", label: "Test workspace", keys: ["mod+3"], vsKeys: ["mod+3"] },
  { id: "ws-docs", label: "Docs workspace", keys: ["mod+4"], vsKeys: ["mod+4"] },
  { id: "ws-git", label: "Git workspace", keys: ["mod+5"], vsKeys: ["mod+5"] },
  // In the code editor ⌘1–⌘3 pick its pane, like VS Code; anywhere else they switch workspace (US-P101.5.1).
  { id: "pane-1", label: "Code: focus the first editor pane", keys: ["mod+1"], vsKeys: ["mod+1"], scope: "editor" },
  { id: "pane-2", label: "Code: focus the second editor pane", keys: ["mod+2"], vsKeys: ["mod+2"], scope: "editor" },
  { id: "pane-3", label: "Code: focus the third editor pane (when there is one)", keys: ["mod+3"], vsKeys: ["mod+3"], scope: "editor" },
  { id: "doc-edit", label: "Docs: edit / done", keys: ["mod+e"], vsKeys: [] },
  { id: "back", label: "Back to the previous screen (Docs pages and Code jumps first; also the mouse's back button)", keys: ["alt+arrowleft", "mod+["], vsKeys: ["ctrl+-"] },
  { id: "forward", label: "Forward again (Docs pages and Code jumps first; also the mouse's forward button)", keys: ["alt+arrowright", "mod+]"], vsKeys: ["ctrl+shift+-"] },
  { id: "symbols", label: "Code: go to symbol in file", keys: ["mod+shift+o"], vsKeys: ["mod+shift+o"] },
  // ⌘T: in the code editor (focus outside the chat) a project symbol; anywhere else in a project a new conversation.
  { id: "ws-symbols", label: "New conversation (in the code editor, outside the chat: go to symbol in project)", keys: ["mod+t"], vsKeys: ["mod+t"] },
  { id: "save", label: "Code: save file", keys: ["mod+s"], vsKeys: ["mod+s"] },
  // Like VS Code (US-P101.3.2): F8 / ⇧F8 walk the Problems list from the editor.
  { id: "next-problem", label: "Code: next problem (error, warning) in the file, then the next file", keys: ["f8"], vsKeys: ["f8"] },
  { id: "prev-problem", label: "Code: previous problem", keys: ["shift+f8"], vsKeys: ["shift+f8"] },
  // ⌘. like VS Code (US-P101.4.1): the language server's quick fixes for the selection or the cursor's line.
  { id: "quick-fix", label: "Code: quick fixes for the selection or the cursor's line", keys: ["mod+."], vsKeys: ["mod+."] },
  { id: "ask-ai", label: "Code: ask AI about the selection", keys: ["mod+i"], vsKeys: ["mod+i"] },
  { id: "refresh", label: "Refresh", keys: ["mod+r"], vsKeys: ["mod+r"] },
  { id: "sync", label: "Home: sync every repository", keys: ["mod+shift+r"], vsKeys: ["mod+shift+r"] },
  { id: "history", label: "File history", keys: ["mod+shift+h"], vsKeys: [] },
  { id: "trace", label: "Trace selected lines", keys: ["mod+alt+t"], vsKeys: [] },
  // ⌘⇧T like VS Code and browsers (US-P101.2.1): the Editor and Beepost reopen their last closed tab.
  { id: "reopen-tab", label: "Reopen the last closed tab (Editor, Beepost)", keys: ["mod+shift+t"], vsKeys: ["mod+shift+t"] },
  { id: "submit", label: "Submit review", keys: ["mod+enter"], vsKeys: ["mod+enter"] },
  { id: "next-hunk", label: "Next hunk (commit in history)", keys: ["j"], vsKeys: ["j"] },
  { id: "prev-hunk", label: "Previous hunk (commit in history)", keys: ["k"], vsKeys: ["k"] },
  { id: "next-file", label: "Next file", keys: ["]"], vsKeys: ["]"] },
  { id: "prev-file", label: "Previous file", keys: ["["], vsKeys: ["["] },
  { id: "viewed", label: "Mark file as viewed", keys: ["v"], vsKeys: ["v"] },
  { id: "comment", label: "Comment on selected line", keys: ["c"], vsKeys: ["c"] },
  // ⌃Tab / ⌃⇧Tab like VS Code (US-P101.5.2/AC4): the code editor pane's tabs, Beepost's.
  { id: "next-tab", label: "Next tab (the editor pane's, Beepost's)", keys: ["ctrl+tab"], vsKeys: ["ctrl+tab"] },
  { id: "prev-tab", label: "Previous tab (the editor pane's, Beepost's)", keys: ["ctrl+shift+tab"], vsKeys: ["ctrl+shift+tab"] },
  // Like VS Code: ⌘B the sidebar, ⌥⌘B the right panel; branches on ⇧⌘B.
  { id: "toggle-side", label: "Show / hide the sidebar", keys: ["mod+b"], vsKeys: ["mod+b"] },
  { id: "toggle-ctx", label: "Show / hide the right panel (in the code editor: go to implementation)", keys: ["mod+alt+b"], vsKeys: ["mod+alt+b"] },
  { id: "branches", label: "Switch branch", keys: ["mod+shift+b"], vsKeys: [] },
  { id: "open-scene", label: "Open scene… (the app in a saved state, beside the editor)", keys: ["mod+alt+s"], vsKeys: [] },
  // With the focus in the code editor ⌘\ splits its pane, like VS Code (EditorPane); anywhere else the projects.
  { id: "split", label: "Split view with another project / separate it (in the code editor: split its pane)", keys: ["mod+\\", "mod+alt+\\"], vsKeys: ["mod+\\", "mod+alt+\\"] },
  { id: "escape", label: "Back / close", keys: ["escape"], vsKeys: ["escape"] },
  { id: "new-tab", label: "New tab (a new conversation, terminal, file… wherever you are)", keys: ["ctrl+n"], vsKeys: ["ctrl+n"] },
  // The Editor's file tree (US-P101.1.1): only while it has focus, so ⌘C / ⌘V keep copying text everywhere else.
  { id: "tree-copy", label: "File tree: copy the selected files and folders", keys: ["mod+c"], vsKeys: ["mod+c"], scope: "tree" },
  { id: "tree-cut", label: "File tree: cut the selected files and folders (paste moves them)", keys: ["mod+x"], vsKeys: ["mod+x"], scope: "tree" },
  { id: "tree-paste", label: "File tree: paste into the selected folder (also files copied in Finder)", keys: ["mod+v"], vsKeys: ["mod+v"], scope: "tree" },
  // US-P101.5.2/AC3: Enter opens (it renamed before), F2 renames; ⌫ / Delete / ⌘⌫ ask to delete, as the menu's Delete… does.
  { id: "tree-rename", label: "File tree: rename in place", keys: ["f2"], vsKeys: ["f2"], scope: "tree" },
  { id: "tree-open", label: "File tree: open the file / open or fold the folder", keys: ["enter", "mod+arrowdown", "space"], vsKeys: ["enter", "mod+arrowdown", "space"], scope: "tree" },
  { id: "tree-delete", label: "File tree: delete the selected files and folders (asks first)", keys: ["backspace", "mod+backspace", "delete"], vsKeys: ["backspace", "mod+backspace", "delete"], scope: "tree" },
  { id: "close-tab", label: "Close tab (file, then repository)", keys: ["mod+w"], vsKeys: ["mod+w"], menu: true },
  { id: "open-file", label: "Open a text file, outside a project", keys: ["mod+alt+o"], vsKeys: ["mod+o"], menu: true },
  { id: "new-file", label: "New text file", keys: ["mod+alt+n"], vsKeys: ["mod+n"], menu: true },
  { id: "zoom-in", label: "Zoom in", keys: ["mod+=", "mod+shift+="], vsKeys: ["mod+=", "mod+shift+="], menu: true },
  { id: "zoom-out", label: "Zoom out", keys: ["mod+-"], vsKeys: ["mod+-"], menu: true },
  { id: "zoom-reset", label: "Actual size", keys: ["mod+0"], vsKeys: [], menu: true },
  // Edit › Select All: the menu sends gm:select-all (selectAll below); on the page ⌘A stays the page's own.
  { id: "select-all", label: "Select all (the focused field, editor, terminal…)", keys: ["mod+a"], vsKeys: ["mod+a"], menu: true },
  // ⇧⌘E like VS Code: the Editor's file tree. Last, so a key the user gives another action too stays that action's.
  { id: "explorer", label: "Editor: show the file tree and focus it", keys: ["mod+shift+e"], vsKeys: ["mod+shift+e"] },
];

// The user's changes, per action: its whole list of combos ([] = none). They live in the core's settings
// (settings.keys), so main.go builds the app menu from them too: applyKeySettings brings them here, setKeys sends them.
type Overrides = Partial<Record<Hotkey, string[]>>;
type KeysPatch = Record<string, string[] | null>;
/** The keyboard preset (US-P101.5.3): Melaio's own keys, or VS Code's (each action's vsKeys). It lives in
 *  settings.keysPreset, beside the user's changes, so it survives a restart. */
export type KeyPreset = "melaio" | "vscode";
export const PRESET_NAMES: Record<KeyPreset, string> = { melaio: "Melaio", vscode: "VS Code" };
let preset: KeyPreset = "melaio";
let presetSaver: ((p: KeyPreset) => Promise<boolean>) | undefined;
/** Where the changes were kept before US-P101.5.1: they move to settings.keys the first time the settings load. */
const LS_KEYS = "gm:keys";
const legacy: Overrides | undefined = (() => {
  try { const v = JSON.parse(localStorage.getItem(LS_KEYS) ?? "null") as Overrides | null; return v && Object.keys(v).length ? v : undefined; } catch { return undefined; }
})();
let overrides: Overrides = legacy ?? {};
let settled = false;
let saver: ((p: KeysPatch) => Promise<boolean>) | undefined;
const subs = new Set<() => void>();

/** A context's actions: their one-key combos, and apart the chords' first and second keys. Only a chord's first
 *  key waits (CHORD_MS) for a second: every other key runs in its keydown (NFR-P101.6). */
interface Single { id: Hotkey; ctx: KeyContext; combos: Combo[] }
interface Chord { id: Hotkey; ctx: KeyContext; first: Combo; firstKey: string; second: Combo }
function byContext<T>(): Record<KeyContext, T[]> { return { app: [], editor: [], terminal: [], tree: [] }; }
let singles = byContext<Single>();
let chords = byContext<Chord>();

function compile() {
  singles = byContext<Single>();
  chords = byContext<Chord>();
  for (const b of BINDINGS) {
    if (b.id === "select-all") continue; // ⌘A on the page is the page's own; the app menu sends gm:select-all
    const ctx = b.scope ?? "app";
    const one: Combo[] = [];
    for (const k of keysOf(b.id)) {
      const [a, z, ...more] = k.trim().split(/\s+/);
      if (!a || more.length) continue;
      if (!z) one.push(parse(a));
      // A chord never starts with Enter: that's the AI prompt's send key (US-P101.5.1/AC6).
      else if (parse(a).key !== "enter") chords[ctx].push({ id: b.id, ctx, first: parse(a), firstKey: a, second: parse(z) });
    }
    singles[ctx].push({ id: b.id, ctx, combos: one });
  }
}
compile();

function changed() {
  compile();
  subs.forEach((f) => f());
}

/** An action's keys in the preset in use (US-P101.5.3): VS Code's (vsKeys), else Melaio's; [] = none. */
export function presetKeysOf(id: Hotkey): string[] {
  const b = BINDINGS.find((x) => x.id === id);
  return ((preset === "vscode" ? b?.vsKeys : b?.keys) ?? []);
}

/** An action's combos: the user's, else the preset's (US-P101.5.3). */
export function keysOf(id: Hotkey): string[] {
  return overrides[id] ?? presetKeysOf(id);
}

/** Whether an action's keys are its own (not the preset's): Settings shows "changed". An action changed back to
 *  the preset's keys is not changed, even while its change is still stored (US-P101.5.3/AC4). */
export function keyChanged(id: Hotkey): boolean {
  const base = presetKeysOf(id), keys = keysOf(id);
  return keys.length !== base.length || keys.some((k) => !base.some((x) => sameKeys(x, k)));
}

/** The store sends the changes to settings.keys with this; it answers whether the core took them. */
export function setKeySaver(f: (p: KeysPatch) => Promise<boolean>) { saver = f; }

/** The store sends the preset to settings.keysPreset with this; it answers whether the core took it. */
export function setPresetSaver(f: (p: KeyPreset) => Promise<boolean>) { presetSaver = f; }

/** The preset in use. */
export const keyPreset = () => preset;

/** Chooses the preset whole (US-P101.5.3): every action's own change stays, the rest take the new preset's keys.
 *  Shown at once; the promise says whether the core took it (a refused save comes back as it was). */
export function setPreset(p: KeyPreset): Promise<boolean> {
  if (p === preset) return Promise.resolve(true);
  preset = p;
  changed();
  return presetSaver ? presetSaver(p) : Promise.resolve(true);
}

/** settings.keys as the core holds it (loaded, saved, or shown again after a refused save): the shortcuts now. */
export function applyKeySettings(keys: Record<string, string[]> | undefined, presetName?: string) {
  const nextPreset: KeyPreset = presetName === "vscode" ? "vscode" : "melaio";
  if (!settled) {
    settled = true;
    if (legacy && !Object.keys(keys ?? {}).length) {
      // The first load since the move: the keys this browser kept go to the settings.
      preset = nextPreset;
      void saver?.(legacy as KeysPatch).then((ok) => {
        if (!ok) return;
        try { localStorage.removeItem(LS_KEYS); } catch { /* storage off */ }
      });
      return;
    }
    try { localStorage.removeItem(LS_KEYS); } catch { /* storage off */ }
  }
  const next = (keys ?? {}) as Overrides;
  if (nextPreset === preset && JSON.stringify(next) === JSON.stringify(overrides)) return;
  preset = nextPreset;
  overrides = next;
  changed();
}

/** Sets an action's combos; null (or the defaults again) drops the change. Shown at once; the promise says
 *  whether the core took it: a refused one (a key the app menu can't take) comes back as it was. */
export function setKeys(id: Hotkey, keys: string[] | null): Promise<boolean> {
  const b = BINDINGS.find((x) => x.id === id);
  if (!b) return Promise.resolve(false);
  const next = { ...overrides };
  const base = presetKeysOf(id);
  if (!keys || (keys.length === base.length && keys.every((k, i) => sameKeys(k, base[i])))) delete next[id];
  else next[id] = keys.map(normKeys);
  return save(next, { [id]: next[id] ?? null });
}

export const resetAllKeys = () => save({}, Object.fromEntries(Object.keys(overrides).map((k) => [k, null])));

function save(o: Overrides, patch: KeysPatch): Promise<boolean> {
  overrides = o;
  changed();
  return saver ? saver(patch) : Promise.resolve(true);
}

const sub = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };

/** The user's changes; re-renders when they change. */
export function useKeyOverrides(): Overrides {
  return useSyncExternalStore(sub, () => overrides);
}

/** The preset in use; re-renders when it changes. */
export function useKeyPreset(): KeyPreset {
  return useSyncExternalStore(sub, () => preset);
}

/** AI prompts: the key that sends and the one that starts a new line, both Enter with modifiers. */
export type PromptKey = "send" | "newline";
export const PROMPT_DEFAULTS: Record<PromptKey, string> = { send: "enter", newline: "shift+enter" };
const LS_PROMPT = "gm:prompt-keys";
let promptKeys: Record<PromptKey, string> = (() => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_PROMPT) ?? "null") as Partial<Record<PromptKey, string>> | null;
    // The earlier choice of three (gm:send-key) is dropped: back to the defaults.
    localStorage.removeItem("gm:send-key");
    if (v?.send && v.newline) return { send: v.send, newline: v.newline };
  } catch { /* storage off */ }
  return { ...PROMPT_DEFAULTS };
})();
export const promptKeysOf = () => promptKeys;

/** Sets one or both prompt keys (null: the defaults). Check promptKeyProblem first. */
export function setPromptKeys(p: Partial<Record<PromptKey, string>> | null) {
  promptKeys = p ? { ...promptKeys, ...p } : { ...PROMPT_DEFAULTS };
  try {
    localStorage.removeItem("gm:send-key");
    if (sameKeys(promptKeys.send, PROMPT_DEFAULTS.send) && sameKeys(promptKeys.newline, PROMPT_DEFAULTS.newline)) localStorage.removeItem(LS_PROMPT);
    else localStorage.setItem(LS_PROMPT, JSON.stringify(promptKeys));
  } catch { /* storage off: this session only */ }
  subs.forEach((f) => f());
}
export const usePromptKeys = () => useSyncExternalStore(sub, () => promptKeys);

/** Why a combo can't be a prompt key: not Enter, the other prompt key, or an app shortcut's. */
export function promptKeyProblem(which: PromptKey, combo: string): string | undefined {
  if (parse(combo).key !== "enter") return "use Enter, alone or with Shift, Option, Ctrl or Cmd: other keys are for typing.";
  const l = keyLabel(combo);
  if (keyLabel(promptKeys[which === "send" ? "newline" : "send"]) === l) return `already the ${which === "send" ? "new line" : "send"} key.`;
  const b = BINDINGS.find((x) => (x.scope ?? "app") === "app" && keysOf(x.id).some((k) => keyLabel(k) === l));
  if (b) return `already the shortcut for “${b.label}”. Pick another, or change that shortcut first.`;
  return undefined;
}

/** The prompt key a press is, if any. Never while an input method composes (Vietnamese Telex, Japanese…): that Enter confirms the text. */
export function promptKeyOf(e: KeyboardEvent): PromptKey | null {
  if (e.key !== "Enter" || e.isComposing || e.keyCode === 229) return null;
  const key = keyOf(e);
  if (hit(parse(promptKeys.send), e, key)) return "send";
  if (hit(parse(promptKeys.newline), e, key)) return "newline";
  return null;
}

interface Combo { mod: boolean; cmd: boolean; ctrl: boolean; alt: boolean; shift: boolean; key: string }

function parse(s: string): Combo {
  const i = s.length > 1 ? s.lastIndexOf("+", s.length - 2) : -1; // the key may be "+" itself
  const mods = i < 0 ? [] : s.slice(0, i).split("+");
  return { mod: mods.includes("mod"), cmd: mods.includes("cmd"), ctrl: mods.includes("ctrl"), alt: mods.includes("alt"), shift: mods.includes("shift"), key: s.slice(i + 1).toLowerCase() };
}

function normStep(s: string): string {
  const c = parse(s);
  return [c.mod && "mod", c.cmd && "cmd", c.ctrl && "ctrl", c.alt && "alt", c.shift && "shift", c.key].filter(Boolean).join("+");
}

/** A combo, or a chord's two ("mod+k v"), written one way. */
function normKeys(s: string): string {
  return s.trim().split(/\s+/).filter(Boolean).map(normStep).join(" ");
}

export const sameKeys = (a: string, b: string) => normKeys(a) === normKeys(b);

const KEY_NAMES: Record<string, string> = { enter: "Enter", escape: "Esc", arrowleft: "←", arrowright: "→", arrowup: "↑", arrowdown: "↓", backspace: "Backspace", delete: "Delete", tab: "Tab", space: "Space", "-": "−" };

/** macOS shows ⌘ / Option; Windows and Linux show Ctrl / Alt (mod is Ctrl there). */
let MAC = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

/** Which system mod means: ⌘ on macOS, Ctrl elsewhere (US-P101.5.1/AC5). The tests try both. */
export function setKeyPlatform(mac: boolean) { MAC = mac; }

/** Between a chord's two keys: "⌘K then V". */
const THEN = " then ";
const chordParts = (s: string) => s.trim().split(/\s+/);

/** "mod+shift+t" → "Shift+Cmd+T" on macOS (order: Ctrl, Option, Shift, Cmd), "Ctrl+Shift+T" elsewhere (Ctrl, Win, Alt, Shift);
 *  a chord "mod+k v" → "Cmd+K then V". */
export function keyLabel(s: string): string {
  return chordParts(s).map(stepLabel).join(THEN);
}

function stepLabel(s: string): string {
  const c = parse(s);
  const k = KEY_NAMES[c.key] ?? (c.key.length === 1 ? c.key.toUpperCase() : (c.key[0] ?? "").toUpperCase() + c.key.slice(1));
  if (!MAC) return [(c.ctrl || c.mod) && "Ctrl", c.cmd && "Win", c.alt && "Alt", c.shift && "Shift", k].filter(Boolean).join("+");
  return [c.ctrl && "Ctrl", c.alt && "Option", c.shift && "Shift", (c.mod || c.cmd) && "Cmd", k].filter(Boolean).join("+");
}

/** "shift+enter" → "⇧↩": a combo in macOS glyphs, for a <kbd> on a button (a chord "⌘K then V"); off macOS the words ("Shift+Enter"). */
export function keyGlyph(s: string): string {
  if (!MAC) return keyLabel(s);
  return chordParts(s).map(stepGlyph).join(THEN);
}

function stepGlyph(s: string): string {
  const c = parse(s);
  const k = c.key === "enter" ? "↩" : c.key === "backspace" ? "⌫" : c.key === "delete" ? "⌦" : KEY_NAMES[c.key] ?? c.key.toUpperCase();
  return [c.ctrl && "⌃", c.alt && "⌥", c.shift && "⇧", (c.mod || c.cmd) && "⌘", k].filter(Boolean).join("");
}

/** Lone modifiers: a press that isn't a key yet. */
const LONE = ["Shift", "Meta", "Control", "Alt", "AltGraph", "CapsLock", "Fn", "OS", "Hyper", "Super"];

/** The combo a key press makes (to record a shortcut); null for a lone modifier. ⌘ on macOS, Ctrl elsewhere, is mod. */
export function comboOf(e: KeyboardEvent): string | null {
  if (LONE.includes(e.key)) return null;
  const mod = MAC ? e.metaKey : e.ctrlKey, other = MAC ? e.ctrlKey : e.metaKey;
  return normKeys([mod ? "mod" : "", other ? (MAC ? "ctrl" : "cmd") : "", e.altKey ? "alt" : "", e.shiftKey ? "shift" : "", keyOf(e)].filter(Boolean).join("+"));
}

const CODE_KEYS: Record<string, string> = { Backquote: "`", Minus: "-", Equal: "=", BracketLeft: "[", BracketRight: "]", Backslash: "\\", Semicolon: ";", Quote: "'", Comma: ",", Period: ".", Slash: "/", Space: "space" };

/** The key: letters as typed (AZERTY, Dvorak…); with ⇧ / ⌥ digits and punctuation by position (⌥O is "ø" on macOS, ⇧= is "+"). */
function keyOf(e: KeyboardEvent): string {
  const k = (e.key ?? "").toLowerCase();
  if (/^[a-z]$/.test(k)) return k;
  if (!e.shiftKey && !e.altKey && k.length === 1 && k !== " ") return k;
  const c = e.code ?? "";
  if (/^Key[A-Z]$/.test(c)) return c.slice(3).toLowerCase();
  if (/^Digit\d$/.test(c)) return c.slice(5);
  return CODE_KEYS[c] ?? (k === " " ? "space" : k);
}

/** mod is ⌘ on macOS and Ctrl elsewhere (US-P101.5.1/AC5): ⌃K on a Mac is not ⌘K, nor Win+K on Windows. */
function hit(c: Combo, e: KeyboardEvent, key: string) {
  if (c.key !== key || c.alt !== e.altKey || c.shift !== e.shiftKey) return false;
  const meta = c.cmd || (c.mod && MAC), ctrl = c.ctrl || (c.mod && !MAC);
  return meta === !!e.metaKey && ctrl === !!e.ctrlKey;
}

/** The file tree's own shortcut a key press is (context "tree"), if any: the focused tree runs it itself. */
export function treeKeyOf(e: KeyboardEvent): Hotkey | null {
  if (e.isComposing) return null;
  const key = keyOf(e);
  return singles.tree.find((b) => b.combos.some((c) => hit(c, e, key)))?.id ?? null;
}

/** The context a key press happens in: the code editor (.cm-editor), a terminal (.xterm), else the app. The file
 *  tree runs its own keys (treeKeyOf). */
export function contextOf(t: EventTarget | null): KeyContext {
  const el = t as HTMLElement | null;
  if (!el?.closest) return "app";
  if (el.closest(".cm-editor")) return "editor";
  if (el.closest(".xterm")) return "terminal";
  return "app";
}

/** Whether an action runs for this press: a context's own keys always do; an app key not where the text goes. */
function allowed(b: { id: Hotkey; ctx: KeyContext }, e: KeyboardEvent, key: string) {
  if (b.ctx !== "app") return true;
  // Inside a terminal every key belongs to the shell (⌃C, ⌃R, Esc…); only ⌘-shortcuts and the terminal toggle reach the app.
  if (b.id !== "terminal" && b.id !== "new-tab" && !e.metaKey && (e.target as HTMLElement | null)?.closest?.(".xterm")) return false;
  // Keys without ⌘ / ⌃ (j, ], ⌥←…) are typing in a field; Esc still works there, and function keys (F8…) type nothing.
  return b.id === "escape" || !!e.metaKey || !!e.ctrlKey || !isField(e) || /^f\d{1,2}$/.test(key);
}

/** How long a chord's first key waits for the second (US-P101.5.1/AC1). */
export const CHORD_MS = 2000;
let waiting: { at: number; next: Chord[] } | null = null;
let hint: HTMLElement | null = null;
let hintTimer: ReturnType<typeof setTimeout> | undefined;

/** A chord's first key: it waits for the second, the hint "⌘K…" in the bottom corner. */
function startChord(next: Chord[], now: number): string {
  waiting = { at: now, next };
  const text = keyGlyph(next[0].firstKey) + "…";
  if (typeof document !== "undefined") {
    hint ??= document.createElement("div");
    hint.className = "chord-hint";
    hint.setAttribute("role", "status");
    hint.textContent = text;
    document.body.appendChild(hint);
  }
  clearTimeout(hintTimer);
  hintTimer = setTimeout(endChord, CHORD_MS);
  return text;
}

function endChord() {
  waiting = null;
  clearTimeout(hintTimer);
  hint?.remove();
}

/** The hint of a chord waiting for its second key ("⌘K…"), or null. */
export const chordWaiting = () => (waiting ? keyGlyph(waiting.next[0].firstKey) + "…" : null);

export type KeyStep = { run: Hotkey } | { wait: string } | { cancel: true };

/** A press while a chord waits: its action, or a cancel (Esc, any other key). null: a lone modifier, still
 *  waiting; undefined: nothing waits (or the 2 s are over), an ordinary press. */
export function chordStep(e: KeyboardEvent, now = Date.now()): KeyStep | null | undefined {
  if (!waiting) return undefined;
  if (now - waiting.at > CHORD_MS) { endChord(); return undefined; }
  if (e.isComposing || LONE.includes(e.key)) return null;
  const { next } = waiting;
  endChord();
  const key = keyOf(e);
  const c = next.find((x) => hit(x.second, e, key));
  return c ? { run: c.id } : { cancel: true };
}

/** An ordinary press: the action to run now, in its keydown; the first key of a chord (it waits); or null. The
 *  context's own keys come first (⌘1 in the code editor picks a pane, elsewhere a workspace), and a key the
 *  focused widget took (the code editor's keymap) is left to it. */
export function keyStep(e: KeyboardEvent, now = Date.now()): KeyStep | null {
  if (e.defaultPrevented || e.isComposing) return null;
  const key = keyOf(e);
  const ctx = contextOf(e.target);
  const chain: KeyContext[] = ctx === "app" ? ["app"] : [ctx, "app"];
  for (const c of chain) {
    const next = chords[c].filter((x) => hit(x.first, e, key) && allowed(x, e, key));
    if (next.length) return { wait: startChord(next, now) };
    const b = singles[c].find((x) => x.combos.some((k) => hit(k, e, key)));
    if (b) return allowed(b, e, key) ? { run: b.id } : null;
  }
  return null;
}

const MODIFIER_KEYS = ["", "shift", "meta", "control", "alt", "altgraph", "capslock", "fn", "os", "mod", "cmd", "ctrl"];

/** Why a combo can't be one of an action's keys (US-P101.5.1/AC3, AC6), or undefined: two keys at most, a real key
 *  in each, no chord starting with Enter (the AI prompt's), a key without ⌘ / Ctrl only where nobody types (the code
 *  editor's, a terminal's or the file tree's own keys; function keys and Esc anywhere), a menu item's a key the menu takes. */
export function keyProblem(id: Hotkey, combo: string): string | undefined {
  const b = BINDINGS.find((x) => x.id === id);
  const st = chordParts(combo).filter(Boolean).map(parse);
  if (!b || !st.length) return "that's not a shortcut.";
  if (st.length > 2) return "two keys at most: one combo, or a chord like ⌘K then V.";
  if (st.some((c) => MODIFIER_KEYS.includes(c.key))) return "modifiers alone aren't a shortcut: hold them and press a key (a letter, a digit, F1…).";
  if (st.length === 2 && st[0].key === "enter") return "a chord can't start with Enter: Enter sends the AI prompt.";
  if (b.menu) return menuKeyProblem(id, combo);
  const f = st[0];
  if ((b.scope ?? "app") === "app" && !f.mod && !f.cmd && !f.ctrl && f.key !== "escape" && !/^f\d{1,2}$/.test(f.key))
    return "a key without ⌘ or Ctrl types text: only code editor, terminal or file tree shortcuts can use one.";
  return undefined;
}

/** The app menu's other items' keys (main.go; menuKeysTaken in internal/core/settings.go). */
const MENU_TAKEN: Record<string, string> = {
  "mod+alt+shift+n": "New Window", "mod+shift+w": "Close Window", "mod+z": "Undo", "mod+shift+z": "Redo",
  "mod+x": "Cut", "mod+c": "Copy", "mod+v": "Paste", "mod+alt+shift+v": "Paste and Match Style",
  "mod+q": "Quit", "mod+h": "Hide", "mod+alt+h": "Hide Others", "mod+m": "Minimize",
};
const MENU_KEY = /^(f([1-9]|1\d|2[0-4])|enter|escape|tab|space|backspace|delete|arrow(left|right|up|down)|home|end|pageup|pagedown|[!-~])$/;

/** cmd on macOS and ctrl elsewhere are mod, as core's menuAccelerator reads them. */
function menuNorm(s: string) {
  const c = parse(s.trim());
  if (MAC && c.cmd) { c.mod = true; c.cmd = false; }
  if (!MAC && c.ctrl) { c.mod = true; c.ctrl = false; }
  return [c.mod && "mod", c.cmd && "cmd", c.ctrl && "ctrl", c.alt && "alt", c.shift && "shift", c.key].filter(Boolean).join("+");
}

/** Why the app menu can't take a combo for one of its items (US-P101.5.1/AC4), with core.MenuAccelerators' rules:
 *  one key, with ⌘ / Ctrl unless a function key, not another menu item's. keys: the items' combos. */
export function menuKeyProblem(id: Hotkey, combo: string, keys: (id: Hotkey) => string[] = keysOf): string | undefined {
  const st = chordParts(combo).filter(Boolean).map(parse);
  if (st.length !== 1) return "the app menu takes one key, not a chord.";
  const c = st[0];
  if (!MENU_KEY.test(c.key)) return `“${c.key}” can't be a menu key.`;
  if (!c.mod && !c.cmd && !c.ctrl && !/^f\d{1,2}$/.test(c.key)) return "a menu shortcut needs ⌘ or Ctrl.";
  const n = menuNorm(combo);
  if (MENU_TAKEN[n]) return `the menu's “${MENU_TAKEN[n]}” uses it.`;
  const other = BINDINGS.find((b) => b.menu && b.id !== id && menuNorm(keys(b.id)[0] ?? "") === n);
  return other ? `“${other.label}” in the menu uses it.` : undefined;
}

function isField(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null;
  return !!t && (t.tagName === "TEXTAREA" || t.tagName === "INPUT" || t.tagName === "SELECT" || t.isContentEditable);
}

export function installHotkeys(): () => void {
  const fire = (k: Hotkey) => {
    const ev = new CustomEvent<Hotkey>("gm:key", { detail: k, cancelable: true });
    window.dispatchEvent(ev);
    return ev;
  };
  // A chord's second key (US-P101.5.1/AC1) is taken first, before the focused widget types it; Esc or another key cancels.
  const second = (e: KeyboardEvent) => {
    const r = chordStep(e);
    if (!r) return;
    e.preventDefault();
    e.stopPropagation();
    if ("run" in r) fire(r.run);
  };
  // Any other key: a one-key shortcut runs here, in its keydown; a chord's first key waits for the second.
  const h = (e: KeyboardEvent) => {
    const r = keyStep(e);
    if (!r || "cancel" in r) return;
    if ("wait" in r) { e.preventDefault(); return; }
    const ev = fire(r.run);
    if (ev.defaultPrevented || r.run !== "escape") e.preventDefault();
  };
  window.addEventListener("keydown", second, true);
  window.addEventListener("keydown", h);
  // The mouse's side buttons: back / forward everywhere (the code editor handles its own first).
  const side = (e: MouseEvent) => { if (e.button === 3 || e.button === 4) e.preventDefault(); };
  const mouse = (e: MouseEvent) => {
    if ((e.button !== 3 && e.button !== 4) || e.defaultPrevented) return;
    e.preventDefault();
    window.dispatchEvent(new CustomEvent<Hotkey>("gm:key", { detail: e.button === 3 ? "back" : "forward", cancelable: true }));
  };
  window.addEventListener("mousedown", side);
  window.addEventListener("mouseup", mouse);
  // On macOS the webview never gets the side buttons: the app sends them (services_darwin.m) and they're
  // replayed as a mouseup where the pointer is, so the code editor still takes its own first.
  let at = { x: 0, y: 0 };
  const track = (e: MouseEvent) => { at = { x: e.clientX, y: e.clientY }; };
  window.addEventListener("mousemove", track, { passive: true });
  const replay = (button: number) => {
    const t = document.elementFromPoint(at.x, at.y) ?? document.body;
    t.dispatchEvent(new MouseEvent("mouseup", { button, bubbles: true, cancelable: true, clientX: at.x, clientY: at.y }));
  };
  // Edit › Select All: in the app ⌘A is a menu shortcut, so the page never gets the key. It's replayed on the
  // focused element (the code editor, a terminal, a grid select their own); else a field's text — never the whole app.
  const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
  const selectAll = () => {
    const el = document.activeElement;
    if (!(el instanceof HTMLElement) || el === document.body) return;
    if (!el.dispatchEvent(new KeyboardEvent("keydown", { key: "a", code: "KeyA", metaKey: mac, ctrlKey: !mac, bubbles: true, cancelable: true }))) return;
    if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) { el.select(); return; }
    if (!el.isContentEditable) return;
    let root = el;
    while (root.parentElement?.isContentEditable) root = root.parentElement;
    const range = document.createRange();
    range.selectNodeContents(root);
    const sel = window.getSelection();
    sel?.removeAllRanges();
    sel?.addRange(range);
  };
  // In the app, ⌘W is a menu shortcut: the menu emits this event instead of closing the window.
  let off = () => {};
  const send = (k: Hotkey) => window.dispatchEvent(new CustomEvent<Hotkey>("gm:key", { detail: k, cancelable: true }));
  try {
    const offs = [
      Events.On("gm:close-tab", () => send("close-tab")),
      Events.On("gm:zoom-in", () => send("zoom-in")),
      Events.On("gm:zoom-out", () => send("zoom-out")),
      Events.On("gm:zoom-reset", () => send("zoom-reset")),
      Events.On("gm:open-file-dialog", () => send("open-file")),
      Events.On("gm:new-text-file", () => send("new-file")),
      Events.On("gm:select-all", selectAll),
      Events.On("gm:mouse-back", () => replay(3)),
      Events.On("gm:mouse-forward", () => replay(4)),
    ];
    off = () => offs.forEach((f) => f());
  } catch { /* not in Wails */ }
  return () => { window.removeEventListener("keydown", second, true); window.removeEventListener("keydown", h); window.removeEventListener("mousedown", side); window.removeEventListener("mouseup", mouse); window.removeEventListener("mousemove", track); off(); };
}

/** Subscribes to hotkeys; the latest handler is always used (no stale closures). */
/** False inside a screen kept alive in the background (Code / Docs): its hotkeys stay quiet. */
export const ScreenActive = createContext(true);
/** False while a screen is mounted but not on screen (a parked view group, a kept
 *  Code / Docs view): background polling (git status, refreshes) pauses there. */
export const ScreenShown = createContext(true);

/** Whether the screen is on screen: an effect that only redraws (a ticking clock) rests in a hidden tab and starts again when shown. */
export function useShown() {
  return useContext(ScreenShown);
}

/** True (in .current) while the screen is on screen: for listeners and timers that should rest in a hidden tab. */
export function useShownRef() {
  const shown = useContext(ScreenShown);
  const r = useRef(shown);
  r.current = shown;
  return r;
}

/** Runs fn each time the screen comes back on screen (not when it first mounts): catch up on what a hidden tab skipped. */
export function useOnReshow(fn: () => void) {
  const shown = useContext(ScreenShown);
  const was = useRef(shown);
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (shown && !was.current) ref.current();
    was.current = shown;
  }, [shown]);
}

export function useHotkey(fn: (k: Hotkey, e: CustomEvent<Hotkey>) => void) {
  const ref = useRef(fn);
  ref.current = fn;
  const active = useContext(ScreenActive);
  const activeRef = useRef(active);
  activeRef.current = active;
  useEffect(() => {
    const h = (e: Event) => { if (activeRef.current) ref.current((e as CustomEvent<Hotkey>).detail, e as CustomEvent<Hotkey>); };
    window.addEventListener("gm:key", h);
    return () => window.removeEventListener("gm:key", h);
  }, []);
}
