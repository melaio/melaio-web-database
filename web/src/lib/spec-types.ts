// Spec-driven development (Go: internal/specs): user stories, one US-*.md file
// each, grouped in spec folders.

export type SpecStatus = "todo" | "doing" | "review" | "done" | "blocked";
/** Status plus what follows from the dependencies: a todo story is ready or waiting. */
export type SpecState = "done" | "doing" | "review" | "blocked" | "ready" | "waiting";
/** A story's state as the UI says it: one set for the overview, the review and the session (US-P22.3.1 AC5). */
export const STATE_LABEL: Record<SpecState, string> = { done: "Done", doing: "In progress", review: "Review", blocked: "Blocked", ready: "Ready", waiting: "Waiting" };

/** A spec still being written (spec.md `status: draft`): its stories don't start until it is approved.
 *  No status, or any other, counts as approved, so older specs aren't blocked (US-P22.3.2 AC5; Go: Folder.Draft). */
export const isDraft = (f?: { status?: string }) => f?.status?.trim().toLowerCase() === "draft";
/** The hint on what a draft spec locks (Implement, Play all). */
export const APPROVE_FIRST = "Approve the spec first — a draft spec's stories don't start";
/** A story that waits only for its draft spec's approval: ready once the spec is approved. */
/** A draft spec that holds its stories back: not when the project's workflow took the block off its approval (US-P61.1.2; Go: Folder.DraftRuns). */
export const locked = (f?: { status?: string; draftRuns?: boolean }) => isDraft(f) && !f?.draftRuns;
export const gated = (s: SpecStory, f?: { status?: string; draftRuns?: boolean }) => s.state === "waiting" && !s.waits?.length && locked(f);

export interface SpecAC { id: string; text: string; done: boolean }

export interface SpecStory {
  id: string;
  title: string;
  path: string;
  folder: string;
  status: SpecStatus;
  fr?: string;
  persona?: string;
  priority?: string;
  after?: string[];
  touches?: string[];
  note?: string;
  /** A ticket in an outside tracker, as text (`ticket:`). */
  ticket?: string;
  /** Frontmatter keys Melaio doesn't read itself, by key: what the project's story template adds (US-P61.1.2). */
  extra?: Record<string, string>;
  /** The criteria of SpecDetail's set; a summary story leaves them out and only counts them. */
  ac?: SpecAC[];
  acDone: number;
  acAll: number;
  /** The story is archived: kept on disk but out of the way (summary only). */
  archived?: boolean;
  report?: string;
  modified: string;
  /** The story file's own mtime: pass it as `base` when writing the story. */
  mtime: string;
  state: SpecState;
  /** Dependencies not done yet. */
  waits?: string[];
  /** Position in the run order, from 1. */
  seq: number;
  /** Longest dependency chain inside its folder. */
  depth: number;
  /** Dependencies in other folders. */
  outside?: string[];
  /** The workflow preset the story follows (frontmatter `workflow:`, default story; P11). */
  workflow?: string;
  /** Where it stands: frontmatter `stage:`, else from its status. */
  stage?: StageVerb;
  /** The format of the file it was read from (Go: Story.Format); Spec Kit and Kiro are read only (P103). */
  format?: SpecFormat;
  /** A Kiro requirement's "**User Story:**" line (Go: Story.UserStory). */
  userStory?: string;
}

// ---------- workflow stages (Go: internal/core/workflows.go; doc purposes use them too) ----------

/** The five stages a task or a doc purpose goes through, in this order. */
export type StageVerb = "intend" | "plan" | "change" | "verify" | "review";
export const STAGE_VERBS: StageVerb[] = ["intend", "plan", "change", "verify", "review"];

export interface SpecCounts { total: number; done: number; doing: number; review: number; blocked: number; ready: number; waiting: number }

export interface SpecFolder {
  path: string;
  id?: string;
  title: string;
  status?: string;
  owner?: string;
  /** Where the feature is, from its stories (an old spec.md's `progress:` is not read). */
  state: SpecStatus;
  after?: string[];
  /** Statuses that count as a finished dependency here (spec.md `satisfied_by`); default done. */
  satisfiedBy?: string[];
  goal?: string;
  spec?: string;
  count: SpecCounts;
  /** The next ready story of this folder (none while the spec is a draft). */
  next?: string;
  acDone: number;
  acAll: number;
  ids: string[];
  /** The spec file's mtime: pass it as `base` when writing the spec. */
  specMtime?: string;
  /** Every story of the folder is archived. */
  archived?: boolean;
  /** A draft whose stories start anyway: the project's workflow took the block off its approval (US-P61.1.2). */
  draftRuns?: boolean;
  /** How the folder is written (Go: Folder.Format): melaio, or speckit / kiro read only (P103). */
  format?: SpecFormat;
  /** A Spec Kit or Kiro folder's documents (plan.md, design.md, tasks.md). */
  docs?: string[];
  /** The Spec Kit or Kiro folder this spec was converted from (spec.md `converted_from`, US-P103.3.1). */
  convertedFrom?: string;
  /** A Spec Kit or Kiro spec kept after converting: the Melaio spec made from it (AC5). */
  convertedTo?: string;
}

/** storyFields: the frontmatter keys the project's story template adds; the story form shows a field for each (US-P61.1.2). */
/** source: the outside task source the set came from ("jira"), read only (US-P91.3.2); none = Melaio's specs/. */
export interface SpecSet { folders: SpecFolder[]; stories: SpecStory[]; problems?: string[]; storyFields?: string[]; source?: string }

/** The set comes from an outside task source (Go: Set.Source): no write, its issues open in the tracker, Refresh reads it again. */
export const outside = (set?: { source?: string }) => !!set?.source && set.source !== "melaio";
const SOURCE_NAME: Record<string, string> = { jira: "Jira", melaio: "Melaio" };
/** A task source's name on its badge. */
export const sourceName = (p?: string) => (p && SOURCE_NAME[p]) || p || "Melaio";

/** How a spec is written (Go: specs.Format*, NFR-P103.4): Melaio's own, or read from GitHub Spec Kit or Kiro. */
export type SpecFormat = "melaio" | "speckit" | "kiro";
const FORMAT_NAME: Partial<Record<string, string>> = { speckit: "Spec Kit", kiro: "Kiro" };
/** A spec or story read from another SDD format (US-P103.2.1/AC1): the format's name on its badge; none for Melaio's own. */
export const foreignFormat = (x?: { format?: string }) => (x?.format ? FORMAT_NAME[x.format] : undefined);
/** Why a Spec Kit or Kiro spec's writes are off (AC2): Melaio reads it, never writes it (NFR-P103.1). */
export const foreignReadOnly = (name: string) => `${name} specs are read only here: convert the spec to Melaio's format to change a story's status, tick its criteria or Play all`;
/** What Melaio's format adds over a Spec Kit or Kiro spec (AC3). */
export const MELAIO_GAINS = "In Melaio's format every story has its own status, its criteria are ticked with evidence, and Play all runs the stories in order.";
/** Converting a Spec Kit or Kiro spec to Melaio's format (Go: specs.ConvertReq, US-P103.3.1): archive moves the original to the _archive/ beside it; none keeps it. */
export interface SpecConvertReq { folder: string; id?: string; archive?: boolean }
/** What converting would write (Go: specs.ConvertPlan), shown before anything is written (AC1). */
export interface SpecConvertPlan {
  source: string;
  format: SpecFormat;
  id: string;
  folder: string;
  /** spec.md, a US-*.md per story, design.md when the original has a plan or a design. */
  files: SpecDraftFile[];
  /** spec_check_draft's check of the draft; no problems = it can be written. */
  check: SpecDraftCheck;
  /** Each new story's status from tasks.md, by id. */
  statuses: Record<string, string>;
  /** The original's open questions, as unanswered Decisions lines. */
  decisions: string[];
  archivedTo?: string;
}
/** What ConvertSpec did: no paths when nothing was written (the plan's check says why). */
export interface SpecConverted { plan: SpecConvertPlan; paths: string[]; set: SpecSet }

/** The conversation a story's implementation runs in (Go: core.StoryRun). */
export interface StoryRun { storyId: string; convId: string; model: string; team: string }

/** The model or team a spec folder implements with (Go: core.SpecChoice), the fallback for its stories' own picks.
 *  branch: the branch its Implement runs on (US-P37.1.1) — a name, DIRECT_BRANCH, or "" when not asked yet.
 *  worktree/base: the spec's own worktree and the branch it started from (US-P37.4.1); "" = the repository. */
export interface SpecChoice { folder: string; model: string; team: string; branch: string; worktree?: string; base?: string; portBase?: number; fallback?: string }

/** Asks for a spec's own worktree (Go: core.SpecWorktreeReq); root, copy and setup come from Settings. */
export interface SpecWorktreeReq { folder: string; branch: string; base?: string; root?: string; copy?: string[]; setup?: string }
/** What making a spec's own worktree did (Go: core.SpecWorktree): what it copied, how much was uncommitted, the setup log. */
export interface SpecWorktree { worktree: string; branch: string; base: string; created: boolean; copied?: string[]; uncommitted?: number; untracked?: string[]; setupLog?: string; portBase?: number }
/** A spec's saved worktree as it is now: exists false when it was removed by hand (US-P37.4.1 AC6). */
export interface SpecWorktreeState { worktree: string; branch: string; base: string; exists: boolean }
/** One spec's worktree as it is now (Go: core.SpecWorktreeInfo, US-P37.4.2): uncommitted files, ahead/behind its base,
 *  merged or not, the files it changed; cleanable, or why it is kept. */
export interface SpecWorktreeInfo { folder: string; branch: string; worktree: string; base: string; portBase?: number; exists: boolean; dirty: number; ahead: number; behind: number; merged: boolean; changed?: string[]; /** files merging into the base would conflict on (git merge-tree) */ conflicts?: string[]; cleanable: boolean; why?: string }
/** Cleans up a spec's worktree; branch deletes its branch too (US-P37.4.2 AC2). */
export interface SpecWorktreeRemoveReq { folder: string; branch?: boolean }
export interface SpecWorktreeRemoved { worktree: string; branch: string; branchDeleted: boolean; note?: string }
/** Another spec's worktree sharing files with a story about to start (US-P37.4.2 AC3). */
export interface WorktreeOverlap { folder: string; branch: string; files: string[] }

/** This machine's marks on a spec folder, by its name — the last path segment, kept across archive moves (Go: core.SpecMark). */
export interface SpecMark { folder: string; pinned: boolean; /** unix ms, 0 = never */ opened: number }

/** One thing a stage's gate checks (Go: core.GateCheck): ac-ticked · status · run (an argv) · approved-by-user. */
export interface GateCheck { kind: string; status?: string; run?: string[]; /** seconds */ timeout?: number }
/** A stage of a workflow file (Go: core.Stage). gate: block · warn · none (older files: always = block, if-risk = warn). */
export interface WorkflowStage { id?: string; label?: string; purpose?: string; artefact: string; gate: string; path?: string; checks?: GateCheck[]; next?: string }
/** A workflow a conversation can follow (Go: core.Workflow). layer: builtin · pack · project. */
export interface WorkflowDef { id: string; name: string; description?: string; builtin?: boolean; file?: string; layer?: string; extends?: string; stages: WorkflowStage[] }
/** The repository's workflows, and the files left out with why (Go: core.WorkflowList). */
export interface WorkflowList { workflows: WorkflowDef[]; problems?: string[] }
/** A purpose as the chat's picker shows it (Go: core.PurposeInfo). picker false = set by where the conversation was opened (review). layer: builtin · pack · project. */
export interface PurposeInfo { id: string; name: string; description: string; picker: boolean; layer: string; /** The groups of Melaio's tools it works with (US-P23.10.2/AC5); a turn gets those of them the project has. */ tools?: string[]; /** The picker's heading it is listed under ("Creators"); none = at the list's top. */ group?: string }
/** The repository's purposes, the one a new conversation starts in, and the files left out with why (Go: core.PurposeList). */
export interface PurposeList { purposes: PurposeInfo[]; default: string; problems?: string[] }
/** Asks for one stage's gate; artefact is the stage's file, relative to the repository (Go: core.WorkflowGateReq). */
export interface WorkflowGateReq { workflow: string; stage: string; artefact?: string; approved?: boolean }
/** Asks for a stage's artefact file, with what fills its path and template (Go: core.StageArtefactReq). */
export interface StageArtefactReq { workflow: string; stage: string; id?: string; slug?: string; title?: string }
/** A stage's artefact: path "" = the stage has none here; exists = the file is there and text is empty (Go: core.StageArtefact). */
export interface StageArtefact { path: string; text?: string; exists?: boolean }
/** One check's outcome; detail says why it failed or holds a run's output (Go: core.GateCheckResult). */
export interface GateCheckResult { check: string; ok: boolean; detail?: string }
/** A gate after its checks ran. pass: the next stage may start; confirm: a check failed under warn (Go: core.GateResult). */
export interface GateResult { stage: string; mode: "block" | "warn" | "none"; checks: GateCheckResult[]; pass: boolean; confirm?: boolean }

/** Moves a spec folder to <specs dir>/_archive/ (git mv in a git repo). noDecision: don't write "Archived: <reason>" in its Decisions. */
export interface ArchiveSpecReq { folder: string; reason?: string; force?: boolean; noDecision?: boolean }
/** Archive refused without force: stories still in progress or in review — the error's cause (Go: specs.ActiveError). */
export interface SpecActive { active: true; folder: string; stories: string[] }

/** Which spec files changed (event "specs:changed"). */
export interface SpecsEvent { repoId: string; paths: string[] }

/** A whole spec Mei was asked to run (spec_run; Go: core.SpecRunStart): the model or team it
 *  implements with, and the fallback model the stories left continue with at a usage limit. */
export interface SpecRunStart { repoId: string; folder: string; model?: string; team?: string; fallback?: string; branch?: string }

/** One decision of a Play all run, with why (Go: core.SpecRunDecision; US-P102.1.2). kind: begin | start | wait | skip | pass | return | block | answer | done | stop, and the user's pause | resume | rerun | question with the Orchestrator's reply (US-P102.3.2). A decision about a story links to it: its file (path) and its conversation (US-P102.2.1/AC5). */
export interface SpecRunDecision { at: string; story?: string; path?: string; conversation?: string; kind: string; why: string }
/** A Play all run the core holds (Go: core.SpecRun; US-P102.1.2): the story it runs now, its conversation, the decisions so far. */
export interface SpecRun {
  id: string; repoId: string; folder: string; orchestrator: string;
  status: "running" | "done" | "stopped";
  story?: string; conversation?: string; why?: string;
  /** Stops once the story running ends its turn (US-P102.3.2/AC1). */
  pause?: boolean;
  /** Stories the user skipped in this run (AC2); next: the one sent to run again, started next (AC3). */
  skipped?: string[]; next?: string;
  decisions: SpecRunDecision[]; startedAt: string; updatedAt: string;
}

/** A cross review's verdict (US-P37.2.1; Go: core.SpecCrossReview). */
export type SpecVerdict = "ok" | "concerns" | "rethink";
/** The axis a finding speaks to: the idea, its feasibility, the product's vision, the risk — or, for a story's code, its quality and the AC it doesn't meet (US-P37.2.2). */
export type FindingAxis = "idea" | "feasibility" | "vision" | "risk" | "code-quality" | "ac";
export type FindingSeverity = "high" | "medium" | "low";

/** One thing a cross review says: its axis, how bad it is, where (file or story) and what to do. */
export interface SpecFinding { axis: FindingAxis; severity: FindingSeverity; where?: string; text: string; suggest?: string }

/** Another model's or team's read of a spec folder (Go: core.SpecCrossReview). Nothing in the spec changes. */
export interface SpecCrossReview {
  id: string;
  at: string;
  folder: string;
  providerId: string;
  model: string;
  team?: string;
  /** the story whose code was reviewed (US-P37.2.2) */
  story?: string;
  verdict?: SpecVerdict;
  summary?: string;
  findings?: SpecFinding[];
  costUsd?: number;
  turns?: number;
  /** the turn failed or gave no usable answer; the rest stays empty */
  error?: string;
  /** what the reviewer wrote when it was no JSON cross review, kept so the card shows it (US-P37.3.2 AC3) */
  raw?: string;
  /** the story changed no file, so no reviewer ran (US-P37.2.2) */
  noChanges?: boolean;
  /** the conversation the reviewer answered in, when it ran in one */
  convId?: string;
}

/** Asks for the prompt of a cross review run in a conversation: a folder, or a story's code (story set). */
export interface CrossReviewPromptReq { folder: string; story?: string; providerId: string; model: string; team?: string }
/** What the conversation sends, or — a story that changed nothing — the review already kept (Go: core.SpecCrossReviewPrompt). */
export interface CrossReviewPrompt { prompt?: string; review?: SpecCrossReview }
/** A conversation's answer to a cross review (Go: core.SpecCrossReviewAnswer). */
export interface CrossReviewAnswer extends CrossReviewPromptReq { convId?: string; text: string; stopped?: boolean; error?: string }

/** Cross review a folder with this model, or with this team's Lead (team set). */
export interface SpecCrossReviewReq { folder: string; providerId: string; model: string; team?: string }

/** Cross review the code a story changed (US-P37.2.2), with this model or this team's Lead. */
export interface StoryCrossReviewReq { folder: string; story: string; providerId: string; model: string; team?: string }

// `base` on every write: the file's mtime as read (SpecStory.mtime, SpecFolder.specMtime).
// A file changed since is not written; the call rejects with a SpecConflict as the error's cause.
export interface SpecStatusReq { path: string; base?: string; status: SpecStatus; note?: string }

/** The file changed on disk since it was read: what it holds now (Go: specs.ConflictError). */
export interface SpecConflict { conflict: true; path: string; mtime: string; content: string }

/** The story fields a form edits (Go: specs.StoryFields). `ac` replaces the criteria, numbered AC1…n; absent leaves them. */
export interface StoryFields {
  title: string;
  fr: string;
  persona?: string;
  priority?: string;
  after?: string[];
  touches?: string[];
  ticket?: string;
  /** The template's extra fields, by key: only the keys named are written (US-P61.1.2). */
  extra?: Record<string, string>;
  /** createStory: the "User story" paragraph. */
  story?: string;
  ac?: SpecAC[];
}

export interface SpecCreated { path: string; set: SpecSet }
export interface CreateSpecReq { id: string; title: string; goal?: string }
export interface CreateStoryReq { spec: string; fields: StoryFields }
export interface SaveStoryReq { path: string; base?: string; fields: StoryFields }
export interface ToggleACReq { path: string; base?: string; ac: string; done: boolean }
export interface SpecApprovalReq { path: string; base?: string; status: "draft" | "approved" }
export interface DecisionReq { path: string; base?: string; q: string; a: string; /** YYYY-MM-DD; today when absent. */ day?: string }
export interface RemoveDecisionReq { path: string; base?: string; line: string }

// ---------- a new spec from an idea (US-P11.3.3; Go: internal/specs/draft.go) ----------

/** story: spec.md and one US-*.md per story · light: one spec.md with the stories inside. */
export type SpecDocStyle = "story" | "light";
/** A file the AI proposed for the draft (not written yet). */
export interface SpecDraftFile { path: string; text: string }
/** What the core found checking a draft: no problems = within the limits. */
export interface SpecDraftCheck { folder?: string; id?: string; style: SpecDocStyle; stories: string[]; words: number; problems: string[] }

/** One story of a structured draft, as the AI returns it (Go: specs.DraftStory). */
export interface SpecDraftStory {
  title: string;
  fr: string;
  persona?: string;
  priority?: string;
  after?: string[];
  touches?: string[];
  ticket?: string;
  story?: string;
  ac: string[];
}
/** A spec drafted from an idea as structured data: Melaio renders the markdown itself (US-P22.3.4). */
export interface SpecDraft {
  id: string;
  title: string;
  goal?: string;
  outOfScope: string[];
  stories: SpecDraftStory[];
}
/** What CreateSpecDraft wrote, the check that let it, and the set it joined. */
export interface SpecDraftCreated { paths: string[]; check: SpecDraftCheck; set: SpecSet }

// ---------- the SDD guide installed into a repo (US-P22.6.2; Go: internal/core/repofiles.go, sddguide.go) ----------

/** create: the file is new · add: a section (with its marker) is appended · update: the marked section is rewritten · same: nothing to write. */
export type RepoFileAction = "create" | "add" | "update" | "same";
/** A file the SDD guide would write: what it holds now and after. `base` is its mtime at preview; a write refuses a file changed since. */
export interface RepoFileChange { path: string; action: RepoFileAction; before: string; after: string; base?: string }
/** A workflow the AI proposed (workflow_propose, US-P61.3.1; Go: core.WorkflowProposal): the files it would write, each with
 *  what the project has now, and the commands its gates run. Nothing is written until the user accepts it. */
export interface WorkflowProposal { id: string; why?: string; files: RepoFileChange[]; runs?: string[] }
/** A file the user chose to write. */
export interface RepoFilePick { path: string; base?: string }
