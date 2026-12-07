// Text search shared by the find bar (⌘F), repository search (⌘⇧F) and the
// quick-open file picker (⌘P).

export interface FindOpts { query: string; regex: boolean; case: boolean; word: boolean }
export interface Mark { start: number; end: number; cur?: boolean }
export type Matcher = (text: string) => [number, number][];

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Builds a matcher for the options, or an error message for a bad regex. */
export function makeMatcher(o: FindOpts): { match?: Matcher; error?: string } {
  if (!o.query) return {};
  let src = o.regex ? o.query : esc(o.query);
  if (o.word) src = `\\b(?:${src})\\b`;
  let re: RegExp;
  try { re = new RegExp(src, o.case ? "g" : "gi"); } catch (e) { return { error: (e as Error).message.replace(/^Invalid regular expression: /, "") }; }
  return {
    match(text) {
      const out: [number, number][] = [];
      re.lastIndex = 0;
      for (let m = re.exec(text); m && out.length < 200; m = re.exec(text)) {
        if (m[0].length === 0) { re.lastIndex++; continue; }
        out.push([m.index, m.index + m[0].length]);
      }
      return out;
    },
  };
}

// ---------------------------------------------------------------- highlighting matches on screen

/** The CSS Custom Highlight API's registry (undefined where the webview has none), for ::highlight rules. */
export const highlights = () => (globalThis.CSS as unknown as { highlights?: Map<string, unknown> } | undefined)?.highlights;
export const Highlight = () => (globalThis as unknown as { Highlight?: new (...r: Range[]) => { priority: number } }).Highlight;

/** Every match of `q` in the text on screen under `root`, as ranges for ::highlight: inside `within` elements when
 *  given (nested ones searched once), skipping `skip` ones, at most `max`. */
export function findRanges(root: Element, q: string, o: { cs?: boolean; within?: string; skip?: string; max?: number } = {}): Range[] {
  const out: Range[] = [];
  if (!q) return out;
  const max = o.max ?? 5000;
  const needle = o.cs ? q : q.toLowerCase();
  for (const el of o.within ? root.querySelectorAll(o.within) : [root]) {
    if (o.within && el.parentElement?.closest(o.within)) continue; // inside one searched already
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT, { acceptNode: (n) => (o.skip && n.parentElement?.closest(o.skip) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) });
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      const text = o.cs ? n.nodeValue ?? "" : (n.nodeValue ?? "").toLowerCase();
      for (let i = text.indexOf(needle); i >= 0; i = text.indexOf(needle, i + needle.length)) {
        const r = document.createRange();
        r.setStart(n, i); r.setEnd(n, i + needle.length);
        out.push(r);
        if (out.length >= max) return out;
      }
    }
  }
  return out;
}

/** The current selection if it is a short single line (to prefill a search). */
export function selectedText(): string {
  const t = window.getSelection?.()?.toString() ?? "";
  return t && !t.includes("\n") && t.length <= 200 ? t : "";
}

// ---------------------------------------------------------------- file picker

export interface PathHit { score: number; idx: number[] } // idx = matched char positions (for highlighting)

/**
 * Fuzzy match for file paths: query chars in order, preferring matches in the
 * file name, at word starts (after / _ - . or camelCase) and in runs.
 * Lower score is better; null = no match. Spaces split the query into parts
 * that must all match (e.g. "order handler").
 */
export function fuzzyPath(q: string, path: string): PathHit | null {
  q = q.trim().toLowerCase();
  if (!q) return { score: 0, idx: [] };
  const lower = path.toLowerCase();
  const nameAt = path.lastIndexOf("/") + 1;
  let total = 0;
  const idx: number[] = [];
  for (const part of q.split(/\s+/)) {
    const h = matchPart(part, path, lower, nameAt);
    if (!h) return null;
    total += h.score;
    idx.push(...h.idx);
  }
  return { score: total + path.length * 0.01, idx: [...new Set(idx)].sort((a, b) => a - b) };
}

function matchPart(q: string, path: string, lower: string, nameAt: number): PathHit | null {
  // Exact substring in the file name wins, then anywhere in the path.
  const inName = lower.indexOf(q, nameAt);
  if (inName >= 0) return { score: inName === nameAt ? 0 : 5, idx: range(inName, q.length) };
  const sub = lower.indexOf(q);
  if (sub >= 0) return { score: 20 + (isStart(path, sub) ? 0 : 10), idx: range(sub, q.length) };
  // Subsequence, greedy from the file name backwards is overkill; greedy forward with bonuses.
  const idx: number[] = [];
  let score = 40, last = -1;
  for (const ch of q) {
    let j = lower.indexOf(ch, last + 1);
    if (j < 0) return null;
    // Prefer a word start a little further on if the gap is small.
    const k = nextStart(path, lower, ch, last + 1);
    if (k >= 0 && k - j < 12) j = k;
    score += j === last + 1 ? 0 : isStart(path, j) ? 2 : 6;
    if (j < nameAt) score += 1;
    idx.push(j);
    last = j;
  }
  return { score, idx };
}

function nextStart(path: string, lower: string, ch: string, from: number): number {
  for (let j = lower.indexOf(ch, from); j >= 0; j = lower.indexOf(ch, j + 1)) if (isStart(path, j)) return j;
  return -1;
}
function isStart(s: string, i: number): boolean {
  if (i === 0) return true;
  const p = s[i - 1];
  return p === "/" || p === "_" || p === "-" || p === "." || p === " " || (p >= "a" && p <= "z" && s[i] >= "A" && s[i] <= "Z");
}
const range = (a: number, n: number) => Array.from({ length: n }, (_, i) => a + i);

/** Splits "path/to/file.go:42" into the path query and a line number. */
export function splitLine(q: string): { q: string; line?: number } {
  const m = /^(.*?)(?::(\d+))?(?::\d+)?$/.exec(q.trim());
  if (!m || !m[2]) return { q: q.trim() };
  return { q: m[1], line: Number.parseInt(m[2], 10) };
}
