import type { DBResultCol, DBValue } from "./types";

// Whether a user may share rows of a connection (spec P4, US-P4.1.1): the server-wide switch is on and one of
// the user's grants there carries share, or share_public for a public link. API-PERM-ME carries both
// (shareEnabled, permissions). The Share button shows only when this is true; the server checks again.
export type ShareGrant = { connection?: string; functions?: string[]; databases?: string[] };
export type ShareAccess = { shareEnabled?: boolean; permissions?: ShareGrant[] };

export function canShare(me: ShareAccess | undefined, connection: string, isPublic = false): boolean {
  if (!me?.shareEnabled) return false;
  return (me.permissions ?? []).some((p) => p.connection === connection
    && (p.functions ?? []).some((f) => f === "share_public" || (!isPublic && f === "share")));
}

/** Whether my grants (API-PERM-ME) carry fn (an authz.Function: "query", "monitor"…) on connection, or on any connection when it is left out;
 *  database: in that database too, as the server's authz.Covers has it.
 *  undefined (still loading): no; null (no grants to read, the desktop app): yes. The UI hides what this says no to; the server checks again. */
export function granted(me: ShareAccess | null | undefined, fn: string, connection?: string, database?: string): boolean {
  if (me === null) return true;
  return (me?.permissions ?? []).some((p) => (connection === undefined || p.connection === connection) && (p.functions ?? []).includes(fn)
    && (!database || !p.databases || p.databases.some((d) => d === "*" || d === database)));
}

/** Why a public link can't be made on this connection (US-P4.2.2 AC5), or undefined when it can. */
export const publicShareBlocked = (me: ShareAccess | undefined, connection: string): string | undefined =>
  canShare(me, connection, true) ? undefined : "Your roles don't grant share_public on this connection";

export type ShareKind = "snapshot" | "ref";

/** Why the picked rows can't be copied into a link, or undefined when they can (US-P7.3.2 AC6). */
export const noRowsPicked = (picked: number): string | undefined => (picked ? undefined : "Pick rows in the grid first to share a copy of them");

// Snapshots (US-P4.2.1): a copy of the picked rows kept on the server until the link expires (US-P7.2.1) or its sharer removes it.
/** What a blurred column's values become in a snapshot; the server writes the same (shareMaskedValue, internal/api/share.go). */
export const MASKED = "••••••";
/** The most rows one snapshot holds (shareSnapshotRows in internal/api/share.go). */
export const SNAPSHOT_ROWS = 1000;

/** A snapshot as it is sent (API-SHARE-CREATE) and opened (API-SHARE-OPEN): the columns in the grid's order, the rows in the order on screen, the blurred columns. */
export interface Snapshot { columns: DBResultCol[]; rows: DBValue[][]; masked: string[] }
/** Days until a link expires (unset when it is made: 7); the server takes no other value (shareLifetime in internal/api/share.go). */
export const SHARE_DAYS = [1, 7, 30, 90] as const;
export type ShareDays = (typeof SHARE_DAYS)[number];
/** Who opens a link (US-P7.3.1): the sharer and the accounts picked by email, every account on this server, or anyone with the link. */
export type ShareAudience = "people" | "signed_in" | "public";
/** audience wins over public, which decides when it is unset; emails (1 to 50) go with "people" only. */
export interface ShareTo { public: boolean; audience?: ShareAudience; emails?: string[] }
/** A refused API-SHARE-CREATE: reason "no_account" lists in emails those with no active account, "recipients" is none or too many. */
export interface ShareRefused extends Error { status: number; reason?: string; emails?: string[] }
export type ShareCreateReq = (Snapshot & ShareTo & { connection: string; kind: "snapshot"; expiresInDays?: ShareDays }) | JsonCreateReq | RefCreateReq;
/** The JSON Playground's content as a link (US-P7.3.3): any JSON value, an array of SNAPSHOT_ROWS items at most. */
export interface JsonCreateReq extends ShareTo { connection: string; kind: "json"; json: unknown; expiresInDays?: ShareDays }
export interface ShareCreated {
  id: string; token: string; path: string; kind: string; public: boolean; audience: ShareAudience; rows: number; max: number; expiresAt: number;
  /** a ref link: the sha256 of its locked SQL */ hash?: string;
  /** whether every recipient was emailed the link; unset when the server sends no email */ emailSent?: boolean;
}
/** A ref link adds when its rows were fetched (at), whether they were cut (truncated) and the row cap (max); a json link has json, and no columns or rows. */
export interface ShareOpened extends Snapshot { json?: unknown; kind: string; public: boolean; createdAt: number; expiresAt: number; at?: number; truncated?: boolean; max?: number }

/** The note a ref link's page shows (US-P4.3.2): when its rows were fetched — a result is reused for a minute (AC2) —
 *  and that they were cut at the row cap (AC3); undefined for a snapshot. */
export function refNote(s: Pick<ShareOpened, "kind" | "at" | "truncated" | "max" | "rows">, when: (ms: number) => string): string | undefined {
  if (s.kind !== "ref") return undefined;
  const parts: string[] = [];
  if (s.at) parts.push(`Data fetched ${when(s.at)}`);
  if (s.truncated) parts.push(`Showing the first ${(s.max ?? s.rows.length).toLocaleString("en-US")} rows only: the query returns more`);
  return parts.length ? parts.join(" · ") : undefined;
}

// JSON links (US-P7.3.3): what the JSON Playground held, filtered or edited.
/** What a json link's page says (AC3): the server can't check the JSON against the database. */
export const JSON_NOTE = "The person who shared this JSON may have edited it: it is not read straight from the database.";
/** Why the playground's JSON can't be shared live (AC2). */
export const JSON_NO_LIVE = "A live link runs the original SQL query, so it can't carry what you filtered or edited here.";

/** An array of flat objects as a grid (AC4): the columns in the order their keys first come, null where an object lacks one.
 *  Undefined for any other JSON: the page shows it as JSON only. */
export function jsonGrid(json: unknown): Snapshot | undefined {
  if (!Array.isArray(json)) return undefined;
  const list: unknown[] = json;
  const types = new Map<string, Set<string>>();
  for (const o of list) {
    if (typeof o !== "object" || o === null || Array.isArray(o)) return undefined;
    for (const [k, v] of Object.entries(o)) {
      if (typeof v === "object" && v !== null) return undefined;
      const seen = types.get(k) ?? new Set<string>();
      if (v !== null) seen.add(typeof v);
      types.set(k, seen);
    }
  }
  if (!types.size) return undefined;
  const typeOf = (t: Set<string>) => (t.size > 1 ? "mixed" : t.has("number") ? "numeric" : [...t][0] ?? "null");
  return {
    columns: [...types].map(([name, t]) => ({ name, type: typeOf(t) })),
    rows: (list as Record<string, DBValue>[]).map((o) => [...types.keys()].map((k) => (Object.hasOwn(o, k) ? o[k] : null))),
    masked: [],
  };
}

/** A json link's flat objects with the page's edits ("row:col" of its grid) in them; a key an object lacks stays out unless it was typed. */
export const jsonEdited = (json: unknown, columns: DBResultCol[], edits: Record<string, DBValue>): unknown[] =>
  (json as Record<string, unknown>[]).map((o, i) => ({
    ...o, ...Object.fromEntries(columns.flatMap((c, j) => (`${i}:${j}` in edits ? [[c.name, edits[`${i}:${j}`]]] : []))),
  }));

// Ref links (US-P4.3.1): no rows are kept; each open runs the locked SQL again on the sharer's connection, on a read-only profile.
/** What the sharer confirms before a ref link is made (AC1); refWarning in internal/api/share.go says the same. */
export const REF_WARNING = "Anyone with this link runs this query with your permissions, on your read-only profile, each time they open it.";
/** A ref link as API-SHARE-CREATE takes it: the query, its database, the blurred columns, and the yes to REF_WARNING. */
export interface RefCreateReq extends ShareTo { connection: string; kind: "ref"; sql: string; database?: string; masked: string[]; /** the columns the link shows (unset: all); the server drops the others on each open */ keep?: string[]; expiresInDays?: ShareDays; confirmed: true }

// The Share modal (US-P7.3.2, components/ShareDialog.tsx).
/** What a grid shares: how many rows are picked, its columns (to pick from), its picked rows as a snapshot, its SQL and blurred columns. */
export interface GridShare { picked: number; columns: string[]; snapshot(): Snapshot; sql: string; masked(): string[] }
/** What the JSON Playground shares: the JSON its editor holds, as a copy only (US-P7.3.3). */
export interface JsonShare { json: unknown }
export type ShareSource = GridShare | JsonShare;
/** The modal's choices: emails as typed, keep unset for every column, agreed the yes to REF_WARNING. */
export interface ShareForm { kind: ShareKind; audience: ShareAudience; emails: string; days: ShareDays; keep?: string[]; agreed: boolean }
/** The most people one link is for (shareMaxPeople in internal/api/share.go). */
export const SHARE_PEOPLE = 50;

/** What the modal opens on (AC4): the choices that show the least to the fewest. */
export const shareForm = (): ShareForm => ({ kind: "snapshot", audience: "people", emails: "", days: 7, agreed: false });

/** The emails typed, split on spaces, commas and semicolons; one typed twice counts once, as on the server. */
export const shareEmails = (text: string): string[] => [...new Set(text.toLowerCase().split(/[\s,;]+/).filter(Boolean))];

/** Why Share is locked (AC4, AC5, AC6), or undefined when it isn't. */
export function shareWhyNot(f: ShareForm, at: { picked: number; publicBlocked?: string }): string | undefined {
  const noRows = f.kind === "snapshot" ? noRowsPicked(at.picked) : undefined;
  if (noRows) return noRows;
  if (f.kind === "ref" && !f.agreed) return "Agree to the warning first";
  if (f.audience === "public" && at.publicBlocked) return at.publicBlocked;
  if (f.audience === "people") {
    const emails = shareEmails(f.emails);
    if (!emails.length) return "Add at least one email";
    const bad = emails.find((e) => !/^[^@]+@[^@]+$/.test(e));
    if (bad) return `${bad} is not an email`;
    if (emails.length > SHARE_PEOPLE) return `${SHARE_PEOPLE} people at most`;
  }
  return f.keep?.length === 0 ? "Pick at least one column" : undefined;
}

/** A snapshot of only the kept columns: the others never leave the browser. */
function keepOnly(snap: Snapshot, keep?: string[]): Snapshot {
  if (!keep) return snap;
  const js = snap.columns.map((c, j) => (keep.includes(c.name) ? j : -1)).filter((j) => j >= 0);
  return { columns: js.map((j) => snap.columns[j]), rows: snap.rows.map((row) => js.map((j) => row[j] ?? null)), masked: snap.masked.filter((n) => keep.includes(n)) };
}

/** The choices as API-SHARE-CREATE takes them; only for a form shareWhyNot lets through. */
export function shareRequest(f: ShareForm, s: ShareSource, connection: string, database?: string): ShareCreateReq {
  const to = {
    connection, public: f.audience === "public", audience: f.audience, expiresInDays: f.days,
    ...(f.audience === "people" ? { emails: shareEmails(f.emails) } : {}),
  };
  if ("json" in s) return { ...to, kind: "json", json: s.json };
  if (f.kind === "snapshot") return { ...to, kind: "snapshot", ...keepOnly(s.snapshot(), f.keep) };
  if (!f.agreed) throw new Error("Agree to the warning first");
  return { ...to, kind: "ref", sql: s.sql, database, masked: s.masked().filter((n) => !f.keep || f.keep.includes(n)), keep: f.keep, confirmed: true };
}

/** Makes the link; a refusal is an answer too, so the modal stays open with its choices: the emails with no active account (AC7), or what went wrong. */
export async function sendShare(req: () => ShareCreateReq, create: (q: ShareCreateReq) => Promise<ShareCreated>): Promise<{ made?: ShareCreated; missing?: string[]; error?: string }> {
  try {
    return { made: await create(req()) };
  } catch (e) {
    const r = e as Partial<ShareRefused> | undefined;
    if (r?.reason === "no_account" && r.emails?.length) return { missing: r.emails };
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

/** The picked rows (indexes into rows, in the order on screen) as a snapshot, every column in the grid's order (AC1);
 *  a blurred column's values never leave the browser (AC3). */
export function snapshotOf(columns: DBResultCol[], rows: DBValue[][], picked: number[], blurred: (j: number) => boolean): Snapshot {
  const hide = columns.map((_, j) => blurred(j));
  return {
    columns: columns.map((c) => ({ name: c.name, type: c.type })),
    rows: picked.map((i) => columns.map((_, j) => (hide[j] ? MASKED : rows[i]?.[j] ?? null))),
    masked: columns.filter((_, j) => hide[j]).map((c) => c.name),
  };
}

/** A share page's JSON view (AC2): one object per row, keyed by the column names. */
export const snapshotJSON = (s: Pick<Snapshot, "columns" | "rows">): Record<string, DBValue>[] =>
  s.rows.map((row) => Object.fromEntries(s.columns.map((c, j) => [c.name, row[j] ?? null])));

// My shares (US-P4.2.3).
/** One of my share links (API-SHARE-LIST): no link in it, the server keeps only its token's hash; openedAt 0 until first opened. */
export interface MyShare {
  id: string; kind: string; public: boolean; visibility: string; connection: string; connectionName: string;
  rows: number; createdAt: number; openedAt: number; expiresAt: number;
  audience: ShareAudience; /** the recipients, for audience "people" */ emails?: string[];
}

/** A link with less than this left is marked in My shares (US-P7.2.2 AC1). */
const EXPIRES_SOON_MS = 3 * 24 * 60 * 60 * 1000;

/** A My shares line as shown (AC1): kind, visibility, connection, last opened, and the button that ends it (Stop for a ref link);
 *  when it expires, and whether that is soon or past — an expired link stays listed until the server's hourly cleanup. */
export function myShareRow(s: MyShare, when: (ms: number) => string, now = Date.now()) {
  const ref = s.kind === "ref";
  const left = s.expiresAt - now;
  return {
    kind: ref ? "Ref" : s.kind === "json" ? "JSON" : "Snapshot",
    visibility: s.public ? "Public" : "Private",
    connection: s.connectionName || s.connection,
    opened: s.openedAt ? when(s.openedAt) : "Never",
    expires: when(s.expiresAt),
    expired: left <= 0,
    soon: left > 0 && left < EXPIRES_SOON_MS,
    action: ref ? "Stop" : "Remove",
  };
}

/** A share link's address: the token in the path, never in the query string. */
export const shareURL = (origin: string, token: string) => `${origin}/share/${encodeURIComponent(token)}`;

/** The login page, then back to path (US-P4.2.2 AC1): the address goes after #, so a share token is never in a query string (loginURL in internal/web/spa.go). */
export const loginURL = (path: string) => `/login.html#next=${encodeURIComponent(path)}`;
