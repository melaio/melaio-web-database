/* The web runtime for the vendored desktop UI.
 *
 * The desktop app imports three names from "@wailsio/runtime": Call, Events and
 * Window. vite.config.ts aliases that package to this module, so the same React
 * app runs on melaio-web-db: every call goes to its HTTP API with the session cookie
 * and CSRF token, and the window controls do nothing.
 *
 * The Database workspace is wired here (browse, query, monitor, data operations,
 * recipes, export/import/dump files and scripts), and the message brokers
 * (Kafka, NATS, RabbitMQ) through /api/broker. AI has no endpoint on melaio-web-db
 * and rejects with a clear message, so the screen shows an error instead of
 * pretending.
 */

import { connFolders, setConnFolder } from "./conn-folders";
import { loginURL } from "./share";

let csrf: string | null = null;
let auth: Promise<void> | null = null;

/** A share link's page (/share/<token>, US-P4.2.2): a public link opens signed out, so this page never sends a visitor to sign in by itself; ShareOpen does for a private link. */
const onSharePage = () => location.pathname.startsWith("/share/");

async function signedIn(): Promise<void> {
  if (csrf) return;
  auth ??= (async () => {
    try {
      const res = await fetch("/api/auth/me", { credentials: "same-origin", headers: { Accept: "application/json" } });
      if (res.ok) {
        const body = await res.json();
        csrf = typeof body?.csrfToken === "string" ? body.csrfToken : null;
      } else if (res.status === 401 && !onSharePage()) {
        // Not signed in: the app's login page, then back to the screen it was on.
        const next = encodeURIComponent(location.pathname + location.search + location.hash);
        location.replace(`/login.html?next=${next}`);
      }
    } catch {
      /* the call that needed it reports the failure */
    }
  })();
  return auth;
}

// Every page load checks the session: an unauthenticated visitor goes to the login page.
void signedIn();

type Method = "POST" | "GET" | "PUT" | "DELETE";

/** Sends a request with the session and the CSRF token; an error answer is thrown with the server's message. */
async function httpResponse(path: string, body?: unknown, method: Method = "POST", signal?: AbortSignal): Promise<Response> {
  await signedIn();
  const headers: Record<string, string> = { Accept: "application/json" };
  const init: RequestInit = { method, headers, credentials: "same-origin", signal };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  if (method !== "GET" && csrf) headers["X-CSRF-Token"] = csrf;
  const res = await fetch(path, init);
  if (!res.ok) {
    let message = `The server answered ${res.status}.`;
    let reason: string | undefined, emails: string[] | undefined; // ShareRefused
    try {
      const err = await res.json();
      if (typeof err?.error === "string") message = err.error;
      if (typeof err?.reason === "string") reason = err.reason;
      if (Array.isArray(err?.emails)) emails = err.emails;
    } catch {
      /* not JSON */
    }
    throw Object.assign(new Error(message), { status: res.status, reason, emails });
  }
  return res;
}

async function http<T>(path: string, body?: unknown, method: Method = "POST", signal?: AbortSignal): Promise<T> {
  const res = await httpResponse(path, body, method, signal);
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** The broker drivers: a connection of one of these is a message broker, not a database. */
const BROKER_DRIVERS = new Set(["kafka", "nats", "rabbitmq"]);
const isBrokerDriver = (d?: string) => !!d && BROKER_DRIVERS.has(d);

/** A stored S3 connection's endpoint as the editor shows it: https://host:port (params' tls picks the scheme). */
function s3EndpointOf(host: string | undefined, port: number | undefined, params: string | undefined): string | undefined {
  if (!host) return undefined;
  const tls = new URLSearchParams(params ?? "").get("tls") === "true";
  const n = Number(port) || 0, def = tls ? 443 : 80;
  return `${tls ? "https" : "http"}://${host}${n && n !== def ? ":" + n : ""}`;
}

/** A melaio-web-db connection, as the Database tool's vault list shows it.
 *  The server keeps no folder, so this browser's map supplies it. */
const vaultEntry = (c: Record<string, any>) => {
  const folder = connFolders()[c.id];
  const s3 = c.driver === "s3";
  return {
    id: c.id, kind: isBrokerDriver(c.driver) ? "broker" as const : "db" as const, name: c.name, driver: c.driver, database: c.database,
    host: s3 ? s3EndpointOf(c.host, c.port, c.params) : c.host, port: s3 ? undefined : c.port, params: c.params,
    user: c.profiles?.[0]?.user ?? c.user,
    hasPassword: c.profiles ? !!c.profiles[0]?.hasSecret : !!c.hasPassword,
    readOnly: !!c.profiles?.[0]?.readOnly || undefined,
    showSystem: !!c.showSystem || undefined,
    ...(folder ? { folder } : {}),
    ...(typeof c.color === "string" && c.color ? { color: c.color } : {}),
    created: 0, updated: 0,
  };
};

/** Every broker operation takes the connection id, then the fields named here. */
const BROKER_OPS: Record<string, string[]> = {
  BrokerOpen: [], BrokerClose: [],
  KafkaTopics: [], KafkaGroups: [],
  KafkaTopic: ["name"], KafkaDeleteTopic: ["name"], KafkaPurgeTopic: ["name"], KafkaGroup: ["name"], KafkaDeleteGroup: ["name"],
  KafkaCreateTopic: ["req"], KafkaResetOffsets: ["req"], KafkaPublish: ["req"], KafkaRead: ["req"],
  KafkaAddPartitions: ["name", "add"], KafkaSetTopicConfig: ["topic", "key", "value"],
  KafkaSchemas: [], KafkaSchemaSubject: ["subject"], KafkaSchemaCreate: ["req"], KafkaSchemaDelete: ["req"], KafkaSchemaSetCompat: ["subject", "level"],
  KafkaSerdeConfig: [], KafkaSerdeConfigSave: ["cfg"],
  BrokerTail: ["req"], BrokerUntail: ["tail"], BrokerTailMessages: ["tail", "after"],
  KafkaScan: ["req"], KafkaExport: ["req"], KafkaDeleteRecords: ["req"],
  KafkaEditOffsets: ["req"], KafkaDeleteOffsets: ["req"], KafkaTopicGroups: ["topic"],
  KafkaCluster: [], KafkaBroker: ["broker"], KafkaSetBrokerConfig: ["broker", "key", "value"], KafkaSetTopicConfigs: ["topic", "set"],
  KafkaReassign: ["req"], KafkaReassignments: ["topic"], KafkaCancelReassign: ["topic", "partitions"], KafkaElectLeaders: ["topic"],
  KafkaCloneTopic: ["from", "to"], KafkaRecreateTopic: ["name"], KafkaTopicNote: ["topic"], KafkaSaveTopicNote: ["topic", "note"], KafkaMetrics: ["req"],
  KafkaACLs: ["filter"], KafkaTopicACLs: ["topic"], KafkaCreateACL: ["acl"], KafkaDeleteACL: ["acl"],
  KafkaScramUsers: [], KafkaScramSave: ["req"], KafkaScramDelete: ["user", "mechanism"],
  KafkaQuotas: [], KafkaSetQuota: ["req"], KafkaDeleteQuota: ["entity"],
  KafkaConnectClusters: [], KafkaConnector: ["cluster", "name"], KafkaConnectPlugins: ["cluster"],
  KafkaConnectorValidate: ["req"], KafkaConnectorSave: ["req"], KafkaConnectorAction: ["req"],
  KafkaKsqlInfo: [], KafkaKsql: ["req"], KafkaKsqlStream: ["req"], KafkaKsqlTerminate: ["query"],
  KafkaRedpanda: [], KafkaTransformDelete: ["name"], KafkaDebugBundleStart: [], KafkaDebugBundleDownload: ["filename"],
  NATSAccount: [], NATSStreams: [], NATSBuckets: [],
  NATSStream: ["name"], NATSDeleteStream: ["name"], NATSDeleteBucket: ["name"], NATSDeleteConsumer: ["stream", "name"],
  NATSSaveStream: ["stream", "create"], NATSPurgeStream: ["name", "subject"], NATSRead: ["req"], NATSDeleteMsg: ["stream", "seq"],
  NATSConsumers: ["stream"], NATSSaveConsumer: ["stream", "consumer"], NATSKeys: ["bucket"], NATSEntry: ["bucket", "key"],
  NATSPut: ["bucket", "key", "value", "bin"], NATSDeleteKey: ["bucket", "key", "purge"], NATSPublish: ["req"], NATSRequest: ["req"],
  RabbitOverview: [], RabbitQueues: [], RabbitExchanges: [], RabbitConnections: [],
  RabbitQueue: ["name"], RabbitDeleteQueue: ["name"], RabbitPurgeQueue: ["name"], RabbitExchange: ["name"], RabbitDeleteExchange: ["name"], RabbitCloseConnection: ["name"],
  RabbitSaveQueue: ["req"], RabbitGet: ["req"], RabbitSaveExchange: ["req"], RabbitBind: ["binding"], RabbitUnbind: ["binding"], RabbitPublish: ["req"],
};

/** One broker operation: the connection, then its named arguments. */
const brokerOp = (op: string, args: any[]): Promise<any> => {
  const body: Record<string, unknown> = { connection: String(args[0] ?? "") };
  for (const [i, k] of BROKER_OPS[op].entries()) body[k] = args[i + 1];
  return http<any>(`/api/broker/${op}`, body).then(async (r) => {
    if (op === "BrokerTail" || op === "KafkaScan") return r?.tail ?? "";
    if (op === "KafkaDeleteRecords") return r?.start ?? 0;
    if (op === "KafkaExport") {
      // The server wrote the file to its files store (an hour's TTL); the browser downloads it.
      const name = `messages.${args[1]?.format === "csv" ? "csv" : "json"}`;
      if (r?.fileId) await saveExportFile(r.fileId, name);
      return { ...r, path: name };
    }
    if (op === "KafkaDebugBundleDownload") {
      // Like an export: the server put the bundle in its files store; the browser downloads it.
      const name = r?.file || String(args[1] ?? "debug-bundle.zip");
      if (r?.fileId) await saveExportFile(r.fileId, name);
      return name;
    }
    if (op === "NATSPut") return r?.revision ?? 0;
    if (op === "KafkaSchemaSetCompat") return r?.level ?? "";
    if (op === "BrokerTailMessages") return r ?? { messages: [], closed: true };
    return r;
  });
};

/** The broker editor tries a connection before saving it. */
const brokerTest = (req: any): Promise<any> => {
  const e = req?.entry ?? {};
  const pw = req?.change?.password;
  return http("/api/broker/test", {
    connection: e.id ?? "", driver: e.driver, host: e.host, port: e.port,
    database: e.database, params: e.params, user: e.user,
    ...(pw !== undefined ? { password: pw } : {}),
  });
};

/** An S3 endpoint as the server keeps it: host and port apart, TLS in params (empty = AWS S3 in the region). */
function s3Parts(host: string | undefined, port: number | undefined, params: string | undefined): { host: string; port: number; params: string } {
  const q = new URLSearchParams(params ?? "");
  let h = String(host ?? "").trim();
  let n = Number(port) || 0;
  const scheme = /^([a-z][a-z0-9+.-]*):\/\//i.exec(h);
  if (scheme) {
    if (scheme[1].toLowerCase() === "https") q.set("tls", "true");
    else q.delete("tls");
    h = h.slice(scheme[0].length);
  }
  const hp = /^(\[[^\]]+\]|[^:/]+)(?::(\d+))?$/.exec(h);
  if (hp) {
    if (!n && hp[2]) n = Number(hp[2]);
    h = hp[1];
  }
  // Empty or AWS's global endpoint: the region's own (the global one refuses opt-in regions' buckets).
  if (!h || /^s3(-external-1)?\.amazonaws\.com$/i.test(h)) h = `s3.${q.get("region") || "us-east-1"}.amazonaws.com`;
  // AWS is always https on 443.
  if (/\.amazonaws\.com$/i.test(h)) {
    q.set("tls", "true");
    n = 443;
  }
  if (!n) n = q.get("tls") === "true" ? 443 : 80;
  return { host: h, port: n, params: q.toString() };
}

/** One saved connection as the admin API shows it (its secrets only as hasSecret). */
async function savedConnection(id: string): Promise<Record<string, any> | undefined> {
  const all = await http<any>("/api/connections", undefined, "GET").catch(() => ({ connections: [] }));
  return ((all?.connections ?? []) as Record<string, any>[]).find((c) => c.id === id);
}

/** The server's connection input for an entry the Database tool edits: its one user is
 *  the first profile (the other profiles and a saved SSH tunnel stay as they are). */
function connInput(e: Record<string, any>, change: Record<string, any> = {}, existing?: Record<string, any>) {
  const old: any[] = existing?.profiles ?? [];
  const password = typeof change.password === "string" ? change.password : "";
  const broker = isBrokerDriver(e.driver);
  const profiles = old.length
    ? old.map((p, i) => i === 0
      ? { id: p.id, name: p.name, user: e.user ?? "", secret: password, readOnly: broker ? !!p.readOnly : !!e.readOnly }
      : { id: p.id, name: p.name, user: p.user ?? "", secret: "", readOnly: !!p.readOnly })
    : [{ name: "default", user: e.user ?? "", secret: password, readOnly: broker ? false : !!e.readOnly }];
  let host = e.host ?? "", port = Number(e.port) || 0, params = e.params ?? "";
  if (e.driver === "s3") ({ host, port, params } = s3Parts(host, port, params));
  return {
    name: e.name ?? "", driver: e.driver, host, port, database: e.database ?? "", params, profiles, showSystem: !!e.showSystem,
    ...(existing?.ssh ? { ssh: { host: existing.ssh.host, port: existing.ssh.port, user: existing.ssh.user, auth: existing.ssh.auth, secret: "", knownHosts: existing.ssh.knownHosts ?? "" } } : {}),
  };
}

/** The Database tool's connection editor saves a connection (database or broker). */
async function vaultSave(req: any): Promise<any> {
  const e = req?.entry ?? {};
  const existing = e.id ? await savedConnection(e.id) : undefined;
  const body = connInput(e, req?.change ?? {}, existing);
  const r = e.id
    ? await http<any>(`/api/connections/${encodeURIComponent(e.id)}`, body, "PUT")
    : await http<any>("/api/connections", body, "POST");
  const id: string = r?.connection?.id ?? e.id ?? "";
  if (id) setConnFolder(id, String(e.folder ?? "")); // a folder is this browser's, not the server's
  return vaultEntry(r.connection);
}

/** The editor's Test connection: the connection as it is typed, saved or not. */
async function dbTest(req: any): Promise<any> {
  const e = req?.entry ?? {};
  const existing = e.id ? await savedConnection(e.id) : undefined;
  const body = { ...connInput(e, req?.change ?? {}, existing), id: e.id ?? "" };
  const p = await http<any>("/api/connections/probe", body);
  if (!p?.ok) throw new Error(p?.error || "the connection failed");
  return { driver: e.driver, version: p.version ?? "", database: p.database, via: p.via, databases: p.databases ?? [] };
}

/** Save a file the browser downloads (the server writes the data, the page keeps the bytes). */
function saveBlob(name: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

async function saveExportFile(fileId: string, name: string): Promise<void> {
  await signedIn();
  const res = await fetch(`/api/files/${encodeURIComponent(fileId)}`, { credentials: "same-origin" });
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
  saveBlob(name, await res.blob());
}

/** Files picked in the browser, by the name the app keeps: the server's id for the same file. */
const pickedFiles = new Map<string, string>();
/** The connection opened last: the import preview asks the server without naming one. */
let lastConnection = "";

/** Pick a file from the browser and upload it to /api/files, the way import and run-script take one. */
async function pickAndUpload(accept?: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const input = document.createElement("input");
    input.type = "file";
    if (accept) input.accept = accept;
    input.onchange = () => {
      const file = input.files?.[0];
      if (!file) { resolve(""); return; }
      void uploadFile(file).then((id) => { pickedFiles.set(file.name, id); resolve(file.name); }, reject);
    };
    input.click();
  });
}

async function uploadFile(file: File): Promise<string> {
  await signedIn();
  const form = new FormData();
  form.append("file", file, file.name);
  const headers: Record<string, string> = {};
  if (csrf) headers["X-CSRF-Token"] = csrf;
  const res = await fetch("/api/files", { method: "POST", credentials: "same-origin", headers, body: form });
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
  const body = await res.json();
  return body?.fileId ?? body?.file?.id ?? "";
}

/** The object without its local path: the server takes the uploaded file's id instead. */
function withoutPath(o: Record<string, any> | undefined): Record<string, any> {
  const { path: _path, ...rest } = o ?? {};
  return rest;
}

/** Files the user picked to read as text, by the name the app keeps. */
const pickedText = new Map<string, File>();

async function pickTextFiles(): Promise<string[]> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.multiple = true;
    input.onchange = () => {
      const files = [...(input.files ?? [])];
      files.forEach((f) => pickedText.set(f.name, f));
      resolve(files.map((f) => f.name));
    };
    input.click();
  });
}

async function readLooseFile(path: string): Promise<{ path: string; text: string }> {
  const f = pickedText.get(path);
  if (!f) throw new Error(`${path} is not in the browser; pick it again.`);
  return { path, text: await f.text() };
}

function writeLooseFile(path: string, text: string): Promise<void> {
  saveBlob(path, new Blob([text], { type: "application/json" }));
  return Promise.resolve();
}

/** The "s3" event's handlers: this page tells them its own downloads' progress, as the desktop core does. */
const s3Handlers = new Set<(event: any) => void>();
const s3Downloads = new Map<string, AbortController>();

/** What a download is saved as: an object's own name; a zip named after the one folder picked, else the bucket. */
function s3FileName(bucket: string, keys: string[]): string {
  if (keys.length > 1) return `${bucket}.zip`;
  const last = keys[0].replace(/\/$/, "").split("/").pop() || bucket;
  return keys[0].endsWith("/") ? `${last}.zip` : last;
}

/** API-DB-S3-DOWNLOAD: starts a download the browser saves; resolves its id at once, the rest comes as "s3" events. */
function s3Transfer(req: any): Promise<string> {
  if (req?.kind !== "get") return Promise.reject(new Error("Uploading to S3 is not available on the web yet"));
  const keys: string[] = req.keys ?? [];
  if (!keys.length) return Promise.reject(new Error("Pick what to download."));
  const id = "dl-" + Date.now().toString(36) + Math.random().toString(36).slice(2);
  const ac = new AbortController();
  s3Downloads.set(id, ac);
  const job = { id, connId: req.id, kind: "get", bucket: req.bucket, name: s3FileName(req.bucket, keys), bytes: 0, total: 0, files: keys.length, filesDone: 0 };
  const emit = (more: object = {}) => s3Handlers.forEach((h) => h({ data: { ...job, ...more } }));
  emit();
  void (async () => {
    const began = Date.now();
    try {
      const res = await httpResponse("/api/db/s3/download", { connection: req.id, bucket: req.bucket, keys }, "POST", ac.signal);
      job.total = Number(res.headers.get("X-Download-Total")) || 0;
      job.files = Number(res.headers.get("X-Download-Files")) || keys.length;
      emit();
      let got = 0, tickAt = Date.now(), tickGot = 0;
      const count = new TransformStream<Uint8Array, Uint8Array>({
        transform(chunk, out) {
          got += chunk.byteLength;
          out.enqueue(chunk);
          const now = Date.now();
          if (now - tickAt < 250) return;
          job.bytes = Math.min(got, job.total); // a zip is a little more than its files
          emit({ rate: Math.round(((got - tickGot) * 1000) / (now - tickAt)) });
          tickAt = now;
          tickGot = got;
        },
      });
      // Read as a Blob, not into an array: the browser may keep a big one on disk.
      const blob = res.body ? await new Response(res.body.pipeThrough(count)).blob() : await res.blob();
      if (ac.signal.aborted) throw new Error("canceled");
      saveBlob(job.name, blob);
      job.bytes = job.total;
      job.filesDone = job.files;
      emit({ done: true, rate: Math.round((job.total * 1000) / Math.max(1, Date.now() - began)) });
    } catch (e) {
      emit({ done: true, rate: 0, error: ac.signal.aborted ? "canceled" : e instanceof Error ? e.message : String(e) });
    } finally {
      s3Downloads.delete(id);
    }
  })();
  return Promise.resolve(id);
}

const recipes = "/api/db/recipes";
const recipe = (id: string) => `${recipes}/${encodeURIComponent(id)}`;

function dispatch(method: string, a: any[]): Promise<any> {
  // AI runs in the desktop app (its core holds the models and prompts), not on melaio-web-db.
  if (method === "DBAI" || method === "LocalModels" || method.startsWith("AI")) {
    return Promise.reject(new Error("AI is available in the Melaio desktop app."));
  }
  switch (method) {
    // The app's boot: there are no projects, no AI providers and no sync here.
    case "Ping": return Promise.resolve("pong");
    case "GetSettings": return Promise.reject(new Error("settings are not available on the web yet"));
    case "ListRecentRepos": return Promise.resolve([]);
    case "SSHConfigHosts": return Promise.resolve([]);
    case "ListForgeHosts": case "Tasks": case "Products": case "Workspaces": return Promise.resolve([]);
    case "Account": return Promise.resolve({ signedIn: false });
    case "VaultSync": return Promise.resolve(null);
    case "VaultFolders": return Promise.resolve([]);
    case "VaultList":
      // An admin sees every connection; anyone else only those a role grants —
      // one with no grant would only answer "forbidden" when opened.
      return Promise.all([
        http<any>("/api/connections", undefined, "GET"),
        http<any>("/api/me/permissions", undefined, "GET").catch(() => ({ permissions: [] })),
        http<any>("/api/auth/me", undefined, "GET").catch(() => ({ isAdmin: false })),
      ]).then(([r, p, me]) => {
        const all = (r?.connections ?? []) as { id?: string }[];
        if (me?.isAdmin) return all.map(vaultEntry);
        const mine = new Set<string>(((p?.permissions ?? []) as { connection?: string }[]).map((x) => String(x.connection ?? "")));
        return all.filter((c) => mine.has(String(c.id ?? ""))).map(vaultEntry);
      });
    case "VaultSave": return vaultSave(a[0] ?? {});
    case "VaultDelete": return http(`/api/connections/${encodeURIComponent(a[0])}`, undefined, "DELETE");
    // API-CONN-COLOR: this account's own colour for a connection
    case "DBConnColor": return http(`/api/connections/${encodeURIComponent(a[0])}/color`, { color: a[1] ?? "" }, "PUT");
    case "DBTest": return dbTest(a[0] ?? {});
    case "VaultSecret": return Promise.reject(new Error("a saved password can't be shown on the web — set a new one"));
    case "BrokerTest": return brokerTest(a[0]);

    // Loose files: recipe export reads and writes a picked file in the browser.
    case "PickTextFiles": return pickTextFiles();
    case "ReadLooseFile": return readLooseFile(a[0]);
    case "WriteLooseFile": return writeLooseFile(a[0], String(a[1] ?? ""));
    case "ShowInFinder": return Promise.resolve(undefined);

    // Exporting: melaio-web-db writes the file and the browser saves it.
    case "SaveTextFileAs": {
      const [name, data] = a as [string, string | undefined];
      if (typeof data === "string" && data) saveBlob(name, new Blob([data], { type: "text/plain" }));
      return Promise.resolve(name);
    }
    case "DBExport": return http<any>("/api/db/export", { connection: a[0], token: a[1], ...a[2] }, "POST", a[3]).then(async (r) => { if (r?.fileId) await saveExportFile(r.fileId, a[2]?.path ?? "export"); return r; });
    case "DBExportProgress": return http<any>("/api/db/export-progress", { token: a[0] }).then((r) => r?.rows ?? 0);
    case "DBDump": return http<any>("/api/db/dump", { connection: a[0], token: a[1], ...a[2] }, "POST", a[3]).then(async (r) => { if (r?.fileId) await saveExportFile(r.fileId, a[2]?.path ?? "dump.sql"); return r; });
    case "DBExportSeed": return http<any>("/api/db/export-seed", { token: a[0], ...a[1] }, "POST", a[2]).then(async (r) => { if (r?.fileId) await saveExportFile(r.fileId, a[1]?.path ?? "export"); return r; });
    case "DBExportMask": return http<any>("/api/db/export-mask", { token: a[0], ...a[1] }, "POST", a[2]).then(async (r) => { if (r?.fileId) await saveExportFile(r.fileId, a[1]?.path ?? "export"); return r; });

    // Import and scripts: the picked file is uploaded first, then named by its id.
    case "DBPickImportFile": return pickAndUpload(".csv,.tsv,.txt,.json,.jsonl,.xlsx,.xls,.sql,.md");
    case "DBPickScriptFile": return pickAndUpload(".sql,.txt");
    case "DBPickFile": return pickAndUpload();
    case "DBImportPreview": {
      const o = a[0] ?? {};
      return http("/api/db/import-preview", { connection: lastConnection, fileId: pickedFiles.get(o.path) ?? "", ...withoutPath(o) }, "POST", a[1]);
    }
    case "DBImportProgress": return http<any>("/api/db/import-progress", { token: a[0] }).then((r) => r?.rows ?? 0);
    case "DBImport": {
      const req = a[2] ?? {};
      return http<any>("/api/db/import", { connection: a[0], token: a[1], fileId: pickedFiles.get(req.path) ?? "", ...withoutPath(req) }, "POST", a[3]);
    }
    case "DBRunScript": {
      const req = a[2] ?? {};
      return http<any>("/api/db/run-script", { connection: a[0], token: a[1], fileId: pickedFiles.get(req.path) ?? "", ...withoutPath(req) }, "POST", a[3]);
    }

    // Browsing and querying (API-DB-…).
    case "DBOpen": lastConnection = a[0]; return http("/api/db/open", { connection: a[0] }, "POST", a[1]);
    case "DBOpenIds": return http("/api/db/open-ids", {});
    case "DBDatabases": return http("/api/db/databases", { connection: a[0] });
    case "DBTree": return http("/api/db/tree", { connection: a[0], database: a[1] });
    case "DBTable": return http("/api/db/table", { connection: a[0], database: a[1], schema: a[2], name: a[3] });
    case "DBRows": return http("/api/db/rows", { connection: a[0], ...a[1] }, "POST", a[2]);
    case "DBCount": return http("/api/db/count", { connection: a[0], ...a[1] }, "POST", a[2]);
    case "DBDistinct": return http("/api/db/distinct", { connection: a[0], ...a[1], col: a[2] }, "POST", a[3]);
    case "DBExec": return http("/api/db/exec", { connection: a[0], session: a[1], database: a[2], sql: a[3], limit: a[4] }, "POST", a[5]);
    case "DBEndSession": return http("/api/db/end-session", { connection: a[0], session: a[1] });
    case "DBClose": return http("/api/db/close", { connection: a[0] });
    case "DBObjects": return http("/api/db/objects", { connection: a[0], database: a[1], schema: a[2], table: a[3] });
    case "DBObjectDDL": return http("/api/db/object-ddl", { connection: a[0], database: a[1], schema: a[2], object: a[3] });
    case "DBSearchData": return http("/api/db/search-data", { connection: a[0], ...a[1] }, "POST", a[2]);
    case "DBHistory": return http("/api/db/history", { connection: a[0], limit: a[1] });
    case "DBAddHistory": return Promise.resolve(a[0]); // the server records a run itself
    case "DBColRules": return http("/api/db/col-rules", {});
    case "SaveDBColRules": return http("/api/db/col-rules", { rules: a[0] });
    // My scripts: on the server for the signed-in account, not in this browser.
    // API-DB-SCRIPT-LIST
    case "DBScripts": return http("/api/db/scripts", undefined, "GET");
    // API-DB-SCRIPT-SAVE
    case "DBSaveScript": return http("/api/db/scripts", a[0]);
    // API-DB-SCRIPT-DELETE
    case "DBDeleteScript": return http(`/api/db/scripts/${encodeURIComponent(a[0])}`, undefined, "DELETE");
    // Sharing rows (spec P4). API-PERM-ME: the switch and my grants decide the Share button.
    case "ShareAccess": return http("/api/me/permissions", undefined, "GET");
    // API-SHARE-CREATE
    case "ShareCreate": return http("/api/shares", a[0]);
    // API-SHARE-OPEN: a public link opens signed out; a private one sends a signed-out visitor to the login page and back (US-P4.2.2 AC1, AC2).
    case "ShareOpen": return http(`/api/shares/${encodeURIComponent(a[0])}`, undefined, "GET").catch((e) => {
      if (e?.status === 401) location.replace(loginURL(location.pathname));
      throw e;
    });
    // API-SHARE-LIST: my share links (US-P4.2.3)
    case "ShareList": return http("/api/shares", undefined, "GET");
    // API-SHARE-RENEW: a new expiry for one of my share links (US-P7.2.2)
    case "ShareRenew": return http(`/api/shares/${encodeURIComponent(a[0])}/expiry`, { expiresInDays: a[1] }, "PUT");
    // API-SHARE-DELETE: Remove (Stop for a ref link) one of my share links
    case "ShareDelete": return http(`/api/shares/${encodeURIComponent(a[0])}`, undefined, "DELETE");
    case "DBPreviewDML": return http("/api/db/preview-dml", { connection: a[0], session: a[1], database: a[2], sql: a[3] }, "POST", a[4]);
    case "DBPlanEdits": return http("/api/db/plan-edits", { connection: a[0], ...a[1] });
    case "DBApply": return http("/api/db/apply", { connection: a[0], ...a[1] });
    case "DBPlanAlter": return http("/api/db/plan-alter", { connection: a[0], ...a[1] });
    case "DBAlter": return http("/api/db/alter", { connection: a[0], ...a[1] });
    case "DBCompare": return http("/api/db/compare", a[0], "POST", a[1]);
    case "DBDiffSchema": return http("/api/db/diff-schema", a[0], "POST", a[1]);
    case "DBPlanSync": return http("/api/db/plan-sync", a[0]);
    case "DBSync": return http("/api/db/sync", a[0]);
    case "DBClassify": return Promise.resolve([]); // the server classifies by connection, not by driver

    // Redis (driver "redis"): the key browser, the workbench, INFO and Pub/Sub.
    // API-DB-REDIS-SCAN
    case "RedisScan": return http("/api/db/redis/scan", { connection: a[0], ...a[1] }, "POST", a[2]);
    // API-DB-REDIS-KEY
    case "RedisKey": return http("/api/db/redis/key", { connection: a[0], ...a[1] }, "POST", a[2]);
    // API-DB-REDIS-CMD
    case "RedisCmd": return http("/api/db/redis/cmd", { connection: a[0], ...a[1] });
    // API-DB-REDIS-EXEC
    case "RedisExec": return http("/api/db/redis/exec", { connection: a[0], db: a[1], text: a[2] }, "POST", a[3]);
    // API-DB-REDIS-INFO
    case "RedisInfo": return http("/api/db/redis/info", { connection: a[0] });
    // API-DB-REDIS-SUBSCRIBE
    case "RedisSubscribe": return http<any>("/api/db/redis/subscribe", { connection: a[0], channels: a[1], patterns: a[2] }).then((r) => r?.sub ?? "");
    // API-DB-REDIS-MESSAGES
    case "RedisMessages": return http("/api/db/redis/messages", { connection: a[0], sub: a[1], after: a[2] });
    // API-DB-REDIS-UNSUBSCRIBE
    case "RedisUnsubscribe": return http("/api/db/redis/unsubscribe", { connection: a[0], sub: a[1] });

    // S3 (driver "s3"): the bucket and object browser, its metadata and tags.
    // API-DB-S3-BUCKETS
    case "S3Buckets": return http("/api/db/s3/buckets", { connection: a[0] }, "POST", a[1]);
    // API-DB-S3-CHECK-BUCKET
    case "S3CheckBucket": return http("/api/db/s3/check-bucket", { connection: a[0], bucket: a[1] }, "POST", a[2]);
    // API-DB-S3-OBJECTS
    case "S3Objects": return http("/api/db/s3/objects", { connection: a[0], ...a[1] }, "POST", a[2]);
    // API-DB-S3-HEAD
    case "S3Head": return http("/api/db/s3/head", { connection: a[0], bucket: a[1], key: a[2] }, "POST", a[3]);
    // API-DB-S3-PREVIEW
    case "S3Preview": return http("/api/db/s3/preview", { connection: a[0], bucket: a[1], key: a[2] }, "POST", a[3]);
    // API-DB-S3-PRESIGN
    case "S3Presign": return http("/api/db/s3/presign", a[0], "POST", a[1]);
    // API-DB-S3-DOWNLOAD (a transfer of kind "get")
    case "S3Transfer": return s3Transfer(a[0]);
    case "S3CancelTransfer": s3Downloads.get(a[0])?.abort(); return Promise.resolve();
    // API-DB-S3-SET-META
    case "S3SetMeta": return http("/api/db/s3/set-meta", a[0], "POST", a[1]);
    // API-DB-S3-SET-TAGS
    case "S3SetTags": return http("/api/db/s3/set-tags", a[0]);
    // API-DB-S3-DELETE-PREVIEW
    case "S3DeletePreview": return http("/api/db/s3/delete-preview", a[0], "POST", a[1]);
    // API-DB-S3-DELETE
    case "S3Delete": return http("/api/db/s3/delete", a[0]);
    // API-DB-S3-COPY
    case "S3Copy": return http("/api/db/s3/copy", a[0]);
    // API-DB-S3-RENAME
    case "S3Rename": return http("/api/db/s3/rename", a[0]);
    // API-DB-S3-MKDIR
    case "S3Mkdir": return http("/api/db/s3/mkdir", { connection: a[0], bucket: a[1], key: a[2] });
    // API-DB-S3-CREATE-BUCKET
    case "S3CreateBucket": return http("/api/db/s3/create-bucket", { connection: a[0], name: a[1], region: a[2] });
    // API-DB-S3-DELETE-BUCKET
    case "S3DeleteBucket": return http("/api/db/s3/delete-bucket", { connection: a[0], bucket: a[1] });

    // Elasticsearch (driver "elasticsearch"): the REST API, a request at a time.
    // API-DB-ES-REQUEST
    case "ESRequest": return http("/api/db/es/request", { connection: a[0], ...a[1] }, "POST", a[2]);

    // Monitor.
    case "DBActivity": return http("/api/db/activity", { connection: a[0], database: a[1] });
    case "DBLocks": return http("/api/db/locks", { connection: a[0], database: a[1] });
    case "DBDashboard": return http("/api/db/dashboard", { connection: a[0], database: a[1] });
    case "DBTopTables": return http("/api/db/top-tables", { connection: a[0], database: a[1] });
    case "DBTerminate": return http("/api/db/terminate", { connection: a[0], database: a[1], pid: a[2], end: a[3] });
    case "CHMonitor": return http("/api/db/ch/monitor", { connection: a[0], database: a[1], view: a[2] });
    case "CHQueryLog": return http("/api/db/ch/query-log", { ...a[3], connection: a[0], database: a[1], view: a[2] });
    case "CHKill": return http("/api/db/ch/kill", { connection: a[0], database: a[1], kind: a[2], id: a[3] });
    case "CHTableStats": return http("/api/db/ch/table-stats", { connection: a[0], database: a[1], schema: a[2], table: a[3] });

    // Data operations and recipes.
    case "DBAnalyzeTransfer": return http("/api/db/analyze-transfer", a[0]);
    case "DBAnalyzeSeed": return http("/api/db/analyze-seed", a[0]);
    case "DBPreviewSeed": return http("/api/db/preview-seed", { planId: a[0], digest: a[1] });
    case "DBAnalyzeSubset": return http("/api/db/analyze-subset", a[0]);
    case "DBPreviewSubset": return http("/api/db/preview-subset", a[0]);
    case "DBAnalyzeMask": return http("/api/db/analyze-mask", a[0]);
    case "DBPreviewMask": return http("/api/db/preview-mask", a[0]);
    case "DBGenerateMaskKey": return http("/api/db/generate-mask-key", a[0]);
    case "DBStartOperation": return http("/api/db/start-operation", a[0]);
    case "DBStartSeedOperation": return http("/api/db/start-seed-operation", a[0]);
    case "DBOperation": return http("/api/db/operation", { id: a[0] });
    case "DBOperationRuns": return http("/api/db/operation-runs", { limit: a[0] });
    case "DBCancelOperation": return http("/api/db/cancel-operation", { id: a[0] });
    case "DBOperationRetention": return http("/api/db/operation-retention", undefined, "GET");
    case "DBSetOperationRetention": return http("/api/db/operation-retention", { days: a[0] }, "PUT");
    case "DBRecipes": return http(recipes, undefined, "GET");
    case "DBRecipe": return http(recipe(a[0]), undefined, "GET");
    case "DBSaveRecipe": return http(recipes, a[0]);
    case "DBDuplicateRecipe": return http(`${recipe(a[0])}/duplicate`, { name: a[1] });
    case "DBRenameRecipe": return http(recipe(a[0]), { name: a[1] }, "PUT");
    case "DBDeleteRecipe": return http(recipe(a[0]), undefined, "DELETE");
    case "DBExportRecipe": return http(`${recipe(a[0])}/export`, undefined, "GET");
    case "DBImportRecipe": return http(`${recipes}/import`, a[0]);
    default:
      if (method in BROKER_OPS) return brokerOp(method, a);
  }
  return Promise.reject(new Error(`${method} is not available on the web yet`));
}

/** The Wails call bridge, backed by melaio-web-db's HTTP API. */
export const Call = {
  ByName(binding: string, ...args: any[]): Promise<any> & { cancel(): void } {
    const p = dispatch(binding.replace(/^main\.AppService\./, ""), args);
    return Object.assign(p, { cancel: () => undefined });
  },
};

/** Window-to-window events: there is one window, so none of them fire but "s3", this page's own downloads. */
export const Events = {
  On: async (name: string, handler: (event: any) => void) => {
    if (name !== "s3") return () => undefined;
    s3Handlers.add(handler);
    return () => { s3Handlers.delete(handler); };
  },
  Once: async (_name: string, _handler: (event: any) => void) => () => undefined,
  Emit: async (_name: string, _data?: any) => undefined,
  Off: () => undefined,
};

/** Window controls: a browser tab has none of them. */
export const Window = {
  Close: async () => undefined,
  Minimise: async () => undefined,
  ToggleMaximise: async () => undefined,
  IsMaximised: async () => false,
};
