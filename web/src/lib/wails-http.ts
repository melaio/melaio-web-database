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

let csrf: string | null = null;
let auth: Promise<void> | null = null;

async function signedIn(): Promise<void> {
  if (csrf) return;
  auth ??= (async () => {
    try {
      const res = await fetch("/api/auth/me", { credentials: "same-origin", headers: { Accept: "application/json" } });
      if (res.ok) {
        const body = await res.json();
        csrf = typeof body?.csrfToken === "string" ? body.csrfToken : null;
      } else if (res.status === 401) {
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

async function http<T>(path: string, body?: unknown, method: "POST" | "GET" | "PUT" | "DELETE" = "POST", signal?: AbortSignal): Promise<T> {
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
    try {
      const err = await res.json();
      if (typeof err?.error === "string") message = err.error;
    } catch {
      /* not JSON */
    }
    throw Object.assign(new Error(message), { status: res.status });
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** The broker drivers: a connection of one of these is a message broker, not a database. */
const BROKER_DRIVERS = new Set(["kafka", "nats", "rabbitmq"]);
const isBrokerDriver = (d?: string) => !!d && BROKER_DRIVERS.has(d);

/** A melaio-web-db connection, as the Database tool's vault list shows it. */
const vaultEntry = (c: Record<string, any>) => ({
  id: c.id, kind: isBrokerDriver(c.driver) ? "broker" as const : "db" as const, name: c.name, driver: c.driver, database: c.database,
  host: c.host, port: c.port, params: c.params,
  user: c.profiles?.[0]?.user ?? c.user,
  hasPassword: c.profiles ? !!c.profiles[0]?.hasSecret : !!c.hasPassword,
  created: 0, updated: 0,
});

/** Every broker operation takes the connection id, then the fields named here. */
const BROKER_OPS: Record<string, string[]> = {
  BrokerOpen: [], BrokerClose: [],
  KafkaTopics: [], KafkaGroups: [],
  KafkaTopic: ["name"], KafkaDeleteTopic: ["name"], KafkaPurgeTopic: ["name"], KafkaGroup: ["name"], KafkaDeleteGroup: ["name"],
  KafkaCreateTopic: ["req"], KafkaResetOffsets: ["req"], KafkaPublish: ["req"], KafkaRead: ["req"],
  KafkaAddPartitions: ["name", "add"], KafkaSetTopicConfig: ["topic", "key", "value"],
  BrokerTail: ["req"], BrokerUntail: ["tail"], BrokerTailMessages: ["tail", "after"],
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
  return http<any>(`/api/broker/${op}`, body).then((r) => {
    if (op === "BrokerTail") return r?.tail ?? "";
    if (op === "NATSPut") return r?.revision ?? 0;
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

/** The broker editor saves a connection as a melaio-web-db connection with one profile. */
async function vaultSave(req: any): Promise<any> {
  const e = req?.entry ?? {};
  if (!isBrokerDriver(e.driver)) throw new Error("Only broker connections can be saved here.");
  let profile: { id?: string; name: string; user: string } = { name: "default", user: e.user ?? "" };
  if (e.id) {
    const all = await http<any>("/api/connections", undefined, "GET").catch(() => ({ connections: [] }));
    const p = ((all?.connections ?? []) as any[]).find((c) => c.id === e.id)?.profiles?.[0];
    if (p) profile = { id: p.id, name: p.name, user: e.user ?? p.user ?? "" };
  }
  const body = {
    name: e.name ?? "", driver: e.driver, host: e.host ?? "", port: e.port ?? 0,
    database: e.database ?? "", params: e.params ?? "",
    profiles: [{ ...(profile.id ? { id: profile.id } : {}), name: profile.name, user: profile.user, secret: req?.change?.password ?? "", readOnly: false }],
  };
  const r = e.id
    ? await http<any>(`/api/connections/${encodeURIComponent(e.id)}`, body, "PUT")
    : await http<any>("/api/connections", body, "POST");
  return vaultEntry(r.connection);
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
    case "DBObjects": return http("/api/db/objects", { connection: a[0], database: a[1], schema: a[2] });
    case "DBObjectDDL": return http("/api/db/object-ddl", { connection: a[0], database: a[1], schema: a[2], object: a[3] });
    case "DBSearchData": return http("/api/db/search-data", { connection: a[0], ...a[1] }, "POST", a[2]);
    case "DBHistory": return http("/api/db/history", { connection: a[0], limit: a[1] });
    case "DBAddHistory": return Promise.resolve(a[0]); // the server records a run itself
    case "DBColRules": return http("/api/db/col-rules", {});
    case "SaveDBColRules": return http("/api/db/col-rules", { rules: a[0] });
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

    // Monitor.
    case "DBActivity": return http("/api/db/activity", { connection: a[0], database: a[1] });
    case "DBLocks": return http("/api/db/locks", { connection: a[0], database: a[1] });
    case "DBDashboard": return http("/api/db/dashboard", { connection: a[0], database: a[1] });
    case "DBTopTables": return http("/api/db/top-tables", { connection: a[0], database: a[1] });
    case "DBTerminate": return http("/api/db/terminate", { connection: a[0], database: a[1], pid: a[2], end: a[3] });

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

/** Window-to-window events: there is one window, so none of them fire. */
export const Events = {
  On: async (_name: string, _handler: (event: any) => void) => () => undefined,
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
