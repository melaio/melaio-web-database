// TS mirror of internal/core/types.go (json tag = field name). Keep in sync by hand.

export type ForgeKind = "github" | "gitlab";
export interface ForgeHost { id: string; kind: ForgeKind; baseUrl: string; keychainRef: string; user: string; connected: boolean }

export interface Repo { id: string; name: string /* its folder's */; alias?: string /* the name the user shows it by */; path: string; remoteUrl: string; forgeHostId: string; branch: string; ahead?: number; behind?: number; lastOpened: string; pending: number; git: boolean /* false: plain folder, coding only */; lazy?: boolean /* registered without loading project services */; missing?: boolean /* its folder is gone (US-P6.2.2) */; source?: "docs" | "code" /* from the project's .melaio/project.json */;
  /** Where it reads its SDD tasks and docs while in no product (P91); a product's choice wins. None = Melaio. */
  taskSource?: TaskSource; docSource?: DocSource }

export type MRFilter = "review-requested" | "authored" | "all";
export interface User { login: string; name: string; avatarUrl: string }
/** A merge request label; GitLab scoped labels keep "scope::value". */
export interface Label { name: string; color?: string; textColor?: string }

export interface MR {
  id: string; forgeId: string; number: number; title: string; description: string;
  author: User; reviewers: User[]; state: "open" | "merged" | "closed"; draft: boolean; labels?: Label[];
  sourceBranch: string; targetBranch: string; baseSha: string; startSha: string; headSha: string;
  filesChanged: number; additions: number; deletions: number; unresolved: number; drafts: number;
  changedSince: boolean; approved: boolean; updatedAt: string; webUrl: string;
  /** Only when the forge payload has them (no extra requests). */
  createdAt?: string; fromFork?: boolean;
  /** The forge's merge check ("" / absent: the forge didn't say — GitHub lists, merged / closed MRs). */
  mergeable?: Mergeable; mergeDetail?: string;
  pipeline?: { status: string; webUrl?: string };
}
export type Mergeable = "mergeable" | "conflicts" | "behind" | "blocked" | "checking" | "unknown" | "";
/** Who approved a merge request and whether you may merge it (the forge's checks stay in MR.mergeable). */
export interface MRMergeInfo {
  approvedBy: User[];
  /** Approvals the project's rules require / still missing (GitLab); 0 = none or unknown. */
  required?: number; left?: number;
  /** GitHub: reviewers whose latest review requests changes. */
  changesRequested?: User[];
  canMerge: boolean; why?: string;
  /** Allowed merge methods; defaults for squash and deleting the source branch. */
  methods?: MergeMethod[]; squash?: boolean; removeSource?: boolean;
}
export type MergeMethod = "merge" | "squash" | "rebase";
/** Merge on the forge, at the head you reviewed (refused if it moved). */
export interface MergeMRReq { mrId: string; sha: string; method?: MergeMethod; removeSource?: boolean; message?: string }
/** A local, working-tree-free merge of the MR head into its freshly fetched target. */
export interface MRConflicts { checked: boolean; gitTooOld?: boolean; conflicted: boolean; files: string[]; target: string; targetSha: string; headSha: string; fetchError?: string }
/** "Resolve locally": the source branch checked out with the target merged in. */
export interface MRMergeRes { branch: string; target: string; message: string; state?: GitRepoState; conflicts: string[]; repo: Repo; canPush: boolean; pushWhy?: string }
/** How "Resolve locally" settles an MR's conflicts: update its source branch, resolve on a new branch, or build the merge result to test. */
export type ResolveStrategy = "update" | "new-branch" | "preview";
export interface ResolveMRReq { strategy: ResolveStrategy; branch?: string; mode?: "merge" | "rebase"; stash?: boolean; useExisting?: boolean }
export interface CloneMRReq { target: string; branch?: string; method?: "cherry-pick" | "merge"; commits?: string[]; stash?: boolean }
export interface CloneBranchReq { source: string; target: string; branch?: string; method?: "cherry-pick" | "merge"; commits?: string[]; stash?: boolean }
export interface MRCommit { sha: string; subject: string; author: User; when: string; parents: string[]; merge: boolean; fixup: boolean }
export interface MRCommitList { commits: MRCommit[]; source: "forge" | "git"; range?: string }
export interface MRStep { cmd: string; note?: string; ok: boolean }
/** Outcome of ResolveMR / CloneMR: `error` when it failed part-way (the steps it ran are still listed). */
export interface MRFlowRes extends MRMergeRes { strategy: ResolveStrategy | "clone"; mode: "merge" | "rebase" | "cherry-pick"; base: string; created: boolean; stashed: boolean; needsForce?: boolean; steps: MRStep[]; skipped?: string[]; error?: string }

export type ReviewKind = "mr" | "local" | "commit";
export type FileStatus = "A" | "M" | "D" | "R";
export interface FileStat { path: string; oldPath?: string; status: FileStatus; additions: number; deletions: number; binary: boolean; viewed: boolean; threads: number; blobId?: string }
export interface Review { id: string; kind: ReviewKind; mrId?: string; title: string; leftRef: string; rightRef: string; leftName: string; baseSha: string; headSha: string; files: FileStat[]; mrState?: MR["state"]; webUrl?: string; mr?: MR }
export interface OpenReviewReq { mrId?: string; commit?: string; leftRef?: string; rightRef?: string; target?: string /* review like an MR into this branch */; checkout: boolean }
export interface DiffOptions { ignoreWhitespace: boolean; blame: boolean; context: number }

export type LineKind = "ctx" | "add" | "del";
export interface WordRun { start: number; end: number; changed: boolean }
export interface BlameRef { sha: string; author: string; when: string; summary: string }
export interface Line { kind: LineKind; oldNo?: number; newNo?: number; text: string; words?: WordRun[]; blame?: BlameRef }
export interface Hunk { id: string; header: string; oldStart: number; oldLen: number; newStart: number; newLen: number; lines: Line[] }
export interface FileDiff { path: string; oldPath?: string; status: FileStatus; language: string; binary: boolean; tooLarge: boolean; hunks: Hunk[] }

export interface Commit { sha: string; author: User; when: string; subject: string; body?: string }
export type RefKind = "head" | "branch" | "remote" | "tag";
export interface Ref { name: string; kind: RefKind }
export interface GraphCommit extends Commit { parents: string[]; refs: Ref[] }
export interface CommitDetail extends GraphCommit { files: FileStat[] }
export interface LogReq { path?: string; all: boolean; limit: number; skip: number; author?: string; grep?: string; since?: string }
export interface MRLink { number: number; title: string; webUrl: string }
export interface TraceReq { path: string; rev: string; startLine: number; endLine: number }
export interface TraceEntry { commit: Commit; path: string; oldPath?: string; hunks: Hunk[]; mr?: MRLink; mrLookup: "found" | "none" | "unavailable" }
export interface SearchReq { pickaxe?: string; regex?: string; path?: string; limit: number }
export interface BlameLinesReq { path: string; oldPath?: string; status: string; oldLines: number[]; newLines: number[] }
export interface FileBlame { path: string; old: Record<string, BlameRef> | null; new: Record<string, BlameRef> | null }
/** Whether a forge host's saved token still works (Settings › Git › Check token). */
export interface ForgeCheck { ok: boolean; user?: string; ms: number; error?: string; hint?: string }
/** Whether git reaches a repository's origin with this machine's credentials (Settings › Git). */
export interface RemoteCheck { remote: string; via: "ssh" | "https" | "other"; ok: boolean; ms: number; heads: number; error?: string; hint?: string }
export interface SyncResult { branch: string; upstream?: string; refsUpdated: number; fastForwarded: number; behind: number; ahead: number; skipped?: string; repo: Repo }
export interface FileContent { path: string; rev: string; text: string; size: number; binary: boolean; tooLarge: boolean; hash?: string; missing?: boolean }
export interface WriteFileReq { path: string; text: string; baseHash: string; create?: boolean }
export interface StatusEntry {
  path: string; origPath?: string; index?: string; work?: string; untracked?: boolean; conflicted?: boolean;
  /** staged lines added / deleted */ indexAdd?: number; indexDel?: number;
  /** unstaged lines added / deleted (a new file: its lines) */ workAdd?: number; workDel?: number; binary?: boolean;
}
export interface HeadInfo { sha: string; subject: string; message: string; pushed: boolean }
export interface WorkStatus { branch: string; upstream?: string; ahead: number; behind: number; head?: HeadInfo; entries: StatusEntry[] }
export interface CommitReq { message: string; amend: boolean; paths?: string[]; /** commit just paths: the rest of the index stays staged */ only?: boolean }
export interface FileRev extends Commit { path: string; oldPath?: string; status: string; parent?: string; merge?: boolean }
export interface BlameReq { path: string; rev: string; /** only this line (inline blame) */ line?: number; /** the unsaved buffer: blamed as it is (git blame --contents) */ contents?: string }
export interface BlameRes { path: string; lines: BlameRef[] }

export type CommentState = "draft" | "sent" | "resolved" | "note";
export interface Comment {
  id: string; reviewId: string; hunkId: string; path: string; oldPath?: string; side: "old" | "new"; line: number;
  oldLine?: number; newLine?: number; body: string; author: User; parentId?: string;
  forgeCommentId?: string; forgeThreadId?: string; state: CommentState; createdAt: string; ai?: AIMeta;
  /** A scan note: the conversation it is being discussed / fixed in (US-P70.2.1). */ convId?: string;
  /** A scan note's state in core (US-P70.3.1): "" Open (omitted), "fixing" while a fix waits for review, "fixed". */ fix?: "" | "fixing" | "fixed";
}
export type Severity = "critical" | "high" | "medium" | "low";
export const SEV_LABEL: Record<Severity, string> = { critical: "Critical", high: "High", medium: "Medium", low: "Low" };
export interface AIMeta { engine: AIEngine; severity?: Severity; category?: string; startLine?: number; endLine?: number; suggestion?: string; jobId?: string;
  /** The finding's check item, and the check set of the scan that made it (a re-scan of the same set replaces it; US-P57.1.1). */
  check?: string; checks?: string[] }
export type AIEngine = "claude" | "ocr";
export interface AISettings { engine: AIEngine; claudePath: string; ocrPath: string; model: string; effort: "low" | "medium" | "high";
  /** Depth of merge request reviews ("" = high: deep); `effort` is for your own changes and commits. */
  mrEffort?: "" | "low" | "medium" | "high";
  /** Checks ticked by default for a repository with no memory (absent = bugs, security); the ticks remembered per repository. */
  scanChecks?: string[]; repoChecks?: Record<string, CheckIds>;
  /** Open Code Review's --model ("" = the model in OCR's own config); `model` is AI native's. */
  ocrModel?: string;
  ruleFile: string; instructions: string; useOcrRules: boolean; flow: string;
  minSeverity: Severity; maxFindings: number; applySuggestions: boolean; tagFindings: boolean;
  /** AI providers the assistant and AI review run on ("" = the Claude sign-in). */
  assistProvider?: string; reviewProvider?: string;
  /** The assistant's default effort ("" = DEFAULT_EFFORT, medium); a conversation can pick its own. */
  assistEffort?: Effort | "";
  /** Auto-continue for every message: how many more parts an unfinished answer runs on its own; 0 / absent = off. */
  autoContinue?: number;
  /** Auto-compact: a conversation near 70 % of its context window is summarized on its own — Codex after the turn, the others before the next message; absent = off. */
  autoCompact?: boolean;
  /** The assistant runs Claude Code's (read-only) subagents without asking; absent = each one asks. */
  subagents?: boolean;
  /** Sub-sessions of a conversation that run at once (P31); 0 / absent = 3. */
  sessionConcurrency?: number;
  /** Two sub-sessions may work in one checkout (P31); no Settings control yet. */
  sessionShareWorktree?: boolean;
  /** A finished session's clean worktree is kept (P31); no Settings control yet. */
  sessionKeepWorktrees?: boolean;
  /** Repo map size per prompt (Phase 1): "" = 3k. */
  repoMap?: RepoMapSize;
  /** Code search's places in a conversation's first turn (Phase 2): "" = on. */
  codeSearch?: "" | "off";
  /** The code graph in the AI's tools and its background builds: "" = on, off = never. */
  codeGraph?: "" | "off";
  /** Project knowledge's items in prompts (US-LM.4.1): "" = on. */
  projectKnowledge?: "" | "off";
  /** Library experts' work logs, kept at a Lead's verdict and offered by area (US-P64.1.1): "" = off. */
  expertDossier?: "" | "on";
  /** The expert sleep that merges/trims an expert's lessons into proposals (US-P64.1.3): "" = economy. */
  expertSleep?: "" | "off" | "local" | "economy";
  /** The user's always-on preferences in every prompt (US-LM.9.1): "" = on. */
  preferences?: "" | "off";
  /** The confirmed lessons of earlier runs about the places a request touches (US-LM.5.2): "" = on. */
  experience?: "" | "off";
  /** Knowledge proposals after a run (US-LM.4.3): "on" = ask the Economy model; "" = off (the default). */
  knowledgeProposals?: "on" | "";
  /** Preference proposals under a conversation's turn (US-LM.9.2): "on" = show the card; "" = off (the default). */
  preferenceProposals?: "on" | "";
  /** Fact proposer (US-P34.3.2/AC6): "on" = the Economy model reads the first decided run of every third conversation, within a daily cost cap; "" = off, facts come only from repeated failures. */
  factProposer?: "on" | "";
  /** Context doctrine (US-LM.8.1): the assistant's and the Lead's system prompts end with how to keep a long conversation's context lean; "" = on. */
  contextDoctrine?: "" | "off";
  /** Search and reference chats: the assistant searches and reads this project's past chats without asking; "" = on, off = never. */
  pastChats?: "" | "off";
  /** First-turn context (US-P88.4.1): what a new conversation starts in; "" or "full" = Full, "lean" = Lean (no repo map, code search, project knowledge or experience in a new session's first turn). */
  firstTurnContext?: "" | "full" | "lean";
  /** Conversation titles: after a conversation's first answer, one small call names it (Economy's model when set); "" = on, off = no automatic call. */
  convTitles?: "" | "off";
  /** Write answers into the spec (US-P22.3.3): an AskCard answer in a chat about a story or a spec goes into its ## Decisions; "" = on. */
  specDecisions?: "" | "off";
  /** The open file's text in prompts (US-P15.1.2): "" = when changed (a clean file goes by its path), always. */
  activeFile?: "" | "always";
  /** MCP servers in chat (US-P15.3.1): "" = mine and Melaio's (local models: Melaio's only), all, melaio (--strict-mcp-config). */
  chatMCP?: "" | "all" | "melaio";
  /** Drop the tool groups a project's runs never call from a new session (US-P34.2.2): "" = on, off = every group, as before. */
  toolPrune?: "" | "off";
  /** Confirm or retire experience rows by their evidence (US-P34.3.1): "" = on, off = statuses stay where they are. */
  factLifecycle?: "" | "off";
  /** The loop guard (US-P34.1.3): a run's tool calls are watched, a stuck turn is judged once and gets one redirect; "" = on. */
  loopGuard?: "" | "off";
  /** The watchdog (US-P50.1.1): every minute the running conversations are scanned and one that is stuck is told once; "" = on. */
  watchdog?: "" | "off";
  /** Economy: a cheaper model answers questions about big files for the agents. */
  economy?: EconomyPrefs;
  /** Output diet (P17): the agents' command output goes through Melaio's filter. */
  outDiet?: OutDietPrefs;
  /** Your own prices per model (AI › Usage › Pricing, US-MEL.7.6): usage costs a priced model from its tokens, past runs too. */
  prices?: ModelPrice[];
  /** Settings › AI › Web (US-P67.2.1, US-P85.1.2): the browser the web tools search and read pages in; absent = Chrome of Melaio. */
  web?: WebPrefs }
/** Whether the web is on, as in the core (webOn): anything but "off" is Chrome of Melaio, the only backend
 *  (US-P85.1.1/AC1, US-P85.2.1). */
export function webReady(w?: WebPrefs): boolean {
  return w?.backend !== "off";
}
/** Chrome of Melaio as Settings › AI › Web shows it (US-P85.1.2/AC2), from WebBrowserInfo / OpenWebBrowser: the browser it
 *  runs or would run, whether it runs, and its profile; none found, no name nor path, and `tried` lists every path looked at. */
export interface WebBrowser { name?: string; path?: string; running: boolean; profileDir?: string; tried?: string[] }
/** The web tools' backend: "melaio" (or unset) is Chrome of Melaio, "off" no web tools (US-P85.1.2). */
export interface WebPrefs { backend?: "melaio" | "off" }
/** $ per 1M tokens for a model id as runs record it (case aside); cacheWrite 0 / absent = the input price. */
export interface ModelPrice { model: string; input: number; output: number; cacheRead: number; cacheWrite?: number }
/** Output diet (P17): off by default; permission unset = allow, as rtk (every command, answered allow), strict = simple commands only, permissions as before. */
export interface OutDietPrefs { on?: boolean; permission?: "strict" }
export interface EconomyPrefs {
  /** The worker model's provider (a key or a local server); "" = Economy off. */
  providerId?: string; model?: string;
  /** The worker when that one is out of its usage limit or can't serve (unset = the provider's own Fallback chain); fallbackModel unset = its default. */
  fallbackId?: string; fallbackModel?: string;
  /** Where it applies: the assistant's conversations, team workers (unset = on), the Lead. */
  assist?: boolean; workers?: boolean; lead?: boolean;
  /** A whole-file Read longer than this goes to bulk_read (unset = 350). */
  minLines?: number;
  /** A provider's own worker, by the main run's provider id: its runs use it instead of the one above (no providerId = off for them). */
  byProvider?: Record<string, EconomyWorker>;
}
/** One provider's own Economy worker; it falls back along the worker account's own Fallback chain. */
export interface EconomyWorker { providerId?: string; model?: string }
export type RepoMapSize = "" | "off" | "1.5k" | "3k" | "6k";
export const REPO_MAP_SIZES: { v: RepoMapSize; label: string; tokens: number }[] = [{ v: "off", label: "Off", tokens: 0 }, { v: "1.5k", label: "1.5k", tokens: 1500 }, { v: "3k", label: "3k", tokens: 3000 }, { v: "6k", label: "6k", tokens: 6000 }];
export interface RepoMapReq { focus?: string[]; query?: string; budget?: number }
export interface RepoMapFile { path: string; tokens: number; symbols: number }
export interface RepoMapStatus { repoId: string; enabled: boolean; budget: number; files: number; symbols: number; skipped?: number; building: boolean; done?: number; total?: number; builtAt?: number; buildMs?: number; error?: string }
export interface RepoMapRes { text: string; tokens: number; prefix: number; files: RepoMapFile[]; status: RepoMapStatus }
export interface RepoMapEvent { repoId: string; files: number; total?: number; done: boolean; error?: string }
/** A group of Melaio's tools and how much a project uses it (US-P34.2.1); prunedAt and restoredAt are the user's marks (US-P34.2.2). */
export interface ToolGroupEvidence { repoId: string; group: string; turnsUnused: number; conversations: number; lastUsedAt?: number; prunedAt?: number; restoredAt?: number }
/** Code search (Phase 2): a place a search found, with the lines that matched best. */
export interface CodeHit { path: string; start: number; end: number; line?: number; symbol?: string; kind?: string; decl?: string; score: number; terms?: string[]; lines?: { n: number; text: string }[] }
export interface CodeSearchStatus { repoId: string; enabled: boolean; files: number; chunks: number; terms: number; skipped?: number; building?: boolean; done?: number; total?: number; builtAt?: number; buildMs?: number; error?: string }
export interface CodeSearchRes { hits: CodeHit[]; status: CodeSearchStatus }
/** Project knowledge (US-LM.4.1): confirmed items kept in .melaio/intel/knowledge.jsonl, and what a prompt about a place gets. */
export type KnowType = "convention" | "decision" | "gotcha" | "architecture" | "dead_end" | "failure_signature" | "stakeholder" | "preference" | "style" | "vision";
export type KnowScope = "repo" | "area" | "product" | "user";
export type KnowStatus = "current" | "superseded" | "contradicted";
export interface KnowRef { kind: "run" | "commit" | "mr" | "thread" | "user"; id: string; url?: string }
export interface KnowItem { id: string; type: KnowType; scope: KnowScope; area?: string; statement: string; why?: string; files?: string[]; symbols?: string[]; status: KnowStatus; valid_from?: string; valid_until?: string; supersedes?: string[]; evidence?: KnowRef[]; /** Where a learned item came from: "conv:<id>#<turn,turn>" (US-P32.2.2). */ source?: string; confidence?: number; pinned?: boolean;
  /** US-P27.2.1: a failure_signature's command (class and first token, never arguments), a dead_end's approach label. */
  class?: string; head?: string; approach?: string;
  /** US-P64.3.2: a stakeholder's person (a name or a forge login); the statement says what they decide, files the area they own. */
  person?: string }
export interface KnowProblem { line: number; msg: string }
export interface ProjectKnowledgeReq { query?: string; files?: string[] }
export interface ProjectKnowledgeRes { on: boolean; items: KnowItem[]; tokens: number; current: number; problems?: KnowProblem[] }
/** A new item as the form sends it (US-LM.4.2): the core sets its id, status and valid_from, and adds the commit. */
export type KnowDraft = Omit<KnowItem, "id" | "status">;
export interface SaveKnowledgeReq { item: KnowDraft; sameAs?: string; supersedes?: string;
  /** The knowledge inbox row it comes from (US-P27.2.3): accepted once the line is written. */ inbox?: string;
  /** The product repository that holds the item sameAs names, when it isn't this one (Merge into a copy, US-P27.2.3/AC5). */ at?: string;
  /** Still true (US-LM.4.5/AC5): a new line with fresh anchors, more confidence, superseding this id. */ stillTrue?: string;
  /** No longer true: a tombstone line (status contradicted, valid_until now) superseding this id. */ contradict?: string;
  /** Merge (US-P27.2.2): with supersedes = the id that stays, these ids are superseded too; the server copies the kept item. */ merge?: string[] }
/** One item of the health panel (US-P27.2.2). */
export interface KnowHealthItem { item: KnowItem; /** stale: its anchors' last state in the ledger */ state?: "changed" | "moved" | "missing"; /** duplicate: the ids it repeats */ with?: string[]; /** over-budget: its line's tokens */ tokens?: number;
  /** Who added its line, from git blame (US-P27.2.3/AC6); unset while it isn't committed. Its MR is evidence kind "mr". */ author?: string; authoredAt?: string; commit?: string }
export interface KnowHealth { stale: KnowHealthItem[]; contradicted: KnowHealthItem[]; duplicate: KnowHealthItem[]; neverUsed: KnowHealthItem[]; overBudget: KnowHealthItem[];
  /** Current items a teammate's commit added in the last `days` (a pull, US-P27.2.3/AC6). */ teammates: KnowHealthItem[];
  tokens: number; /** memoryBudget */ budget: number; /** ledger runs read in the window; 0 = no ledger data */ runs: number; days: number; problems?: KnowProblem[] }
export interface SaveKnowledgeRes { item: KnowItem; path: string; /** The repository whose file was written: the product's knowledge home for a product item (US-P27.2.3/AC4). */ repoId?: string; /** A fingerprint merge whose statement differed (US-P27.2.1/AC4). */ problems?: KnowProblem[] }
/**
 * The user's always-on items (US-LM.9.1, US-P32.2.2): how the AI should work, and what Mei learned about the
 * user's style, vision and decisions — kept in intel/preferences.jsonl in Melaio's data folder.
 */
export type PrefType = "preference" | "style" | "vision" | "decision";
export interface PreferenceItem extends Omit<KnowItem, "type" | "scope"> { type: PrefType; scope: "user" }
export interface PreferencesRes { on: boolean; items: PreferenceItem[]; tokens: number; current: number; problems?: KnowProblem[] }
export interface PreferenceDraft { type?: PrefType; statement: string; why?: string; source?: string; confidence?: number; pinned?: boolean; evidence?: KnowRef[] }
export interface SavePreferenceReq { item?: PreferenceDraft; edit?: string; supersedes?: string; forget?: string; sameAs?: string }
export interface SavePreferenceRes { item: PreferenceItem; path: string }
/** US-P32.2.2: what a Mei conversation shows about the user, with the turns that show it. */
export interface MeiIdea { type: "style" | "vision" | "decision"; statement: string; why?: string; source: string; turns: number[]; explicit?: boolean }
export interface LearnMeRes { conversation: string; ideas: MeiIdea[]; note?: string; model?: string; tokens?: number; costUsd?: number }
/** Learn after a model change (US-P32.4.2): the account and model the conversation moves to; an empty field is Settings › Assistant's choice. */
export interface LearnReq { provider?: string; model?: string }
/** Knowledge proposals after a run (US-LM.4.3): what one finished run taught, as SaveKnowledge takes it. Nothing is written until the user saves. */
export interface KnowProposeReq { runId: string; correction?: string }
export interface KnowProposal { item: KnowItem; sameAs?: string; supersedes?: string; nearby: KnowItem[]; /** A model-free proposal's dedupe key (US-P34.3.2): Dismiss records it. */ factKey?: string; /** Its row in the knowledge inbox (US-P27.2.3): Save and Dismiss decide it there. */ inboxId?: string }
/** A current product item of another repository of the product that says what a draft says (US-P27.2.3/AC5). */
export interface KnowCopy { repoId: string; repoName: string; item: KnowItem }
/** The knowledge inbox (US-P27.2.3): a proposal or a draft not decided yet, in melaio.db on this machine only — never in the repository. */
export type KnowInboxStatus = "pending" | "accepted" | "dismissed";
export interface KnowInboxEntry { id: string; repoId: string; /** "melaio" for a run's proposal, the user's name for a draft. */ author: string; origin: "propose" | "draft"; runId?: string; status: KnowInboxStatus; savedId?: string; at: number; decidedAt?: number; proposal: KnowProposal }
export interface KnowProposals { runId: string; proposals: KnowProposal[]; note?: string; model?: string; tokens?: number; costUsd?: number }

/** Experience (US-LM.5.2): a lesson a finished run taught about a place, the runs that repeated it, and the user's verdict on it. */
export type ExpStatus = "candidate" | "confirmed" | "promoted" | "dismissed" | "contradicted";
export interface ExpTrigger { files?: string[]; symbols?: string[]; area?: string }
/** A pointer to something that can be opened again (a run, its conversation or thread, a commit) — never a copy of the text. */
export interface ExpEvidence { kind: "run" | "conversation" | "thread" | "commit"; id: string }
export interface Experience { id: string; at: number; lastAt: number; repoId?: string; repoName?: string; type: string; trigger: ExpTrigger; observed: string; lesson: string; evidence: ExpEvidence[]; seenCount: number; confidence: number; status: ExpStatus; /** Who set the status: the machine's lifecycle or the user (US-P34.3.1). */ statusBy?: "auto" | "user"; /** The distinct conversations the evidence came from. */ conversations?: number; /** The knowledge item "Save as rule" saved the lesson as; "" while it isn't promoted. */ promotedTo?: string }
/** A lesson with how often the mistake came back: repeats after the first sighting, and how many had the lesson in the prompt. */
export interface ExperienceCase extends Experience { repeats: number; warned: number }
export interface ExperienceReport { on: boolean; items: ExperienceCase[] }
export interface ExperienceReportReq { repoId?: string; since?: number; until?: number; status?: ExpStatus; limit?: number }
/** Code graph (Phase 3): a repository's files, symbols and the edges between them, one view at a time. */
export type CodeGraphView = "query" | "node" | "neighbors" | "path" | "community" | "gods" | "stats";
export interface CodeGraphReq { view?: CodeGraphView; node?: string; relation?: string; community?: number; source?: string; target?: string; undirected?: boolean; maxHops?: number; topN?: number; excludeHubs?: number; question?: string; mode?: "bfs" | "dfs"; depth?: number; budget?: number; withNodes?: boolean }
export interface CodeGraphNode { id: string; label: string; type?: string; file?: string; line?: number; community?: number; degree?: number }
export interface CodeGraphCommunity { id: number; name?: string; size: number }
export interface CodeGraphStatus { repoId: string; path?: string; nodes: number; edges: number; communities: number; extracted?: number; inferred?: number; ambiguous?: number; commit?: string; builtAt?: number; building: boolean; error?: string; communityList?: CodeGraphCommunity[] }
export interface CodeGraphRes { text: string; nodes?: CodeGraphNode[]; status: CodeGraphStatus }
export interface AITestResult { ok: boolean; message: string; model?: string; latencyMs: number; authMethod?: string; version?: string }
export interface AIAccount { engine: "claude" | "ocr"; signedIn: boolean; email?: string; name?: string; org?: string; orgRole?: string; billing?: string; authMethod?: string; warning?: string; defaultModel?: string; provider?: string; configPath?: string }
export interface AITestRecord extends AITestResult { engine: string; at: string }
export interface AIRunRecord { repoId: string; repoName: string; reviewId: string; title: string; flow: string; state: AIJobState; error?: string; findings: number; model?: string; costUsd?: number; tokens?: number; at: string; durationMs: number }
export interface AIStatus { tools: AITools; claude: AIAccount; ocr: AIAccount; tests: Record<string, AITestRecord>; runs: AIRunRecord[] }
export interface RepoRuleInfo { repoId: string; name: string; rulePath: string; exists: boolean; rules: number }
export interface AIConfigInfo { ocrConfigPath: string; ocrProvider?: string; ocrModel?: string; globalRulePath: string; globalRules: string; globalRulesExists: boolean; repos: RepoRuleInfo[]; template: string }
export interface AIToolInfo { name: string; path: string; version: string; found: boolean; error?: string; /** the CLI accepts --effort */ effort?: boolean }
export interface AITools { claude: AIToolInfo; codex: AIToolInfo; ocr: AIToolInfo }
export type CheckLayer = "builtin" | "user" | "repo"
export interface ScanCheck { id: string; title: string; description: string; icon?: string; paths?: string[]; sensitive?: string[]; categories?: string[]; body: string; layer: CheckLayer; path: string; tokens: number
  /** the layer of the check this file replaces (same id); absent = overrides nothing */
  overrides?: CheckLayer
  /** bad/good snippets in its `## Examples` */
  examples?: number
  /** estimated input tokens of a try */
  tryTokens?: number }
export interface CheckTryCase { kind: "bad" | "good"; lang?: string; path: string; findings: number; notes?: string[]; pass: boolean; error?: string }
export interface CheckTry { checkId: string; pass: boolean; cases: CheckTryCase[]; tokens: number; costUsd: number; model?: string }
export interface CheckProblem { layer: CheckLayer; path: string; reason: string }
/** A check's score in a repository over the last 30 days (US-P57.4.3). */
export interface CheckStat { id: string; sent: number; deleted: number; dropped: number; noisy: boolean }
/** A check file drafted from a review comment: not written yet. path = ".melaio/checks/<id>.md" (repo layer, relative to the repo root). */
export interface CheckDraft { id: string; path: string; text: string }
export interface CheckPack { checks: ScanCheck[]; invalid: CheckProblem[] }
export interface AIReviewReq { reviewId: string; engine?: AIEngine; flow?: string; background?: string; kind?: "review" | "security";
  /** The check items to run in one scan: bugs, security, perf, convention (US-P57.1.1). Absent = from `kind`; empty is refused. */
  checks?: string[];
  /** "repo" = scan the whole source rather than the merge request's change; "changes" (no review) = the uncommitted changes against HEAD. */
  scope?: "" | "repo" | "changes";
  /** With scope "repo": the folder to scan, relative to the repository root ("" = all of it). */
  path?: string;
  /** "Rescan all": review every file again, skipping the per-file result cache (US-P57.3.4). */
  noCache?: boolean;
  /** "Scan these files too": no triage, every selected file is reviewed (US-P57.3.5). */
  noTriage?: boolean }
export type AINodeCategory = "tool" | "agent" | "output";
export interface AINodeType { type: string; category: AINodeCategory; title: string; description: string; requires?: string[] }
export interface AIFlowNode { id: string; type: string; label?: string; config?: Record<string, unknown> }
export interface AIFlow { id: string; name: string; description: string; nodes: AIFlowNode[]; edges: [string, string][]; builtIn: boolean }
export type AIStepState = "pending" | "running" | "done" | "skipped" | "failed";
export interface AIStep { node: string; type: string; label: string; state: AIStepState; detail?: string; ms?: number;
  /** Tokens this step used so far; the review step's groups done / total; when the step started (a live timer); its log (file and step names only). */
  tokens?: number; done?: number; total?: number; startedAt?: string; log?: string[] }
export interface AIFlowsRes { flows: AIFlow[]; nodes: AINodeType[] }
export type AIJobState = "running" | "done" | "failed" | "canceled";
export interface AIJob {
  id: string; reviewId: string; engine: AIEngine; model?: string; state: AIJobState; startedAt: string; finishedAt?: string;
  progress: string[]; flow?: string; kind?: "review" | "security"; checks?: string[]; steps?: AIStep[]; files: number; findings: number; summary?: string; error?: string; costUsd?: number; tokens?: number;
  /** What the pipeline's model calls used: the split, calls and tools (absent for the external OCR CLI). */
  usage?: TurnUsage;
  /** A Source scan: scope "repo" and the folder scanned; its reviewId is `source:<path>`. */
  scope?: string; path?: string;
  /** US-P57.3.4: files taken from the per-file result cache; and whether this run skipped the cache ("Rescan all"). */
  cached?: number; noCache?: boolean;
  /** US-P57.3.5: files the triage left out (highest score first; set when done), and whether this run had no triage. */
  triaged?: { path: string; score: number; checks?: string[] }[]; noTriage?: boolean;
}
export type SubmitEvent = "comment" | "approve" | "request_changes";
export interface SubmitReq { reviewId: string; event: SubmitEvent; body?: string }
export interface SubmitRes { sent: number; failed: number; webUrl: string }

export type Theme = "system" | "light" | "dark";
export type LightBg = "melaio" | "paper" | "calm";
export type DarkBg = "melaio" | "graphite" | "midnight" | "calm";
export type Accent = "melaio" | "blue" | "purple" | "pink" | "orange" | "coffee" | "black";
/** The look's style: Melaio (unset; the classic look) or Calm, quieter and squarer (P9), which a new install starts in. */
export type Style = "melaio" | "calm";
/** P59: direct (the current checkout), branch (a new branch) or worktree (a worktree of their own). */
export type WorkMode = "direct" | "branch" | "worktree";
/** The mode the assistant or the team runs in; never chosen runs as direct (US-P59.1.1). */
export const workMode = (s: Pick<Settings, "aiWorkMode" | "teamWorkMode"> | undefined, which: "ai" | "team"): WorkMode => (which === "team" ? s?.teamWorkMode : s?.aiWorkMode) || "direct";
export interface Settings { /** The document's schema version (US-P14.1.2), written by the core; never edited. */ version?: number; theme: Theme; style?: Style; lightBg?: LightBg; darkBg?: DarkBg; accent?: Accent; /** The first pick of the Calm style has set both backgrounds to Calm (US-P9.1.3/AC2). */ calmBg?: boolean; /** Your own colour themes, and the id of the one in use; unset = the preset look (US-P60.1.1). */ customThemes?: CustomTheme[]; customTheme?: string; /** Where each panel sits and what is hidden (US-P60.2.1); unset = the layout as it always was. Not `layout`, the window layout. */ layout2?: Layout2; /** Layouts saved under a name; with layoutPerWorkspace on, each workspace remembers its own in workspaceLayouts (US-P60.2.2). */ layoutPresets?: LayoutPreset[]; layoutPerWorkspace?: boolean; workspaceLayouts?: WorkspaceLayout[]; /** The layout preset in use (US-P60.3.2): the core applies the preset when a save changes it to another id, and clears it once the layout is no longer that preset. */ layoutPreset?: string; diffView: "unified" | "split"; showBlame: boolean; ignoreWhitespace: boolean; zoom?: number; uiFontSize?: number; codeFontSize?: number; codeFont?: string; codeLineHeight?: number; codeGuides?: "lines" | "box" | "off"; treeFontSize?: number; treeRowHeight?: number; /** AI conversations (chat, Lead, answers); 0 / unset = follow the interface size. */ chatFontSize?: number; /** AI workspace conversation column: comfortable (unset, 920px) | wide | full. */ chatWidth?: "comfortable" | "wide" | "full"; /** The app's language: i18n's, and a translation's target (US-P30.1.1/AC3); unset = vi. */ lang?: string; /** Offer the translate icon for a selection anywhere in Melaio (US-P30.3.1/AC3); unset = on. */ translateOnSelect?: boolean; /** Translate a selection made in code, the editor and code blocks included (US-P30.2.3/AC2); unset = off. */ translateInCode?: boolean; /** Where a translation comes from (P30): the Google Translate page in the browser (unset), the official Cloud Translation API, or Apple's framework (macOS 15+). */ translateSource?: "browser" | "google" | "apple"; /** The Vault login holding the Cloud Translation API key. */ translateKeyId?: string; /** Tools' aliases by tool id (Settings › Appearance › Tool names); AI conversations are told them. */ toolNames?: Record<string, string>; /** Code editor: the import block starts folded (unset = on). */ foldImports?: boolean; /** Code editor: blame of the cursor line after it (unset = on). */ inlineBlame?: boolean; /** Code editor auto-save (US-P101.2.2): after delay (1 s after the last key), on focus change; unset = off. */ autoSave?: "off" | "delay" | "focus"; /** ⌘S formats with the language server first (unset = off). */ formatOnSave?: boolean; /** Language ids ⌘S saves without formatting. */ formatSkip?: string[]; /** Breadcrumbs above the code editor (US-P101.3.1): folders, file, the symbols around the cursor (unset = on). */ breadcrumbs?: boolean; /** Inlay hints in the code editor (US-P101.4.1): types and parameter names from the language server (unset = on). */ inlayHints?: boolean; /** Sticky scroll in the code editor (US-P101.4.2): the lines opening the blocks around the top stay pinned (unset = on). */ stickyScroll?: boolean; /** Bracket pair colors in the code editor (US-P101.4.2): a color per nesting level of ()[]{} (unset = off). */ bracketColors?: boolean; /** Keyboard shortcuts changed in Settings › Shortcuts (US-P101.5.1), by action id: its whole list of combos ("mod+k v" a chord), [] none; the app menu is built from it. */ keys?: Record<string, string[]>; /** The keyboard shortcut preset (US-P101.5.3): "vscode" gives each action its VS Code key unless `keys` overrides it; unset = Melaio's own. */ keysPreset?: "melaio" | "vscode"; /** Record AI runs in the local run ledger (unset = on; only ever this Mac). */ runLedger?: boolean; /** The AI's edits are accepted and saved as they come, with no review (unset = off: review, Accept saves). */ aiWriteDirect?: boolean; /** Where the AI assistant and the Agent team make their changes (P59); absent = never chosen, runs as direct (workMode). */ aiWorkMode?: WorkMode; /** Worktree mode: Auto ("auto", "") names a new chat's branch from its first message and makes the worktree with the defaults; Manual ("ask") asks the branch and uses specs.worktree*. */ aiWorktreeBranch?: "ask" | "auto"; teamWorkMode?: WorkMode; /** Conversations record a trace of each turn for Developer tools (P24); a conversation's own switch overrides it. Unset = off. */ debugConv?: boolean; layout?: "auto" | "wide" | "portrait" | "bottom"; /** Open projects: tabs on top (default, unset) or a rail on the left. */ tabs?: "left" | "top"; /** A project's conversation tabs: empty is Auto (tabSide: horizontal beside a project rail, vertical under project tabs), top above the chat, left a column at its left (Settings › Appearance › Layout). */ convTabs?: "" | "top" | "left"; /** The terminal's tabs, as convTabs (empty: Auto). */ termTabs?: "" | "top" | "left"; /** The SFTP screen's file tabs, as convTabs (empty: Auto). */ sftpTabs?: "" | "top" | "left"; /** Project tabs kept live in the background (instant switch, nothing redraws); 0 / unset = 4. */ keepTabs?: number; gitPath: string; /** The browser the pane opens for a project (P33); unset finds Chrome, Chromium or Edge. */ browserPath?: string; /** BeeRuntime's engine is the first this machine looks for (US-SBOX.6.2/AC4); unset = on, off leaves an outside engine answering. */ beeRuntimeOn?: boolean; /** CPUs the BeeRuntime VM boots with; unset = 2. */ beeRuntimeCpus?: number; /** Memory (MiB) the BeeRuntime VM boots with; unset = 1024. */ beeRuntimeMiB?: number; sceneSnapshotGB?: number; /** Scene instances that run at once (US-P75.3.1/AC8); unset = 4; past it a new one waits. */ sceneMaxInstances?: number; /** The marketplace catalogue's index.json URL (US-P7.3.1); empty = the default. */ packCatalogue?: string; ai: AISettings; /** Mei's setup (US-P32.4.1): her gender and name, tone, reply language, account and model, autonomy, Delegate scope and daily budget. */ mei?: MeiPrefs; docs?: DocsPrefs; codeServers?: Record<string, CodeServerPref>; localHistory?: LocalHistoryPrefs; /** Test workspace: runs kept per project (unset/0 = 50). */ tests?: TestsPrefs; terminal?: TerminalPrefs; /** Spec worktrees (US-P37.4.1): where they live on this machine, the untracked files copied in, the command run once on creation. */ specs?: SpecsPrefs; /** What the forge events of an MR with an owner do (US-P49.2.1/AC2): observe (unset) shows them in its conversation, auto hands them to its agent; one rule for comments and reviews, one for CI. */ forgeRules?: ForgeRules; beepost?: BeequestPrefs; /** Settings › Network (P44): the shared proxy pool and each tool's binding. */ network?: NetworkPrefs; /** Settings Mei may change without asking (US-P55.5.1): the ticked catalog keys; none by default. */ meiMayEdit?: string[] }
/** A change to some fields (US-P14.1.2): a JSON merge patch. Nested objects merge; null or undefined clears a field. */
export type PatchOf<T> = { [K in keyof T]?: (NonNullable<T[K]> extends readonly unknown[] ? T[K] : NonNullable<T[K]> extends object ? PatchOf<NonNullable<T[K]>> : T[K]) | null };
export type SettingsPatch = PatchOf<Settings>;
/** A colour theme as data (US-P60.1.1), and a theme pack's theme.json: colours over a base style, for light, dark or both. A set maps a token of THEME_TOKENS (lib/appearance.ts) to a colour. */
/** The ids of a slot's panels, in order (an alias: the settings inventory reads Record<string, PanelIds>). */
export type PanelIds = string[];
/** The check ids a repository's scan panel ticked (an alias, for the same reason as PanelIds: the settings inventory reads Record<string, CheckIds>). */
export type CheckIds = string[];
/** The layout as data (US-P60.2.1; Go: core.Layout2): each slot's panels (sidebar · right · bottom), the hidden slots, and focus. Unset = the layout as it always was. */
export interface Layout2 { slots?: Record<string, PanelIds>; hidden?: Record<string, boolean>; focus?: boolean; /** A panel's size where its edge was dragged, as a share of the window (US-P60.2.4): sidebar · right · bottom, and each workspace's own two (P93: ai.sidebar · code.sidebar · …). */ sizes?: Record<string, number> }
/** What a layout preset keeps (US-P60.2.2; Go: core.LayoutSnapshot): the panels' places, where the project and conversation tabs show, and the conversation width. Unset = that setting's default. */
export interface LayoutSnapshot { layout2?: Layout2; tabs?: string; convTabs?: string; chatWidth?: string }
/** A layout saved under a name (Go: core.LayoutPreset). The built-in ones are in lib/layoutPresets.ts, not in the settings. */
export interface LayoutPreset extends LayoutSnapshot { id: string; name: string }
/** The layout one workspace (ai · code · git · docs) remembers while layoutPerWorkspace is on, and the preset it was last set from (Go: core.WorkspaceLayout). */
export interface WorkspaceLayout extends LayoutSnapshot { workspace: string; preset?: string }
export interface CustomTheme { id: string; name: string; base: Style; light?: Record<string, string>; dark?: Record<string, string> }
/** Installed fonts a theme pack names: put in front of the app's own stack, never downloaded (US-P7.2.2). */
export interface ThemeFont { ui?: string; mono?: string }
/** A role a pack's crew.json gives (US-P7.2.3); missingSkills names no enabled pack gives: a warning, the name still goes to the agent. */
export interface PackRole {
  kind: CrewRoleKind; name: string; role?: string; icon?: string; skills?: string[]; owns?: string[]; engine?: CrewEngine; provider?: CrewProvider; model?: string;
  tools?: "read" | "ask" | "auto" | "yolo"; instructions?: string; skillPacks?: Record<string, string>; missingSkills?: string[];
}
export interface PackCrew { pack: string; name: string; version: string; file: string; roles: PackRole[]; crews: { name: string; description?: string; roles: string[] }[] }
/** A pack's Beequest file (callanything.collection v1), shown read-only under the pack's name. */
export interface PackCollection { pack: string; name: string; version: string; file: string; root: string; data: unknown }
/** A project's Beepost notebook under .melaio/beepost (US-P97.1.1): its path (env/x.json included), bytes and the hash they were read at. */
export interface RepoCollectionFile { file: string; hash: string; data: unknown }
/** A document handed to Export (a Beepost notebook's doc, US-P97.6): name is the file's name without the extension,
 *  markdown the doc as written and html the app's render of it (a PDF's layout). */
export interface DocumentExportReq { name: string; title: string; lang?: string; format: "markdown" | "html" | "pdf"; markdown: string; html: string }
/** The file an export made: its name with the format's extension, its type, a PDF's pages, its bytes in base64. */
export interface DocumentExport { name: string; mime: string; pages?: number; data: string }
/** An installed theme pack's theme.json as the core reads it (US-P7.2.2): tokens + terminal palette as the set of the
 *  modes its appearance names. settings.customTheme = id picks it. */
export interface PackTheme { id: string; pack: string; version: string; file: string; name: string; appearance: "dark" | "light" | "both"; base?: Style; light?: Record<string, string>; dark?: Record<string, string>; font?: ThemeFont; warnings?: string[] }
/** A look the AI proposed in Theme creator (theme_propose, layout_propose — US-P60.3.1; Go: core.AppearanceProposal): a custom
 *  theme, or a layout — where the panels sit, or a layout preset by its id. Nothing is saved until the user applies it. */
export interface AppearanceProposal { id: string; why?: string; theme?: CustomTheme; layout?: Layout2; preset?: string }
/** Spec worktrees (US-P37.4.1): worktreeRoot relative to the repository ("" = ../<repo>-wt), worktreeCopy the
 *  untracked files copied into a new one (globs, "" = .env*), worktreeSetup the command run once in it ("" = none). */
export interface SpecsPrefs { worktreeRoot?: string; worktreeCopy?: string; worktreeSetup?: string }
/** Terminal look and shell integration. prompt: "auto" keeps your prompt unless it is the stock one. */
export interface TerminalPrefs { fontSize?: number; lineHeight?: number; font?: string; prompt?: "auto" | "melaio" | "own"; shell?: string /* a path from termShells; unset = the system's default */; plain?: boolean; placement?: "panel" | "tab"; input?: "editor" | "classic"; sshInput?: "editor" | "classic"; plainOutput?: boolean; sshPlainOutput?: boolean; suggest?: boolean; sshSuggest?: boolean; mouse?: boolean }
/** Saved versions kept per file for Compare / Restore (on unless off). */
export interface LocalHistoryPrefs { off?: boolean; keep?: number }
/** Test workspace (US-P71.2.3): how many test runs each project keeps. */
export interface TestsPrefs { keep?: number; fixRounds?: number }

/** Mei's setup (US-P32.4.1): her gender and what she is called, how she speaks, the account and model her turns run on, how far she acts unasked, the Delegate scope and the day's budget. */
export interface MeiPrefs { name?: string; /** Female (default) or male; with no name set, the name follows it: Mei or Tian. */ gender?: "female" | "male"; tone?: "brief" | "warm" | "precise"; lang?: "vi" | "en"; providerId?: string; model?: string; autonomy?: "ask" | "act"; delegateScope?: "conversation" | "app"; /** Whether Mei reads past conversations of every open project; absent or "" = on. Separate from ai.pastChats. */ history?: "on" | "off"; budgetUsd?: number; /** A shell command Mei's report lines are also sent to (stdin JSON, $MELAIO_NOTIFY_TEXT); empty = none. */ notifyCommand?: string; /** The switch over the voice Mei remembers (US-P106.3.2); absent = on. */ voice?: MeiVoicePrefs; /** What Mei tells you of and how often Jira is read (US-P104.3.2). */ events?: MeiEventPrefs }
export interface MeiVoicePrefs { enabled?: boolean }
/** Settings › Mei › What Mei tells you (US-P104.3.2): each switch is on unless false; jiraPollSec is 60–1800 seconds, absent = 600;
 *  jiraJql is the JQL of the issues Jira is read for, without ORDER BY or a date field (absent = the default). */
export interface MeiEventPrefs { jiraMention?: boolean; jiraAssign?: boolean; jiraStatus?: boolean; reviewRequested?: boolean; recheck?: boolean; jiraPollSec?: number; jiraJql?: string; newsStyle?: string }
export interface LocalVersion { id: string; at: number; size: number; kind: "original" | "saved" }
export interface CodeServerPref { path?: string; disabled?: boolean }
export interface CodeServer { id: string; name: string; languages: string[]; exts: string[]; install: string; path?: string; override?: string; disabled?: boolean; running?: boolean }
/** A language as the editor needs it (a language pack of the core): extensions are lower case with the dot, fileNames are globs on the file name, mode is a @codemirror/language-data name (or a mode of ours: Zig), servers are CodeServer ids. */
export interface LanguagePack { id: string; name: string; extensions: string[]; fileNames: string[]; lineComment?: string; blockComment?: string[]; mode?: string; lspLanguage?: string; servers: string[]; /** from the user's folder, not shipped with the app */ user?: boolean }
/** The user's language packs: their folder, and the pack files left out with why (field "": the file could not be read). */
export interface LanguagePackState { dir: string; errors: { file: string; field?: string; message: string }[] }
/** A plugin of the marketplace's catalog with what this app has of it. state: available · installed · update (a newer version is published) · unsupported (another kind, or it needs a newer Melaio). */
export interface MarketPlugin { id: string; kind: string; name: string; summary?: string; publisher?: string; version: string; url: string; size: number; sha256: string; signature: string; minAppVersion?: string; installed?: boolean; installedVersion?: string; state: "available" | "installed" | "update" | "unsupported" }
/** What the user confirms before an install: the verified file's file names and the commands it would run (alt: tried when the server's main command is missing); replaces names the built-in language it takes the place of. */
// Marketplace packs (US-P7.1.2): installed from a git URL or a folder.
export interface PackInstallReq { url?: string; path?: string; ref?: string; sha256?: string; /** the catalogue version's sha256: the core refuses a tree that doesn't match (US-P7.3.1) */ expect?: string }
export interface PackProblem { file?: string; line?: number; field?: string; msg: string }
export interface PackInert { seam?: string; permission?: string; files?: string[]; why: string }
export interface PackManifest { id: string; name: string; version: string; kind: string; melaio?: string; license?: string; price: { usd?: number; model?: string }; description?: string; contents: Record<string, string[]>; permissions?: string[]; compatible?: string[]; panels?: PackPanelDecl[] }
/** A webview panel a plugin pack declares in melaio.yaml (US-P60.2.3). */
export interface PackPanelDecl { id: string; title: string; entry: string; slots: ("sidebar" | "right" | "bottom")[] }
/** An enabled pack's panel as the core lists it; id is its panel-registry and layout2 id, "pack:<pack>:<panel>". */
export interface PackPanel { id: string; pack: string; version: string; panel: string; title: string; entry: string; slots: ("sidebar" | "right" | "bottom")[] }
export interface PackReport { dir: string; manifest: PackManifest; contents: Record<string, string[]>; errors: PackProblem[]; /** kept out, the pack still installs: a theme's unknown token (US-P7.2.2) */ warnings?: PackProblem[]; inert: PackInert[] }
/** A file of a pack as the pack page shows it: its exact text, or why not ("binary" | "too large"). */
export interface PackFile { path: string; seam: string; size: number; text?: string; skipped?: string }
/** One command a workflow pack's gate runs, as its file writes it (US-P61.3.2/AC2): shown verbatim at install, never summarized. */
export interface PackRun { workflow: string; stage: string; command: string[] }
export interface PackPreview { report: PackReport; source: string; ref?: string; commit?: string; sha256: string; installed: boolean; files: PackFile[]; runs?: PackRun[] }
// The marketplace catalogue (US-P7.3.1): a static index.json, cached by the core for a day.
export interface PackCatalogueVersion { version: string; url: string; ref?: string; sha256?: string; melaio?: string; compatible?: string[] }
export interface PackCatalogueEntry { id: string; name: string; kind: string; description?: string; publisher: string; versions: PackCatalogueVersion[]; tags?: string[] }
export interface PackCatalogue { url: string; packs: PackCatalogueEntry[]; fetchedAt?: string; /** shown from the cache (or empty) because the fetch failed */ offline: boolean; error?: string }
export interface InstalledPack { id: string; version: string; kind: string; name: string; source: string; ref?: string; commit?: string; sha256: string; dir: string; installedAt: string; enabled: boolean; changed?: boolean; missing?: boolean }
// Enable per app and per project (US-P7.1.3): .melaio/packs.yaml beside the project's code.
export interface ProjectPack { id: string; version: string; enabled: boolean; source?: string }
export interface ActivePack { id: string; version: string; scope: "project" | "app"; dir: string }
export interface DroppedPack { id: string; version: string; scope: "project" | "app"; reason: string }
export interface ProjectPacks { file: string; entries: ProjectPack[]; active: ActivePack[]; dropped: DroppedPack[]; missing: ProjectPack[] }
/** "" = no entry: follow the app toggle. */
export type ProjectPackState = "on" | "off" | "";
export interface PacksEvent { kind: "progress" | "changed"; progress?: string; packs?: InstalledPack[] | null } // null on progress events from the core
export interface PluginPreview { plugin: MarketPlugin; extensions: string[]; fileNames: string[]; commands: { server: string; line: string; install?: string; alt?: boolean }[]; replaces?: string }
export interface CodeSession { id: string; serverId: string; rootUri: string; root: string; /** the commit a private checkout holds (startCodeServerAt) */ rev?: string }

/** The identifier clicked in a diff: where to look it up (rev "" = the working tree). Col is 1-based, in UTF-16 units. */
export interface SymbolSearchReq { rev?: string; path: string; line: number; col: number; symbol: string }
/** decl: a declaration · impl: an implementation (or, for a concrete method or type, an interface it satisfies) · call · ref: any other use. */
export type SymbolHitKind = "decl" | "impl" | "call" | "ref";
export interface SymbolHit {
  path: string; line: number; col: number; endCol: number; text: string; kind: SymbolHitKind;
  /** what a decl / impl declares: "OrderRepository.Save", "(*pgRepo).Save" */ name?: string;
  /** the function the place is in, and its line */ caller?: string; callerLine?: number;
  /** the other type a use goes through (an interface a concrete method is called through) */ via?: string;
  /** the enclosing declaration's lines */ from?: number; to?: number;
  test?: boolean;
}
export interface SymbolTarget { kind: string; name: string; owner?: string; pkg?: string }
export interface SymbolSearchRes { symbol: string; rev: string; target: SymbolTarget; engine: "go-syntax" | "text"; hits: SymbolHit[]; truncated?: boolean; note?: string }
export interface CodeServerEvent { s: string; m?: string; exited?: boolean; error?: string;
  /** Files changed on disk under the server's root: p relative to it, t the LSP FileChangeType (2 changed, 3 deleted). */
  files?: { p: string; t: number }[] }
export interface DocsPrefs { width?: "compact" | "comfortable" | "wide" | "full"; size?: "small" | "medium" | "large" | "xlarge"; font?: "sans" | "serif"; lineHeight?: number; wrap?: string; spellCheck?: boolean }
/** Several repositories and folders known as one product; its description goes to every AI run in them. */
export interface Product { id: string; name: string; color?: string; description?: string; context?: string; repos: ProductRepo[]; areas?: ProductArea[]; links?: ProductLink[]; createdAt?: string; updatedAt?: string;
  /** Made from a workspace (US-P6.2.3): its folder; with autoDiscover the product follows the workspace's ticked projects. */
  root?: string; autoDiscover?: boolean;
  /** One of its repositories (US-P27.2.3/AC4): new product-scoped knowledge items are written to its knowledge file only; unset = the repository saved from. */
  knowledgeHome?: string;
  /** Where its SDD tasks and docs come from (P91); unset = Melaio's own (specs/ and the repositories' Markdown). */
  taskSource?: TaskSource; docSource?: DocSource }
/** A product's tasks from Jira through a saved connection (P91). */
export interface TaskSource { provider: "melaio" | "jira"; connectionId?: string; project?: string; jql?: string }
/** A product's docs from Confluence through a saved connection (P91). */
export interface DocSource { provider: "melaio" | "confluence"; connectionId?: string; space?: string }
export type IntegrationProvider = "jira" | "confluence";
/** A saved Jira/Confluence Cloud connection (P91): its API token stays in the Vault, hasToken only says one is there. */
/** "oauth": signed in with Atlassian in the browser (no email, no API token); absent: email and API token. */
export type IntegrationAuth = "oauth";

export interface Integration { id: string; provider: IntegrationProvider; name: string; site: string; email: string; hasToken: boolean; auth?: IntegrationAuth; /** Atlassian refused the sign-in while Mei polled it for Jira events: polls stopped until it is signed in again (US-P104.1.1/AC5). */ signInAgain?: boolean }
/** A connection being saved or tested: id "" (or none) adds one, token "" keeps the saved one. */
export interface IntegrationSaveReq { id?: string; provider: IntegrationProvider; name: string; site: string; email: string; token?: string; auth?: IntegrationAuth }
/** Where a kind of connection sits in the Integration center (US-P105.1.1). */
export type IntegrationGroup = "source" | "forge" | "channel";
/** none: nothing saved · connected: saved and working · attention: saved, reason says what needs the user. */
export type IntegrationStatus = "none" | "connected" | "attention";
/** One kind of outside connection in the catalog: what it is and how it stands, never a secret (US-P105.1.1). */
export interface IntegrationEntry { id: string; name: string; description: string; group: IntegrationGroup; status: IntegrationStatus; count: number; reason?: string }
/** A misc note: the developer's quick scratch (kept in the app data dir). id "" creates. */
export interface Note { id: string; title: string; body: string; pinned?: boolean; /** Written in the rich editor: the body is Markdown. */ rich?: boolean; createdAt?: string; updatedAt?: string; /** The file and line it is about, when Mei saved it from the screen you were on (US-P32.3.3/AC1). */ file?: string; line?: number; /** The task it is on, when it is on one. */ taskId?: string; taskName?: string }
/** A beesketch's scene, the shape Excalidraw saves (elements are its own types). */
export interface BeesketchScene { type: "excalidraw"; version: number; source: string; elements: unknown[]; appState?: Record<string, unknown>; files?: Record<string, unknown> }
/** A drawing board without its scene (the list): kept in the app data dir, so every project sees it. */
export interface BeesketchMeta { id: string; name: string; createdAt?: string; updatedAt?: string }
export interface Beesketch extends BeesketchMeta { scene?: BeesketchScene }
/** One drawing operation an AI asked for (MCP beesketch_draw, _edit, _delete, _scene). */
export interface BeesketchOp { id: string; boardId: string; kind: "draw" | "edit" | "delete" | "scene"; args?: { elements?: unknown[]; edits?: Record<string, unknown>[]; ids?: string[]; all?: boolean; scene?: BeesketchScene } }
/** The core says a board appeared (saved) or an AI asked to draw on one (op). */
export interface BeesketchEvent { kind: "saved" | "op"; board?: BeesketchMeta; op?: BeesketchOp }
/** A library the Excalidraw library site handed back (melaio://libraries#addLibrary=<url>&token=<id>). */
export interface BeesketchLibrary { url: string; token?: string }
/** Where the canvas put a node: top-left, and its size once resized (absent = the layout's own). */
export interface D2Pos { x: number; y: number; w?: number; h?: number }
/** A D2 board's camera: pan in board pixels, zoom (0 = fit). */
export interface D2View { x: number; y: number; zoom: number }
/** A D2 board without its diagram (the list): kept in the app data dir, so every project sees it. */
export interface D2BoardMeta { id: string; name: string; createdAt?: string; updatedAt?: string }
/** The language a board's source is written in: D2 drawn on the canvas, Mermaid drawn as written. */
export type D2Lang = "d2" | "mermaid";
/** The Beegram board: the source is the structure, positions the canvas's geometry. */
export interface D2Board extends D2BoardMeta { lang?: D2Lang; source: string; positions?: Record<string, D2Pos>; view?: D2View; locked?: boolean }
/** An AI saved a D2 board from the core: the list follows, and the open board takes the new text. */
export interface D2BoardEvent { kind: "saved"; board?: D2BoardMeta }
/** One screen of a BeeDesign: where it sits on the board and its HTML (each element has a data-bd-id). */
export interface BeeFrame { id: string; name: string; x: number; y: number; w: number; h: number; html: string; /** The scene this frame is the design of (US-P75.3.3); omitted when none. */ scene?: string }
/** A BeeDesign without its frames (the list); error = the file doesn't read (bad JSON with its line, or gone). */
export interface BeeDesignMeta { id: string; path: string; name: string; rev: number; frames: number; error?: string }
/** A design file of the repo, design/<id>.bee.json; rev is what a save is checked against. */
export interface BeeDesign { id: string; path: string; version: number; name: string; rev: number; tokens: string[]; /** The design's shared stylesheet, loaded after the token files and before each frame's own <style>. */ css?: string; frames: BeeFrame[] }
/** What a save wrote, and what the sanitizer took out of the HTML. */
/** A CSS variable of a design's token files, as the core parses them (US-P63.2.1). */
export interface BeeToken {
  name: string;
  /** As declared under `selector` (the first declaration of the name). */
  value: string;
  /** The value with var(--x) resolved (up to 5 steps); omitted when equal to value or unresolvable. */
  resolved?: string;
  /** Of the resolved value. */
  kind: "color" | "length" | "other";
  /** Repo-relative token file. */
  file: string;
  selector: string;
  /** Redeclared under other selectors, in file order. */
  also?: BeeTokenAlt[];
}
export interface BeeTokenAlt { selector: string; value: string; resolved?: string; kind: BeeToken["kind"]; file: string }
/** errors: "path: why" for token files that don't read. */
export interface BeeTokenSet { tokens: BeeToken[]; errors?: string[] }

export interface BeeDesignSaved { design: BeeDesign; removed: string[] }
/** Where an element goes: the id of the new parent (absent: the one it has now) and its place among that parent's children, the element itself left out. */
export interface BeeDesignMove { parent?: string; index: number }
/** One change to an element of a frame, by data-bd-id; an absent field is left alone. */
export interface BeeDesignEdit { id: string; html?: string; text?: string; style?: string; class?: string; move?: BeeDesignMove; remove?: boolean;
  /** HTML put beside the element (before/after) or inside it (first/last child); any data-bd-id in it is dropped, new ones are given. */
  insert?: { html: string; at: "before" | "after" | "first" | "last" };
  /** Attributes to set; null removes one. data-bd-id can't be set or removed. */
  attr?: Record<string, string | null>;
  /** Single declarations of the inline style to change or add; null (or "") removes one. */
  styleSet?: Record<string, string | null>;
  /** Clone the element right after itself, every element of the clone with a new data-bd-id. */
  duplicate?: boolean }
/** A design after a patch: the frame and ids it changed, the ids it added, and what the sanitizer removed. */
export interface BeeDesignPatch { design: BeeDesign; frame: string; changed: string[]; newIds: string[]; removed: string[]; /** One per duplicate edit: the old id → new id of the clone's subtree. */ duplicates?: { of: string; ids: Record<string, string> }[] }
/** An AI asked the window for a frame's picture (US-P39.2.2); answer it with beedesignOpDone. */
export interface BeeDesignOp { id: string; repoId: string; designId: string; frameId: string;
  /** Crop to this data-bd-id. */ element?: string;
  /** Absent = the app's theme. */ theme?: "light" | "dark";
  /** True = measure only, send no PNG. */ noImage?: boolean }
/** A design was saved (the board reloads it), an AI asked for a frame's picture, or the design file was deleted. */
export interface BeeDesignEvent { kind: "saved" | "op" | "deleted"; repoId: string; design?: BeeDesignMeta; op?: BeeDesignOp }
/** The core asks the window whether melaio-viz blocks can be drawn (US-P78.2.1); answer it with vizCheckDone. */
export interface VizCheckOp { id: string; blocks: string[] }
/** One block as lib/viz checked it (Go core.VizChecked): drawn (sum) or not (why). */
export interface VizChecked { ok: boolean; sum?: string; why?: string }
export interface ProductRepo { repoId: string; path: string; name?: string; role?: string; notes?: string; missing?: boolean; /** Its service contracts (OpenAPI, AsyncAPI, .proto, schema.graphql), paths inside it, from the last scan — when it was opened or Rescan (read-only; US-P48.4.1). */ contracts?: string[]; /** ProductArea ids it belongs to (none = the product as a whole); a shared part sits in several. */ areas?: string[]; /** older saves: one area */ area?: string;
  /** The part it plays: web, mobile, desktop, gateway, service, worker, data, infra, lib (unset: not sorted yet). */ kind?: string;
  /** The other parts it calls (by repoId), drawn as arrows on the product map. */ calls?: ProductCall[] }
/** One part of a product calls another: via rest, grpc, graphql, event, db or other. */
export interface ProductCall { to: string; via?: string; note?: string }
/** A part of a product (payment, CRM, gaming…) with its own repos and notes for AI; runs in it get it first, then the product. */
export interface ProductArea { id: string; name: string; description?: string; context?: string }
export interface ProductLink { label: string; url: string }
/** Who is signed in to melaio.com (optional; signedIn false: no one). */
export interface Account { signedIn: boolean; email?: string; name?: string; image?: string }

export interface GrepReq { query: string; regex?: boolean; case?: boolean; word?: boolean; path?: string; rev?: string; limit?: number }
export interface GrepMatch { path: string; line: number; col: number; text: string; repoId?: string /* set by a workspace search (US-P6.2.1) */ }
export interface GrepRes { matches: GrepMatch[]; files: number; truncated: boolean }

export interface Branch { name: string; remote: boolean; sha: string; upstream?: string; ahead?: number; behind?: number; gone?: boolean; current: boolean; when: string; subject: string; author: string }
export interface BranchList { current: string; detached?: string; dirty: number; branches: Branch[] }

export interface CreateMRReq { source: string; target: string; title: string; description: string; draft: boolean; removeSource: boolean; squash: boolean; labels?: string[] }
export interface UpdateMRReq { mrId: string; target?: string; title?: string; description?: string }
export interface MRDraft {
  source: string; target: string; defaultTarget: string; targets: string[]; commits: Commit[]; title: string; description: string; pushed: boolean; onRemote: boolean;
  /** the open MR from source into target (a second one can't be opened) */
  existing?: MR;
  /** every open MR from source, into any target */
  open?: MR[];
  forgeKind?: ForgeKind;
}

export interface AssistThread { id: string; path: string; line: number; endLine?: number; body: string }
export interface AssistFile { path: string; text: string }
/** handoff: asks the conversation's session for a summary to carry into a new session (the reply is the summary). */
/** The model tagged in a composer for a second opinion (US-P26.1.1): the chip's provider and model. */
export interface ConsultRef { providerId: string; model: string }
/** A second opinion the tagged model gave in a conversation (US-P26.2.2): shown beside the ask it read. */
export interface Consult {
  id: string; at: string; providerId: string; model: string; /** the ask it read, when one waits */ askId?: string;
  /** what the user asked it */ question?: string;
  advice?: string; reason?: string; /** the answer it suggests, when an ask waits */ answers?: Record<string, string[]>; allow?: boolean; message?: string; add?: string[];
  /** what the turn took */ costUsd?: number; turns?: number;
  /** set instead of advice when its answer was unusable */ error?: string;
  /** true while the model reads the ask: the card shows at once, with a spinner, and fills in when the answer comes (P26). */
  running?: boolean;
}
/** One second-opinion turn the core runs for a tagged message (US-P26.2.1). */
export interface ConsultReq {
  scope: "team" | "assist"; taskId?: string; thread?: string; repoId?: string; conversation?: string;
  askId?: string; providerId: string; model: string; prompt: string;
}
/** A translation request (US-P30.1.1): the selected text; from "" = detected, to "" = the app's lang. */
export interface TranslateReq { text: string; from?: string; to?: string }
/** One sentence of a translation: the source text and what it became. */
export interface TranslateSentence { text: string; orig?: string }
/** One part of speech a word has, with its meanings. */
export interface TranslateDict { pos: string; terms: string[] }
/** What the translate card draws (US-P30.1.1/AC1). */
export interface Translation { text: string; from: string; to: string; sentences: TranslateSentence[]; dict: TranslateDict[]; phonetic?: string; source: string }
/** plan: a planning turn — the reply comes with steps (no edits) that the conversation then runs one by one. */
export type AssistMode = "comment" | "batch" | "selection" | "prompt" | "command" | "handoff" | "plan";
/** Claude Code's effort levels, lowest first ("" = Settings' default). */
export const EFFORTS = ["low", "medium", "high", "xhigh", "max"] as const;
export type Effort = (typeof EFFORTS)[number];
/** One name per level everywhere: the picker, Settings, /effort. */
export const EFFORT_LABEL: Record<Effort, string> = { low: "Low", medium: "Medium", high: "High", xhigh: "Very high", max: "Max" };
/** The assistant's effort when Settings has none (core's DefaultAssistEffort). */
export const DEFAULT_EFFORT: Effort = "medium";
/** Settings' assistant effort, always a level: "" or unset is DEFAULT_EFFORT. */
export const assistEffortOf = (ai?: { assistEffort?: string }): Effort =>
  (EFFORTS as readonly string[]).includes(ai?.assistEffort ?? "") ? ai!.assistEffort as Effort : DEFAULT_EFFORT;
/** What an assistant request is for, as the usage dashboard counts it ("" = from the mode: comment/batch → fix, else chat). */
export type AssistPurpose = "chat" | "fix" | "commit-message" | "split-commits" | "release-notes" | "explain-history" | "conflict" | "title" | "mei";
/** One thing a screen shows, as Mei's snapshot names it (P32/US-P32.2.1): a kind, a name, an id or a path — never a value. */
export interface MeiRef { kind: string; id?: string; name?: string; path?: string }
/** The workspace Mei is asked from (P32/US-P32.2.1), sent with every turn; the core packs it into the prompt's <screen> block. */
export interface MeiScope {
  /** The screen kind: code | review | task | board | docs | db | beepost | notes | products | settings | … */
  view?: string;
  repo?: MeiRef;
  product?: MeiRef;
  task?: MeiRef;
  spec?: MeiRef;
  story?: MeiRef;
  /** The tool in front: a database connection, a Beepost request, a note, a document. */
  tool?: MeiRef;
  /** The files open in the editor (paths). */
  tabs?: string[];
  /** The rows the screen lists, one line each. */
  lists?: string[];
  /** The diff on screen, as unified text. */
  diff?: string;
  /** The AI conversation open on screen and how its last turn went (P46/US-P46.1.1). */
  conv?: MeiConv;
}
/** The conversation Mei's snapshot names (US-P46.1.1): an assistant chat, a project's chat with a team's Lead, or a task's team run. */
export interface MeiConv {
  kind: "chat" | "lead" | "team";
  id: string;
  name: string;
  repoId?: string;
  repoName?: string;
  /** The last turn: at work, waiting on the user, failed, stopped on a usage / rate / budget / turns limit, or done. */
  state: "running" | "waiting" | "failed" | "limited" | "idle";
  /** The last turn's error, one line (the core keeps 300 characters). */
  error?: string;
  /** The conversation's last message, one line (the core keeps 200 characters). */
  last?: string;
}
export interface AssistReq { mode: AssistMode; prompt: string; branch?: string; mrTitle?: string; mrDescription?: string; threads?: AssistThread[]; files?: AssistFile[]; activePath?: string; /** The cursor's line in the active file (no selection): a clean file goes by its path and line. */ activeLine?: number; selStart?: number; selEnd?: number; selection?: string; /** A new conversation: the repo's "always allow" rules are forgotten. */ newChat?: boolean; /** The chat tab the request belongs to: each keeps its own "always allow" rules. */ conversation?: string; purpose?: AssistPurpose; /** The conversation mode (ConvMode.id; absent: the one it has, else Code). A session keeps the mode it began in. */ convMode?: string; /** What the conversation is for: a purpose's id (core's RepoPurposes, US-P23.10.2); absent: none, the turn runs as before. */ workPurpose?: string; /** Remote: the SSH host the conversation works on (its id or name, as ssh_hosts lists it); a session keeps the host it began on. */ sshHost?: string; /** The process the conversation follows, for Efficiency (story = a spec story's session; "" = quick). */ workflow?: "story" | "quick" | "bug" | (string & {}); /** The workflow stage the run serves (P11). */ stage?: string; /** The stage control the user clicked (P11.1.3): draft · check · rerun · request-changes · edit-step; "" = free chat. */ stageAsk?: string; /** The artefact so far a stage's brief points at (a spec folder, a story file, the last changed file). */ artefact?: string; /** The task's issue link (a GitLab / GitHub link or a ticket id) the brief names (US-P11.1.5/AC3). */ issue?: string; mentions?: Mention[]; /** Files pasted into the message (by id; the core re-reads the rest). */ attachments?: Attachment[]; /** What the conversation said with an agent team since the assistant's last turn (a fresh session carries it). */ team?: CrewMsg[]; /** The conversation's model (/model); "" = Settings. */ model?: string; /** The AI provider the conversation runs on (a Claude Code one); "" = Settings' assistant account. */ provider?: string; /** "Resume anyway" (US-P86.3.1): this turn resumes the session even though its prompt cache expired. */ keepSession?: boolean;
  /** The screen Mei was asked from (P32/US-P32.2.1): names, ids and paths only; the core packs it under a token cap. */
  scope?: MeiScope;
  /** How hard the model thinks on this conversation; "" = Settings' assistant effort. */ effort?: Effort | "";
  /** The conversation's debug mode (P24): record this turn's trace; unset = the settings' toggle. */ debug?: boolean;
  /** A project the AI may read, read-only: the one a new project was started from (US-P6.4.2/AC4). */ readRepo?: string;
  /** What a chat reads of its product (US-P48.1.2): "repo" = only this repository; unset = every one of the product. */ productScope?: "repo";
  /** The conversation's first-turn context (US-P88.4.1): "lean" = a new session's first turn without the repo map, code search, project knowledge and experience; unset = Full. */ firstTurnContext?: "lean";
  /** The workflow file the conversation follows and its stage (US-P61.2.1): the turn's prompt names them in one line. */ follows?: { id: string; stage: string };
  /** The folder this turn runs in when it is not the repository — a spec's own worktree (US-P37.4.1 AC2); unset = the repository. */ workDir?: string;
  /** The model tagged in the composer for a second opinion (US-P26.1.1); unset = a plain message. */ consult?: ConsultRef }

// ---------- attachments (files pasted / dropped / picked into an AI composer) ----------
/** A stored attachment: uploaded once, requests carry it by id. `path` is filled by the core, never trusted from the UI. */
export interface Attachment {
  id: string; name: string; mime: string; size: number; path?: string; width?: number; height?: number;
  /** Large text, PDFs, Word files: a text copy and an outline the AI reads in parts; tokens is an estimate. */
  textPath?: string; outlinePath?: string; tokens?: number; pages?: number;
  level?: KnowledgeLevel; warning?: string;
}
/** How a document fits the model's context: "" fits, large = read in parts, over = larger than the whole context. */
export type KnowledgeLevel = "" | "large" | "over";
export type KnowledgeScope = "task" | "repo";
export type KnowledgeMode = "auto" | "always" | "off";
/** A document added to a Beework task or a project, which the AI consults when a request touches it. */
export interface KnowledgeDoc {
  id: string; scope: KnowledgeScope; owner: string; name: string; mime: string; size: number;
  pages?: number; chars?: number; tokens?: number; note?: string; mode: KnowledgeMode;
  path: string; textPath?: string; outlinePath?: string; addedAt: string;
  level?: KnowledgeLevel; warning?: string; pending?: boolean;
}
export interface KnowledgeRes { docs: KnowledgeDoc[]; failed?: string[] }
export interface AttachmentBlob { mime: string; data: string } // data: base64
export interface PickAttachmentsRes { attachments: Attachment[]; failed?: string[] }

// ---------- AI usage analytics ----------
/** One recorded AI run: tokens, cost as the harness reported it, tool-call counts by name. Never prompts or arguments. */
export interface AIUsageRun {
  id: string; at: number; kind: string; repoId?: string; repoName?: string; productId?: string; taskId?: string; agentId?: string; agentName?: string;
  providerId?: string; providerName?: string; vendor?: string; harness?: string; model?: string; local?: boolean;
  inputTokens: number; outputTokens: number; cacheRead: number; cacheWrite: number; totalTokens: number;
  costUsd: number; costKnown: boolean; turns: number; toolCalls: number; tools?: Record<string, number>; durationMs: number;
  /** costUsd is at your price for the model (Pricing), not the reported one */
  customPrice?: boolean;
  /** costUsd priced the cached input at the input price: the model has no known cache-read price (a direct Economy call, US-P18.1.3/AC7) */
  cacheAtInput?: boolean;
  outcome: "done" | "failed" | "canceled"; session?: string;
  /** characters of the prompt that started the turn (terminal logs; never the text) */
  promptChars?: number;
}
/** A period (ms since epoch, from inclusive, to exclusive; whole days) and an optional scope: any of the projects or products, on any of the providers. */
export interface AIUsageReq { from: number; to: number; repoIds?: string[]; productIds?: string[]; providerIds?: string[] }
export interface AIUsageTotals { runs: number; failed: number; canceled: number; inputTokens: number; outputTokens: number; cacheRead: number; cacheWrite: number; totalTokens: number; costUsd: number; costUnknown: number; toolCalls: number; avgDurationMs: number }
/** newTokens: input + output + cache write; cacheRead apart, billed at about a tenth (US-P18.2.2/AC6). */
export interface AIUsageDay { day: string; tokens: number; costUsd: number; runs: number; newTokens: number; cacheRead: number }
export interface AIUsageSlice { key: string; label: string; runs: number; tokens: number; costUsd: number; toolCalls: number; other?: boolean }
/** One model of one provider: tokens = input + output, cache = cache read + write. */
export interface AIUsageModelUse {
  providerId: string; providerName: string; model: string;
  /** failed: failed or canceled runs */ runs: number; failed: number;
  /** cacheRead / cacheWrite: the provider's prompt cache */ inputTokens: number; outputTokens: number; cacheRead: number; cacheWrite: number;
  total: number; costUsd: number; toolCalls: number;
  /** Melaio's savings (estimated tokens, from the run ledger): open buffers an earlier turn sent and this one did not, Bash output Output diet cut net of read-backs, files Economy read or wrote */ reused: number; diet: number; economy: number;
  /** What those Economy calls cost (US-P18.1.3/AC3): the calls, the cheaper model's tokens and cost, the calls with no known cost (0 when absent, fixUsage) */
  economyCalls: number; economyTokens: number; economyCostUsd: number; economyCostUnknown: number;
  /** Economy in dollars: kept-out tokens at this model's input price less Economy's cost; absent unless both prices are known; negative when it cost more */ economyNetUsd?: number;
  /** costUsd is at your price for the model (Pricing) */ customPrice?: boolean;
}
/** Economy over the period with its own cost (US-P18.1.3/AC3); netUsd absent unless every price it needs is known. */
export interface AIUsageEconomy { calls: number; keptOut: number; tokens: number; costUsd: number; costUnknown: number; netUsd?: number }
export interface AIUsageReport {
  from: number; to: number; totals: AIUsageTotals; days: AIUsageDay[];
  byProvider: AIUsageSlice[]; byModel: AIUsageSlice[]; byAgent: AIUsageSlice[]; byKind: AIUsageSlice[]; byProject: AIUsageSlice[]; byProduct: AIUsageSlice[]; byTool: AIUsageSlice[];
  /** Every provider × model pair (not rolled up). */ byProviderModel: AIUsageModelUse[];
  economy: AIUsageEconomy;
}

/** The feature report (US-P18.2.1): what each Melaio AI feature added to and kept out of the runs of a period. */
export type FeatureVerdict = "too few" | "pays" | "costs" | "unclear" | "fixed cost"
export type FeatureId = "system" | "tools" | "format" | "buffers" | "map" | "search" | "knowledge" | "rules" | "outDiet" | "economy"
export interface FeatureAdded { fresh: number; cached: number; usd?: number; note?: string }
export interface FeatureUsed { text: string; n?: number; of?: number; share?: number; neverCalled?: string[]; retries?: number; retryTokens?: number; calls?: number; failed?: number;
  /** Economy (US-P18.2.2/AC4): its cheaper models, the files it wrote, and the redo rate of the files the agents of the same runs wrote themselves. */
  models?: string[]; written?: number; ownN?: number; ownOf?: number; ownShare?: number }
export interface FeatureRow {
  id: FeatureId; label: string; own?: boolean; runs: number; countsFrom: number;
  added: FeatureAdded; keptOut: number | null; keptOutUsd?: number; keptOutNote?: string;
  used: FeatureUsed; verdict: FeatureVerdict; why: string;
}
/** cached, fixed: of added, the part read from cache (about a tenth of the price) and Melaio's fixed cost (system prompt, tools, answer format). */
export interface FeatureTotals { added: number; keptOut: number; net: number; note: string; cached: number; fixed: number }
export interface FeatureReport { from: number; to: number; runs: number; rows: FeatureRow[]; totals: FeatureTotals }
// US-P18.3.1: the newest kept benchmark against native, one line per harness.
export interface NativeBenchmarkLine {
  harness: string; model: string; date: string; revision: string; repository: string
  freshMelaio: number; freshNative: number; outputMelaio: number; outputNative: number
  costMelaio: number; costNative: number; costKnown: boolean
  passing: number; failing: number; unknown: number
  systemHash?: string; toolsHash?: string; keptAt: number; runAt: number
  stale?: string[]
}
export interface NativeBenchmark { results: NativeBenchmarkLine[] }

// ---------- LLM efficiency (P8) ----------
/** One named thing of a setup: a rule, a skill, an MCP server (names and hashes, never text). */
export interface SetupItem { name: string; source: string; version?: string }
/** What a run ran under: Melaio's settings, rule set, skills, MCP servers, CLAUDE.md / AGENTS.md hashes, a mark by hand. */
export interface Setup {
  scope: "melaio" | "terminal"; model?: string; provider?: string; effort?: string; repoMap?: string; codeSearch?: string; economy?: string; harness?: string; prompts?: string; instructions?: string;
  /** Output diet: on · on · strict (none = off; P17). */
  outDiet?: string;
  /** Context doctrine: on (none = off; US-LM.8.1). */
  doctrine?: string;
  ruleSet?: string; rules?: SetupItem[]; skills?: SetupItem[]; mcp?: SetupItem[]; native?: Record<string, string>; mark?: string;
}
export interface SetupInfo { id: string; firstSeen: number; lastSeen: number; label?: string; setup: Setup }
/** A marker of the timeline: a change Melaio noticed (auto) or one marked by hand (user). repoId "" = every project. */
export interface SetupChange {
  id: string; at: number; repoId?: string; repoName?: string; scope: "melaio" | "terminal" | "user"; fromId?: string; toId?: string;
  diff: string[]; source: "auto" | "user"; note?: string; runsAfter: number; fromLabel?: string; toLabel?: string;
}
export interface SetupTimelineReq { from: number; to: number; repoId?: string }
export interface SetupTimeline { changes: SetupChange[]; setups: Record<string, SetupInfo> }
/** One side of a comparison: a period, narrowed by project, product, setup, session, model or kind. */
export interface EffSide {
  label: string; from: number; to: number; repoId?: string; productId?: string; setupId?: string; session?: string; model?: string; kind?: string; workflow?: EffWorkflow;
  /** on: runs with Economy (they called its tools, or their setup turns it on for their kind) · off: the rest (US-P10.3.2). */
  economy?: "on" | "off";
  /** A benchmark's replays of one setup instead (bench.go). */
  bench?: string; benchSide?: "a" | "b";
}
/** The process a run followed: a chat, a spec story's session, a Beework task. */
export type EffWorkflow = "quick" | "story" | "team";
export interface EffFilter { includeLogs: boolean; includeInstant?: boolean; kinds?: string[]; /** only turns that started a conversation */ firstTurns?: boolean;
  /** the conversation's length in turns (US-LM.1.7; none = any) */ length?: "1" | "2-5" | "6-20" | "21+" }
export interface EfficiencyReq { a: EffSide; b: EffSide; filter: EffFilter }
export interface EffValue { n: number; value: number; lo: number; hi: number; ok: boolean }
export type EffVerdict = "better" | "worse" | "unclear" | "few" | "none";
export interface EffDelta { abs: number; rel: number; relLo: number; relHi: number; absLo: number; absHi: number; verdict: EffVerdict }
export interface EffMetricRow { id: string; label: string; unit: "tokens" | "usd" | "pct" | "count" | "min"; better: "down" | "up"; a: EffValue; b: EffValue; delta: EffDelta;
  /** context: cross-turn context (US-LM.1.7), shown apart from usage and cost */ group?: "context" }
export interface EffPart { key: string; label: string; tokens: number }
/** A run as the metrics see it (usage joined with the ledger). */
export interface EffRun {
  id: string; at: number; kind: string; repoId?: string; repoName?: string; productId?: string; model?: string; session?: string; setupId?: string;
  source: string; input: number; output: number; cacheRead: number; cacheWrite: number; costUsd: number; costKnown: boolean; turns: number; durationMs: number;
  outcome: string; ledgered: boolean; searches: number; edits: number; accepted: number; success: "yes" | "no" | "unknown" | "error"; corrected: boolean;
  offered: number; offeredUsed: number;
  /** first: started its conversation · later: resumed it (re-reads it) */
  turn?: "first" | "later"; workflow?: EffWorkflow | "";
  /** ms, the first human accept / commit / apply */
  decidedAt?: number;
  /** a Lead's apply of the team's work ("" / absent = none) */
  applied?: "applied" | "discarded" | "conflicted";
  /** log: the outcome is a terminal log's heuristics (US-P8.1.3 AC4), not the ledger's events */
  outcomeSource?: "log";
  /** what Melaio's prompt offered this turn (ledgered runs) */
  offer?: LedgerOfferSizes;
  /** A benchmark replay's scores: the tests the accepted change added, criteria ticked of all, its diff's similarity to the accepted one (which changed humanLines lines). */
  tests?: "pass" | "fail"; acDone?: number; acAll?: number; similarity?: number; humanLines?: number;
  /** Economy (P10): the agent; the setup's Economy ("" = off); the run's own calls of its tools; the economy calls billed to it, whose tokens and cost are in the totals (econTokens, econCost: their part); workers: files write_from_reference created / the agent wrote itself, the Lead's verdict, sent back. */
  agent?: string; economySetup?: string; econUsed?: number; econCalls?: number; econTokens?: number; econCost?: number; econFiles?: number; ownFiles?: number; verdict?: "approved" | "redo" | "takeover"; redone?: boolean;
  /** What Output diet did in the run (P17; none = off for it). */
  outDiet?: LedgerOutDiet;
  /** Context lifetime (US-LM.1.7; the ledger's): the turn in its session, the conversation's length, files re-read, the cached prefix, a compaction. */
  turnIndex?: number; convTurns?: number; rereads?: number; cacheState?: "warm" | "expired" | "broken"; compacted?: "manual" | "auto";
}
export interface EffSideReport { label: string; runs: number; logs: number; instant: number; filtered: number; parts: EffPart[]; sample: EffRun[] }
export interface EfficiencyReport { a: EffSideReport; b: EffSideReport; metrics: EffMetricRow[] }
export interface IngestSource { source: string; label: string; path: string; found: boolean; sessions: number; runs: number; lastAt?: number }
/** What is recorded and from where: Melaio's runs always, terminal sessions when on. */
/** A kernel plugin's state in the boot audit (internal/plugin State; "disabled" is audit only). */
export type PluginState = "pending" | "loading" | "active" | "inactive" | "failed" | "unloading" | "disposed" | "disabled";
/** One entry of this boot's kernel plugin audit (core.PluginEntry, US-P23.1.2): names, states, reasons — no prompt, output or secret. */
export interface PluginEntry { id: string; state: PluginState; reason: string; provides: string[]; missing: string[]; /** unix ms; absent: never started */ startedAt?: number; durationMs: number }
export interface IngestStatus { on: boolean; melaioRuns: number; melaioLast?: number; sources: IngestSource[]; lastPass?: number; skippedLines: number }
/** One way to undo a change: setting / ruleSet / skill Melaio does; file (open it and its diff) and manual are yours. */
export interface RevertAction { kind: "setting" | "ruleSet" | "skill" | "file" | "manual"; key?: string; value?: string; repoId?: string; path?: string; rel?: string; label: string }
/** Where a running experiment stands: runs after the change (the primary metric's n) against min_runs, its rows, the changes meanwhile. */
export interface ExperimentProgress {
  /** few: a benchmark that ended under 10 runs a side. */
  state: "collecting" | "decided" | "no-difference" | "few"; runs: number; before: number; primary: EffMetricRow; guards: EffMetricRow[]; guardsWorse: string[];
  confounders: SetupChange[]; result: string;
}
/** A change watched until it is kept or reverted (P8, US-P8.2.3). repoId: the scope (none = every project); changeId: its timeline marker (none = started from Settings). */
export interface Experiment {
  id: string; name: string; hypothesis?: string; repoId?: string; repoName?: string; metric: string; guards: string[]; minRuns: number;
  changeId?: string; changeAt: number; setupBefore?: string; setupAfter?: string; diff: string[]; revert: RevertAction[]; logs: boolean;
  status: "running" | "decided" | "ended"; decision?: "keep" | "revert"; decidedAt?: number;
  /** At the close: better | worse | no-difference | undecided, the primary metric's line, the other changes meanwhile. */
  verdict?: string; result?: string; confounders?: string[]; createdAt: number;
  /** Running ones: the numbers now. */
  progress?: ExperimentProgress;
  /** benchmark: done stories replayed under two setups (US-P8.3.1); team-benchmark: recorded team runs before and after a cut (US-P25.5.1); keep: what Keep sets (setup B; revert sets setup A). */
  kind?: "benchmark" | "team-benchmark"; bench?: Benchmark; keep?: RevertAction[];
}
export interface ExperimentReq { name: string; hypothesis?: string; changeId?: string; repoId?: string; metric?: string; guards?: string[]; minRuns?: number; endRunning?: boolean }
/** What Keep / Revert / End did: what Melaio turned back, what is left to you (files to open, steps by hand), what failed. */
export interface ExperimentDecision { experiment: Experiment; undone: string[]; open: RevertAction[]; failed: string[] }
/** One side of a benchmark (US-P8.3.1): the AI settings with these changed (none = as in Settings now). */
export interface BenchSetup { label?: string; model?: string; effort?: string; provider?: string }
/** A done story to replay: its change (end) replayed from the commit before it (base), the originals' tokens, the tests it added; problem: why it can't be. */
export interface BenchTask {
  storyId: string; title: string; path: string; folder: string; base?: string; end?: string; at?: number;
  origTokens: number; origCost: number; costKnown: boolean; guessed?: boolean; tests: string[]; humanLines: number; problem?: string;
}
export interface BenchRun { task: number; side: "a" | "b"; rep: number; run: EffRun; error?: string }
/** A benchmark's plan and replays. phase budget: stopped before a replay would go over it. */
export interface Benchmark {
  a: BenchSetup; b: BenchSetup; k: number; check?: string; budgetUsd?: number; budgetTokens?: number; estTokens: number; estUsd: number;
  tasks: BenchTask[]; runs: BenchRun[]; spentTokens: number; spentUsd: number; phase: "running" | "done" | "canceled" | "budget" | "failed"; error?: string;
}
export interface BenchReq { repoId: string; name?: string; hypothesis?: string; stories: string[]; a: BenchSetup; b: BenchSetup; k?: number; check?: string; budgetUsd?: number; budgetTokens?: number }
/** The estimate before starting: tasks × k × 2 runs, the originals' tokens and cost that many times. */
export interface BenchPlan { tasks: BenchTask[]; k: number; runs: number; tokens: number; costUsd: number; costKnown: boolean; problems: string[] }

/** Insights (P8, insights.go): the rule that fired. */
export type InsightRule = "long-chat" | "repo-map" | "code-search" | "corrections" | "model" | "cache" | "economy" | "out-diet";
/** What an insight's nudge offers; kind "" or none = only the comparison. arg: the session (new-chat), the model, the rule, the agent (team-agent). */
export interface InsightAction { kind?: "new-chat" | "settings-repomap" | "settings-codesearch" | "settings-model" | "open-rules" | "settings-economy" | "team-agent" | ""; label?: string; arg?: string }
/** One thing the numbers prove (n ≥ 20, its 90 % interval past the threshold), with the comparison that proves it. */
export interface Insight {
  key: string; rule: InsightRule; title: string;
  /** One line, for the chat header or a card. */
  line: string;
  action: InsightAction; repoId?: string;
  /** The conversation it is about (long-chat). */
  session?: string;
  metric: string; value: number; n: number; lo: number; hi: number;
  /** The Efficiency tab's sides and filter, prefilled. */
  compare: EfficiencyReq;
  at: number;
}
/** repoId: that project's insights and the global ones (none = all); session: only that conversation's; refresh: evaluate now. */
export interface InsightsReq { repoId?: string; session?: string; refresh?: boolean }

// ---------- Run ledger (Project Intelligence, Phase 0) ----------
/** One file of a run: how the prompt offered it and what the harness did with it. Paths only. */
export interface LedgerFile { path: string; external?: boolean; offeredKind?: "" | "mention" | "buffer" | "reference" | "hunks" | "knowledge" | "attachment" | "product" | "map" | "search" | "memory" | "diff"; offeredTokens?: number; readN?: number; grepN?: number; editN?: number; firstReadMs?: number; inOutcome?: boolean;
  /** ms: the modification time its last read saw, when the run ended with it in context (US-LM.1.7) */ heldMtime?: number }
export interface LedgerLoc { file: string; line?: number }
export interface LedgerOutcome {
  state: "done" | "failed" | "canceled"; edits?: number; accepted?: number; rejected?: number; partial?: number; commit?: string; fixedThreads?: number;
  verdict?: "approved" | "redo" | "takeover"; applied?: "applied" | "discarded" | "conflicted"; workerState?: "done" | "failed";
  build?: "ok" | "failed"; buildError?: LedgerLoc; panic?: LedgerLoc;
  /** Assistant: answers asked again because they couldn't be read, and their tokens (US-P15.4.1). */ retries?: number; retryTokens?: number;
  /** Review: this run failed and stopped the Deep review from launching more (US-LM.1.6). */ stopped?: boolean;
  /** Knowledge: the run whose outcome the extraction read (US-LM.4.3). */ of?: string;
  /** Task: the preset it left and the one it took up, and the story file it drafted or kept (US-P11.1.4/AC4). */ switch?: { from: string; to: string; story?: string };
}
export interface LedgerCorrections { rejectedChunks?: number; followupNegative?: boolean; reopenedThreads?: number; redo?: boolean;
  /** Accepted AI hunks put back within 30 min, and more than half rewritten within 10 min (US-LM.1.5). */ reverted?: number; reedited?: number }
export interface LedgerMetrics { reads: number; greps: number; editedFiles: number; used: number; offeredFiles: number; offeredUsed: number; precision: number; miss: number; tokens: number; retry: boolean; success: "yes" | "no" | "unknown" | "error";
  /** Searches beyond the Grep tool (Phase 2): grep / rg / find through the shell, and Melaio's search_code / find_symbol / repo_map. */
  shellSearches?: number; codeSearches?: number }
export interface LedgerOfferSizes { buffers?: number; buffersReused?: number; mentions?: number; history?: number; knowledge?: number; attachments?: number; product?: number; rules?: number; instructions?: number; map?: number; search?: number; memory?: number; experience?: number;
  /** Why the repo map was or wasn't in the prompt (US-LM.1.4); "" = not judged. */ mapState?: "off" | "not built" | "error" | "offered";
  /** The context doctrine the system prompt ends with (US-LM.8.1): its tokens, none = off. */
  doctrine?: number;
  /** Melaio's tools offered (US-P15.3.1): their schemas' tokens, and how many. */
  tools?: number; toolCount?: number;
  /** The system text Melaio wrote for the run, and the <preferences> block (US-P18.1.2): their tokens; none = not recorded (a run from before), not 0. */
  system?: number; preferences?: number;
  /** The first turn's budget (US-P15.3.2): its tokens, and the blocks it left out (comma-separated). */
  budget?: number; leftOut?: string;
  /** The blocks a Lean conversation's first turn had off (US-P88.4.1), comma-separated; none = Full. */
  leanOff?: string;
  /** The run's own Read / Grep / Glob / search_code / find_symbol calls (US-P88.4.2), from its stream; none = its engine
   *  doesn't report tool calls (or a row from before): no count, never 0. */
  explore?: LedgerExplore }
export interface LedgerExplore { read: number; grep: number; glob: number; searchCode: number; findSymbol: number }
/** What Output diet did in one run (US-P17.3.1): commands, the outputs its filter cut (lines and bytes in and out), the tokens saved, raw files read back. Filter names and numbers only. */
export interface LedgerOutDiet {
  commands: number; filtered: number; linesIn: number; linesOut: number; bytesIn: number; bytesOut: number; tokensSaved: number; rawReads: number;
  /** filter → outputs it cut */ filters?: Record<string, number>;
  /** filter → its raw files read back ("unknown": cut in an earlier turn) */ readBack?: Record<string, number>;
}
export type LedgerKind = "assist" | "lead" | "worker" | "review" | "knowledge" | "task";
export interface LedgerRun {
  id: string; at: number; kind: LedgerKind; purpose?: string; repoId?: string; repoName?: string; productId?: string; areaIds?: string[]; taskId?: string; conversation?: string; agentName?: string;
  model?: string; harness?: string; inputTokens: number; outputTokens: number; cacheTokens: number; costUsd: number; durationMs: number; turns: number; session?: string;
  /** The task's workflow preset and the stage the run served (P11). */ workflow?: string; stage?: string;
  bash?: Record<string, number>; tools?: Record<string, number>; offer: LedgerOfferSizes; outcome: LedgerOutcome; corrections: LedgerCorrections; metrics: LedgerMetrics; files?: LedgerFile[];
  /** What Output diet did (P17; none = off for the run). */ outDiet?: LedgerOutDiet;
  /** Context lifetime (US-LM.1.7): its turn (1 = its session's first), the last prompt and the model's window (tokens), a compaction, out of room, files re-read, the cached prefix (later turns). */
  turnIndex?: number; contextTokens?: number; contextWindow?: number; compacted?: "manual" | "auto"; overflow?: boolean; rereads?: number; cacheState?: "warm" | "expired" | "broken";
  /** What changed the cached prefix when it broke, when the digests say (US-P15.2.1/AC4): "system changed", "tools changed" or both. */
  cacheCause?: string;
  /** The first main-thread model call (tokens): what cacheState is judged on, apart from the run's totals (its usage and cost). */
  firstCall?: { input: number; cacheRead: number; cacheWrite: number };
}
/** What the UI tells the ledger after a run: counts add up, strings replace, booleans turn on. */
export interface LedgerNote { edits?: number; accepted?: number; rejected?: number; partial?: number; files?: string[]; editedFiles?: string[]; commit?: string; fixedThreads?: number; followupNegative?: boolean; reopenedThreads?: number; reverted?: number; reedited?: number }
export interface LedgerReq { repoId?: string; productId?: string; taskId?: string; since: number; until: number; kind?: LedgerKind | ""; limit?: number; format?: "json" | "csv"; conversation?: string;
  /** Only the runs a row of AI usage's feature table counts (US-P18.2.2/AC3). */ feature?: FeatureId }
export interface LedgerTotals { runs: number; known: number; successes: number; successRate: number; avgReads: number; avgTokens: number; tokensPerSuccess: number; precision: number; miss: number; rejectRate: number; retryRate: number; correctionsPerRun: number;
  /** The harness's own searches (Grep / Glob / LS and grep / rg / find through the shell) and Melaio's code search calls, per run. */
  avgSearches?: number; avgCodeSearches?: number;
  /** Σ tokens of answers asked again because they couldn't be read (US-P15.4.1). */ retryTokens?: number;
  /** Output diet (P17): Σ tokens it saved, Σ its raw files read back. */ outDietSaved?: number; rawReads?: number;
  /** Runs with a correction, and their share of the rated runs (US-LM.1.5; -1 = none rated). */ corrected?: number; correctionRate?: number }
export interface LedgerWeek extends LedgerTotals { week: string }
/** One run kind's totals and weeks: the correction rate per kind and week (US-LM.1.5). */
export interface LedgerKindWeeks { kind: LedgerKind; totals: LedgerTotals; byWeek: LedgerWeek[] }
export interface LedgerReport { since: number; until: number; runs: LedgerRun[]; totals: LedgerTotals; byWeek: LedgerWeek[]; byKind?: LedgerKindWeeks[] }

// ---------- @mentions ----------
/** doc = a knowledge document of a task (taskId) or a project (repoId), by docId. */
export type MentionKind = "project" | "product" | "folder" | "file" | "doc" | "story" | "conversation";
/** The intent behind a mention: target = put the change here; context = read it; pointer = location only. */
export type MentionRole = "target" | "context" | "pointer";
export interface Mention { kind: MentionKind; role?: MentionRole; repoId?: string; productId?: string; path?: string; label?: string; taskId?: string; docId?: string; conversationId?: string }
/** What a doc mention tells the AI about its document (it reads the rest with its tools). */
export interface MentionDocInfo {
  of: string; mime: string; tokens?: number; pages?: number; path: string; textPath?: string; outlinePath?: string; note?: string; mode: KnowledgeMode;
  /** How the AI reads it: whole | in parts | over | pdf pages | not readable as text. */
  read: string; pending?: boolean;
}
/** A resolved mention: what the AI receives for it (names, outline, conventions; content only for small context files and documents). */
export interface MentionInfo extends Mention {
  repo?: string; name: string; exists: boolean; error?: string;
  size?: number; lines?: number; language?: string; outline?: string[]; content?: string;
  entries?: string[]; total?: number; package?: string; patterns?: string[];
  repos?: string[]; doc?: MentionDocInfo; bytes: number;
}
export interface MentionPayload { items: MentionInfo[]; bytes: number; tokens: number; budget: number; trimmed?: number }
export interface MentionSuggestReq { repoIds: string[]; prompt: string; mentions?: Mention[]; limit?: number }
export interface MentionSuggestion extends Mention { repo: string; reason: string; score: number }
export interface AssistEdit { path: string; search: string; replace: string; threadId?: string; note?: string;
  /** The product repository it changes, by name (US-P48.2.1); absent = the conversation's. */ repo?: string;
  /** That repository's id, set by the core's check; absent = the conversation's. */ repoId?: string }
/** An edit the core refused, with why: a line in the conversation (core.RefusedEdit, US-P48.2.1/AC6). */
export interface RefusedEdit { repo: string; path: string; reason: string }
export interface AssistResult { reply: string; edits: AssistEdit[]; fixed?: string[]; commitMessage?: string; session?: string; model?: string; costUsd?: number; tokens?: number; /** the part of tokens read from the prompt cache */ cachedTokens?: number;
  /** Set when a usage limit moved the run to the fallback account: the session is that account's now. */ provider?: string;
  /** The slash command this run executed (reply = its output, never edits). */ command?: string; context?: ContextUsage; harness?: HarnessInfo; /** The answer suggests another purpose (the core keeps only one the user can pick). */ switch?: PurposeSwitch; /** The workflows the turn proposed (workflow_propose): a card each, under the answer. */ workflows?: import("./spec-types").WorkflowProposal[]; /** The themes and layouts the turn proposed (theme_propose, layout_propose): a card each, under the answer. */ looks?: AppearanceProposal[];
  /** A planning turn's steps (mode "plan"). */ plan?: AssistPlan;
  /** What the answer left for later (it stopped at a coherent point): "continue" runs the next part. */ remaining?: string[];
  /** Tokens by kind, model and tool calls across the answer's runs (retries included). */ usage?: TurnUsage;
  /** Answers asked again because they couldn't be read, and what those retries cost. */ retries?: number; retryTokens?: number;
  /** The browser screenshots the turn took, in order: two of one page show as a before/after card (US-P38.3.2/AC3). */ shots?: AssistShot[];
  /** Every note the message sent from the browser pane, with the agent's answer: the checklist card (US-P43.2.4). */ notes?: AssistNote[];
  /** The edits the core refused, with why: a line each in the conversation (US-P48.2.1/AC6). */ refused?: RefusedEdit[];
  /** The files and Melaio objects the turn made for the user, in order: a card each under the answer (P28). */ artifacts?: Artifact[];
  /** The pages web_read read in this turn, in order (US-P67.2.2): a link of an answer no turn of its conversation read is marked. */ sources?: WebSource[] }
/** One page web_read read in a conversation's turn (Go core.WebSource, US-P67.2.2): its URL after redirects, the one asked when
 *  it redirected, its title, when (RFC 3339) and in which turn (its job id). A web_search result is never one. */
export interface WebSource { url: string; asked?: string; title?: string; at: string; turn?: string }
/** What a turn made for the user (core.Artifact, P28): a file kept in Melaio's data folder, or a Melaio object
 *  opened in its own viewer. Metadata only; a file's bytes are read by id. */
export interface Artifact { id: string; kind: "file" | "ref"; name: string; mime: string; size?: number; /** a PDF's, when known */ pages?: number; ref?: ArtifactLink }
/** The Melaio object a ref artifact opens (core.ArtifactLink). */
export interface ArtifactLink { /** beegirl: a ref made before the rename, still opened as beepost */ tool: "beepost" | "beegirl" | "beesketch" | "d2board" | "beedesign" | "page" | "spec"; id: string }
/** One browser screenshot of a turn (core.AssistShot): the before/after card's images. */
export interface AssistShot { id: string; name: string; mime: string; url?: string; width?: number; height?: number; at?: string }
/** How the agent answered a pane note (browser_note_status); none: it never did. */
export type NoteStatus = "fixed" | "not_fixed" | "need_info";
/** One note the user sent from the browser pane and the agent's answer (core.AssistNote, US-P43.2.4). */
export interface AssistNote {
  id: string; text: string;
  /** Its whole [Nk] block, sent again by "Resend what isn't done". */ block?: string;
  page?: string; status?: NoteStatus; reason?: string;
  /** The crop sent with it, and a fixed note's page after. */ before?: AssistShot; after?: AssistShot;
}
/** What one answer used (core.TurnUsage). */
export interface TurnUsage { input: number; output: number; cacheRead: number; cacheWrite: number; calls?: number; toolCalls?: number }
/** A big request split into steps, each run as its own turn in the conversation's session. */
export interface AssistPlan { goal?: string; steps: AssistPlanStep[] }
export interface AssistPlanStep { title: string; detail?: string; files?: string[] }
/** How full a conversation's context window is after its latest turn; used 0 = unknown (e.g. right after /compact). */
export interface ContextUsage { used: number; window: number; model?: string; compacted?: boolean; trigger?: "auto" | "manual" | string; preTokens?: number; overflow?: boolean; estimated?: boolean }
/** What a CLI harness reported when its session started (Claude Code's system/init). */
/** An answer's suggestion to go on in another purpose (Go: core.PurposeSwitch, US-P23.10.2/AC7): the chat offers it, the user decides. */
export interface PurposeSwitch { purpose?: string; mode?: string; why?: string }
export interface HarnessInfo { harness: "claude" | "codex" | "grok" | "cursor" | "agy" | "opencode" | string; model?: string; permissionMode?: string; version?: string; commands?: string[] }
export interface AssistJob { id: string; state: AIJobState; progress: string[]; asks?: AssistAsk[]; result?: AssistResult; error?: string; startedAt: string; finishedAt?: string;
  /** The pages web_read read in this turn, however it ended (a failed one has no result), US-P67.2.2. */ sources?: WebSource[];
  /** The conversation's session after the run, as the core keeps it (core/convsess.go). */ conv?: ConvView;
  /** What Economy did in this turn; absent when it was off. */ econ?: EconUse;
  /** Steers (steerAssist ids) the model has read in this turn. */ steers?: string[];
  /** This turn's history calls that read, in order (US-P19.3.1). */ reads?: HistoryRead[];
  /** The conversation may read the project's past conversations for all its calls now. */ historyGrant?: boolean;
  /** The sub-sessions this turn spawned: their tree shows under its message (US-P31.4.1). */ sessionIds?: string[];
  /** Melaio's tools this turn called, in order (US-P32.3.1/AC4). */ actions?: AssistAction[];
  /** The asks Mei answered in the user's place this turn, each with her reason (US-P32.3.2). */ decisions?: MeiDecision[];
  /** The loop guard's notices this turn (US-P34.1.3/AC3, AC4): system notices, never your messages. */ notices?: AssistNotice[];
  /** This turn's trace while it runs (P24); absent when the debug mode was off. */ trace?: TraceEvent[];
  /** The CLI's background tasks of this turn, oldest first (US-P47.1.1). */ bgTasks?: BgTask[];
  /** Each progress line's [ms since the turn started, tokens so far], trimmed with progress. */ marks?: [number, number][];
  /** The turn's tokens so far (input, cache writes, output; cache reads aside); Claude Code only. */ tokens?: number }
/** One background task of a Claude Code turn (core.BgTask, US-P47.1.1). */
export interface BgTask {
  id: string; kind: "shell" | "subagent" | "other"; /** first line, ≤ 120 characters, secrets redacted */ label: string;
  /** the CLI's subagent_type ("Explore", "general-purpose", …), the mark its row shows; absent for a shell */ subagentType?: string;
  status: "running" | "stopping" | "completed" | "failed" | "killed"; startedAt: string; finishedAt?: string;
  /** the CLI's output file, when it named one */ output?: string; /** killBgTask can stop it now */ killable: boolean;
  /** why it ended, shown after its status: "exit code: 3", "killed by user", "app exited" (US-P47.1.2) */ reason?: string;
}
/** A piece of a background job's output, read from the window's own offset (core.BgOutput, US-P47.1.2):
 *  dropped bytes before it are not read here — spill is the file that has them all. */
export interface BgOutput { text: string; next: number; dropped?: number; spill?: string; done: boolean }
/** A turn's background tasks changed (the backend's "assist" event, US-P47.1.1): the whole list. */
export interface AssistEvent { repoId: string; conversation?: string; jobId: string; bgTasks: BgTask[];
  /** How many of the conversation's background-job notices wait for its next turn (US-P47.2.2/AC4); absent: unchanged. */ notices?: number }
/** A system notice of a turn (core.AssistNotice): the loop guard's redirect or its notice (US-P34.1.3). */
export interface AssistNotice { id: string; kind: string; text: string; at: string }
/** One event of a turn's trace (core.TraceEvent, P24): when it happened (atMs, from the turn's start), what it was, and how long it took (durMs). */
export type TraceKind = "input" | "model" | "tool" | "result" | "system" | "ask" | "steer" | "melaio";
export interface TraceUsage { input: number; output: number; cacheRead: number; cacheWrite: number }
export interface TraceEvent { atMs: number; kind: TraceKind; turn?: number; toolUseId?: string; parent?: string; name?: string; input?: string; output?: string; usage?: TraceUsage; stopReason?: string; durMs?: number; /** input or output was cut when the trace was saved (US-P24.2.4). */ truncated?: boolean }
/** A finished turn as "Save as agent test" writes it (US-P74.2.2, testsvc.AgentRecording): the scenario's JSON and what the save box lists — "step N: Tool — why" lines. */
export interface AgentRecording { name: string; path: string; json: string; tools: string[] | null; volatile: string[] | null; replayed: string[] | null; notes: string[] | null; exists: boolean }
/** A history call that read (core.HistoryRead): the tool, the AI's purpose, the conversations it returned, when. */
export interface HistoryRead { tool: string; purpose: string; convs: { id: string; title: string }[]; at: string }
/** Economy in a run (core/econ_report.go): all zero when it was on but unused. saved: an estimate (characters / 4) of the tokens kept out of the main model's context. */
export interface EconUse { model?: string; reads: number; writes: number; gated: number; whole: number; failed: number; lines: number; tokens: number; costUsd: number; saved: number }
/** One Economy step: a progress line "econ: {json}". gate: a whole Read of a big file turned away · whole: read whole anyway. */
export interface EconEvent { kind: "read" | "write" | "gate" | "whole" | "failed"; model?: string; paths?: string[]; files?: number; lines?: number; tokens?: number; costUsd?: number; saved?: number }
/** A summary waiting for (or carried into) a conversation's next session. source: ai = the old session wrote it, transcript = the core's digest. */
export interface ConvHandoff { text: string; source: "ai" | "transcript" | string; reason: string; at: string; messages: number; /** The account and model the next session runs on (US-P32.4.2: a model change). */ provider?: string; model?: string }
/** A conversation's session as the core decides it: the app shows it and never sends a session. */
export interface ConvView { session?: string; provider?: string; model?: string; context?: ContextUsage; handoff?: ConvHandoff; /** The conversation's mode (ConvMode.id; absent: Code), as core keeps it with the conversation. */ mode?: string; /** The purpose its session began in (absent: none). */ purpose?: string; /** Remote: the SSH host the conversation works on, for its header (US-P68.4.1). */ host?: ConvHost;
  /** The core left the session for this turn: cache (prompt cache expired) | model (another model on the same account, US-P86.4.1) | lost (the harness no longer knows it). */ left?: string;
  /** The hand-over this turn's fresh session started with. */ carried?: ConvHandoff;
  /** The last turn stopped on a usage limit; resetAt: when it resets, if the error said. */ limited?: boolean; resetAt?: string;
  /** A retry of the last message is scheduled (retryAt); the run it started (retryJob); why it couldn't start. */ retryAt?: string; retryJob?: string; retryError?: string;
  /** The retry retryJob names ran late: Melaio was closed when it was due (US-P55.3.1/AC7). */ retryLate?: boolean;
  /** "quiet": a background job's notice waits for the next turn instead of waking the conversation (US-P47.2.2/AC3). */ jobWake?: "quiet";
  /** The session's prompt cache as the core reckons it (P86); absent without a session or on a local model. */ cache?: ConvCache }
/** A conversation's prompt cache (US-P86.1.1): window (ms the provider keeps it), lastAt (the last turn), expiresAt (lastAt + window) —
 *  the app counts down to it without asking again; confirmed: the last turn read or wrote the cache, estimated: only the idle time is known;
 *  tokens: what the next turn reads back; nextSend: handover when the next message leaves the session for a fresh one, else resume;
 *  warmUsd / coldUsd: those tokens at the model's cache-read / cache-write price, absent when it has none. */
export interface ConvCache { window: number; lastAt: string; expiresAt: string; confidence: "confirmed" | "estimated"; tokens: number;
  nextSend: "resume" | "handover"; warmUsd?: number; coldUsd?: number;
  /** The model the session's turns asked for, and what the next message does when it asks another on the same account: a prompt cache is per
   *  model, so the picker naming another is a cold cache, confirmed (US-P86.4.1). */ model?: string; /** the model it ran on */ ran?: string; modelSend?: "resume" | "handover";
  /** The hand-over's estimated size (tokens) when nextSend or modelSend is handover (US-P86.3.1); absent = not known. */ handover?: number }
/** A chat turn the core started without the app (event "assist:turn", US-P55.3.1): Mei's message (by "mei", text), a background job's notice
 *  (by "job", text; label: the jobs it is for, US-P47.2.2) or a scheduled retry (retry; late: it was due while Melaio was closed). The app follows its job. */
/** What the forge events of an MR with an owner do (US-P49.2.1/AC2): observe (unset) or auto, for comments and reviews, and for CI. */
export interface ForgeRules { commentOwner?: "observe" | "auto"; ciOwner?: "observe" | "auto" }
/** A forge event as the conversation holding its MR shows it (US-P49.2.1/AC2): who, what kind, one sentence, the link. */
export interface ForgeNoteItem { id: string; kind: "comment" | "review" | "ci"; mr: number; /** "@login", or "CI" */ who: string; text: string; url?: string;
  /** the event's whole text and where it is, for the agent "Send to agent" hands it to (AC3) */ body?: string; path?: string; line?: number }
/** Who holds an MR (US-P49.2.1/AC1): a conversation, a sub-session (in conversation conv) or a team run. */
export interface ForgeOwner { kind: "conversation" | "session" | "team"; conv?: string; session?: string; task?: string; thread?: string }
/** The forge events of one poll that a conversation only observes (the rule's observe mode): one line each, with "Send to agent". A sub-session's go to its conversation. */
export interface ForgeNote { repoId: string; conversation: string; owner: ForgeOwner; items: ForgeNoteItem[] }
export interface ConvTurn { repoId: string; conversation: string; job: string; text?: string; /** session: a sub-session's notice woke it (US-P47.3.1) */ by?: "mei" | "job" | "session" | "forge"; label?: string; retry?: boolean; late?: boolean }
/** A saved assistant conversation of a project (the chat tabs' History; app data dir, never the repo). `data` only when loaded one by one. */
export interface AIChat { id: string; repoId: string; title: string; createdAt: string; updatedAt: string; /** The core's session (the app never writes it). */ session?: string;
  /** The core's: how full the session is, its last turn, a summary waiting for the next session. */ context?: ContextUsage; sessionAt?: string; handoff?: boolean; model?: string; messages: number; lastLine?: string; /** The tokens its answers used (the history list's column). */ usage?: TurnUsage; /** The workflow preset the task follows (P11). */ workflow?: string; /** Where it stands: intend · plan · change · verify · review. */ stage?: string;
  /** The backend's history metadata (US-P16.1.1); the app's save never writes it. */ status?: HistoryStatus; lastActivityAt?: string; leadProvider?: string; data?: unknown }
/** The user's own label for a conversation (label + color), shown on its tab and History row. */
export interface ConvBadge { id: string; label: string; /** #rrggbb */ color: string }
/** An answer saved from a conversation to a repository or as a doc, kept with the conversation (US-P13.3.1). */
export interface SavedOutput { id: string; /** The answer it came from. */ msgKey: string; kind: "repo" | "doc"; path: string; repoId: string; title: string; at: number }
/** A conversation's history status: what its runtime does now, else how its last turn ended (P16, FR-P16.1). */
export type HistoryStatus = "waiting" | "running" | "scheduled" | "failed" | "canceled" | "interrupted" | "completed" | "unknown";
/** A provider a conversation's Lead ran on: its id, and its name then (it may be renamed or deleted since). */
export interface ProviderUse { id: string; name?: string }
/** A conversation as history lists it: metadata only, never its transcript (US-P16.1.1). */
export interface HistoryItem {
  id: string; kind: "chat" | "run"; owner: "project" | "task" | "mei"; ownerId: string; /** A run: the task's conversation tab. */ thread?: string; title: string;
  createdAt: string; /** Its last message, answer or change of status (not a rename or an opened tab). */ lastActivityAt: string;
  messageCount: number; lastLine?: string;
  /** The providers its Lead ran on, after routing and fallback: the last one (unset = unknown) and all, the first first. */
  lastLeadProvider?: ProviderUse; leadProvidersUsed: ProviderUse[];
  model?: string; status: HistoryStatus; /** A team's run applied or discarded: it opens to read. */ readOnly?: boolean;
  /** A run's agent team, as the run recorded it. */ teamId?: string; teamName?: string;
  /** The tokens the conversation used, when its runs reported them. */ usage?: TurnUsage;
}
/** "mei": Mei's own conversations, app-wide, with ownerId "mei" (US-P42.1.1). */
export type HistoryScope = "project" | "task" | "mei";
export type HistoryDateField = "activity" | "created";
/** How conversation history orders its rows: last activity or creation, newest first, or title A–Z. */
export type HistorySort = HistoryDateField | "title";
export interface HistoryQuery {
  scope: HistoryScope; ownerId: string; q?: string; dateField?: HistoryDateField;
  from?: string; to?: string; providerIds?: string[]; includeUnknownProvider?: boolean;
  statuses?: HistoryStatus[]; /** rows carrying any of these badges */ badgeIds?: string[]; sort?: HistorySort; limit?: number; cursor?: string;
}
export interface HistoryPage { items: HistoryItem[]; total: number; nextCursor?: string }
export interface AssistOption { label: string; description?: string }
export interface AssistQuestion { question: string; header?: string; kind?: "choice" | "text" | "number"; description?: string; options: AssistOption[]; multiSelect?: boolean }
/** The assistant stopped to ask: a clarifying question, or permission to use a tool. */
export interface AssistAsk { id: string; kind: "question" | "permission" | "history" | "browser-level"; tool?: string; title?: string; detail?: string; reason?: string; rule?: string; /** what Allow covers beyond this call (a BeeDesign write: the design for the rest of the run) */ scope?: string; questions?: AssistQuestion[]; at: string;
  /** Who decides the area an expert's question is about, with a draft the user can copy (US-P64.3.2/AC3). */
  stakeholders?: AskStakeholder[] }
/** A stakeholder of an ask (core.AskStakeholder): the person, what they decide, the ask's files in their area, a message to them. */
export interface AskStakeholder { person: string; decides: string; repoId: string; files: string[]; draft: string }
/** allow=false skips a question / denies a tool; answers: question → chosen labels (or typed text). */
export interface AssistAnswer { allow: boolean; always?: boolean; answers?: Record<string, string[]>; message?: string }
/** One Melaio tool a turn called (core.AssistAction): the panel's action log (US-P32.3.1/AC4). */
export interface AssistAction { at: string; tool: string; /** the arguments on one short line, no secret value */ params?: string; /** "ok" or "error" */ result: string; error?: string; durMs?: number }
/** Where the assistant sends the app (core.AppGo, US-P32.3.1/AC1): the screen and what it opens. */
export interface AppGo { kind: string; id?: string; path?: string; line?: number; conn?: string; item?: string }
/** One ask from the core to the window (core.MeiUIReq, US-P41.2.1/2.2): "snapshot" reads the screen, "click" | "fill" | "press" act on a ref; secrets are the vault's strings to hide. */
export interface MeiUIReq { id: string; op: string; args?: { secrets?: string[]; ref?: string; text?: string; key?: string; value?: unknown } }

/** Delegate (core.MeiDelegate, US-P32.3.2): Mei answers the asks waiting on the user — in the conversation open, or in every conversation. */
export interface MeiDelegate { on: boolean; scope: "conversation" | "all"; repoId?: string; conversation?: string; since?: string }
export interface MeiDelegateReq { on: boolean; scope?: "conversation" | "all"; repoId?: string; conversation?: string }
/** Watch (core.MeiWatch, US-P55.2.1): Mei follows the user's instruction in the conversations given her while they are away; off keeps the last scope and instruction. */
/** An agent in one of Melaio's terminals as its hooks tell it: the `agent:state` event (US-P21.1.1).
 *  state "" = no prompt yet; since = when the state began (Unix ms); unseen = it stopped and the user hasn't looked. */
export interface AgentState { paneId: string; agent: string; state: "" | "working" | "blocked" | "idle"; sessionId?: string; transcriptPath?: string; since: number; unseen?: boolean }
/** The program in a terminal's foreground (core.TermProc, US-P21.2.2): screen rules name the agent by it. */
export interface TermProc { name: string; script?: string }
/** "New agent terminal" (core.AgentTermReq, US-P21.2.1): Claude Code or Codex's own TUI in the repo's checkout or a new worktree on bee/<slug>/<agent>; prompt goes on its command line. */
export interface AgentTermReq { repoId: string; agent: "claude" | "codex"; worktree?: boolean; name?: string; prompt?: string; /** the account and model it runs on ("" = the CLI's own sign-in) */ provider?: string; model?: string }
/** An agent terminal's worktree removed (core.AgentTermRemoved, AC6) — or not: it holds uncommitted changes (git status --short), the user is asked first. */
export interface AgentTermRemoved { removed: boolean; dir: string; branch?: string; changes?: string[] }
/** "Run in terminal" (core.AgentLaunchReq, US-P21.2.1/AC5): an assistant turn (its conversation's account, host) or a crew run (its task's team's Lead). */
export interface AgentLaunchReq { kind: "assist" | "crew"; repoId?: string; taskId?: string; provider?: string; model?: string; sshHost?: string }
/** Where it runs (core.AgentLaunch): in an agent terminal, or headless as before with the reason in one line. */
export interface AgentLaunch { mode: "terminal" | "headless"; reason?: string; agent?: "claude" | "codex"; repoId?: string; provider?: string; model?: string }
/** An agent terminal Melaio keeps across restarts (core.AgentTerm): id = its pane (terminal session); alive: its process runs; sessionId (from its hooks) is what Resume continues. */
export interface AgentTerm { id: string; agent: "claude" | "codex"; repoId: string; dir: string; branch?: string; worktree?: boolean; title: string; sessionId?: string; provider?: string; model?: string; started: number; alive: boolean }
export interface MeiWatch { on: boolean; scope: "all" | "list"; conversations?: string[]; instruction?: string; since?: string; by?: "user" | "mei" }
export interface MeiWatchReq { on: boolean; scope?: "all" | "list"; conversations?: string[]; instruction?: string }
/** One person in Mei's voice store (core.MeiPerson, US-P106.1.1): keyed by the Jira account or forge login, with the display name the user recognizes and how Mei calls them. */
export interface MeiPerson { key: string; display: string; call: string; updatedAt: string }
/** Mei's voice (core.MeiVoice, US-P106.1.1): what she calls herself and the user, each person's name, and her tone notes. */
export interface MeiVoice { selfPronoun: string; userAddress: string; people: MeiPerson[]; toneNotes: string[] }
/** One line of the voice change log (core.MeiVoiceChangeLine, US-P106.3.1): what mei_voice_remember changed this run. */
export interface MeiVoiceChangeLine { id: string; at: string; conv?: string; item: string; kind: string; value: unknown; oldValue?: unknown; undone?: boolean }
/** One ask Mei answered in the user's place, with her reason; undone: those asks wait for the user again (US-P32.3.2). */
export interface MeiDecision { id: string; at: string; repoId: string; conversation?: string; jobId?: string; ask: AssistAsk; answer: AssistAnswer; reason: string; providerId?: string; model?: string; undone?: boolean; decidedBy?: string }

/** The experts' weekly 1:1 in Mei's inbox (core.MeiEvent of kind one_on_one, US-P64.3.2): built by code, its figures and its text. */
export interface MeiOneOnOneEvent { id: string; at: string; kind: "one_on_one"; text: string; oneOnOne: MeiOneOnOne }
export interface MeiOneOnOne { from: string; to: string; experts: OneOnOneExpert[] }
/** One expert's week: jobs and % approved first time against the week before; lessons accepted that week; what waits for the user (rules). */
export interface OneOnOneExpert { expertId: string; name: string; jobs: number; firstPass: number; prevJobs: number; prevFirstPass: number; newLessons?: string[]; ineffective?: string[]; candidates?: string[] }

/** A scheduled Mei prompt (core.MeiSchedule, US-P32.3.3): it runs at `at` while the app is open, in a session of its own. */
export interface MeiSchedule {
  id: string;
  conversation?: string;
  repoId?: string;
  prompt: string;
  at: string;
  state: "pending" | "running" | "done" | "failed";
  /** It ran after its time, because the app was closed or Mei was hidden. */
  late?: boolean;
  /** The session of its run, a child of the conversation's root. */
  sessionId?: string;
  reply?: string;
  error?: string;
  ranAt?: string;
  costUsd?: number;
  tokens?: number;
  createdAt?: string;
  updatedAt?: string;
}

// ---------- rule sets ----------

/** One source of rules: a linked .md / .txt file (re-read on every run) or pasted text. */
export interface RuleItem {
  id: string;
  kind: "file" | "text";
  name: string;
  path?: string;
  text: string;
  glob: string; // "" = all files
  disabled?: boolean;
  missing?: boolean;
  size: number;
}

export interface RuleSet {
  id: string;
  name: string;
  description: string;
  items: RuleItem[];
  replace: boolean; // only this set's rules (otherwise added on top of rule.json / built-in)
  updatedAt: string;
}

export interface RuleSetConfig {
  sets: RuleSet[];
  default: string; // set id for repositories without their own
  repos: Record<string, string>; // repoId → set id, "none" = no set
}

// ---------- docs (Markdown knowledge base) ----------

export interface DocInfo { path: string; title: string; wordCount: number; modifiedAt: number; tags: string[] }
export interface DocHeading { level: number; text: string; slug: string; line: number }
export interface DocEdge { path: string; title: string; anchor?: string; text: string }
export interface DocPayload extends DocInfo {
  content: string;
  hash: string;
  headings: DocHeading[];
  outbound: DocEdge[];
  backlinks: DocEdge[];
  broken: string[];
  /** Where an outside doc comes from ("confluence", US-P91.4.2); absent for the project's own Markdown. An outside doc is read only. */
  source?: string;
  /** The doc's page on its source, for "Open in Confluence". */
  url?: string;
}
/** Matches are wrapped in \x02 … \x03. */
export interface DocHit { path: string; title: string; titleHl: string; snippet: string; headingSnippet?: string; field: string; score: number }
export interface DocSaveReq { path: string; content: string; baseHash: string }
export interface DocRenameRes { path: string; updated: number; skipped: string[] }

export interface TermSession { id: string; shell: string; cwd: string; title?: string }
/** A shell a terminal can start (the ▾ by a terminal's "+"). */
export interface TermShell { name: string; path: string }
/** The vault: SSH hosts and snippets, the keychain of keys hosts share, logins, env sets.
 *  Secrets stay in the Keychain; has* say which exist. */
export type VaultKind = "ssh" | "login" | "key" | "snippet" | "env" | "db" | "broker" | "note" | "card" | "identity" | "api" | "document" | "integration" | "passkey";
export type SSHAuth = "agent" | "key" | "password";
/** The kinds P95 adds beside the tool-bound ones (the Vault's account categories). */
export type AccountVaultKind = Extract<VaultKind, "note" | "card" | "identity" | "api" | "document">;
/** How the app names and draws each P95 kind (US-P95.1.1/AC5). The Vault UI (US-P95.2.1) and the
 *  web team vault (US-P95.3.1) read these, so a label or icon key never drifts between them. */
export const VAULT_KIND_INFO: Record<AccountVaultKind, { label: string; icon: string }> = {
  note: { label: "Notes", icon: "note" },
  card: { label: "Cards", icon: "credit-card" },
  identity: { label: "Identities", icon: "identity" },
  api: { label: "API", icon: "api" },
  document: { label: "Documents", icon: "document" },
};
export interface VaultEntry {
  id: string; kind: VaultKind; name: string; host?: string; port?: number; user?: string; auth?: SSHAuth;
  /** ssh: the keychain key it signs in with. */ keyId?: string;
  /** ssh: a key file it pointed at before keys moved into the keychain (imported from the editor). */ keyPath?: string;
  url?: string; notes?: string; tags?: string[];
  /** db: the folder it's in, in the Database tool's list (none: outside folders). */ folder?: string;
  /** db/broker on the web server: this account's own colour for it (#rrggbb, API-CONN-COLOR); its row and tabs show it. */ color?: string;
  /** The encrypted folder (P102) of the same synced vault it sits in; not `folder` above. */ folderId?: string;
  /** key: what shows without its secret. */ publicKey?: string; fingerprint?: string; keyType?: string; encrypted?: boolean;
  /** key: why ssh can't use it (saved before keys were checked). */ problem?: string;
  /** snippet: what it types. */ command?: string;
  /** env: its variable names (the values stay in the Keychain). */ vars?: string[];
  /** db: its engine, the database (the file, for SQLite), extra connection parameters, the SSH host (a vault id) it goes through. */
  driver?: DBDriver; database?: string; params?: string; tunnelId?: string;
  /** db: production — every change asks first, each time; ssh: an AI's asks on it say production. */ prod?: boolean;
  /** ssh: what an AI may do on it — unset asks before changes, read: only commands that read, none: hidden from AI. */ aiAccess?: "read" | "none";
  /** db: read only — only what reads runs (a write, DDL or grid save is refused). */ readOnly?: boolean;
  /** db: the most seconds a statement may run (unset: no limit). */ timeoutSec?: number;
  /** db: the product it was set up as on top of its engine (supabase, neon, planetscale…; lib/dbcatalog). */ flavor?: string;
  /** Where it lives: unset/local = this Mac, personal = the account, team = a team's vault. */
  scope?: "local" | "personal" | "team"; teamId?: string;
  /** card: non-secret description; the number, CVV and PIN stay sealed. */ cardBrand?: string; cardLast4?: string; expiryMonth?: number; expiryYear?: number; holder?: string;
  /** identity: contact fields; ID numbers stay sealed. */ firstName?: string; lastName?: string; company?: string; email?: string; phone?: string; address?: string; birthday?: string;
  /** api: public key id (url is the endpoint). */ clientId?: string;
  /** document: the source file's name. */ documentName?: string;
  /** passkey (P103): the site it signs in to; the browser extension makes and uses it, the app lists and deletes it. */ rpId?: string;
  hasPassword?: boolean; hasPassphrase?: boolean; hasKey?: boolean; hasEnv?: boolean; hasNumber?: boolean; hasCvv?: boolean; hasPin?: boolean; hasText?: boolean; hasIdNumber?: boolean; hasTotp?: boolean; hasRecovery?: boolean; created: number; updated: number; used?: number;
}
/** Per secret: undefined keeps it, "" removes it. keyFile: read the key from this file (picked in the open panel). env: an env set's NAME=value text. */
export interface VaultChange { password?: string; passphrase?: string; key?: string; keyFile?: string; env?: string; number?: string; cvv?: string; pin?: string; text?: string; idnumber?: string; totp?: string; recovery?: string }
export type VaultField = "password" | "passphrase" | "key" | "env" | "number" | "cvv" | "pin" | "text" | "idnumber" | "totp" | "recovery";
/** Who someone is in a team (P94). */
export type VaultTeamRole = "owner" | "admin" | "member";
/** A team of the signed-in Melaio account (P94). */
export interface VaultTeam { id: string; name: string; slug: string; role: VaultTeamRole; members: number; createdAt?: string }
/** One person in a team, as melaio.com lists them. */
export interface TeamMember { userId: string; role: VaultTeamRole; name?: string; email: string; joinedAt?: string }
/** An invitation nobody has accepted yet; `link` is shown once, right after inviting. */
export interface TeamInvite { id: string; email: string; role: "member" | "admin"; expiresAt: string; createdAt?: string; link?: string }
/** A browser paired with the account (P96). No key until `approvedAt` is set. */
export interface VaultDevice { id: string; name: string; publicKey: string; fingerprint: string; createdAt: string; approvedAt?: string; /** the account has a keyring: this browser opens with the passphrase, no Send keys (P106) */ keyring?: boolean }
/** How the synced vault stands on this Mac (P94): queued changes and last sync. */
export interface VaultSyncStatus { pending: number; lastSync?: string; owners: number }
/** Whether this Mac uses the account keyring (P106); `code` is the account's own 8-character code once open (US-P106.4.2 AC4). */
export interface VaultKeyringState { state: "open" | "unlock" | "setup"; code?: string }
/** A member of a team waiting for a Confirm; `fingerprint` is computed on this Mac from the public key (P106, US-P106.4.2 AC1). */
export interface VaultWaitingMember { userId: string; name?: string; email?: string; fingerprint: string; mismatch: boolean; canConfirm: boolean }
/** A team this account administers and its waiting members (US-P106.4.2). */
export interface VaultWaitingTeam { teamId: string; team: string; keyVersion: number; holdsKey: boolean; autoConfirm: boolean; autoHere: boolean; /** this account owns the team: it may turn the team's own auto-confirm (US-P106.6.1) */ owner: boolean; members: VaultWaitingMember[]; noKeyring: { userId: string; name?: string; email?: string }[]; problem?: string }
/** A team's own auto-confirm as melaio.com reads it back after the owner changed it; `unsupported` when the server has no route for it (P106, US-P106.6.1). */
export interface VaultTeamAutoConfirm { teamId: string; autoConfirm: boolean; unsupported?: boolean }
/** A member this Mac Confirmed on its own, for the notice (US-P106.4.2 AC2). */
export interface VaultConfirmedMember { teamId: string; team: string; userId: string; name?: string; email?: string; fingerprint: string; at: string }
/** A member a team key rotation didn't reach, with why (US-P106.4.2 AC3). */
export interface VaultMissedMember { userId: string; name?: string; email?: string; reason: string }
/** What a team key rotation reached: its new version, and who it didn't (US-P106.4.2 AC3). */
export interface VaultRotation { version: number; missed: VaultMissedMember[] }
/** An encrypted folder (P102): its name sealed in the vault, opened by the core. */
export interface VaultFolder { id: string; name: string; scope: "personal" | "team"; teamId?: string }
/** A deleted item in a synced vault's trash (US-P102.4.1): meta only, never a secret. */
export interface VaultTrashItem { id: string; kind: VaultKind; name: string; scope: "personal" | "team"; teamId?: string; folderId?: string; deletedAt: string; daysLeft: number }
/** One trashed item and its vault, for restore and purge. */
export interface VaultTrashRef { id: string; scope: "personal" | "team"; teamId?: string }
/** What a private key is, read without using it. */
export interface KeyInfo { type: string; fingerprint?: string; publicKey?: string; comment?: string; encrypted?: boolean; format: string; /** what was repaired in the pasted text */ fixed?: string; /** a name for it: the file's, or the key's comment */ name?: string }
export interface KeyGenReq { name: string; type: "ed25519" | "rsa"; comment: string }
/** A line of ~/.ssh/known_hosts; matches: the saved hosts it's for. */
export interface KnownHost { line: number; hosts?: string[]; hashed?: boolean; marker?: string; keyType: string; fingerprint: string; comment?: string; matches?: string[] }
/** A terminal recording (Logs). kind "" = recorded before kinds were kept. */
export interface TermLog { path: string; name: string; kind: "ssh" | "shell" | "run" | ""; title: string; host?: string; vaultId?: string; cwd?: string; started: number; ended?: number; modified: number; size: number; active?: boolean; sessionId?: string }
export interface TermLogText { text: string; size: number; truncated?: boolean }
export interface SSHHost { alias: string; hostName?: string; user?: string; port?: number }
/** docker: a console in a container instead (the Docker tool). */
export interface SSHReq { vaultId?: string; alias?: string; target?: string; docker?: DockerTerm }
/** A terminal on an engine: a console in a container (id), or a Compose command for a stack (up | pull | restart | stop | down | logs). */
export interface DockerTerm { env: string; id?: string; compose?: { project: string; action: string } }
export interface DockerComposeFile { path: string; text: string }
export interface TermEvent { id: string; data?: string; exited?: boolean; code?: number; at?: number; ssh?: SSHReq; sshOS?: string }
/** SSH › SFTP: a file or folder on a host. time is as sftp shows it: "Sep 28 09:12" (this year) or "Mar 31 2024". */
export interface SFTPEntry { name: string; dir?: boolean; link?: boolean; size: number; mode: string; time: string; owner: string }
/** home: where the host starts ("~"). */
export interface SFTPListing { path: string; home?: string; entries: SFTPEntry[] }
/** SSH › SFTP, the left side: a file or folder on this Mac (time: modified, unix ms). */
export interface LocalEntry { name: string; dir?: boolean; link?: boolean; size: number; time: number; mode: string }
export interface LocalListing { path: string; home: string; entries: LocalEntry[] }
/** A path on the host (downloads) or on this Mac (uploads). */
export interface SFTPItem { path: string; dir?: boolean; size?: number }
/** get: into dir on this Mac ("" = Downloads); put: into the host folder dir. */
export interface SFTPTransferReq { vaultId: string; kind: "get" | "put"; items: SFTPItem[]; dir?: string }
/** A transfer's progress, or its end (done). total 0 = unknown (a folder from the host). get: local = where it went; put: dir = the host folder. */
export interface SFTPEvent { id: string; vaultId: string; kind: "get" | "put"; name: string; bytes: number; total?: number; done?: boolean; error?: string; local?: string[]; dir?: string }
/** A host's text file opened to edit (content: as read; empty after a write). hash: its SHA-256, what an upload checks the host still has. */
export interface SFTPFile { path: string; content?: string; hash: string; size: number }

// ---------- Database tool (connections are vault entries of kind "db") ----------
export type DBDriver = "postgres" | "mysql" | "sqlite" | "mongodb" | "clickhouse" | "redis" | "elasticsearch" | "s3";
/** What a connection reached; via: the SSH host it went through. */
export interface DBInfo { driver: DBDriver; version: string; database?: string; via?: string; /** every database on the server the user can connect to */ databases?: string[] }
export interface DBObject { name: string; kind: "table" | "view"; /** ClickHouse: its engine (MergeTree, MaterializedView, Dictionary, Distributed…) */ engine?: string }
/** A schema (PostgreSQL), a database (MySQL) or an attached file (SQLite "main"); current: the connection is in it. */
export interface DBSchema { name: string; current?: boolean; objects: DBObject[] }
export interface DBColumn { name: string; type: string; nullable?: boolean; default?: string; key?: boolean; autoInc?: boolean; comment?: string }
export interface DBIndex { name: string; columns: string[]; unique?: boolean; primary?: boolean }
export interface DBForeignKey { name: string; columns: string[]; refSchema?: string; refTable: string; refColumns: string[]; onUpdate?: string; onDelete?: string }
export interface DBTableInfo { schema: string; name: string; kind: "table" | "view"; columns: DBColumn[]; indexes: DBIndex[]; foreignKeys: DBForeignKey[]; ddl: string }
/** A cell: big integers and binary data (\x…) come as text. */
export type DBValue = string | number | boolean | null;
export interface DBResultCol { name: string; type: string }
/** One statement's result: rows (query), or rows changed (affected; -1 unknown). more: cut at the limit. */
export interface DBResult { statement: string; columns: DBResultCol[]; rows: DBValue[][]; query?: boolean; affected: number; more?: boolean; ms: number; error?: string; /** where in the statement the engine says the error is: 1-based, in characters (PostgreSQL) */ errorPos?: number; /** MongoDB: the result as mongosh writes it — each document, or the value */ shell?: string[] | null; /** ClickHouse: what it read and wrote, under its query_id */ stats?: DBQueryStats; /** spec P5: the table's transform that shaped this result */ transform?: DBTransformNote }
/** What a table's transform (spec P5) did to one result: applied, or skipped and why; rows before (total) and after its filter (kept). */
export interface DBTransformNote { id: string; schema: string; table: string; version: number; applied: boolean; skipped?: string; total: number; kept: number; errors: number; error?: string }
export interface DBQueryStats { queryId: string; readRows: number; readBytes: number; totalRows?: number; writtenRows?: number; writtenBytes?: number }
/** A column the rows are sorted by, and its direction. */
export interface DBSort { col: string; desc: boolean }
/** database: PostgreSQL's database on the server (unset = the connection's own). sorts: the columns, in order; order/desc: one column (the older form). */
export interface DBRowsReq { database?: string; schema: string; table: string; where?: string; sorts?: DBSort[]; order?: string; desc?: boolean; offset: number; limit: number; /** MongoDB: each document whole, as one cell (the Documents view) */ docs?: boolean }
/** What the backend exports to: CSV, JSON (an array), JSON lines, Markdown, INSERT statements (MongoDB: insertOne commands), Excel. */
export type DBExportFormat = "csv" | "json" | "jsonl" | "md" | "sql" | "xlsx";
/** An export streamed into a file by the backend, no row limit: a table's rows (with its filter and sort), or query's — one SQL statement that reads, on the query tab's session. */
export interface DBExportReq { database?: string; schema?: string; table?: string; where?: string; sorts?: DBSort[]; order?: string; desc?: boolean; query?: string; session?: string; format: DBExportFormat; path: string; into?: string }
/** What an export wrote; cut: why it stopped before the last row (an XLSX sheet is full). */
export interface DBExportRes { rows: number; ms: number; cut?: string }
/** A change from the grid: key finds the row (primary key, or all its values); values are what to set. */
export interface DBEdit { op: "update" | "insert" | "delete"; key?: Record<string, DBValue>; values?: Record<string, DBValue>; /** the row as it was (an update's, a delete's): for the SQL that undoes the save */ old?: Record<string, DBValue> }
/** A run of a query tab or a grid's save, kept in the app's database. rollback: the SQL that undoes a save; source: where it came from. */
export interface DBHistoryEntry { id?: string; conn: string; database?: string; sql: string; at: number; ms?: number; error?: string; affected?: number; rollback?: string; source?: "editor" | "grid" | "ai" | "mcp" | "structure" | "sync" | "import" | "script" }
/** A query the account saved on the server (API-DB-SCRIPT-*): where it runs, and when it last changed (Unix ms). */
export interface DBSavedScript { id: string; name: string; sql: string; conn?: string; database?: string; updated: number; /** its chart (US-P3.2.1); saving: absent keeps the saved one, null clears it (it opens as the table) */ chart?: DBChart | null }
/** A Script's chart as API-DB-SCRIPT-SAVE keeps it: the Chart view's type, X column ("": the row number), Y columns and series column; version: the format, 1. */
export interface DBChart { version: 1; type: "line" | "bar" | "area" | "pie" | "number"; x: string; y: string[]; series?: string }
/** A dashboard tile (spec P3, FR-P3.3): one of the owner's Scripts on the 12-column grid; name, chart, params: its Script's; gone: the Script was deleted. */
export interface DBBoardTile { script: string; x: number; y: number; w: number; h: number; name?: string; chart?: DBChart | null; params?: string[]; gone?: boolean }
/** Fills the :name parameter of every tile whose Script has it; value: the dashboard's own, until the viewer changes it. */
export interface DBBoardFilter { name: string; label?: string; kind: "text" | "time"; value?: string }
/** Who else sees a dashboard: account ids and role ids. */
export interface DBBoardViewers { users: string[]; roles: string[] }
/** A dashboard (API-DB-BOARD-LIST); viewers: its owner's only. */
export interface DBBoard { id: string; name: string; owner: string; mine: boolean; tiles: DBBoardTile[]; filters: DBBoardFilter[]; viewers?: DBBoardViewers; updated: number }
/** What API-DB-BOARD-SAVE takes: no id creates one. */
export interface DBBoardSave { id?: string; name: string; tiles: { script: string; x: number; y: number; w: number; h: number }[]; filters: DBBoardFilter[]; viewers: DBBoardViewers }
/** Who a dashboard can be shared with (API-DB-BOARD-PEOPLE). */
export interface DBBoardPeople { users: { id: string; email: string }[]; roles: { id: string; name: string }[] }
/** One tile's answer (API-DB-BOARD-RUN); at: when it was fetched (ms); cached: from the 5-minute cache. */
export interface DBBoardRun { result: DBResult; at: number; cached: boolean }
/** A column rule, kept in the app's database: columns named like pattern (* matches anything) go first or last in the Data grid, or are hidden or blurred until picked. */
export interface DBColRule { pattern: string; place: "first" | "last" | "hide" | "blur" }
export type DBImportFormat = "csv" | "tsv" | "json" | "jsonl" | "xlsx";
/** How to read a file to import (none: detected). noHeader: the first row is data (columns col1, col2…); sheet: XLSX's (none: the first). */
export interface DBImportOpts { path: string; format?: DBImportFormat; delimiter?: string; encoding?: string; noHeader?: boolean; sheet?: string }
/** A file to import as it reads: types — what each column looks like; sample — the first rows (null: NULL); rows — all of them; fingerprint — the file as previewed; sheet / sheets — XLSX's read and all. */
export interface DBImportPreview { format: DBImportFormat; delimiter?: string; encoding: string; columns: string[]; types: ("int" | "decimal" | "bool" | "date" | "timestamp" | "text")[]; sample: (string | null)[][]; rows: number; fingerprint: string; sheet?: string; sheets?: string[] | null }
/** The file's column source (its place in the preview) goes to the table's column name; a new table: its type, key — in the primary key. */
export interface DBImportCol { source: number; name: string; type?: string; key?: boolean }
/** What to import where: mode — append, or truncate (emptied first); conflict — a row whose key is there: error, skip or update. */
export interface DBImportReq extends DBImportOpts { fingerprint: string; database?: string; schema: string; table: string; create?: boolean; columns: DBImportCol[]; emptyNull?: boolean; nullText?: string; mode?: "append" | "truncate"; conflict?: "error" | "skip" | "update" }
export interface DBImportRes { rows: number; batches: number; ms: number; created?: boolean }
/** A schema to a .sql file (gzipped when the name ends .gz): tables — none: all; drop — DROP TABLE IF EXISTS before the CREATEs. */
export interface DBDumpReq { database?: string; schema: string; tables?: string[]; structure: boolean; data: boolean; drop?: boolean; /** pg_dump / mysqldump when installed (else Melaio writes it, with a warning) */ native?: boolean; path: string }
/** native: the tool that wrote it — then tables and rows are not counted. */
export interface DBDumpRes { tables: number; rows: number; ms: number; native?: string; warnings?: string[] | null }
/** A .sql / .sql.gz file run on a connection; atomic — one transaction (PostgreSQL, SQLite), a failure leaves nothing. */
export interface DBScriptReq { database?: string; schema?: string; path: string; atomic: boolean }
export interface DBScriptRes { statements: number; ms: number; atomic: boolean }
/** PostgreSQL's monitor: a client session (ms in its state; blockedBy: the pids it waits for), a lock, one reading of the counters, a table's size. */
export interface DBSession { pid: number; user: string; app: string; client: string; state: string; wait?: string; ms: number; blockedBy: number[]; query: string }
export interface DBLockRow { pid: number; user: string; type: string; mode: string; granted: boolean; relation?: string; state: string; ms: number; blockedBy: number[]; query: string }
/** The counters only grow: a rate is the difference of two readings (at: unix ms). */
export interface DBDashStats { at: number; size: number; conns: number; commits: number; rollbacks: number; blksHit: number; blksRead: number; returned: number; fetched: number; inserted: number; updated: number; deleted: number; deadlocks: number; tempFiles: number; tempBytes: number; waiting: number; states: Record<string, number> }
export interface DBTableSize { name: string; bytes: number; rows: number }
/** ClickHouse's monitor of one database: a running query (totalRows: expected, 0 when unknown), a mutation (fail: its last error while it runs), a background merge (progress %), a table's active parts summed up (maxParts: the most in one partition). */
export interface CHQuery { id: string; user: string; client: string; ms: number; readRows: number; readBytes: number; totalRows: number; writtenRows: number; memory: number; query: string }
export interface CHMutation { table: string; id: string; command: string; created: string; partsToDo: number; done: boolean; fail?: string; failAt?: string }
export interface CHMerge { table: string; ms: number; progress: number; parts: number; rows: number; bytes: number; memory: number; mutation: boolean; result: string }
export interface CHTableStorage { name: string; engine: string; rows: number; bytes: number; compressed: number; uncompressed: number; parts: number; partitions: number; maxParts: number; changed?: string }
export interface CHMonRows { queries: CHQuery; mutations: CHMutation; merges: CHMerge; storage: CHTableStorage }
/** A query that ran, from system.query_log (API-DB-CH-QUERYLOG, view history): db the database it ran in, cut its text longer than kept, indexes the data skipping indexes it used, comment its log_comment. */
export interface CHLogEntry { at: string; id: string; kind: string; db: string; ms: number; readRows: number; readBytes: number; resultRows: number; writtenRows: number; memory: number; error?: string; query: string; cut?: boolean; comment?: string; indexes?: string[]; hash: string }
/** Queries alike but for their literals, summed up by normalized_query_hash (view top). */
export interface CHTopQuery { hash: string; query: string; count: number; totalMs: number; avgMs: number; maxMs: number; peakMemory: number; readRows: number; errors: number; last: string }
/** History's filters: hours back (7 days at most), only failed, only mine; top: what to rank by. */
export interface CHLogReq { hours: number; errors?: boolean; mine?: boolean; sort?: "time" | "memory" | "errors" | "count" }
export interface CHLogRows { history: CHLogEntry; top: CHTopQuery }
/** A ClickHouse table's Info page: engine and keys, its active parts summed up (maxParts: the most in one partition), each column's size and codec, the latest 200 partitions. */
export interface CHColumnStats { name: string; type: string; codec?: string; compressed: number; uncompressed: number }
export interface CHPartition { partition: string; rows: number; bytes: number; parts: number }
export interface CHTableStats {
  engine: string; engineFull: string; sortingKey: string; primaryKey: string; partitionKey: string; samplingKey: string; ttl?: string; comment?: string;
  rows: number; bytes: number; compressed: number; uncompressed: number; parts: number; partitions: number; maxParts: number; newest?: string;
  columns: CHColumnStats[]; top: CHPartition[];
}
/** Tables copied between schemas of the same engine: mode — append, overwrite (the target's rows deleted first) or upsert (by its key); filters — a table's WHERE. */
export interface DBTransferReq { src: DBSyncSide; dst: DBSyncSide; tables?: string[]; structure: boolean; data: boolean; mode?: "append" | "overwrite" | "upsert"; filters?: Record<string, string> }
/** ran: the structure statements run on the target. */
export interface DBTransferRes { tables: number; rows: number; ms: number; ran?: DBStmt[] | null; warnings?: string[] | null }
/** A reviewed transfer's options: schemaPolicy — existing_only (default), create_missing or add_missing_columns; writePolicy — insert (default), insert_skip_existing, merge or replace_table. */
export type DBTransferSchemaPolicy = "existing_only" | "create_missing" | "add_missing_columns";
export type DBTransferWritePolicy = "insert" | "insert_skip_existing" | "merge" | "replace_table";
export interface DBTransferConstant { type: string; value?: string | null }
/** One target column's value source: kind — source, constant, default or omit. */
export interface DBTransferColumnMapping { target: string; kind: "source" | "constant" | "default" | "omit"; source?: string; constant?: DBTransferConstant }
/** A structured row filter: a group (op and/or, children) or a leaf on one source column — no SQL text. */
export interface DBTransferFilter { op: string; column?: string; value?: DBTransferConstant; values?: DBTransferConstant[]; from?: DBTransferConstant; to?: DBTransferConstant; children?: DBTransferFilter[] }
/** One table's overrides: the mapping, the match key of skip/merge, what merge may update, and the source rows it reads. */
export interface DBTransferTableRule {
  columns?: DBTransferColumnMapping[]; excludeSources?: string[]; matchKey?: string[]; updateColumns?: string[];
  nullPolicy?: "preserve_target" | "overwrite"; filter?: DBTransferFilter; limit?: number; orderBy?: string[];
}
export interface DBTransferOptions { schemaPolicy?: DBTransferSchemaPolicy; writePolicy?: DBTransferWritePolicy; tables?: DBTransferTableRule[] }
export interface DBTransferTablePair { source: string; target: string }
export interface DBTransferIssue { code: string; severity: string; side?: string; scope?: string; table?: string; column?: string; constraint?: string; batch?: number; message: string }
export interface DBTransferMatchKey { columns: string[]; index?: string; sourceUnique?: boolean }
export interface DBTransferTableAssessment {
  sourceName: string; targetName: string; state: string; missingColumns?: string[] | null; extraColumns?: string[] | null;
  columns?: DBTransferColumnMapping[]; matchKey?: DBTransferMatchKey | null; updateColumns?: string[] | null; nullPolicy?: string;
  filterSQL?: string; dependencies?: number[] | null; ddl?: DBStmt[] | null; issues?: DBTransferIssue[] | null;
}
export interface DBTransferAssessment { options?: DBTransferOptions; tables?: DBTransferTableAssessment[] | null; loadOrder?: number[] | null; issues?: DBTransferIssue[] | null }
export interface DBTransferPlan { version?: number; driver?: string; srcSchema?: string; dstSchema?: string; options?: DBTransferOptions; digest?: string; tables?: { source: string; target: string; sourceFingerprint?: string; targetFingerprint?: string }[] | null }
/** planId/digest name the reviewed plan; assessment comes back even when the plan has blockers.
 *  recipeId/recipeRevision name the saved recipe this review came from; a one-off leaves them out, and a revision that no longer matches is refused. */
export interface DBAnalyzeTransferReq {
  src: DBSyncSide; dst: DBSyncSide; tables: DBTransferTablePair[]; options: DBTransferOptions;
  recipeId?: string; recipeRevision?: number;
}
export interface DBAnalyzeTransferRes { planId: string; expiresAt: number; plan: DBTransferPlan; assessment: DBTransferAssessment }
/** A seed generator: only the fields its kind reads. seed + generatorVersion + locale + timezone + anchor are what make a recipe reproducible. */
export type DBSeedKind = "omit" | "fixture" | "constant" | "sequence" | "uuid" | "text" | "number" | "time" | "enum" | "boolean" | "json" | "relation";
export interface DBSeedColumnGenerator {
  column: string; kind: DBSeedKind; constant?: string | null; start?: number | null; step?: number | null;
  min?: number | null; max?: number | null; scale?: number | null; values?: string[] | null; weights?: number[] | null;
  nullRate?: number | null; prefix?: string; length?: number | null; from?: string | null; to?: string | null;
  unique?: boolean; refTable?: string; refColumn?: string; fixture?: (string | null)[] | null; fields?: Record<string, DBSeedColumnGenerator> | null;
}
/** How many children each generated parent row gets; the child table's rows are derived from it. */
export interface DBSeedPerParent { table: string; min: number; max: number }
/** One table's recipe: rows, the write policy of a later run, and a generator per column (a column left out is omitted). */
export interface DBSeedTableRule { table: string; rows: number; writePolicy?: "insert" | "insert_skip_existing" | "merge"; matchKey?: string[] | null; perParent?: DBSeedPerParent | null; columns?: DBSeedColumnGenerator[] | null }
export interface DBSeedRequest { schema: string; seed: number; locale?: string; timezone?: string; anchor?: string; tables: DBSeedTableRule[] }
/** A validated column: type* is what the generator was checked against, config is the recipe verbatim. */
export interface DBSeedColumnPlan { column: string; field?: string; kind: string; type: string; family: string; typeBits?: number; typeMaxLen?: number; typeScale?: number; typeValues?: string[] | null; unique?: boolean; nullable?: boolean; omit?: boolean; config: DBSeedColumnGenerator; fields?: DBSeedColumnPlan[] | null }
export interface DBSeedTablePlan { table: string; state: string; rows: number; writePolicy: string; matchKey?: string[] | null; perParent?: DBSeedPerParent | null; fingerprint: string; columns?: DBSeedColumnPlan[] | null; issues?: DBTransferIssue[] | null }
export interface DBSeedAssessment { tables?: DBSeedTablePlan[] | null; issues?: DBTransferIssue[] | null }
export interface DBSeedPlan { version?: number; metadataVersion?: number; generatorVersion?: number; driver?: string; schema?: string; seed?: number; locale?: string; timezone?: string; anchor?: string; tables?: DBSeedTablePlan[] | null; digest?: string }
export interface DBAnalyzeSeedReq { side: DBSyncSide; tables: string[]; recipe: DBSeedRequest; recipeId?: string; recipeRevision?: number }
/** planId/digest name the reviewed recipe; assessment comes back even when it has blockers. */
export interface DBAnalyzeSeedRes { planId: string; expiresAt: number; plan: DBSeedPlan; assessment: DBSeedAssessment }
/** A bounded window of generated values: a nil cell is NULL; truncated means the run has more rows than this. */
export interface DBSeedTablePreview { table: string; columns: string[]; rows: (string | null)[][]; total: number; truncated?: boolean }
export interface DBSeedPreview { plan: DBSeedPlan; tables: DBSeedTablePreview[] }
/** One table of a reviewed seed plan into a file — the values a run would insert, without writing to the database. */
export interface DBSeedExportReq { planId: string; digest: string; table: string; format: "json" | "jsonl" | "sql"; path: string }
/** How a relation is traversed: parent closure is required for a valid subset; children are a deliberate selection. */
export type DBSubsetRelationMode = "include_parents" | "include_children" | "exclude";
/** A root table's rows: a structured filter, and a limit that needs a stable order. */
export interface DBSubsetRoot { table: string; filter?: DBTransferFilter; limit?: number; orderBy?: string[] }
/** One foreign key's traversal: from is the child, to the parent; name or columns pick the constraint when the pair has more than one. */
export interface DBSubsetRelation { from: string; to: string; name?: string; columns?: string[]; mode: DBSubsetRelationMode; filter?: DBTransferFilter; limit?: number; orderBy?: string[] }
/** Bounds the closure read; a cap reached before the closure is complete blocks the plan. */
export interface DBSubsetCaps { maxRows?: number; maxBytes?: number; maxDepth?: number; timeoutSeconds?: number }
export interface DBSubsetRequest { schema: string; roots: DBSubsetRoot[]; relations?: DBSubsetRelation[]; caps?: DBSubsetCaps }
/** One table's role and the facts that let it join the closure. */
export interface DBSubsetTablePlan { name: string; role: string; state: string; key: string[]; keyIndex?: string; filterSQL?: string; filterArgs?: DBValue[] | null; limit?: number; orderBy?: string[] | null; parents?: string[] | null; children?: string[] | null; reason: string; issues?: DBTransferIssue[] | null }
/** One traversed foreign key; mode says which direction the closure walks. */
export interface DBSubsetEdge { name: string; from: string; to: string; columns: string[]; parentColumns: string[]; mode: DBSubsetRelationMode; filterSQL?: string; filterArgs?: DBValue[] | null; limit?: number; orderBy?: string[] | null }
export interface DBSubsetAssessment { request: DBSubsetRequest; caps: DBSubsetCaps; tables?: DBSubsetTablePlan[] | null; edges?: DBSubsetEdge[] | null; loadOrder?: number[] | null; cyclic?: boolean; issues?: DBTransferIssue[] | null }
export interface DBSubsetPlan { version?: number; metadataVersion?: number; driver?: string; schema?: string; request?: DBSubsetRequest; tables?: DBSubsetTablePlan[] | null; edges?: DBSubsetEdge[] | null; loadOrder?: number[] | null; cyclic?: boolean; digest?: string }
export interface DBAnalyzeSubsetReq { side: DBSyncSide; tables: string[]; recipe: DBSubsetRequest }
/** planId/digest name the reviewed recipe; assessment comes back even when it has blockers. */
export interface DBAnalyzeSubsetRes { planId: string; expiresAt: number; plan: DBSubsetPlan; assessment: DBSubsetAssessment }
/** One row's values in the table's column order. */
export interface DBSubsetPreviewRow { values: DBValue[] }
export interface DBSubsetPreviewTable { table: string; role: string; reason: string; columns: string[]; rowsRead: number; rows: DBSubsetPreviewRow[]; truncated?: boolean; issues?: DBTransferIssue[] | null }
/** complete is false when a cap stopped the closure or a referenced parent row was missing. */
export interface DBSubsetPreview { tables: DBSubsetPreviewTable[]; totalRows: number; totalBytes: number; complete: boolean; issues?: DBTransferIssue[] | null }
export interface DBPreviewSubsetReq { planId: string; digest: string; rowsPerTable?: number }
/** A masking transform. Domain keeps one value's replacement stable across tables; keys are never masked. */
export type DBMaskKind = "redact" | "null" | "synthetic" | "token" | "date_shift";
export type DBMaskCharset = "alnum" | "lower" | "upper" | "digits" | "hex";
export type DBMaskUnit = "day" | "hour" | "minute" | "second";
export interface DBMaskRule {
  table: string; column: string; kind: DBMaskKind; domain?: string; constant?: string | null;
  prefix?: string; suffix?: string; length?: number; charset?: DBMaskCharset;
  min?: string | null; max?: string | null; scale?: number | null; from?: string | null; to?: string | null;
  days?: number; unit?: DBMaskUnit; entityColumn?: string;
}
/** keyRef names a Vault/Keychain entry, never the key itself. */
export interface DBMaskRequest { schema: string; keyRef?: string; rules: DBMaskRule[] }
export interface DBMaskColumnPlan {
  table: string; column: string; kind: string; domain?: string; type: string; family: string;
  typeBits?: number; typeMaxLen?: number; typeScale?: number; nullable?: boolean; config: DBMaskRule;
}
export interface DBMaskTablePlan { table: string; fingerprint: string; columns: DBMaskColumnPlan[]; unmasked: string[]; issues?: DBTransferIssue[] | null }
export interface DBMaskAssessment { request: DBMaskRequest; tables: DBMaskTablePlan[]; issues?: DBTransferIssue[] | null }
export interface DBMaskPlanTable { table: string; fingerprint: string; columns: DBMaskColumnPlan[]; unmasked: string[] }
export interface DBMaskPlan { version?: number; metadataVersion?: number; driver?: string; schema?: string; request?: DBMaskRequest; tables?: DBMaskPlanTable[] | null; digest?: string }
export interface DBAnalyzeMaskReq { side: DBSyncSide; tables?: string[]; recipe: DBMaskRequest }
/** planId/digest name the reviewed recipe; assessment comes back even when it has blockers. */
export interface DBAnalyzeMaskRes { planId: string; expiresAt: number; plan: DBMaskPlan; assessment: DBMaskAssessment }
/** Only the masked columns are shown; read counts the row read for truncation. */
export interface DBMaskPreviewTable {
  table: string; columns: string[]; rows: DBValue[][]; read: number; truncated?: boolean;
  masked: string[]; unmasked: string[]; orderBy?: string[] | null; note?: string; issues?: DBTransferIssue[] | null;
}
export interface DBMaskReportTable { table: string; masked: string[]; unmasked: string[] }
export interface DBMaskReport { tables: DBMaskReportTable[] }
/** complete is false when the plan is stale, a table is missing or a transform failed. */
export interface DBMaskPreview { tables: DBMaskPreviewTable[]; report: DBMaskReport; complete: boolean; issues?: DBTransferIssue[] | null }
export interface DBPreviewMaskReq { planId: string; digest: string; rowsPerTable?: number }
/** One table of a reviewed masking plan into a file, masked before it is written; nothing goes to the database. */
export interface DBExportMaskReq { planId: string; digest: string; table?: string; format: string; path: string }
export interface DBExportMaskRes { rows: number; ms: number; table: string; masked: string[]; unmasked: string[]; digest: string; issues?: DBTransferIssue[] | null }
export interface DBMaskKeyReq { name?: string }
export interface DBMaskKeyRes { ref: string }
export interface DBStartOperationReq { planId: string; digest: string; requestId: string }
/** A data operation's lifecycle: queued → validating → running → verifying → succeeded | succeeded_with_warnings; also failed, cancelling → cancelled, interrupted, outcome_unknown. */
export type DBOperationState = "queued" | "validating" | "running" | "verifying" | "succeeded" | "succeeded_with_warnings" | "failed" | "cancelling" | "cancelled" | "interrupted" | "outcome_unknown";
/** What a run proved it wrote: none, partial (some batches), complete, or unknown (a commit's effect cannot be proven). */
export type DBWriteOutcome = "none" | "partial" | "complete" | "unknown";
/** code is what the UI acts on; next is the step to take, never derived from message. */
export interface DBOperationIssue { code: string; severity: string; scope?: string; table?: string; column?: string; constraint?: string; batch?: number; message: string; next?: string }
export interface DBOperationTableProgress { source: string; target: string; read: number; inserted: number; updated: number; deleted: number; unchanged: number; skipped: number; failed: number }
/** A run the backend owns; plan is kept on one run (the list leaves it out), so a report reads after the plan registry forgets it. */
export interface DBOperationRun {
  id: string; requestId: string; kind: string; planId: string; digest: string; plan?: DBTransferPlan;
  /** A seed run keeps its reviewed recipe here; a transfer run leaves it out. */
  seedPlan?: DBSeedPlan | null;
  src: DBSyncSide; dst: DBSyncSide; state: DBOperationState; writeOutcome: DBWriteOutcome;
  createdAt: number; startedAt?: number; endedAt?: number; elapsedMs?: number; phase?: string; table?: string;
  rowsRead: number; inserted: number; updated: number; deleted: number; unchanged: number; skipped: number; failed: number;
  copied?: number; estimate?: number | null; tables?: DBOperationTableProgress[] | null; issues?: DBOperationIssue[] | null;
  error?: string; reportError?: string;
}
/** A saved configuration: what to run, never what happened. It names connections by their vault entry and holds no password, key or token. */
export type DBRecipeKind = "transfer" | "seed";
export interface DBRecipe {
  id: string; version: number; revision: number; kind: DBRecipeKind; name: string;
  createdAt: number; updatedAt: number; src: DBSyncSide; dst: DBSyncSide;
  /** A transfer recipe: the table pairs and the reviewed options. */
  tables?: DBTransferTablePair[] | null; options?: DBTransferOptions | null;
  /** A seed recipe: the tables and the generator recipe. */
  seedTables?: string[] | null; seed?: DBSeedRequest | null;
}
/** A connection a recipe file names, so an import on another machine can remap it. No credential is in it. */
export interface DBRecipeConnection { id: string; name?: string; driver?: string; host?: string; database?: string }
/** A recipe as a file: its format version, the recipe itself and the connections it names. */
export interface DBRecipeFile { version: number; exportedAt: number; recipe: DBRecipe; connections: DBRecipeConnection[] }
/** remap maps the file's connection ids to this machine's vault entries; name overrides the saved name. */
export interface DBRecipeImportReq { file: DBRecipeFile; remap?: Record<string, string>; name?: string }
/** The saved recipe and the connection ids the file names that this machine is known not to have. */
export interface DBRecipeImportRes { recipe: DBRecipe; missing: string[] }
/** A table of src compared with one of dst (the same engine) by key (none: the source's primary key). */
export interface DBCompareReq { src: DBSyncSide; dst: DBSyncSide; srcTable: string; dstTable: string; key?: string[]; limit?: number; sample?: number }
export interface DBCellDiff { column: string; src: DBValue; dst: DBValue }
/** A row in both whose values differ: its key, the cells, the target's row (key, then columns). */
export interface DBRowDiff { key: DBValue[]; changes: DBCellDiff[]; dst: DBValue[] }
/** Rows are the key's values, then columns'. added: only in the source; removed: only in the target; sampled: the counts are the sample's;
 *  confidence: the share of the larger table looked at; cut: more differences than the lists hold. */
export interface DBCompareRes {
  key: string[]; columns: string[]; skipped?: string[] | null; srcRows: number; dstRows: number; sampled?: boolean; looked: number; confidence: number;
  added: DBValue[][]; removed: DBValue[][]; modified: DBRowDiff[]; addedN: number; removedN: number; modifiedN: number; same: number; cut?: boolean; ms: number;
}
/** A table in a schema diff: added — only in the source; removed — only in the target; changes — what the target needs, a line each (+ add, - drop, ~ change). */
export interface DBTableDiff { name: string; status: "added" | "removed" | "changed" | "same"; changes?: string[] | null; srcDdl?: string; dstDdl?: string }
/** Two schemas compared; renames: a removed and an added table alike enough to be one renamed (a hint — sync doesn't rename). */
export interface DBSchemaDiff { tables: DBTableDiff[]; renames?: { from: string; to: string; score: number }[] | null }
export interface DBSyncSide { conn: string; database?: string; schema: string }
/** A schema diff's sides; tables: those picked to sync. */
export interface DBSyncReq { src: DBSyncSide; dst: DBSyncSide; tables?: string[] }
/** A word looked for in a schema's text columns: tables — none: all; limit — rows per table (default 20). */
export interface DBSearchReq { database?: string; schema: string; term: string; tables?: string[]; limit?: number }
/** A table the word is in: looked — the text columns looked in; query — the SELECT that finds every row; found — the first rows. */
export interface DBSearchHit { table: string; looked: string[]; query: string; found: DBResult }
/** hits: the tables it's in; searched: how many were looked in; failed: those that couldn't be, and why. */
export interface DBSearchRes { hits: DBSearchHit[]; searched: number; failed?: string[] | null }
/** A schema's function, procedure, trigger or sequence: of — a trigger's table; key — what finds it again (PostgreSQL: its oid). */
export interface DBSchemaObject { name: string; kind: "function" | "procedure" | "trigger" | "sequence"; of?: string; key?: string }
/** A column as the structure editor left it: orig — its name in the table (none: new); drop — take it out; default — an SQL expression. */
export interface DBColumnDraft { name: string; type: string; nullable?: boolean; default?: string | null; comment?: string; key?: boolean; orig?: string; drop?: boolean }
/** An index as the structure editor left it (not the primary key): columns by their names in the draft; orig — its name in the table (none: new). */
export interface DBIndexDraft { name: string; columns: string[]; unique?: boolean; orig?: string; drop?: boolean }
/** A table as the structure editor left it: table — its name now (none: a new table); name — its name after. */
export interface DBTableDraft { database?: string; schema: string; table?: string; name: string; columns: DBColumnDraft[]; indexes: DBIndexDraft[] }
export interface DBEditReq { database?: string; schema: string; table: string; edits: DBEdit[] }
/** What a statement can do: read; tx — a transaction or a session setting; unknown — can't tell (CALL…); write — changes rows; ddl — changes structure, or drops. */
export type DBRisk = "read" | "tx" | "unknown" | "write" | "ddl";
/** One statement and what it can do. danger: why to ask before it runs. text: with its arguments written in (to show). */
export interface DBStmt { sql: string; args?: DBValue[] | null; text?: string; risk: DBRisk; danger?: string; /** it can't be undone (DROP, TRUNCATE, FLUSHALL…) */ fatal?: boolean }
/** What a change would run, statement by statement, and what to know first — nothing has run. */
/** One turn of a query tab's AI chat, as the model reads it back. */
export interface DBAIMsg { role: "user" | "assistant"; text: string }
/** An AI action in a query tab: chat about the database (prompt), write SQL from a request, explain / make faster the sql, fix it (error); history is the chat so far, provider + model pick the account. */
export interface DBAIReq { conn: string; database?: string; action: "chat" | "generate" | "explain" | "optimize" | "fix"; prompt?: string; sql?: string; source?: "selection" | "statement" | "editor"; picked?: string; error?: string; provider?: string; model?: string; history?: DBAIMsg[] }
/** The AI's answer; sql: its one SQL block (none when it gave none, or several). */
export interface DBAIRes { text: string; sql?: string; model?: string; costUsd?: number }
/** A change an AI asked to run on a database (db_execute): allowed or refused by the user; only this SQL runs, once. */
export interface DBAsk { kind?: "ssh" | "ssh-upload" | "s3"; id: string; conn: string; connName: string; database?: string; sql: string; statements: DBStmt[] | null; why?: string; by?: string; prod?: boolean }
export interface DBAskEvent { kind: "ask" | "cancel"; ask?: DBAsk }
export interface DBPlan { statements: DBStmt[]; warnings?: string[] | null; /** undoes the statements, the last one first */ rollback?: DBStmt[] | null; /** the rollback undoes every one of them */ rollbackComplete?: boolean }

// ---------- Redis (a Database connection with driver "redis") ----------
/** A reply; bin: s isn't UTF-8 and is shown escaped (\xNN, \\). */
export interface RedisValue { k: "str" | "status" | "int" | "nil" | "err" | "arr"; s?: string; i?: number; a?: RedisValue[]; bin?: boolean }
/** ttl: ms (-1: none); size: bytes (-1: unknown). */
export interface RedisKey { key: string; bin?: boolean; type: string; ttl: number; size: number }
export interface RedisScanReq { db: number; cursor: string; match: string; type?: string; count?: number }
/** cursor "0": the whole database is scanned; total: DBSIZE. */
export interface RedisScanRes { cursor: string; keys: RedisKey[]; total: number; /** about how many keys the page went through */ scanned?: number }
export interface RedisKeyReq { db: number; key: string; bin?: boolean; cursor?: string; match?: string; count?: number }
/** A hash's field (field), a list's element (index), a member (score: a sorted set's), a stream entry (field: its id, entry: its fields). */
export interface RedisItem { field?: string; fieldBin?: boolean; value: string; bin?: boolean; score?: string; index: number; entry?: RedisItem[] }
export interface RedisKeyValue { key: string; bin?: boolean; type: string; ttl: number; size: number; encoding?: string; length: number; value?: string; valueBin?: boolean; cut?: boolean; items?: RedisItem[]; cursor: string }
/** bin: [command, argument] pairs given escaped — they go as their bytes. */
export interface RedisCmdReq { db: number; cmds: string[][]; bin?: [number, number][] }
export interface RedisExecRes { command: string; value?: RedisValue; error?: string; ms: number; db: number }

// ---------- Elasticsearch (a "db" connection with driver elasticsearch, over its REST API) ----------
/** One request to the cluster: path with its query ("/_cat/indices?format=json"); body: JSON text. */
export interface ESRequest { method: string; path: string; body?: string }
/** What the cluster answered (an error status is an answer too); cut: the body was longer than the limit. */
export interface ESResponse { status: number; body: string; ms: number; cut?: boolean }

// ---------- S3 (a "db" connection with driver s3) ----------
export interface S3Bucket { name: string; region?: string; created?: string }
export interface S3BucketList { buckets: S3Bucket[]; listDenied?: boolean; error?: string; /** The connection's own bucket list (its buckets param), not ListBuckets. */ fixed?: boolean }
/** One page of a bucket's listing: under prefix (the folder plus the filter, matched by S3), from token (the previous page's next). */
export interface S3ListReq { bucket: string; prefix?: string; token?: string }
/** One object of a listing; modified: RFC 3339. */
export interface S3Object { key: string; size: number; modified?: string; storageClass?: string; etag?: string }
/** One page (up to 1,000): folders (ending in "/") and objects; next: the token of the page after (none: the last). */
export interface S3ObjectList { bucket: string; prefix: string; prefixes: string[]; objects: S3Object[]; next?: string }
export interface S3Tag { key: string; value: string }
/** HeadObject's answer and the object's tags (tagsError: they couldn't be read). */
export interface S3ObjectHead { bucket: string; key: string; size: number; modified?: string; contentType?: string; etag?: string; storageClass?: string; versionId?: string; cacheControl?: string; contentEncoding?: string; metadata: Record<string, string>; tags: S3Tag[]; /** false: the service doesn't implement object tags, so they can't be edited. */ tagsSupported: boolean; tagsError?: string }
/** An object up to 1 MB shown as text, or an image (data: base64); no kind: no preview, why says why. */
export interface S3Preview { kind?: "text" | "image"; contentType?: string; text?: string; data?: string; why?: string }

/** S3: a presigned link that reads (GET) or replaces (PUT) an object for seconds (60–604800: a minute to 7 days). */
export interface S3PresignReq { id: string; bucket: string; key: string; method: "GET" | "PUT"; seconds: number }

/** S3: an object's new content type, Cache-Control (empty = none) and the whole user metadata set. */
export interface S3MetaReq { id: string; bucket: string; key: string; contentType: string; cacheControl: string; metadata: Record<string, string> }

/** S3: an object's whole tag set (at most 10); an empty one removes every tag. */
export interface S3TagsReq { id: string; bucket: string; key: string; tags: S3Tag[] }
/** A delete on connection id (US-P89.2.3): objects, and prefixes ending in / with everything under them. */
export interface S3DeleteReq { id: string; bucket: string; keys: string[] }
/** A copy on connection id (US-P89.2.3): keys, objects or prefixes, to dstBucket under dstPrefix; move: delete the sources once copied. */
export interface S3CopyReq { id: string; bucket: string; keys: string[]; dstBucket: string; dstPrefix?: string; move?: boolean }
/** Rename one object (US-P89.2.3): key → newKey, its full new key. */
export interface S3RenameReq { id: string; bucket: string; key: string; newKey: string }
/** Starts a transfer on connection id. put: uploads paths (files and folders on this Mac) into bucket under prefix, each folder's structure kept as prefixes. */
/** put: uploads paths (files and folders on this Mac) into bucket under prefix. get: downloads keys (objects, and
 *  prefixes ending in "/" with everything under them) into dir, a folder on this Mac. */
export interface S3TransferReq { id: string; kind: "put" | "get"; bucket: string; prefix?: string; paths?: string[]; keys?: string[]; dir?: string; /** put: replace objects already there (asked first); without it such an upload is refused. */ overwrite?: boolean }
/** A transfer's start, progress or end (done; error when it failed): bytes and files so far; multipart: files that went up in parts. */
/** rate: bytes a second (over the last tick while it runs, the average at the end); error "canceled": it was cancelled. */
export interface S3Event { id: string; connId: string; kind: "put" | "get"; bucket: string; prefix?: string; dir?: string; name: string; bytes: number; total: number; files: number; filesDone: number; multipart?: number; rate?: number; done?: boolean; error?: string }
/** Files and folders dragged from Finder onto a bucket view: target is that view's data-s3-drop. */
export interface S3Drop { target: string; paths: string[] }
export interface RedisInfoSection { name: string; fields: { name: string; value: string }[] }
export interface RedisInfo { sections: RedisInfoSection[]; databases: number }
export interface RedisMessage { seq: number; at: number; channel: string; pattern?: string; message: string; bin?: boolean }
export interface RedisSubState { messages: RedisMessage[]; error?: string; closed?: boolean }

// ---------- Message brokers (the Brokers tool; Vault entries of kind "broker") ----------

export type BrokerDriver = "kafka" | "nats" | "rabbitmq";
export interface BrokerNode { id: string; host: string; port: number; rack?: string; controller?: boolean }
/** jetstream: the NATS account has JetStream. management: RabbitMQ's management API (absent: it doesn't answer — managementError says why). */
export interface BrokerInfo { driver: BrokerDriver; version?: string; cluster?: string; nodes: BrokerNode[]; jetstream?: boolean; management?: string; managementError?: string; /** Kafka Test connection with services named: why the brokers didn't answer */ brokerError?: string; /** Kafka Test connection: how each service answered */ services?: BrokerServiceCheck[] }
/** How a service beside a Kafka cluster answered Test connection (US-P111.1.1). */
export interface BrokerServiceCheck { kind: string; name?: string; url: string; ok: boolean; error?: string }
/** bin: value is escaped (\xNN for bytes that aren't UTF-8). */
export interface BrokerHeader { key: string; value: string; bin?: boolean }
export interface BrokerMessage {
  seq: number; /** unix ms */ at: number; topic: string; partition: number; offset: number;
  key?: string; keyBin?: boolean; value: string; valueBin?: boolean; /** the value's bytes */ size: number; /** value is its first 256 KB */ cut?: boolean; headers?: BrokerHeader[];
  /** NATS: the subject it asks to be answered on */ reply?: string;
  /** NATS JetStream: the stream it's stored in (offset: its sequence) */ stream?: string;
  /** RabbitMQ: the exchange it went to (topic: its routing key), delivered before, its AMQP properties */ exchange?: string; redelivered?: boolean; props?: Record<string, string>;
  /** Kafka (US-P111.2.2): what key and value were read as, their registry schema, why one couldn't be read as asked (it's then in hex), and whether a masking rule hid part of them */
  keyFormat?: string; keySchema?: KafkaSchemaUse; keyError?: string; valueFormat?: string; valueSchema?: KafkaSchemaUse; valueError?: string; masked?: boolean;
}
/** A live tail: what arrives on topics from now on (partition ≥ 0: that partition of the one topic). */
export interface BrokerTailReq { topics: string[]; partition: number; serde?: KafkaSerde }
/** US-P111.2.2 — how keys and values are read (unset: auto); keyType/valueType: the message of Protobuf (file .proto). */
export interface KafkaSerde { key?: string; value?: string; keyType?: string; valueType?: string }
export interface KafkaSchemaUse { id: number; subject?: string; version?: number }
/** The registry schema Publish sends with (version unset: the latest; message: Protobuf's, unset the first). */
export interface KafkaSchemaPick { subject: string; version?: number; message?: string }
/** A masking rule: topic regex ("": every topic), field path ("": the whole key or value), how (stars | remove | ends), on (value | key). */
export interface KafkaMaskRule { topic: string; path: string; how: string; on: string }
export interface KafkaProtoFile { name: string; text: string }
/** A connection's masking rules and .proto files; types: the messages the files define. */
export interface KafkaSerdeConfig { masks: KafkaMaskRule[]; protos: KafkaProtoFile[]; types: string[]; typesError?: string }
export interface BrokerTailState { messages: BrokerMessage[]; error?: string; closed?: boolean; /** a filtered scan's counts (US-P111.3.1) */ scan?: KafkaScanStats }
/** US-P111.3.1: a filtered scan — where it starts (as Read), at most limit matches, the JavaScript filter. */
export interface KafkaScanReq extends KafkaReadReq { filter?: string }
/** stop: why it stopped (absent while it scans); error: the first message the filter failed on. */
export interface KafkaScanStats { scanned: number; matched: number; errors: number; error?: string; ms: number; stop?: "limit" | "end" | "max" | "time" | "stopped" | "error" }
/** The messages shown, or every match of scan. */
export interface KafkaExportReq { format: "json" | "csv"; messages?: BrokerMessage[]; scan?: KafkaScanReq }
/** path "": the user cancelled Melaio One's save dialog. */
export interface KafkaExportRes { messages: number; scan?: KafkaScanStats; path?: string }
export interface KafkaDeleteRecordsReq { topic: string; partition: number; to: "offset" | "time"; offset?: number; time?: number }
export interface KafkaTopic { name: string; partitions: number; replicas: number; internal?: boolean; /** about how many it holds (end − start) */ messages: number; error?: string; /** bytes on the brokers' disks, replicas included (-1: unknown) */ size?: number; /** partitions with fewer in-sync replicas than replicas */ underReplicated?: number }
/** Offsets -1: unknown. */
export interface KafkaPartition { id: number; leader: number; replicas: number[]; isr: number[]; offline?: number[]; start: number; end: number; error?: string }
/** set: set on the topic (not the broker's default). */
export interface KafkaTopicConfig { name: string; value: string; set?: boolean; sensitive?: boolean; /** where the value comes from: topic, static, default… */ source?: string; /** what it takes when not set on the topic */ default?: string }
export interface KafkaTopicInfo { topic: KafkaTopic; partitions: KafkaPartition[]; configs: KafkaTopicConfig[]; /** bytes by broker ID */ sizeByBroker?: Record<string, number> }
/** partitions, replicas 0: the cluster's defaults. */
export interface KafkaCreateTopicReq { name: string; partitions: number; replicas: number; configs?: Record<string, string> }
export interface KafkaGroup { name: string; state: string; type?: string; protocol?: string; members: number; lag: number; topics: string[]; error?: string }
/** lag: what it's behind on the partitions it was given. */
export interface KafkaMember { id: string; instance?: string; client: string; host: string; assigned: { topic: string; partitions: number[] }[]; lag: number }
/** committed -1: nothing yet; lag -1: unknown. */
export interface KafkaGroupOffset { topic: string; partition: number; committed: number; end: number; lag: number; member?: string; error?: string }
export interface KafkaGroupInfo { group: KafkaGroup; coordinator?: string; members: KafkaMember[]; offsets: KafkaGroupOffset[] }
/** US-P111.4.1: one partition's move — to the start, the end, a time (unix ms) or an offset. */
export interface KafkaOffsetEdit { topic: string; partition: number; to: "start" | "end" | "time" | "offset"; time?: number; offset?: number }
/** preview: only work out where the offsets go, commit nothing. */
export interface KafkaEditOffsetsReq { group: string; edits: KafkaOffsetEdit[]; preview?: boolean }
/** old -1: nothing committed; lag: what the group is behind after the move. */
export interface KafkaOffsetPlan { topic: string; partition: number; old: number; new: number; end: number; lag: number }
/** partition -1: every partition of the topic. */
export interface KafkaDeleteOffsetsReq { group: string; topic: string; partition: number }
/** A group with offsets on a topic; lag: on that topic, summed. */
export interface KafkaTopicGroup { name: string; state: string; members: number; lag: number; offsets: KafkaGroupOffset[]; error?: string }
/** US-P111.5.1 — a partition that isn't healthy; kinds: no-leader, offline, under-replicated. */
export interface KafkaPartitionProblem { topic: string; partition: number; leader: number; replicas: number[]; isr: number[]; offline?: number[]; kinds: string[] }
/** replicas, leaders: the partitions it holds and leads. */
export interface KafkaClusterBroker { id: number; host: string; port: number; rack?: string; controller?: boolean; version?: string; replicas: number; leaders: number }
/** controller -1: unknown. */
export interface KafkaClusterInfo { version?: string; cluster?: string; controller: number; brokers: KafkaClusterBroker[]; topics: number; partitions: number; underReplicated: number; offline: number; noLeader: number; problems: KafkaPartitionProblem[] }
/** source: dynamic, dynamic-default, static, default…; default: what it goes back to when the dynamic value is deleted. */
export interface KafkaBrokerConfig { name: string; value: string; source: string; default?: string; sensitive?: boolean }
export interface KafkaLogDir { dir: string; size: number; total: number; usable: number; error?: string }
export interface KafkaTopicSize { topic: string; size: number; partitions: number }
export interface KafkaBrokerDetail { id: number; configs: KafkaBrokerConfig[]; dirs: KafkaLogDir[]; dirsError?: string; topics: KafkaTopicSize[] }
/** replicas 0: as it is; brokers []: any; assign: partitions placed by hand; preview: only work out the moves. */
export interface KafkaReassignReq { topic: string; replicas?: number; brokers?: number[]; assign?: Record<number, number[]>; preview?: boolean }
export interface KafkaPartitionMove { partition: number; from: number[]; to: number[] }
/** synced: the replicas being added that are in sync already. */
export interface KafkaReassignment { partition: number; replicas: number[]; adding: number[]; removing: number[]; synced: number[] }
export interface KafkaElection { partition: number; result: "elected" | "not-needed" | "failed"; error?: string }
export interface KafkaMetricsReq { range: "1h" | "24h"; topic?: string }
/** points: [unix seconds, per second]. */
export interface KafkaMetricSeries { name: string; points: [number, number][] }
export interface KafkaMetric { key: "bytesIn" | "bytesOut" | "messagesIn"; by: "broker" | "topic"; series: KafkaMetricSeries[] }
/** enabled false: the connection names no Prometheus (the charts are hidden). */
export interface KafkaMetricsRes { enabled: boolean; source?: "jmx" | "redpanda"; range?: string; step?: number; metrics: KafkaMetric[]; note?: string }
/** US-P111.6.1: an ACL in Kafka's words (TOPIC, LITERAL, READ, ALLOW…). */
export interface KafkaACL { resourceType: string; resourceName: string; pattern: string; principal: string; host: string; operation: string; permission: string }
/** principal and resource: a part of it, any case; resourceType and operation: exactly. */
export interface KafkaACLFilter { principal?: string; resourceType?: string; resource?: string; operation?: string }
/** enabled false: the cluster has no authorizer. */
export interface KafkaACLList { enabled: boolean; acls: KafkaACL[] }
export interface KafkaScramUser { user: string; mechanisms: { mechanism: string; iterations: number }[] }
/** create: refused when the user already has a password for that mechanism. */
export interface KafkaScramReq { user: string; mechanism: string; password: string; iterations?: number; create?: boolean }
/** type user, client-id or ip; no name: that type's default. */
export interface KafkaQuotaEntity { type: string; name?: string | null }
export interface KafkaQuota { entity: KafkaQuotaEntity[]; values: Record<string, number> }
/** null removes that quota. */
export interface KafkaQuotaReq { entity: KafkaQuotaEntity[]; set: Record<string, number | null> }
/** US-P111.7.1: a Connect cluster's connectors; error: that cluster didn't answer (the others still show). */
export interface KafkaConnectTask { id: number; state: string; worker?: string; trace?: string }
export interface KafkaConnector { name: string; type: string; plugin: string; state: string; worker?: string; trace?: string; tasks: KafkaConnectTask[] }
export interface KafkaConnectCluster { name: string; url: string; error?: string; connectors: KafkaConnector[] }
/** config: a sensitive value shows as "******"; sent back as is, the saved one is kept. */
export interface KafkaConnectorInfo extends KafkaConnector { cluster: string; config: Record<string, string> }
export interface KafkaConnectPlugin { class: string; type: string; version?: string }
export interface KafkaConnectorSaveReq { cluster: string; name: string; create?: boolean; config: Record<string, string> }
/** errors by config field; saved: there was none, and it was saved. */
export interface KafkaConnectValidation { errorCount: number; errors: Record<string, string[]>; saved?: boolean }
export interface KafkaConnectActionReq { cluster: string; name: string; action: "pause" | "resume" | "restart" | "restart-task" | "delete"; task?: number }
export interface KafkaKsqlReq { sql: string; properties?: Record<string, string> }
/** One statement's answer: a table (columns, rows) or a message; json, the answer as ksqlDB gave it. */
export interface KafkaKsqlResult { type: string; statement?: string; message?: string; list?: string; columns?: string[]; rows?: unknown[][]; warnings?: string[]; json: string }
export interface KafkaKsqlSource { name: string; topic: string; keyFormat?: string; valueFormat?: string; isWindowed?: boolean }
export interface KafkaKsqlQuery { id: string; queryType?: string; state?: string; queryString: string; sinks?: string[] }
export interface KafkaKsqlLists { configured: boolean; url?: string; streams: KafkaKsqlSource[]; tables: KafkaKsqlSource[]; queries: KafkaKsqlQuery[] }
/** tail: poll its rows with brokerTailMessages, stop it with brokerUntail; print: a PRINT, its lines as they come. */
export interface KafkaKsqlStarted { tail: string; queryId?: string; columns?: string[]; types?: string[]; print?: boolean }
export interface KafkaTransformPartition { node: number; partition: number; status: string; lag: number }
/** env: the variables' names only. */
export interface KafkaRedpandaTransform { name: string; input: string; outputs: string[]; env?: string[]; partitions: KafkaTransformPartition[] }
export interface KafkaPartitionBalancer { status: string; secondsSinceLastTick: number; reassignments: number; unavailableNodes: number[]; overDiskLimitNodes: number[] }
export interface KafkaDebugBundle { jobId: string; status: string; filename?: string; size?: number }
/** configured: the connection names a Redpanda Admin API; each part has its own error. */
export interface KafkaRedpandaState { configured: boolean; url?: string; transforms: KafkaRedpandaTransform[]; transformsError?: string; balancer?: KafkaPartitionBalancer; balancerError?: string; bundle?: KafkaDebugBundle; bundleError?: string }
/** topic "": every topic the group has offsets on. */
export interface KafkaResetReq { group: string; topic?: string; to: "start" | "end" | "time" | "offset"; time?: number; offset?: number }
/** partition -1: by key; key "": none. */
export interface KafkaPublishReq { topic: string; partition: number; key?: string; keyBin?: boolean; value: string; valueBin?: boolean; headers?: BrokerHeader[]; /** string (unset), json, avro, protobuf, json-schema */ keyFormat?: string; keySchema?: KafkaSchemaPick; valueFormat?: string; valueSchema?: KafkaSchemaPick }
export interface KafkaReadReq { topic: string; partition: number; from: "newest" | "start" | "offset" | "time"; offset?: number; time?: number; limit?: number; serde?: KafkaSerde }
/** partial: it stopped waiting before every partition gave all it asked for. */
export interface KafkaReadRes { messages: BrokerMessage[]; partial?: boolean }
export type BrokerReadRes = KafkaReadRes;
/** US-P111.2.1 — the Schema Registry page. configured false: the connection names no registry. */
export interface KafkaSchemaList { configured: boolean; url?: string; compatibility?: string; subjects: KafkaSchemaSubject[] }
/** compatibility "": the global level applies; deleted: soft deleted (a hard delete is open). */
export interface KafkaSchemaSubject { subject: string; version: number; id: number; type: string; compatibility?: string; deleted?: boolean }
export interface KafkaSchemaRef { name: string; subject: string; version: number }
export interface KafkaSchemaVersion { version: number; id: number; type: string; schema: string; references: KafkaSchemaRef[]; deleted?: boolean }
export interface KafkaSchemaSubjectInfo { subject: string; compatibility?: string; global: string; deleted?: boolean; versions: KafkaSchemaVersion[] }
export interface KafkaSchemaCreateReq { subject: string; type?: string; schema: string; references?: KafkaSchemaRef[] }
/** version unset: the whole subject; permanent needs confirm = the subject's name. */
export interface KafkaSchemaDeleteReq { subject: string; version?: number; permanent?: boolean; confirm?: string }

// ---------- NATS (a "broker" entry with driver nats) ----------
/** The account's JetStream use and limits (-1: none); enabled false: no JetStream. */
export interface NATSAccount { enabled: boolean; domain?: string; memory: number; store: number; streams: number; consumers: number; maxMemory: number; maxStore: number; maxStreams: number; maxConsumers: number }
export type NATSRetention = "limits" | "interest" | "workqueue";
export type NATSStorage = "file" | "memory";
/** A stream's config and state. maxAge: ms (0: forever); max* -1: no limit; times unix ms. */
export interface NATSStream {
  name: string; description?: string; subjects: string[]; retention: NATSRetention; storage: NATSStorage; discard: "old" | "new"; replicas: number;
  maxAge: number; maxMsgs: number; maxBytes: number; maxMsgsPerSubject: number;
  messages: number; bytes: number; firstSeq: number; lastSeq: number; firstTime?: number; lastTime?: number; consumers: number; created?: number; mirror?: string; sources?: string[];
}
export interface NATSReadReq { stream: string; subject?: string; from: "newest" | "start" | "seq" | "time"; seq?: number; time?: number; limit?: number }
export type NATSDeliver = "all" | "last" | "new" | "seq" | "time" | "last_per_subject";
export type NATSAck = "explicit" | "all" | "none";
/** filter: subjects joined by commas; ackWait ms; delivered / ackFloor: stream sequences. */
export interface NATSConsumer {
  name: string; description?: string; durable?: boolean; push?: boolean; filter?: string; deliver: NATSDeliver; startSeq?: number; startTime?: number; ack: NATSAck; ackWait?: number; maxDeliver?: number;
  pending: number; ackPending: number; redelivered: number; waiting: number; delivered: number; ackFloor: number; lastActive?: number; created?: number; paused?: boolean;
}
/** ttl: ms (0: values never expire). */
export interface NATSBucket { name: string; description?: string; values: number; bytes: number; history: number; ttl: number; storage: string; maxBytes?: number; compressed?: boolean }
export interface NATSKeys { keys: string[]; cut?: boolean }
export interface NATSEntry { key: string; value: string; valueBin?: boolean; cut?: boolean; size: number; revision: number; created: number; op: "put" | "delete" | "purge" }
/** entry: absent when the key is deleted; history: newest first. */
export interface NATSEntryRes { entry?: NATSEntry; history: NATSEntry[] }
/** jetstream: wait for the stream to store it; timeout: a request's, ms. */
export interface NATSPublishReq { subject: string; reply?: string; value: string; valueBin?: boolean; headers?: BrokerHeader[]; jetstream?: boolean; timeout?: number }
export interface NATSReply { message: BrokerMessage; ms: number }

// ---------- RabbitMQ (a "broker" entry with driver rabbitmq; database: the vhost) ----------
/** uptime: ms; sizes: bytes. */
export interface RabbitNode { name: string; running: boolean; type?: string; memUsed: number; memLimit: number; memAlarm?: boolean; diskFree: number; diskFreeLimit: number; diskAlarm?: boolean; fdUsed: number; fdTotal: number; uptime: number }
/** rates: messages a second. */
export interface RabbitOverview {
  version: string; erlang: string; cluster: string; node: string; messages: number; ready: number; unacked: number;
  connections: number; channels: number; exchanges: number; queues: number; consumers: number; publishRate: number; deliverRate: number; vhosts: string[]; nodes: RabbitNode[];
}
export type RabbitQueueType = "classic" | "quorum" | "stream";
export interface RabbitQueue {
  name: string; type: RabbitQueueType; state?: string; node?: string; durable: boolean; autoDelete?: boolean; exclusive?: boolean;
  messages: number; ready: number; unacked: number; consumers: number; memory: number; publishRate: number; deliverRate: number; args?: Record<string, unknown>; idleSince?: string;
}
export interface RabbitBinding { source: string; destination: string; destinationType: "queue" | "exchange"; routingKey: string; propertiesKey: string; args?: Record<string, unknown> }
export interface RabbitConsumer { tag: string; channel: string; connection: string; peer: string; ackRequired: boolean; prefetch: number }
export interface RabbitQueueInfo { queue: RabbitQueue; bindings: RabbitBinding[]; consumers: RabbitConsumer[] }
/** messageTtl: ms; maxLength: messages (0 / absent: none). */
export interface RabbitQueueReq { name: string; type: RabbitQueueType; durable: boolean; autoDelete?: boolean; messageTtl?: number; maxLength?: number; deadLetterExchange?: string; deadLetterKey?: string }
/** remove false: the messages go back (redelivered); true: they're acknowledged — gone. */
export interface RabbitGetReq { queue: string; count: number; remove?: boolean }
export type RabbitExchangeType = "direct" | "fanout" | "topic" | "headers";
/** name "": the default exchange. */
export interface RabbitExchange { name: string; type: string; durable: boolean; autoDelete?: boolean; internal?: boolean; args?: Record<string, unknown>; publishInRate: number; publishOutRate: number }
/** bindings: where it routes to; incoming: the exchanges that route to it. */
export interface RabbitExchangeInfo { exchange: RabbitExchange; bindings: RabbitBinding[]; incoming: RabbitBinding[] }
export interface RabbitExchangeReq { name: string; type: RabbitExchangeType; durable: boolean; autoDelete?: boolean; internal?: boolean }
/** rates: bytes a second; connectedAt: unix ms. */
export interface RabbitConnection { name: string; user: string; vhost: string; peer: string; client?: string; state?: string; channels: number; tls?: boolean; recvRate: number; sendRate: number; connectedAt?: number }
/** exchange "": the default one (the routing key is a queue's name); expiration: ms, as text. */
export interface RabbitPublishReq {
  exchange: string; routingKey: string; value: string; valueBin?: boolean; headers?: BrokerHeader[];
  contentType?: string; persistent?: boolean; messageId?: string; correlationId?: string; replyTo?: string; expiration?: string; type?: string; priority?: number;
}

/** Preview lines for reference lists (1-based line → text). Paths are project-relative or absolute. */
export interface LineReq { path: string; lines: number[] }
export interface FileLines { path: string; lines: Record<number, string> }

/** Processes tool (witr-style: what runs, what listens, and why). */
export interface Proc { pid: number; ppid: number; uid: number; user: string; cpu: number; rss: number; elapsed: number; state: string; name: string; command: string }
export interface ProcSystem { cores: number; memTotal: number; memUsed: number }
export interface ProcList { procs: Proc[]; uid: number; self: number; system?: ProcSystem }
export interface ProcPort { pid: number; name: string; proto: string; addr: string; port: number }
export interface ProcSource { kind: string; name: string; detail?: string }
export interface ProcWhy { proc: Proc; chain: Proc[]; children: Proc[]; source: ProcSource; cwd?: string; git?: { root: string; name: string; branch?: string }; ports: ProcPort[]; warnings: string[]; nice?: number }
export interface Container { id: string; name: string; image: string; state: string; status: string; ports: string; engine: string; created: string }
/** The Docker tool: an environment's engine ("local", "ssh:<vault id>", "ssh:cfg:<alias>"). */
export interface DockerPort { ip: string; private: number; public: number; proto: string }
export interface DockerContainer { id: string; name: string; image: string; imageId: string; command: string; /** Unix seconds */ created: number; state: string; status: string; ports: DockerPort[]; labels: Record<string, string> | null; /** its Compose project, if any */ project: string }
export interface DockerVersion { version: string; apiVersion: string; minApiVersion: string; os: string; arch: string; kernel: string; platform: string; engine: "docker" | "podman" }
export interface DockerInfo { name: string; server: string; os: string; arch: string; cpus: number; memory: number; driver: string; rootDir: string; containers: number; running: number; paused: number; stopped: number; images: number; swarm: string }
/** where: how the engine is reached (unix:///var/run/docker.sock, SSH → /var/run/docker.sock). */
export interface DockerHost { env: string; where: string; /** the engine answering: BeeRuntime, Docker Desktop, OrbStack… (unset for an SSH host) */ app?: string; version: DockerVersion; info: DockerInfo }
/** The BeeRuntime VM: its state, the CPUs and memory the next boot reads, and the socket the engine answers on. */
export interface BeeRuntimeVM { state: "stopped" | "starting" | "running" | "sleeping"; cpus: number; memoryMiB: number; socket: string }
export interface DockerDetail { id: string; name: string; image: string; created: string; state: string; running: boolean; exitCode: number; startedAt: string; finishedAt: string; health: string; tty: boolean; /** the whole inspect document */ raw: unknown }
/** containers: -1 when the engine didn't count them. */
export interface DockerImage { id: string; tags: string[]; digests: string[]; created: number; size: number; containers: number }
/** containers: the ones attached to it. */
export interface DockerNetwork { id: string; name: string; driver: string; scope: string; internal: boolean; subnets: string[]; containers: number; created: string }
/** containers: the ones mounting it. */
export interface DockerVolume { name: string; driver: string; mountpoint: string; created: string; labels: Record<string, string> | null; project: string; containers: number }
/** reclaimed: bytes. */
export interface DockerPruned { deleted: number; reclaimed: number }
/** One reading of a container's use. cpu: percent (200 = two CPUs busy); mem without the page cache; memLimit 0: none read.
 *  The network and block counters are totals since it started. */
export interface DockerUsage { cpu: number; mem: number; memLimit: number; netRx: number; netTx: number; blockRead: number; blockWrite: number; pids: number }
export interface ProcDetails { started: number; exe?: string; files: { fd: string; type: string; name: string }[]; fileMore?: number; libs: number; sockets: { proto: string; local: string; remote?: string; state?: string }[]; env?: string[]; envNote?: string; launchd?: { label: string; domain: string; plist?: string; state?: string; runs?: number; lastExit?: string; program?: string; props?: Record<string, string> }; warnings: string[] }
export interface ProcHit { pid: number; reason: string }

// ---------- Beework: one change across several repositories ----------
export interface TaskRepo { repoId: string; base?: string }
export interface TaskEvent { at: string; text: string; repoId?: string; kind?: "branch" | "commit" | "push" | "mr" | "ai" | "sync" | "note" }
export type TaskStatus = "backlog" | "todo" | "doing" | "review" | "done";
export type TaskPriority = "low" | "medium" | "high" | "urgent";
/** A spec (and some of its stories) a task works on, by id: archiving or renaming the folder doesn't break it (US-P22.5.1). */
export interface SpecRef { repoId: string; specId: string; stories?: string[] }
/** A ref with the index's progress now — computed, never stored (US-P22.5.1 AC3). */
export interface SpecRefView extends SpecRef {
  found: boolean; title?: string; path?: string; archived?: boolean;
  storiesDone: number; storiesAll: number; acDone: number; acAll: number;
  review?: number; blocked?: number; missing?: string[];
}
/** A task that references a spec, listed on the spec's screen (US-P22.5.1 AC4). */
export interface SpecTask { id: string; name: string; ticket?: string; status: TaskStatus; priority?: TaskPriority; stories?: string[] }
export interface Task { id: string; name: string; ticket?: string; ticketUrl?: string; description?: string; branch: string; repos: TaskRepo[]; log?: TaskEvent[]; createdAt: string; updatedAt: string; status?: TaskStatus; rank?: number; priority?: TaskPriority; doneRequest?: DoneRequest; teamId?: string; /** The workflow file the task follows and its stage (US-P61.2.1); set with setTaskWorkflow. */ follows?: { id: string; stage: string }; specs?: SpecRef[]; specViews?: SpecRefView[] }
/** An AI says the task is done; only the user moves it to Done. */
export interface DoneRequest { by: string; note?: string; at: string }
/** How other tools reach Melaio's MCP server (the task board). */
export interface MCPInfo { enabled: boolean; running: boolean; url?: string; token?: string; error?: string }
export interface TaskRepoStatus {
  repoId: string; name: string; path: string; missing?: boolean; git: boolean; branch: string; onTask: boolean; hasBranch: boolean; base: string;
  upstream?: string; ahead: number; behind: number; dirty: number; commits: number; files: number; additions: number; deletions: number; error?: string;
}
export interface TaskResult { repoId: string; ok: boolean; skip?: boolean; detail?: string; error?: string }
export interface TaskCommit { repoId: string; message: string }

// ---------- run configurations ----------
export type RunKind = "start" | "test" | "build" | "other";
export interface RunConfig { id: string; name: string; kind: RunKind; command: string; cwd?: string; env?: string[]; source: string; tool: string; custom?: boolean; watch?: WatchCfg }
/** Watch: rebuild and restart ▶ Run on file changes. Globs are relative to the configuration's folder. */
/** whilePaused: a change saved while the debugger has the program paused — ask ("Reload now", default) | reload | wait (until it continues). */
export interface WatchCfg { enabled: boolean; include?: string[]; exclude?: string[]; debounceMs?: number; build?: string; whilePaused?: "" | "ask" | "reload" | "wait" }
/** What turning watch on starts from: defaults or the project's .air.toml / nodemon settings, and whether the command already watches. */
export interface WatchSuggestion { watch: WatchCfg; from?: string; selfWatch?: string; plan?: string }
/** State of a watched run (id = its terminal session). */
export interface RunWatchEvent {
  id: string; repoId: string; configId: string;
  state: "building" | "running" | "failed" | "exited" | "stopped";
  running?: boolean; files?: string[]; more?: number; tookMs?: number; reload?: boolean; code?: number; warn?: string; at: number;
  /** Changes saved but waiting: the program is paused in the debugger. */
  held?: boolean;
  /** The session runs the program under the debugger. */
  debug?: boolean;
}
export interface RunConfigList { configs: RunConfig[]; start?: string; test?: string }

// ---------- Debugger (Go, Delve) ----------
/** A line breakpoint as set (personal: Melaio's data folder, not the project). logMessage makes it a logpoint. */
export interface Breakpoint { line: number; condition?: string; hitCondition?: string; logMessage?: string; enabled: boolean }
/** What the debugger made of an enabled breakpoint; actualLine when it moved it. */
export interface BreakpointState { line: number; verified: boolean; message?: string; actualLine?: number }
export type DebugState = "starting" | "running" | "paused" | "exited";
/** The debugger's side of a debug session (id = its terminal session). */
export interface DebugEvent {
  id: string; repoId: string; configId: string;
  kind: "state" | "stopped" | "output" | "breakpoints";
  state?: DebugState; reason?: string; description?: string; text?: string; category?: string;
  threadId?: number; file?: string; path?: string; line?: number; frame?: string;
  bpFile?: string; bps?: BreakpointState[];
  gen: number; ended?: boolean; note?: string; at: number;
}
export interface DebugSession { id: string; repoId: string; configId: string; whilePaused: "ask" | "reload" | "wait"; state: DebugEvent; bps: Record<string, BreakpointState[]> }
export interface DebugThread { id: number; name: string }
export interface DebugFrame { id: number; name: string; file?: string; path?: string; line: number; column?: number; runtime?: boolean }
export interface DebugStack { frames: DebugFrame[]; total: number }
export interface DebugScope { name: string; ref: number; expensive?: boolean }
export interface DebugVar { name: string; value: string; type?: string; ref?: number; children?: number; expr?: string }
/** One test to debug: Go (dir + -test.run pattern) or Node (runner vitest | jest, the file, a -t pattern). */
export interface DebugTestReq { dir: string; run: string; name: string; runner?: "vitest" | "jest"; file?: string }
export interface DlvInfo { path?: string; version?: string; install: string; error?: string }
/** js-debug (the Node debugger): pinned version, cached copy (path when installed), where it comes from, the node it runs with. */
export interface JSDebugInfo { version: string; path?: string; url: string; dir: string; size: string; node?: string; error?: string }
export type DebugAction = "continue" | "pause" | "next" | "stepIn" | "stepOut" | "restart" | "stop";

// ---------- Browser pane (P33) ----------
/** A project's browser: the Chromium-family browser Melaio runs for it, its DevTools port and the profile of its own (US-P33.1.1). */
/** A browser tool level (US-P38.1.2): Basic, Debug (inspect, network detail…), Deep (eval, breakpoints, trace). */
export type BrowserLevel = "basic" | "debug" | "deep";
/** What a level costs per turn, as the core's toolsOffer counts it. */
export interface BrowserLevelInfo { level: BrowserLevel; tools: number; tokens: number }
/** A project's browser-tool setting (.melaio/project.json) and, asked with a conversation, its own level ("" = the project's). */
export interface BrowserTools { level: BrowserLevel; autoRaise: boolean; convLevel?: BrowserLevel; levels: BrowserLevelInfo[] }
export interface BrowserInfo { repoId: string; running: boolean; name?: string; path?: string; port?: number; profileDir?: string; pid?: number; /** Launched with another proxy than Settings now asks for: reopen it to apply (US-P44.3.2/AC4). */ proxyStale?: boolean; /** Every path looked at, when no browser was found (US-P33.1.1/AC3). */ tried: string[] }
/** A project's browser that went away on its own: its last window was closed, or it crashed (US-P33.1.1/AC5). */
export interface BrowserEvent { repoId: string; kind: "exited" | "proxy-stale" | "proxy-ok" | "scene-manual" | "scene-manual-done"; code?: number; error?: string; /** scene-manual / scene-manual-done: the scene instance waiting and the tab to finish the step in (US-P75.2.1/AC5). */ instance?: string; tab?: string }
/** Who a scene instance's browser context is (US-P75.2.1): the saved state itself never leaves the core. */
export interface SceneActor { instance: string; actor?: string; guest?: boolean; reused?: boolean; became?: boolean; context: string; tab: string; url: string; millis: number }
/** A Beepost collection file derived from the traffic of a scene's last manual step: proposed only, never saved (US-P75.2.1/AC6, AC8). */
export interface SceneDerived { path: string; text: string; requests: string[]; vars?: string[] }
/** The pane's WebSocket for a project's browser: ws://127.0.0.1:<port>/p/<token>, one token per project (US-P33.1.2, NFR-P33.2). */
export interface BrowserMirror { url: string }
/** One line of the page's console in the pane's DevTools (US-P33.2.1/AC1). */
export interface PaneConsoleLine { level: "log" | "info" | "warn" | "error"; text: string; /** The URL Chrome names, or the source for a browser log entry. */ source?: string; /** 1-based; 0 when Chrome does not know. */ line?: number; at?: number }
/** The pane's console: a line, or the separator a navigation leaves with Preserve log on (US-P33.2.1/AC3). */
export type PaneLogItem = ({ kind: "console" } & PaneConsoleLine) | { kind: "nav"; url: string; at?: number };
/** One request in the pane's network list (US-P33.2.1/AC2). type is the resource type: document, fetch, xhr. */
export interface PaneNetEntry { id: string; method: string; url: string; status?: number; type?: string; millis?: number; bytes?: number; failed?: string; pending?: boolean; /** When it turned failed, in this window's clock: the pane's strip puts it on the step it followed (US-P43.1.2/AC3). */ errAt?: number }
/** A request the pane selected: its headers and its body, cut at 1 MB (US-P33.2.1/AC2, NFR-P33.4). */
export interface PaneNetDetail { id: string; loading?: boolean; status?: number; requestHeaders?: Record<string, string>; responseHeaders?: Record<string, string>; body?: string; base64?: boolean; cut?: boolean; error?: string }
/** One node of the page's DOM in the pane's Elements panel (US-P33.2.2/AC1). */
export interface PaneDomNode { nodeId: number; parentId?: number; nodeType: number; tag: string; id?: string; class?: string; text?: string; childCount: number }
/** One computed style property of the selected node (US-P33.2.2/AC1). */
export interface PaneDomStyle { name: string; value: string }
/** The selected node's box model, as Chrome gives its four quads (US-P33.2.2/AC1). */
export interface PaneDomBox { content: number[]; padding?: number[]; border?: number[]; margin?: number[]; width: number; height: number }
/** An element picked with Design Mode, on its way to the AI chat (US-P33.3.1/AC2, AC4). image is the PNG's base64. */
export interface PaneDesign { name: string; url?: string; title?: string; text: string; image?: string; width?: number; height?: number; clipped?: boolean }

// ---------- Agent Builder (a Beework task's team of agents) ----------
export type CrewRoleKind = "lead" | "impl" | "backend" | "frontend" | "fullstack" | "mobile" | "test" | "devops" | "security" | "dba" | "data"
  | "architect" | "ba" | "designer" | "review" | "docs" | "explore" | "migrate" | "custom" | "orchestrator";
export type CrewEngine = "claude" | "codex" | "grok" | "cursor" | "agy" | "opencode";
export type CrewProvider = "anthropic" | "openai" | "ollama" | "lmstudio";
export interface CrewLesson {
  rule: string; why?: string; at: string;
  /** Repo ids the lesson applies to (an expert's lessons); empty/absent = everywhere. */
  scope?: string[];
  /** Repo-relative files of the turn the lesson came from. */
  files?: string[];
  /** "" / absent = accepted (in the prompt); "candidate" waits for the user; "superseded" was merged into another and is kept. */
  state?: "" | "candidate" | "superseded";
  /** Where it came from: "" = a Lead's review. */
  source?: "" | "report" | "correction" | "sleep" | "chat";
  /** Times the work was redone with the same rule while it was in the prompt; >= 2 = ineffective. */
  misses?: number;
  /** Sleep candidates only: what the proposal does. */
  action?: "merge" | "write" | "remove";
  /** merge/remove: the rule texts it merges or removes. */
  targets?: string[];
}
/** A reusable specialist in the library: teams bring it in by expertId (P52.2.1). */
export interface CrewExpert {
  id: string; name: string; avatar?: string; kind: CrewRoleKind; role: string; instructions: string; skills: string[];
  tools: "read" | "ask" | "auto" | "yolo"; minEffort?: "" | "low" | "medium" | "high" | "xhigh" | "max";
  lessons: CrewLesson[]; updatedAt?: string;
  /** What the bot's own chat runs on (US-P90.4.1): its account and model; unset = Settings' Claude sign-in, the CLI's default. */
  providerId?: string; model?: string;
}
/** One message of a bot's own chat (US-P90.4.1). */
export interface BotMsg { id: string; role: "user" | "bot" | "system"; text: string; at: string; model?: string; costUsd?: number; error?: boolean }
/** A bot's own chat (US-P90.4.1): one thread per expert, kept across restarts; busy/step/asks are its running turn's. */
/** A bot's status for the Hive (US-P90.4.2): its chat's running turn and asks, when it last wrote there (lastAt, the unread dot),
 *  its seats in the live team runs, and its track record from the work log: jobs and the % approved at their first review. */
export interface BotStatus { expertId: string; busy?: boolean; asks?: number; lastAt?: string; seats?: BotSeat[]; jobs: number; firstPass: number }
/** A bot in a team run that hasn't finished (an agent of the run's team linked to it): the run's task, its agent's state there, its asks, off there. */
export interface BotSeat { task: string; state?: string; asks?: number; off?: boolean }
export interface BotChat { expertId: string; messages: BotMsg[]; session?: string; sessionOn?: string; createdAt: string; updatedAt: string; busy?: boolean; step?: string; asks?: AssistAsk[] }
/** One line of an expert's work log, written by the core at a Lead's verdict (US-P64.1.1). */
export interface CrewDossierEntry {
  id: string; task: string; repoId: string; files: string[];
  verdict: "approve" | "redo" | "takeover"; round: number; note?: string; at: string;
}
/** An expert's track record in one area (a file's first two folders) of one repo, derived from its work log (US-P64.2.1). */
export interface CrewArea { repoId: string; area: string; jobs: number; firstPass: number; last: string }
export interface CrewAgent {
  id: string; name: string; role: string; kind: CrewRoleKind; engine: CrewEngine; provider: CrewProvider; model: string;
  /** A data:image/ URL shown as the agent's face (cards, faces, chat); unset = its role's icon. */
  avatar?: string;
  /** Hide the model name where the chat and the cards name the agent (it shows its name alone). */
  hideModel?: boolean;
  /** The AI provider account it runs on (Settings › AI providers); unset = the builtin for its engine. */
  providerId?: string;
  effort: "low" | "medium" | "high"; instructions: string; skills: string[]; repos: string[]; owns: string[];
  tools: "read" | "ask" | "auto" | "yolo"; budgetUsd: number; maxTurns: number; delegation?: "auto" | "solo" | "always"; rounds?: number;
  lessons: CrewLesson[]; approval: number[];
  /** The library expert this agent takes kind, role, skills, tools and lessons from. */
  expertId?: string;
  /** Economy: "" follows Settings (on for workers, off for the Lead) · on · off. */
  economy?: "" | "on" | "off";
  /** Output diet: "" follows Settings · on · off (P17). */
  outDiet?: "" | "on" | "off";
}
/** A team of agents in the Team space. Tasks work with the default team unless they pick another (Task.teamId). */
export interface CrewTeam { id: string; name: string; description?: string; /** a data:image/ URL, shown on its conversation tabs */ logo?: string; default?: boolean; agents: CrewAgent[]; /** the model that decides in your place in its conversations; a conversation can pick another */ human?: CrewHuman; /** lead: the Lead coordinates and reviews every diff · peer: workers ask a reviewer teammate before reporting (read as lead when unset) */ collab?: CrewCollab; updatedAt?: string }
export type CrewCollab = "lead" | "peer";
/** A .beebot file (US-P90.3.1): one bot (an expert) or one hive (a team), without ids, repos, provider accounts, budgets, paths or keys. */
export interface Beebot { format: "beebot/1"; bot?: BeebotBot; hive?: BeebotHive }
export interface BeebotBot {
  name: string; avatar?: string; kind: CrewRoleKind; role: string; instructions: string; skills: string[]; tools: "read" | "ask" | "auto" | "yolo";
  minEffort?: CrewExpert["minEffort"]; lessons: { rule: string; why?: string; at?: string }[];
  /** A hive's agent: how it runs in the team. */
  engine?: CrewEngine; model?: string; effort?: string; owns?: string[]; maxTurns?: number; delegation?: "auto" | "solo" | "always"; rounds?: number; hideModel?: boolean;
}
/** A hive: its agents in order, the Lead (the Queen) first. */
export interface BeebotHive { name: string; description?: string; logo?: string; collab?: CrewCollab; workerKnowledge?: boolean; agents: BeebotBot[] }
/** What an import created: the expert of a bot or the team of a hive. */
export interface BeebotImport { expert?: CrewExpert; team?: CrewTeam }
export interface CrewMsg { role: "user" | "lead" | "agent"; text: string; /** what the conversation shows when it differs from text (the model tag, US-P26.1.1) */ shown?: string; /** Melaio sent it for you: the Lead reads it, the conversation doesn't show it */ hidden?: boolean; /** "mei": Mei sent this message in your place (conversation_send, US-P55.3.1/AC4) */ by?: "mei"; at: string; error?: boolean; /** a Lead's message: the account's name (and id, for its logo) and the model that sent it, as they were then */ provider?: string; providerId?: string; model?: string; attachments?: Attachment[]; /** command: a slash command the user ran · output: its output · system: Melaio's note */ kind?: "command" | "output" | "system" | "agent" | "asked" | "consult"; /** kind "asked": a question an agent asked during the turn (from: who) and the answer */ ask?: AssistAsk; answer?: AssistAnswer; /** the human delegate that answered it and its reason (unset = you answered) */ decidedBy?: string; decidedWhy?: string; /** the steps a planning turn answered with (/plan) */ plan?: AssistPlan;
  /** an agents' message (kind "agent"): who sent it to whom (agent ids, "lead", "all"), and what it is — the Lead's brief, a worker's report, or a message */ from?: string; to?: string; via?: "brief" | "report" | "consult" | ""; /** a report: its turn's steps (the last 300), the worker's diff then and the Lead's verdict on that turn (unset in runs saved before them) */ steps?: string[]; /** its steps' marks, when kept */ marks?: [number, number][]; diff?: { files: number; add: number; del: number }; review?: CrewReview; /** a Lead's turn: the tokens it used (the chip under its answer); a report: its worker turn's */ usage?: TurnUsage; /** a report: what its worker turn cost (unset in runs saved before it) */ costUsd?: number; /** kind "consult": the second opinion the user asked for (US-P26.2.2) */ consult?: Consult; /** kind "system": a forge event on the run's MR it only observes — the line with "Send to agent" (US-P49.2.1/AC2) */ forge?: ForgeNoteItem }
/** One decision a conversation's human delegate made for you: an agent's ask answered, or the Lead's proposal of new agents. */
export interface CrewDecision {
  id: string; at: string; kind: "ask" | "proposal"; /** who asked ("lead" for a proposal) */ from?: string; /** the model that decided */ providerId?: string; model?: string;
  ask?: AssistAsk; answer?: AssistAnswer; proposal?: { agent: CrewAgent; agents?: CrewAgent[]; reason: string; /** hire_expert: one agent, its expertId set */ fromLibrary?: boolean; /** proposed agent id → why no library expert fits */ whyNotLibrary?: Record<string, string> };
  /** a proposal: the agents offered, those added and the others (ids) */ added?: string[]; declined?: string[]; reason: string;
}
export type CrewState = "idle" | "queued" | "planning" | "leading" | "working" | "asking" | "review" | "redo" | "approved" | "merged" | "takeover" | "done" | "failed" | "paused";
export interface CrewReview { verdict: "approved" | "redo" | "takeover"; note: string; round: number; /** the verdict came on a light review: wait let the Lead approve on the report and the file list (US-P64.2.2) */ light?: boolean }
export interface CrewAgentRun {
  state: CrewState; /** paused: when Melaio pings its AI account again (RFC3339) */ pausedUntil?: string; /** paused: the account error's first line */ pauseWhy?: string;
  brief?: string; owns?: string[]; steps: string[]; /** how many of the last steps are its current (or last) turn's */ turnSteps?: number;
  /** each step's [unix ms, its tokens so far], lined up with the end of steps */ marks?: [number, number][]; /** its tokens so far in this run (Claude Code only) */ tokens?: number; costUsd: number; turns: number; asks: AssistAsk[];
  review?: CrewReview; diff?: { files: number; add: number; del: number }; report?: string; round?: number; error?: string; branch?: string; dir?: string;
  context?: ContextUsage; harness?: HarnessInfo; econ?: EconUse; /** the tokens its turns used (unset: the harness reports none) */ usage?: TurnUsage;
  /** The user's /model and /effort for this worker in this run (unset: its agent's in the team). */ providerId?: string; model?: string; effort?: string;
}
/** A worker's slash command once its turn is over (US-P53.2.1): the command's output and the run as it left it. */
export interface CrewCommandRes { reply?: string; run?: CrewRun }
/** An agent's share of a run as history lists it (there the run's agents are left out). */
export interface CrewAgentUsage { usage?: TurnUsage; costUsd?: number; turns?: number }
/** A task of the team's shared board (crew_tasks.go): agents claim ready ones (pending, every blocker completed). */
export interface CrewTask {
  id: string; revision: number; subject: string; description: string; status: "pending" | "in_progress" | "completed" | "deleted";
  /** the agent id holding it */ owner?: string; blockedBy?: string[]; /** paths it will change (advisory) */ scopes?: string[];
  /** its workers' turns that ended by their own error, and the latest one's first line; at 3 (maxTaskFailures)
   *  it is broken: not delegated again until the user writes (US-P80.2.1) */
  failures?: number; lastFailure?: string;
}
/** A conversation's team run changed (the backend's "crew" event); read it with crewRun. */
export interface CrewEvent { taskId: string; thread: string }
/** The model a conversation's user picked to decide in their place: a provider account and one of its models. */
export interface CrewHuman { providerId: string; model: string }
export interface CrewRun {
  id: string; taskId: string; thread?: string; taskName?: string; teamId?: string; teamName?: string; /** workers the Lead may not delegate to here */ disabled?: string[]; brief: string; phase: string; startedAt: string; finishedAt?: string; stopped?: boolean;
  /** The Lead is blocked in wait for its workers: a message sent now reaches it in the running turn. */ waiting?: boolean;
  /** Why it stopped: the user (canceled) or Melaio quitting (interrupted). */ canceled?: boolean; interrupted?: boolean;
  agents: Record<string, CrewAgentRun>; /** each agent's share of the run, as history lists it (the agents are left out there) */ agentUsage?: Record<string, CrewAgentUsage>; plan?: { agent: string; brief: string; owns: string[] }[];
  /** The team's task board; deleted tasks stay as tombstones. */
  tasks?: CrewTask[];
  /** agents: all of them when the Lead proposes several at once (create_agents); agent is the first. */
  proposal?: { agent: CrewAgent; agents?: CrewAgent[]; reason: string; /** hire_expert: one agent, its expertId set */ fromLibrary?: boolean; /** proposed agent id → why no library expert fits */ whyNotLibrary?: Record<string, string> };
  result?: { files: number; repos: number; add: number; del: number; per?: { repoId: string; name: string; branch: string; files: number; add: number; del: number }[]; reply?: string };
  error?: string; /** direct: a direct (or branch) run's Lead turn is over, nothing to apply */ applied?: "" | "applied" | "discarded" | "direct"; /** Where the run makes its changes, fixed when it starts (P59); a branch run's branch (US-P59.4.2). */ workMode?: WorkMode; branch?: string;
  messages?: CrewMsg[]; // the conversation with the Lead
  model?: string; // the Lead's model in this conversation (/model)
  /** The Lead's effort in this conversation (/effort; unset = the agent's own). */
  effort?: string;
  /** /clear: a fresh session's hand-over starts after this many messages. */
  cleared?: number;
  /** The Lead's last turn stopped on a usage / rate limit; resetAt: when it resets, if the error said. */
  limited?: boolean; resetAt?: string;
  /** A retry of the last message is scheduled then (saved with the run: Melaio opened again sets it again, US-P55.3.1/AC7). */
  retryAt?: string;
  /** The model that decides in your place in this conversation (asks and the Lead's agent proposals); unset = you. */
  human?: CrewHuman;
  /** What the human delegate decided, newest last; an answered ask shows who decided and why. */
  decisions?: CrewDecision[];
}
/** One thing quitting Melaio now would stop (or drop: a retry scheduled for later), with where it is. */
export interface BusyItem { kind: "run" | "debug" | "terminal" | "transfer" | "review" | "assist" | "team" | "retry"; text: string; detail?: string; repoId?: string; taskId?: string; thread?: string; at?: string }
/** A message to the Lead of one of a task's conversations (thread "" = the first). Room for more fields (attachments…). */
export interface CrewStartReq { thread: string; /** a run this message starts: its work mode ("" = teamWorkMode) and, for branch, the branch already checked out (US-P59.4.2) */ workMode?: WorkMode; branch?: string; /** a spec's own worktree the run works in (a spec story's thread), straight into it; unset = the main checkout */ checkout?: string; brief: string; mentions?: Mention[]; attachments?: Attachment[]; /** brief is a slash command, sent as is */ command?: boolean; /** the Lead's model from now on */ model?: string; /** the Lead's next turn starts a fresh session */ clear?: boolean; /** as clear, carrying a digest of the conversation */ handoff?: boolean; /** the Lead's effort from now on ("default" = the agent's own) */ effort?: string; /** a project's conversation (repoScope): the team it starts with ("" = the default) */ teamId?: string; /** a planning turn (/plan): the Lead changes nothing and answers with steps */ plan?: boolean; /** the assistant conversation the thread continues (its first run only) */ history?: CrewMsg[]; /** the model that decides in your place in this conversation (asks and the Lead's agent proposals); each answer shows why; unset = you */ human?: CrewHuman; /** worker ids the Lead may not delegate to in this conversation */ disabled?: string[];
  /** The model tagged in the composer for a second opinion (US-P26.1.1). */ consult?: ConsultRef;
  /** What the conversation shows when the tag is in it (brief has the tag taken out); "" = brief. */ shown?: string;
  /** Melaio sends the message for you: the Lead reads it, the conversation doesn't show it. */ hidden?: boolean }
/** A file a conversation's team changed, read from its Lead's branch for the chunk review: its text where the run started and on the branch. */
export interface CrewChange { repoId: string; path: string; status: "A" | "M" | "D"; base: string; after: string; binary?: boolean }
export interface LocalModel { provider: CrewProvider; id: string; size?: number }
/** A thing a session runtime can do (P31, US-P31.1.2). */
export type SessionCap = "spawn" | "resume" | "steer" | "message" | "cancel" | "live";
/** What a runtime can do with a session and what it lacks (P31, US-P31.1.2; Go core.RuntimeCaps). */
export interface RuntimeCaps { runtime: string; label: string; spawn: boolean; resume: boolean; steer: boolean; message: boolean; cancel: boolean; live: boolean; note?: string }
/** A conversation mode (P67, core/convmodes.go): the list lives in core only (NFR-P67.3); `icon` names an Icon.tsx icon,
 *  `hint` is one line, `groups` the tool groups it may use (absent: the project's, as they are), `web` it gets web tools. */
export interface ConvMode { id: string; name: string; icon: string; hint: string; groups?: string[]; web?: boolean; /** The mode works on one SSH host (Remote): a turn names it (AssistReq.sshHost). */ host?: boolean; /** Where a conversation of the mode can go on once its work is in (Idea: its brief): a new chat in that purpose with a hand-over. */ next?: { purpose: string; label: string; why: string }[] }
/** What a session's message is for (Go core.SessionMessageType). */
export type SessionMessageType = "dispatch" | "report" | "question" | "decision" | "steer" | "done" | "failed" | "cancelled";
/** One message between a conversation's sessions (Go core.SessionMessage). */
export interface SessionMessage { id: string; taskId?: string; sender: string; recipient: string; type: SessionMessageType; payload?: unknown; artifactRefs?: string[]; correlationId?: string; createdAt: string; ackedAt?: string }
/** A session change pushed by the backend (Go core.SessionUpdate, US-P31.4.1): its row, or a line of its transcript. */
/** A running conversation went stuck (Go core.WatchdogEvent, US-P50.1.1): told once per stuck spell. */
export interface WatchdogEvent {
  kind: "chat" | "lead" | "team" | "session";
  /** As conversation_status names it. */
  id: string;
  name: string;
  repoId: string;
  repoName: string;
  /** Its last progress (RFC 3339). */
  since: string;
  /** Where its line shows: a project id or "task:<id>", and the chat or Lead thread there. */
  place: string;
  conv: string;
}
export interface SessionUpdate { sessionId: string; conversationId?: string; session?: Session; line?: SessionLine; /** a report the session sent its parent (Go core.SessionReport) */ report?: SessionReport }
/** Why a session reported to its parent (Go core.SessionReportKind). */
export type SessionReportKind = "state_change" | "report" | "question" | "done" | "failed" | "cancelled";
/** A report of a session to its parent at a milestone (Go core.SessionReport, US-P31.2.2). */
export interface SessionReport { reportId: string; sessionId: string; parentId?: string; kind: SessionReportKind; state: SessionState; summary?: string; reason?: string; path?: string; createdAt: string }

// ---------- sub-sessions (P31, US-P31.1.1 / US-P31.2.1; Go core.Session*). ----------

/** Where a session is in its lifecycle (Go core.SessionState). */
export type SessionState = "queued" | "running" | "waiting" | "blocked" | "done" | "failed" | "cancelled";
/** One session of a conversation's tree (Go core.Session). */
export interface Session {
  id: string;
  parentId?: string; // "" = the conversation's root session
  conversationId: string;
  runtime: string;
  provider?: string;
  worktree?: string;
  taskRef?: string;
  runtimeSession?: string;
  state: SessionState;
  reason?: string; // why it is in its current state
  createdAt: string;
  updatedAt: string;
  deletedAt?: string;
}
/** A session with its sub-sessions, oldest first (Go core.SessionNode). */
export interface SessionNode extends Session { children: SessionNode[] }
/** One entry of a session's transcript (Go core.SessionLine): its task, a steer, its progress, its result or an error. */
export interface SessionLine { at: string; kind: "task" | "steer" | "progress" | "result" | "error" | string; text: string }
/** One task a spawn starts a session for (Go core.SessionTask). */
export interface SessionTask { title?: string; prompt: string; runtime?: string; provider?: string; model?: string }
/** Start one or more sub-sessions of a conversation (Go core.SessionSpawnReq). */
export interface SessionSpawnReq { conversation: string; parentId?: string; tasks: SessionTask[] }

// ---------- loose files (plain text editor) ----------
/** How a loose file's text is read and written (an old log, a catalog in GBK…). */
export type FileEncoding = "utf-8" | "utf-8-bom" | "utf-16le" | "utf-16be" | "latin-1" | "windows-1258" | "gbk" | "big5" | "shift-jis";
export interface LooseFile { path: string; name: string; text: string; size: number; mtime: number; eol: "\n" | "\r\n"; encoding: FileEncoding; binary?: boolean; tooLarge?: boolean; readOnly?: boolean }
/** A sheet of an .xlsx / .xlsm file, as the Files tab reads it (row and column numbers are 1-based). */
export interface SheetBook { sheets: string[]; sheet: string; startRow: number; rows: string[][]; cols: number; lastRow: number; cut: boolean; colsCut: boolean; mtime: number; readOnly?: boolean }
/** A cell set in a sheet (1-based row and column; "" clears it). */
export interface SheetEdit { sheet: string; row: number; col: number; text: string }
/** One entry of an archive, as the Files tab lists it (link = a symlink, never extracted). */
export interface ArchiveEntry { name: string; size: number; dir?: boolean; link?: boolean; mtime?: number }
/** An archive's entries (cut = more than were listed). */
export interface ArchiveList { path: string; name: string; size: number; mtime: number; kind: string; entries: ArchiveEntry[]; total: number; cut: boolean }
/** What extracting an archive wrote (skipped: links and entries outside the folder). */
export interface ArchiveExtract { dir: string; files: number; dirs: number; bytes: number; skipped: number }
/** A path handed to Melaio from Finder (Open With, services, melaio:// links). */
export interface OpenRequest { path: string; terminal?: boolean; dir?: boolean; /** melaio://docs/page/<id> */ page?: string; /** melaio://docs/file/<repo>/<path> */ docFile?: string; /** melaio://specs/<repo>/<story id> */ story?: string; /** melaio://vault?kind=…&id=…: an item the browser extension cannot use */ vault?: string; vaultKey?: string; /** melaio://beepost/hub?src=…: a Beepost Hub page's one-time source */ hubOpen?: string }
/** What a Beepost Hub's one-time source holds (Go: HubOpen, app_beepost_hub.go). */
export interface HubOpen { hub: string; workspace: string; title: string; notebooks: { collection: string; file: string; text: string }[] }

// Workspace folders (P6; Go: internal/workspace, internal/core/workspaces.go).
export type FolderKind = "repo" | "repos" | "monorepo" | "plain" | "nested";
/** A repository the scan found without running git; lastCommit: the newest branch ref write (zero time = no commit). */
export interface RepoHint { path: string; name: string; branch?: string; remote?: string; ahead?: number; behind?: number; lastCommit: string; archived?: boolean }
/** What a folder holds, as the open sheet shows it; name: the workspace name it suggests. */
export interface WorkspaceHint { path: string; kind: FolderKind; repos: RepoHint[]; folders: string[]; files: string[]; packages: string[]; capped?: boolean; name: string }
export type WorkspaceMode = "workspace" | "single";
export interface WorkspaceRepo { repoId: string; path: string; /** ticked: opens with the workspace */ enabled: boolean; /** outside the workspace's folder: linked, never moved (US-P6.3.1) */ linked?: boolean }
/** A remembered folder: how it opens (mode), its repositories in tab order. */
export interface Workspace { id: string; path: string; name: string; color: string; mode: WorkspaceMode; depth: number; createdAt: string; lastOpened: string; repos: WorkspaceRepo[] }
/** The sheet's choice; repoPaths: the ticked repositories (workspace mode). */
export interface OpenWorkspaceReq { path: string; name: string; color: string; mode?: WorkspaceMode; depth?: number; repoPaths: string[] }
export interface WorkspaceOpen {
  workspace: Workspace; repos: Repo[]; failed?: string[];
  /** a new project's Create (US-P48.3.1): the product it is now in, joined or made */ product?: string;
  /** why it couldn't be added to a product — the project was created anyway */ productError?: string;
}
/** Opening a folder: hint = the sheet asks (nothing opened); workspace = a remembered choice replayed. */
export interface FolderOpen { hint?: WorkspaceHint; workspace?: Workspace; repos: Repo[]; failed?: string[] }
/** The folder watcher ("gm:workspace", US-P6.2.2): a repository the workspace doesn't know, a ticked one gone or back. */
export interface WorkspaceEvent { kind: "new-repo" | "missing" | "back" | "clone" | "proposal" | "proposal-gone" | "doc-proposal" | "doc-proposal-gone"; workspaceId: string; workspace: string; path: string; name: string; repoId?: string; /** clone (US-P6.3.1): git's progress line */ progress?: string; /** proposal, proposal-gone (US-P6.3.2) */ proposal?: RepoProposal; /** doc-proposal, doc-proposal-gone (US-P12.7.1) */ docProposal?: DocRunProposal }
/** A repository an AI proposed for a workspace (US-P6.3.2; Go: core.RepoProposal): a card until Add or Dismiss; by itself it changes nothing. */
export interface RepoProposal {
  id: string; workspaceId: string; workspace: string; name: string;
  /** a repository on disk, or one to clone */ path?: string; url?: string;
  /** where it will be: the path, or the folder the clone makes */ dest: string;
  /** outside the workspace's folder: it stays where it is */ linked?: boolean;
  why: string; by: "assistant" | "lead" | "mcp";
  /** the chat of the run that made it: the assistant's conversation, the Lead's runKey */ conv?: string; repoId?: string;
  /** the URL's host when neither a forge host nor a remote host of the workspace's repositories */ unknownHost?: string;
  at: string;
  /** "new": a new project next to the assistant's (US-P6.4.2) — dest the folder Create makes, repoId the project it comes from,
   *  workspaceId "" outside a workspace; brief: what it is, its README and its conversation's first message */
  kind?: "new"; brief?: string;
  /** "new" (US-P48.3.1): the AI's proposed role of the project in a product (at most 80 characters) */ role?: string;
  /** "new": the product the source project is in — the new one joins it */ product?: string;
  /** "new", only when the source is in no product: the name Create's "product with both projects" would get */ newProduct?: string;
}
/** A document run the chat proposed (US-P12.7.1; Go: core.DocRunProposal): the template, targets and purpose filled in,
 *  nothing run until Start; once it runs, runId is the run's reference docai:<runId>. */
export interface DocRunProposal {
  id: string; repoId: string; repo: string;
  templateId: string; templateName: string;
  /** A DocPurpose id ("reference" when unsure). */
  purpose: string;
  title: string; targets?: string[]; path: string; why: string;
  by: "assistant" | "lead" | "mcp"; conv?: string; at: string;
  /** The run the user started from it (absent = still waiting). */
  runId?: string;
}
/** "Describe as Product…" (US-P6.2.3): the workspace's product; skipped = "web (in Shop)"; existed = it had one already. */
export interface ProductFromWorkspace { product: Product; skipped: string[]; existed: boolean }

// ---------- AI providers ----------
export type AIVendor = "anthropic" | "openai" | "xai" | "deepseek" | "openrouter" | "ollama" | "lmstudio" | "cursor" | "google" | "opencode" | "custom";
export type AIHarness = "claude" | "codex" | "grok" | "cursor" | "agy" | "opencode";
/** login: the CLI's own sign-in (kept in its home) · token: Claude long-lived token · apikey · none (local). */
export type AIAuth = "login" | "token" | "apikey" | "none";
export interface AIProvider {
  id: string; name: string; vendor: AIVendor; harness: AIHarness; auth: AIAuth;
  baseUrl?: string; home?: string; models: string[]; role?: string; maxParallel?: number; fallback?: string;
  disabled?: boolean; builtin?: boolean; updatedAt?: string;
  /** Fold older messages as the chat grows (US-LM.8.2). Off by default. */
  foldContext?: boolean;
  /** The reasoning levels this endpoint accepts, declared per provider (US-P92.1.1); unset = none and nothing is sent. */
  reasoningEffort?: ("low" | "medium" | "high")[];
  /** The account's own CLI arguments, added to every run as typed (--dangerously-skip-permissions, --yolo…). */
  args?: string;
  /** What its CLI does about approvals without them (read-only; Go: harnessSpec.Asks). */
  asks?: string;
  /** The catalog service it was connected from (openrouter, deepseek, kimi… custom). */
  service?: string;
  /** A picture the user uploaded for this account (a data:image/ URL), shown wherever it is named; unset = the vendor's mark. */
  logo?: string;
  /** The wires the key speaks, each at its base URL — they decide what can drive it. */
  endpoints?: Partial<Record<Wire, string>>;
  hasSecret: boolean; account?: string; status?: "ready" | "signed-out" | "no-key" | "no-cli" | "disabled"; detail?: string;
  /** How long (s) it keeps a session's prompt cache; resuming after that re-reads the whole context. 0 = a local model. */
  cacheWindowS?: number;
  /** Out of its usage limit until then (ISO); unset = not limited. */
  limitedUntil?: string;
}
export interface AIProviderSave { provider: AIProvider; secret?: string; clearSecret?: boolean }
/** A coding CLI installed on this Mac that no provider runs on yet. */
export interface DetectedCLI { harness: AIHarness; vendor: AIVendor; name: string; /** false: only its app is (Cursor.app without cursor-agent) */ installed: boolean; /** the official install command, when not installed */ install?: string; signedIn: boolean; account?: string }
export interface AIProviderTest { ok: boolean; model?: string; reply?: string; error?: string; seconds: number }
/** Subscription quota reported by the provider; a missing window is unknown, not zero. */
export interface QuotaWindow { usedPercent: number; windowMinutes: number; resetsAt?: string }
export interface QuotaBucket { id: string; label: string; group?: string; usedPercent: number; windowMinutes?: number; resetsAt?: string }
export interface ProviderQuota { session?: QuotaWindow; weekly?: QuotaWindow; buckets?: QuotaBucket[]; checkedAt: string; error?: string }
/** One model a provider offers (from a vendor API, Codex CLI, or Melaio's static table). */
export interface ModelInfo { id: string; label: string; note?: string; context?: number; local?: boolean; aliases?: string[]; alias?: boolean; /** $ per 1M tokens */ inPerM?: number; outPerM?: number; /** can't call tools: chats, can't run as an agent */ noTools?: boolean }
export interface ModelList { models: ModelInfo[]; source: "api" | "cli" | "static"; fetchedAt: string; warning?: string }
/** Asks for a provider's models: a saved one by id, or an unsaved one by vendor / auth / endpoint; secret = a key typed but not saved yet. */
export interface ProviderModelsReq { providerId?: string; vendor?: AIVendor; auth?: AIAuth; baseUrl?: string; secret?: string; force?: boolean; service?: string; endpoints?: Partial<Record<Wire, string>> }
/** A wire protocol: Anthropic Messages (Claude Code), OpenAI Responses (Codex), OpenAI Chat Completions (OpenAI-compatible; Claude Code through Melaio's bridge). */
export type Wire = "anthropic" | "responses" | "chat";
/** One model service Melaio knows how to connect. */
export interface ServiceInfo {
  id: string; name: string; mark: string; color: string; group: "gateway" | "lab" | "fast" | "local" | "other";
  auth: "apikey" | "none"; endpoints: Partial<Record<Wire, string>>; keyUrl?: string; note?: string; models?: string[]; custom?: boolean;
}
/** Ask a service or URL which wires it speaks (no tokens spent). */
export interface ProbeReq { service: string; baseUrl?: string; secret?: string; providerId?: string }
export interface ProbeCheck { wire: Wire; url: string; ok: boolean; status?: number; note?: string }
export interface ProbeRes { endpoints: Partial<Record<Wire, string>>; checks: ProbeCheck[]; keyOk: boolean; harness?: AIHarness; models: ModelList; error?: string }
/** A sign-in run by Melaio in a fresh CLI profile (the link opens in the browser you pick). */
export interface ProviderLogin {
  id: string; providerId: string; stage: "starting" | "open-link" | "enter-code" | "done" | "failed";
  url?: string; code?: string; asksCode: boolean; account?: string; message?: string; error?: string; browsers: string[];
}

// ---------- git tools (undo, conflicts, rebase, cherry-pick, stashes, tags, bisect, cleanup…) ----------

export interface RebaseStep { sha: string; action: "pick" | "reword" | "squash" | "fixup" | "drop"; message?: string; subject?: string }
export interface GitOpReq {
  op: string; sha?: string; shas?: string[]; name?: string; names?: string[]; message?: string; mode?: string; path?: string; content?: string;
  patch?: string; cached?: boolean; reverse?: boolean; index?: number; steps?: RebaseStep[]; base?: string; command?: string; remote?: string; force?: boolean; limit?: number;
  ranges?: LineRange[]; // conflict-blame
}
/** 1-based inclusive lines of one side of a conflict. */
export interface LineRange { side: "ours" | "theirs"; from: number; to: number }
/** Who last touched a LineRange: distinct commits, newest first, with how many of its lines each touched. */
export interface ConflictBlame extends LineRange { commits: (BlameRef & { lines: number })[] }
export interface GitBisect { current?: string; subject?: string; left?: number; firstBad?: string; log?: string }
export interface GitRepoState { op: "" | "merge" | "rebase" | "cherry-pick" | "revert" | "bisect" | "unmerged"; head?: string; step?: string; conflicts?: string[]; bisect?: GitBisect }
export interface ConflictFile {
  path: string; base: string; ours: string; theirs: string; working: string; oursRef?: string; theirsRef?: string;
  oursWhat?: string; theirsWhat?: string; merged?: string; oursLog?: string; theirsLog?: string; kind: "text" | "binary" | "deleted-by-us" | "deleted-by-them" | "added-by-both";
}
export interface ProtectedRef { name: string; canPush: boolean; canForce: boolean }
export interface RepoAccess { known: boolean; reason?: string; level?: "none" | "read" | "write" | "maintain" | "admin"; role?: string; protected?: ProtectedRef[]; protectedTags?: string[] }
export interface GitCaps {
  writable: boolean; whyReadOnly?: string; bare?: boolean; shallow?: boolean; detached?: boolean; remotes?: string[];
  lfs: boolean; usesLfs?: boolean; submodules?: boolean; access?: RepoAccess;
}
export interface ReflogEntry { sha: string; selector: string; action: string; subject: string; when: string }
export interface StashEntry { index: number; message: string; branch?: string; when: string; files: number }
export interface TagEntry { name: string; sha: string; annotated: boolean; message?: string; when: string; pushed: boolean }
export interface CleanupBranch { name: string; sha: string; reason: "merged" | "gone"; when: string; subject?: string }
export interface Submodule { path: string; sha: string; status: "ok" | "modified" | "uninitialized" | "conflict"; branch?: string }
export interface LFSStatus { installed: boolean; tracked?: string[]; files: number; missing: number }
export interface GitOpRes {
  caps?: GitCaps;
  message?: string; state?: GitRepoState; conflicts?: string[]; versions?: ConflictFile; reflog?: ReflogEntry[]; stashes?: StashEntry[]; tags?: TagEntry[];
  branches?: CleanupBranch[]; subs?: Submodule[]; lfs?: LFSStatus; commits?: Commit[]; text?: string; deleted?: { name: string; sha: string }[];
  blame?: ConflictBlame[];
  /** resolved-files / unresolve: files resolved in this operation that can go back to their conflicts. */
  resolved?: string[];
}

// ---------- file tree operations ----------
/** One path the user is about to delete (for the confirmation). */
export interface DeleteItem {
  path: string; dir: boolean; symlink?: boolean;
  files: number; // files on disk (1 for a file)
  committed: number; // of those, committed at HEAD (restorable from git)
  changed: number; // committed files with uncommitted changes
  capped?: boolean; // folder too big to count fully
  error?: string; // why it can't be deleted
}
export interface DeletePreview { items: DeleteItem[]; git: boolean; trash: boolean }
export interface DeleteRes { deleted: string[]; trashed: boolean }

// ---------- Beequest (HTTP requests, flows, environments) ----------
/** collection: the top level above folders, holding requests and flows. */
export type BeeKind = "request" | "flow" | "env" | "folder" | "collection";
/** A saved request, flow, environment or folder. data: its content (lib/beequest/model), kept as is by the core. */
export interface BeeItem { id: string; kind: BeeKind; name: string; parent?: string; /** its place among its siblings (unset = as created) */ pos?: number; data?: unknown; updatedAt?: string }
export interface BeeHeader { name: string; value: string }
export interface BeeGRPCReq { method: string; maxMessages?: number; protoFiles?: Record<string, string> }
export interface BeeGRPCStatus { code: number; name: string; message?: string }
export interface BeeGRPCMethod { method: string; input: string; output: string; clientStreaming: boolean; serverStreaming: boolean }
export interface BeeGRPCDiscovery { services: string[]; methods: BeeGRPCMethod[] }
/** A request with its {{variables}} filled in, as the core sends it. */
export interface BeeSendReq {
  method: string; url: string; headers?: BeeHeader[]; body?: string; bodyBase64?: boolean;
  /** multipart/form-data: the core builds the body (files read from disk) and its Content-Type */
  parts?: { name: string; value?: string; file?: string; type?: string }[];
  /** the body is this file (read by the core) */
  bodyFile?: string;
  /** a WebSocket or Server-Sent Events: what's sent (ws), and when to stop listening — the body is what came, a JSON list */
  stream?: { kind: "ws" | "sse"; send?: string[]; max?: number; waitMs?: number; until?: string };
  /** gRPC transport: headers are metadata and body contains protobuf JSON messages. */
  grpc?: BeeGRPCReq;
  timeoutMs?: number; noRedirects?: boolean; insecure?: boolean;
  /** This request's own proxy, over Settings' (US-P44.3.1): "none" goes direct, a pool item's id through that item;
   *  unset: Settings'. */
  proxy?: string;
  /** What the history knows it by. */
  itemId?: string; name?: string; noHistory?: boolean;
  /** Values masked in the history (passwords, tokens); never stored. */
  secrets?: string[];
  /** Digest, AWS SigV4 or OAuth2: done by the core as it sends (never kept in the history) */
  auth?: BeeSignAuth;
  /** The cookie jar it keeps and sends cookies with (US-P20.3.4): the environment and profile's, or a flow run's own
   *  (unset: none). noCookies: "Don't send cookies" — none sent, none kept. */
  jar?: string; noCookies?: boolean;
  /** The project it's sent from, whose Target scope applies (US-P35.4.1): nothing (a schema fetch, say) is never
   *  stopped. sendAnyway: the "Send anyway" the block offers sends it this once (AC3). */
  repoId?: string; sendAnyway?: boolean;
}
/** A cookie a jar keeps (RFC 6265). hostOnly: sent to domain only, not its subdomains; expires: Unix ms (unset: a
 *  session cookie, kept until it's cleared); created: Unix ms. */
export interface BeeCookie { name: string; value: string; domain: string; path: string; hostOnly?: boolean; expires?: number; secure?: boolean; httpOnly?: boolean; sameSite?: string; created?: number }
/** A change to a jar: clear empties it first, then remove goes (by name, domain and path), then set is added. */
export interface BeeCookieEdit { clear?: boolean; remove?: BeeCookie[]; set?: BeeCookie[] }
/** An auth the core signs with: Digest (answers the server's 401 challenge, so it goes twice), AWS SigV4, or OAuth2
 *  (the core gets the token, keeps it in the Keychain under cache — the environment and profile — and on a 401
 *  gets a new one once and sends the request once more). */
export interface BeeSignAuth {
  type: "digest" | "awsv4" | "oauth2"; user?: string; pass?: string; accessKey?: string; secretKey?: string; sessionToken?: string; region?: string; service?: string;
  grant?: string; tokenUrl?: string; authUrl?: string; refreshUrl?: string; redirectUrl?: string; clientId?: string; clientSecret?: string; scopes?: string; audience?: string; clientAuth?: "body"; cache?: string;
}
/** What came back. error: a transport failure or non-OK gRPC status; base64: the body isn't text. */
export interface BeeResponse { status: number; statusText?: string; proto?: string; url?: string; headers: BeeHeader[]; grpc?: BeeGRPCStatus; trailers?: BeeHeader[]; body: string; base64?: boolean; size: number; truncated?: boolean; timeMs: number; timings?: BeeTimings; error?: string; /** a stream: how much came, and why listening stopped */ note?: string; via?: BeeVia }
/** What a request went through (US-P20.3.5): the client certificate the server asked for and got, the CA added in Settings that trusted it, the proxy. */
export interface BeeVia { cert?: string; ca?: string; proxy?: string; /** the pool item proxy is (P44) */ proxyItem?: string }
export interface BeeHistoryEntry { id: string; at: string; req: BeeSendReq; res: BeeResponse }
/** A request's content as one save left it (core/beequest_versions.go): who saved it — you, an AI, a restore — or
 *  "before", what was there before the first change kept. */
export interface BeeVersion { id: string; itemId: string; at: string; source: "you" | "ai" | "restore" | "before"; name?: string; data: unknown }
/** A folder's or collection's run as kept (US-P20.4.1): the newest 20 of each, requests and responses masked and capped as the History keeps them. */
export interface BeeRunRecord {
  id: string; at: string; /** the folder or collection */ root: string; name: string;
  state: "ok" | "failed" | "skipped"; ms: number;
  /** how it ran: Run failed again runs with it */ opts?: BeeRunOpts;
  items: BeeRunItem[];
}
export interface BeeRunOpts { ids: string[]; envId?: string; profile?: string; iterations: number; delayMs: number; stopOnFail: boolean; /** it ran a data source's rows (they aren't kept: they may hold secrets) */ rows?: number }
export interface BeeRunTest { name: string; ok: boolean; error?: string }
export type BeeRunState = "running" | "ok" | "failed" | "skipped";
/** What a request (or a flow's step) sent and got. */
export interface BeeRunStep { id: string; name: string; state: BeeRunState; ms?: number; error?: string; tests?: BeeRunTest[]; req?: BeeSendReq; res?: BeeResponse }
/** A request or flow of a run, in one iteration. */
export interface BeeRunItem { itemId: string; name: string; kind: "request" | "flow"; iteration: number; state: BeeRunState; ms?: number; error?: string; tests?: BeeRunTest[]; steps?: BeeRunStep[] }
/** A run an AI asked for over MCP (bee_run): the core waits for beeRunDone. profile: by id or name. */
export interface BeeRunCall { id: string; itemId: string; profile?: string; vars?: Record<string, string>; by?: string;
  /** a scene's beepost step (US-P75.1.1): a failed run is an error, and the answer is {"vars"}: what extract keeps, Beepost's rules on the response itself */
  scene?: boolean; extract?: SceneExtract[];
  /** the test run engine (US-P71.2.1): the answer is the structured result {"state","tests","steps"} */
  test?: boolean }
/** From the core: items changed (an AI saved one), run one, stop one (run.id), or (intercept) a project's Intercept queue changed. */
export interface BeeEvent { kind: "items" | "run" | "cancel" | "session" | "intercept" | "deleted"; run?: BeeRunCall; /** items: the one an AI just saved (no data) */ item?: BeeItem; /** session: what an interactive session got */ session?: BeeSessionEvent; /** intercept: the project whose queue this is */ repoId?: string; intercept?: BeeIntercept; /** deleted: what an AI deleted, parents first, with their data (Undo saves them back) */ gone?: BeeItem[] }
/** Intercept (US-P35.1.1): one message stopped on the browser pane's connection. response: the answer the server gave,
 *  before the page gets it; pausedAt: Unix ms; tab: the pane's tab that sent it. */
export interface BeeInterceptReq { id: string; stage: "request" | "response"; method: string; url: string; resourceType?: string; headers?: Record<string, string>; body?: string; status?: number; responseHeaders?: Record<string, string>; responseBody?: string; responseBodyBase64?: boolean; note?: string; pausedAt: number; tab?: string }
/** Intercept (US-P35.1.1): a project's queue — what waits, and what went on without the user: passed (the queue was
 *  full), timedOut (the wait was over), flushed (Intercept was turned off or the pane closed). */
export interface BeeIntercept { on: boolean; request: boolean; response: boolean; keep: number; wait: number; pending: BeeInterceptReq[]; passed: number; timedOut: number; flushed: number }
/** What the user changed before Forward: a field left out is as it was, and a body held to "" is an edited, empty body. */
export interface BeeInterceptEdit { method?: string; url?: string; headers?: Record<string, string>; body?: string; status?: number; responseHeaders?: Record<string, string>; responseBody?: string; responseBodyBase64?: boolean }
/** Traffic (US-P35.1.2): one captured request as a listing shows it — host and path first, with method, status,
 *  MIME and time. Its bodies come with the record. */
/** A captured request as a listing shows it; inScope: within the project's Target scope (US-P35.4.1/AC2). */
export interface BeeTrafficRow { id: string; at: string; method: string; url: string; host: string; path: string; status?: number; mime?: string; inScope?: boolean }
/** Traffic (US-P35.1.2): one captured request whole — its request and response, headers and bodies. base64: the
 *  body isn't text; cut: it was over 1 MB; error: the request failed (no answer, so status 0). */
export interface BeeTrafficEntry extends BeeTrafficRow { repoId?: string; type?: string; millis?: number; size?: number; tab?: string; requestHeaders?: Record<string, string>; responseHeaders?: Record<string, string>; requestBody?: string; requestBodyBase64?: boolean; responseBody?: string; responseBodyBase64?: boolean; cut?: boolean; error?: string }
/** Traffic (US-P35.1.2): what the Site map narrows a capture by; an empty field does not filter, and query
 *  searches the URL and both bodies. */
export interface BeeTrafficFilter { host?: string; method?: string; statusMin?: number; statusMax?: number; mime?: string; query?: string; limit?: number; /** in/out of the project's Target scope (US-P35.4.1/AC2) */ scope?: "in" | "out" }
/** Traffic (US-P35.1.2): the captured requests the filters matched, what the filters can pick from, and how many
 *  records the project keeps. */
export interface BeeTrafficList { rows: BeeTrafficRow[]; total: number; matched: number; hosts?: string[]; mimes?: string[]; keep: number }
/** A rule of a project's Target scope (US-P35.4.1/AC1): a glob over host and path ("*", "?", case ignored) — or, with
 *  regex, a regular expression matched as written against that text and the whole URL. */
export interface BeeScopeRule { pattern: string; regex?: boolean }
/** A project's Target scope (US-P35.4.1): the hosts and paths its Beepost may send to. No include rule: every host and
 *  path is in scope; an exclude always wins. */
export interface BeeScope { repoId?: string; include?: BeeScopeRule[]; exclude?: BeeScopeRule[] }
/** A Match & Replace rule (US-P35.4.2/AC1): match is a regular expression (Go's syntax; ${1} in replace is its first
 *  group) over a request's url, header or body, or a response's header or body. A header rule reads each header as one
 *  "Name: value" line: replaced by nothing it goes, and with nothing to match it adds replace as a header. inScope: only
 *  what is in the project's Target scope. */
export interface BeeRule { id: string; on: boolean; name?: string; target: "request" | "response"; part: "url" | "header" | "body"; match: string; replace: string; inScope?: boolean }
/** A project's Match & Replace, in the order the rules run (US-P35.4.2). */
export interface BeeRules { repoId?: string; rules: BeeRule[] }
/** What rules work on: a request and its response's headers and body — the preview's sample (US-P35.4.2/AC2). */
export interface BeeRuleSample { method?: string; url: string; headers?: BeeHeader[]; body?: string; responseHeaders?: BeeHeader[]; responseBody?: string }
/** A preview: the sample as the rules left it, and the ids of the rules that changed it, in the order they ran. */
export interface BeeRulesPreview { sample: BeeRuleSample; hits: string[] }
/** One message of an interactive WebSocket / SSE session (US-P20.3.3): in (came) or out (sent), at its Unix ms; data is
 *  base64 when binary; control: a ping or its pong, not a message; event / id: an SSE event's name and the last id. */
export interface BeeStreamMsg { dir: "in" | "out"; at: number; data: string; binary?: boolean; size: number; control?: boolean; event?: string; id?: string }
/** A session's messages since its last event, or (closed) that it ended and why; code: a WebSocket's close code. */
export interface BeeSessionEvent { id: string; msgs?: BeeStreamMsg[]; closed?: boolean; reason?: string; code?: number; at?: number }
/** Where a request's time went (ms), like Postman's timeline; 0 = didn't happen (a reused connection: no DNS, TCP, TLS). */
export interface BeeTimings { prepare: number; socket: number; dns: number; tcp: number; tls: number; wait: number; download: number; process: number; total: number; reused?: boolean }
/** Beequest's history (Settings › Advanced): off, and how many requests it keeps (unset = 300); its network (Settings › Beepost network):
 *  client certificates by host, CA files trusted on top of the system's, the proxy; its Intercept queue: how many messages it holds
 *  (unset = 50, at most 500) and seconds a stopped message waits (unset = 300, at most 3600). */
export interface BeequestPrefs { historyOff?: boolean; historyKeep?: number; certs?: BeeClientCert[]; cas?: string[]; proxy?: BeeProxy; interceptKeep?: number; interceptWait?: number; /** Captured requests a project keeps (US-P35.1.2); unset = 5000. */ trafficKeep?: number }
/** The certificate sent to the hosts host matches (a glob; "host:port" for one port): PEM cert + key, or a PKCS#12 file (pfx).
 *  vaultId: the Vault login holding the password of the PKCS#12 file or the encrypted key. */
export interface BeeClientCert { id: string; host: string; cert?: string; key?: string; pfx?: string; vaultId?: string }
/** mode: system (unset) | none | manual — url (http://, https://, socks5://), user with the password of the Vault login vaultId, hosts that go direct. */
export interface BeeProxy { mode?: "system" | "none" | "manual"; url?: string; user?: string; vaultId?: string; bypass?: string[] }

/** Settings › Network (P44): the proxy pool every network tool can use, and how each tool (by id) uses it. */
export interface NetworkPrefs { pool?: ProxyItem[]; bindings?: Record<string, ProxyBinding>; health?: ProxyHealth }
/** One upstream proxy (http://, https://, socks5://); its password is never here: vaultId names the Vault login holding it. weight: 0 / unset = 1. */
export interface ProxyItem { id: string; label?: string; url: string; user?: string; vaultId?: string; bypass?: string[]; enabled: boolean; weight?: number }
/** mode: off (as before P44) | direct (the tool dials the items) | broker (through the local broker); items: preferred first, empty = the
 *  whole pool in its order; sticky: session | request, empty = the tool's default. */
export interface ProxyBinding { mode: ProxyMode; items?: string[]; sticky?: ProxySticky }
export type ProxyMode = "off" | "direct" | "broker";
export type ProxySticky = "session" | "request";
/** The active health check: every `every` seconds each enabled item fetches url; off while either is unset. */
export interface ProxyHealth { url?: string; every?: number }
/** A pool item as Settings › Network shows it (the core's NetworkStatus): never its password. health: ok | failed (cooling down) |
 *  unknown (nothing seen yet) | off (disabled); users: the tools bound to it, from the bindings. */
export interface ProxyItemStatus { id: string; label?: string; kind: string; address: string; enabled: boolean; weight: number; health: "ok" | "failed" | "unknown" | "off"; error?: string; problem?: string; latencyMs?: number; requests: number; failures: number; users: string[] }
/** A tool's binding as shown; current: the item it is on now ("" when off or none is usable). */
export interface NetworkTool { id: string; label: string; mode: ProxyMode; sticky: ProxySticky; stickyDefault: ProxySticky; items: string[]; current?: string }
export interface NetworkStatus { pool: ProxyItemStatus[]; tools: NetworkTool[] }
/** One request through a pool item (the Test button): shown, never saved. */
export interface ProxyTest { ok: boolean; ms: number; ip?: string; error?: string }

/** The Network tool: one layer's check (proxy, dns, tcp, tls, http, ssh); skip = not tried, a layer below failed. */
export type NetState = "ok" | "warn" | "fail" | "skip";
export interface NetFact { name: string; value: string; bad?: boolean }
export interface NetCert { subject: string; issuer: string; notBefore: string; notAfter: string; names?: string[] }
export interface NetStep { layer: string; state: NetState; summary: string; ms: number; error?: string; hint?: string; facts?: NetFact[]; certs?: NetCert[] }
/** A diagnosis: the target as read, each layer's check, the verdict; failedAt: the layer that failed; addr: the IP connected to. */
export interface NetReport { target: string; scheme: string; host: string; port: number; url?: string; steps: NetStep[]; verdict: string; failedAt?: string; addr?: string; goal?: NetGoal; question?: string; answer?: "yes" | "partly" | "no" }
/** What a check is for: it decides what's looked at and the question answered. */
export type NetGoal = "whitelist" | "dns" | "cloudflare" | "https" | "full";
/** ports: whitelist — the ports to try; expect: dns — where the name should point, cloudflare — the origin IP. */
export interface NetReq { target: string; goal: NetGoal; ports?: number[]; expect?: string }
export interface NetHop { n: number; addr?: string; ms: number; lost?: boolean }
/** The route to a host; cut: stopped after several silent hops in a row. */
export interface NetRoute { host: string; addr: string; hops: NetHop[]; reached: boolean; cut?: boolean }

/** One setting Mei may be allowed to change (Settings › Mei › "Mei may change"). */
export interface MeiSetting { key: string; group: string; kind: "bool" | "string" | "int" | "number" | "json"; values?: string[]; ui?: boolean; /** The key settings_set takes when it isn't key itself (auto-approve: per place). */ form?: string; ticked: boolean }
/** One change Mei made (or the user undid). at is RFC 3339. */
export interface MeiSettingChange { id: string; at: string; key: string; before?: unknown; after?: unknown; reason: string; undone?: boolean }

/** Scenes (P75, internal/scene): the states the project's app can be put in, from .melaio/scenes. */
export interface SceneParam { type: "string" | "number" | "boolean"; default?: string | number | boolean }
/** A layer or a step pointing at a recipe, with its parameters. */
export interface SceneUse { recipe: string; with?: Record<string, unknown> }
export interface SceneExtract { name: string; from: string; path?: string; regex?: string }
export interface SceneStack {
  compose?: { file: string; services?: string[] };
  app?: { run: string; service?: string };
  env?: Record<string, string>;
  ready?: Record<string, { port?: number; http?: string; health?: boolean }>;
  timeoutSec?: number;
}
/** One scene, what it extends merged in; name is its path under .melaio/scenes ("checkout/cart-3-items"), file is relative to the project. */
export interface Scene {
  name: string; file: string; title: string; extends?: string;
  params?: Record<string, SceneParam>; vars?: Record<string, string>;
  stack?: SceneStack; data?: SceneUse[];
  /** guest: `"actor": null`, a visitor who is not signed in. */
  actor?: string; guest?: boolean;
  mocks?: SceneMocks;
  at?: { url?: string; recipe?: string; with?: Record<string, unknown> };
}
/** One mock rule of a scene (US-P75.2.2): what it matches and what it answers. */
export interface SceneMock {
  name?: string;
  match: { method?: string; host?: string; path?: string; body?: string };
  respond?: { status?: number; headers?: Record<string, string>; body?: unknown; file?: string };
  passthrough?: boolean; delayMs?: number;
}
export interface SceneMocks { rules: SceneMock[]; strict?: boolean; clock?: { now?: string; frozen?: boolean } }
/** One answer to save as a mock (US-P75.2.2/AC4): the response's headers and body; cut = only the start of the body was kept. */
export interface SceneMockRecord { method: string; url: string; status: number; headers?: Record<string, string>; body?: string; base64?: boolean; cut?: boolean }
export interface SceneMocksReq { scene: string; records: SceneMockRecord[] }
export interface SceneMocksSaved { file: string; rules: string[]; bodies: string[] }
/** A request no rule matched where one had to (US-P75.2.2/AC5): leaving the stack under strict (browser), or reaching the mock service (server). */
export interface SceneUnmocked { side: "browser" | "server"; method: string; url: string; count: number; last: string }
/** What one open instance's mocks did (US-P75.2.2/AC8): each rule's matches, in the scene's order, and the unmocked requests. */
export interface SceneMockStat { instance: string; scene: string; url: string; strict?: boolean; rules: { id: string; hits: number }[]; unmocked: SceneUnmocked[] }
/** A recipe step: exactly one of its kinds. */
export interface SceneStep {
  name?: string;
  command?: { argv: string[]; in?: string };
  sql?: { db: string; query?: string; file?: string };
  beepost?: { run: string; profile?: string; extract?: SceneExtract[] };
  browser?: { flow?: string; steps?: unknown[]; extract?: SceneExtract[] };
  state?: { cookies?: { name: string; value: string; domain?: string; path?: string }[]; localStorage?: Record<string, string>; headers?: Record<string, string> };
  recipe?: SceneUse;
}
export interface SceneRecipe { name: string; file: string; params?: Record<string, SceneParam>; steps: SceneStep[] }
/** Why a file can't be used: the file, where in its JSON, the reason. */
export interface SceneProblem { file: string; path?: string; reason: string }
export interface SceneSet { scenes: Scene[]; recipes: Record<string, SceneRecipe>; problems?: SceneProblem[]; /** The project's actors by id (US-P75.3.2/AC4). */ actors?: Record<string, { name: string; profile?: string }> }
/** Opening a scene beside the Editor (US-P75.3.2): one layer's state, an open instance, its browser context and the pane showing it. */
export type SceneLayerName = "stack" | "data" | "mocks" | "actor" | "at";
export interface SceneLayerState { layer: SceneLayerName; state: "not started" | "started" | "ready" | "failed"; millis?: number; step?: string; why?: string; logs?: string }
export interface SceneInstance { id: string; repoId: string; scene: string; purpose: "dev" | "test" | "demo" | "security"; actor?: string; url: string; vars: Record<string, string>; layers: SceneLayerState[]; shared?: string; /** actor + at ran again after an app reload (AC5). */ restored?: boolean }
export interface SceneInstanceContext { instance: string; actor?: string; guest?: boolean; context: string; tab: string; url: string; port: number }
export interface ScenePane { instance: SceneInstance; context: SceneInstanceContext }
/** An open instance with what it uses (AC8): started is RFC 3339, cpu a percent, memory bytes. */
export interface SceneRunning extends SceneInstance { started: string; containers: number; cpu: number; memory: number; contexts: number }
/** A file of a draft; original "" = a new file. */
export interface SceneDraftFile { path: string; text: string; original: string }
/** A Beedesign frame linked to a scene (US-P75.3.3). */
export interface SceneFrame { design: string; designName: string; frame: string; frameName: string }
/** The "scene:proposal" event: the files an AI saved with scene_save, to Accept. */
export interface SceneProposal { repoId: string; conv: string; files: SceneDraftFile[]; why?: string }
/** The "scene" event: a layer's progress or the instance's life. */
export interface SceneEvent { instance: string; repoId?: string; scene: string; purpose: string; kind: "started" | "ready" | "failed" | "queued" | "ended" | "reloaded" | "restored"; layer?: SceneLayerName; at: string; millis?: number; step?: string; why?: string; logs?: string }
/** What one scene's data snapshots take on disk (US-P75.1.3/AC8); a snapshot shared by two scenes counts for both. */
export interface SceneUsage { scene: string; bytes: number; snapshots: number; used: string }
/** The snapshot budget (bytes), what all projects' snapshots take, and the share of each scene of this project. */
export interface SceneSnapshotUsage { limit: number; total: number; scenes: SceneUsage[] }
/** The SSH host a Remote conversation works on (Go core.ConvHost): its id, its name when it was picked and a hash of its address. */
export interface ConvHost { id: string; name: string; /** A hash of the address it led to when picked (never the address): a host now leading elsewhere is not this one. */ key: string }
/** What kind of stuck a Blocker is (Go specs.Block*, US-P79.1.1). */
export type BlockerKind = "blocked" | "cycle" | "missing-dep" | "bad-file" | "draft-spec" | "stale" | "ac-mismatch" | "no-report";
/** One root cause that keeps stories from moving (Go specs.Blocker): root is the story id, or the spec folder / file path; affected the stories it holds up through `after`, in run order. */
export interface Blocker { kind: BlockerKind; root: string; title?: string; path?: string; affected: string[]; evidence: string[]; steps: string[] }
/** One scan of the whole specs/ (Go core.SpecBlockerReport, US-P79.1.2): when it ran and its blockers, most stories held up first. */
export interface SpecBlockerReport { at: string; blockers: Blocker[] }
/** One numbered step to clear a blocker (Go core.SpecBlockerStep): what to do, and the action button it maps to ("" = none). */
export interface SpecBlockerStep { text: string; action?: "open" | "edit-note" | "set-status" | "approve-spec" | "run-story" | "rescan" | "" }
/** A blocker with its diagnosis (Go core.DiagnosedBlocker, US-P79.2.1): fallback = the AI gave none, steps are the scan's defaults. */
export interface DiagnosedBlocker extends Omit<Blocker, "steps"> { summary?: string; steps: SpecBlockerStep[]; fallback?: boolean }
/** A blocker scan with each blocker diagnosed (Go core.SpecBlockerDiagnosis); error: why the AI turn gave nothing usable;
 *  report: the project-relative markdown file it was written to (US-P79.3.3), reportError: why it couldn't be. */
export interface SpecBlockerDiagnosis { at: string; blockers: DiagnosedBlocker[]; error?: string; report?: string; reportError?: string }
