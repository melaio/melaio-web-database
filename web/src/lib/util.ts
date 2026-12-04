/** This build runs in a browser (main.tsx marks it), not in the desktop app's own window: what needs the desktop is a notice, not a silent no-op. */
export const isWebRuntime = () => document.documentElement.dataset.runtime === "web";

export const timeAgo = (iso: string | undefined) => {
  if (!iso) return "";
  const t = new Date(iso).getTime();
  if (!t || t < 0) return "";
  const m = Math.max(1, Math.round((Date.now() - t) / 60_000));
  if (m < 60) return `${m}m`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h`;
  const d = Math.round(h / 24);
  if (d < 30) return d === 1 ? "yesterday" : `${d}d`;
  const mo = Math.round(d / 30);
  return mo < 12 ? `${mo}mo` : `${Math.round(mo / 12)}y`;
};

export const fullDate = (iso: string | undefined) => (iso ? new Date(iso).toLocaleString() : "");

export const short = (sha: string | undefined) => (sha ? sha.slice(0, 7) : "");

export const initials = (name: string) =>
  (name || "?").split(/[\s._-]+/).filter(Boolean).map((s) => s[0]).slice(0, 2).join("").toUpperCase();

/** Identity colours (avatars, repo marks): one muted set, all readable with white initials, shared with products and rail avatars. */
export const IDENTITY_COLORS = ["#2b8861", "#3f6fb5", "#6f5fb8", "#a8556f", "#a3652a", "#2f7f87", "#7a6a2c", "#5b6b82"];
const palette = IDENTITY_COLORS;
export const colorFor = (key: string) => {
  let h = 0;
  for (const ch of key || "?") h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return palette[h % palette.length];
};

export const basename = (p: string) => p.split("/").pop() ?? p;
export const dirname = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

export const isZeroSha = (sha: string | undefined) => !!sha && /^0+$/.test(sha);

/** The first element matching `sel` that is on screen — not in a project tab, view or screen kept hidden in the background (.away). */
export function onScreen<T extends Element = HTMLElement>(sel: string): T | undefined {
  for (const el of Array.from(document.querySelectorAll<T & Element>(sel))) if (!el.closest(".away")) return el;
  return undefined;
}

/** Simple fuzzy score: all query chars in order; lower = better; -1 = no match. */
export function fuzzy(q: string, s: string): number {
  q = q.toLowerCase();
  s = s.toLowerCase();
  if (!q) return 0;
  const direct = s.indexOf(q);
  if (direct >= 0) return direct;
  let i = 0, score = 100, last = -1;
  for (const ch of q) {
    const j = s.indexOf(ch, last + 1);
    if (j < 0) return -1;
    score += j - last;
    last = j;
    i++;
  }
  return score;
}

const isPlain = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && Object.getPrototypeOf(v) === Object.prototype && !("$$typeof" in v);

/** `next` with every part that equals `prev`'s (plain objects and arrays, compared deeply) replaced by `prev`'s own
 *  object, and `prev` itself when nothing differs: data read again from the core keeps its identity where it didn't
 *  change, so a memoized view of it is skipped. */
export function shareEqual<T>(prev: unknown, next: T): T {
  if (Object.is(prev, next)) return next;
  if (Array.isArray(prev) && Array.isArray(next)) {
    let same = prev.length === next.length;
    const out = next.map((v, i) => { const s = shareEqual(prev[i], v); if (!Object.is(s, prev[i])) same = false; return s; });
    return (same ? prev : out) as T;
  }
  if (isPlain(prev) && isPlain(next)) {
    const keys = Object.keys(next);
    let same = keys.length === Object.keys(prev).length;
    const out: Record<string, unknown> = {};
    for (const k of keys) {
      const s = shareEqual(prev[k], next[k]);
      if (!Object.is(s, prev[k]) || !(k in prev)) same = false;
      out[k] = s;
    }
    return (same ? prev : out) as T;
  }
  return next;
}

/** A file size: "930 B", "3.7 KB", "48.2 MB". */
export function fmtSize(n: number) {
  return n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(n < 10 * 1024 ? 1 : 0)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`;
}
