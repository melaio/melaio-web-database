// Core call layer. Inside Wails: Call.ByName("main.AppService.<Method>").
// Outside Wails (vite dev in a browser) or with VITE_MOCK=1: mock data so the UI
// works without the core. Detected by one Ping at startup (800 ms timeout),
// because @wailsio/runtime defines window._wails even outside Wails.
import { Call, Events } from "@wailsio/runtime";
// The Test workspace and editor tests are not part of this server; the API's
// signatures keep their names, without a module of their own.
type SecAccepted = any;
type SecAudit = any;
type SecHost = any;
type SecPlan = any;
type SecSurface = any;
type SecTraffic = any;
type TestHistory = any;
type TestHistResult = any;
type TestRunDetail = any;
type TestRunEvent = any;
type TestAffected = any;
type TestAffectedOpts = any;
type TestRunInfo = any;
type TestRunReq = any;
type TestFixLoop = any;
type TestSincePass = any;
type TestTree = any;
type TestCoverageInfo = any;
type TestGaps = any;
type TestSym = any;
import type { Account, AgentRecording, AIHarness, NetworkStatus, ProviderQuota, ProxyTest, SpecBlockerDiagnosis, SpecBlockerReport, VaultFolder, VaultTrashItem, VaultTrashRef, WebBrowser } from "./types";
import type { SceneActor, SceneDerived, SceneDraftFile, SceneEvent, SceneFrame, SceneMockStat, SceneMocksReq, SceneMocksSaved, ScenePane, SceneProposal, SceneRunning, SceneSet, SceneSnapshotUsage } from "./types";
import type {
  Task, TaskEvent, TaskRepoStatus, TaskResult, TaskCommit, SpecRef, SpecTask, RunConfig, RunConfigList, WatchCfg, WatchSuggestion, RunWatchEvent,
  BrowserEvent, BrowserInfo, BrowserLevel, BrowserMirror, BrowserTools, Breakpoint, DebugAction, DebugEvent, DebugScope, DebugSession, DebugStack, DebugTestReq, DebugThread, DebugVar, DlvInfo, JSDebugInfo,
  AIConfigInfo, CrewArea, CrewDossierEntry, AIFlowsRes, ProcDetails, ProcHit, ProcList, ProcPort, ProcWhy, Container, BeeRuntimeVM, DockerComposeFile, DockerContainer, DockerDetail, DockerHost, DockerImage, DockerNetwork, DockerPruned, DockerUsage, DockerVolume, LineReq, FileLines, LocalVersion, VaultEntry, VaultKind, VaultChange, VaultField, VaultTeam, VaultTeamRole, TeamMember, TeamInvite, VaultDevice, VaultSyncStatus, VaultKeyringState, VaultWaitingTeam, VaultConfirmedMember, VaultRotation, VaultTeamAutoConfirm, KeyInfo, KeyGenReq, KnownHost, TermLog, TermLogText, SSHHost, SSHReq, TermEvent, SFTPEvent, SFTPFile, SFTPListing, SFTPTransferReq, LocalListing, TermSession, CodeServer, CodeServerEvent, CodeSession, LanguagePack, LanguagePackState, MarketPlugin, PluginPreview, DocInfo, DocPayload, DocHit, DocSaveReq, DocRenameRes, RuleItem, RuleSet, RuleSetConfig, AssistJob, AssistReq, AssistAnswer, AssistEvent, BgOutput, ConvTurn, ConvView, AppGo, Attachment, AttachmentBlob, PickAttachmentsRes, KnowledgeDoc, KnowledgeRes, KnowledgeScope, AIChat, ConvBadge, HistoryQuery, HistoryPage, SavedOutput, CrewTeam, CrewExpert, Beebot, BeebotImport, BotChat, BotStatus, CrewRun, CrewCommandRes, CrewEvent, CrewChange, BusyItem, LocalModel, RuntimeCaps, ConvMode, Session, SessionNode, SessionSpawnReq, SessionLine, SessionMessage, SessionUpdate, WatchdogEvent, TaskStatus, MCPInfo, LooseFile, SheetBook, SheetEdit, ArchiveList, ArchiveExtract, OpenRequest, CreateMRReq, UpdateMRReq, MRDraft, CommitReq, HeadInfo, WorkStatus, WriteFileReq, AIStatus, BranchList, GrepReq, GrepRes, AIFlow, AINodeType, AIJob, AIReviewReq, AITestResult, AITools, BlameLinesReq, BlameReq, BlameRes, Comment, FileBlame, Commit, CommitDetail, DiffOptions, FileContent, FileDiff, FileRev, ForgeHost, ForgeCheck, SyncResult, RemoteCheck, GraphCommit,
  AIProvider, AIProviderSave, AIProviderTest, ProviderLogin, ModelList, ProviderModelsReq, ServiceInfo, DetectedCLI, ProbeReq, ProbeRes, EconomyPrefs, Product, Integration, IntegrationEntry, IntegrationSaveReq, TaskSource, DocSource, Note, AIUsageReq, AIUsageReport, AIUsageRun, FeatureReport, NativeBenchmark, GitOpReq, GitOpRes, CrewStartReq, Mention, MentionPayload, MentionSuggestReq, MentionSuggestion, Consult, ConsultReq, Translation, TranslateReq,
  LedgerNote, LedgerReport, LedgerReq, LedgerRun, LearnMeRes, LearnReq, MeiDelegate, MeiDelegateReq, MeiOneOnOneEvent, MeiSchedule, MeiSetting, MeiSettingChange, MeiVoiceChangeLine, MeiWatch, MeiWatchReq, MeiVoice, AgentState, AgentLaunch, AgentLaunchReq, AgentTerm, AgentTermRemoved, AgentTermReq, TermProc, RepoMapEvent, RepoMapReq, RepoMapRes, RepoMapStatus, SymbolSearchReq, SymbolSearchRes, ToolGroupEvidence,
  DeletePreview, DeleteRes, LogReq, MR, MRConflicts, MRMergeRes, MRMergeInfo, MergeMRReq, ResolveMRReq, CloneMRReq, CloneBranchReq, MRCommitList, MRFlowRes, MRFilter, OpenReviewReq, Repo, Review, SearchReq, Settings, SettingsPatch, SubmitReq, SubmitRes, TraceEvent, TraceEntry, TraceReq,
} from "./types";
import type { BeeCookie, BeeCookieEdit, BeeEvent, BeeGRPCDiscovery, BeeHistoryEntry, BeeItem, BeeKind, BeeResponse, BeeRunRecord, BeeSendReq, BeeIntercept, BeeInterceptEdit, BeeRule, BeeRules, BeeRuleSample, BeeRulesPreview, BeeScope, BeeTrafficEntry, BeeTrafficFilter, BeeTrafficList, BeeVersion } from "./types";
import type { BeeDesign, BeeDesignEdit, BeeDesignEvent, BeeDesignMeta, BeeDesignPatch, BeeDesignSaved, BeeTokenSet, D2Board, D2BoardEvent, D2BoardMeta, Beesketch, BeesketchEvent, BeesketchLibrary, BeesketchMeta, VizCheckOp, VizChecked } from "./types";
import type { DocRunProposal, FolderOpen, OpenWorkspaceReq, ProductFromWorkspace, RepoProposal, Workspace, WorkspaceEvent, WorkspaceHint, WorkspaceOpen } from "./types";
import type { ForgeNote } from "./types";
import type { BenchPlan, BenchReq, BenchTask, EfficiencyReport, EfficiencyReq, Experiment, ExperimentDecision, ExperimentReq, IngestStatus, Insight, InsightsReq, SetupChange, SetupTimeline, SetupTimelineReq } from "./types";
import type { DocAITemplates, DocAIStartReq, DocAIRun, DocAIActReq, DocAIPlan, DocAIPlanReq, DocAIStaleDoc, DocAIStyle } from "./docai-types";
import type { CHLogReq, CHLogRows, CHMonRows, CHTableStats, DBDashStats, DBLockRow, DBScriptReq, DBScriptRes, DBSession, DBTableSize } from "./types";
import type { DBAIReq, DBAIRes, DBAskEvent, DBBoard, DBBoardPeople, DBBoardRun, DBBoardSave, DBColRule, DBEditReq, DBExportReq, DBExportRes, DBHistoryEntry, DBInfo, DBPlan, DBResult, DBRowsReq, DBSavedScript, DBSchema, DBSchemaDiff, DBSchemaObject, DBSearchReq, DBSearchRes, DBStmt, DBSyncReq, DBTableDraft, DBTableInfo } from "./types";
import type { MyShare, ShareAccess, ShareCreateReq, ShareCreated, ShareOpened } from "./share";
import type { DBAnalyzeMaskReq, DBAnalyzeMaskRes, DBAnalyzeSeedReq, DBAnalyzeSeedRes, DBAnalyzeSubsetReq, DBAnalyzeSubsetRes, DBAnalyzeTransferReq, DBAnalyzeTransferRes, DBCompareReq, DBCompareRes, DBDumpReq, DBDumpRes, DBExportMaskReq, DBExportMaskRes, DBImportOpts, DBImportPreview, DBImportReq, DBImportRes, DBMaskKeyReq, DBMaskKeyRes, DBMaskPreview, DBOperationRun, DBPreviewMaskReq, DBPreviewSubsetReq, DBRecipe, DBRecipeFile, DBRecipeImportReq, DBRecipeImportRes, DBSeedExportReq, DBSeedPreview, DBStartOperationReq, DBSubsetPreview, DBTransferReq, DBTransferRes } from "./types";
import type { ESRequest, ESResponse, RedisCmdReq, RedisExecRes, RedisInfo, RedisKeyReq, RedisKeyValue, RedisScanReq, RedisScanRes, RedisSubState, RedisValue, S3Bucket, S3BucketList, S3CopyReq, S3DeleteReq, S3Drop, S3Event, S3ListReq, S3MetaReq, S3ObjectHead, S3ObjectList, S3Preview, S3PresignReq, S3RenameReq, S3TagsReq, S3TransferReq } from "./types";
import type { NetReport, NetReq, NetRoute } from "./types";
import type { KafkaACL, KafkaACLFilter, KafkaACLList, KafkaScramUser, KafkaScramReq, KafkaQuota, KafkaQuotaEntity, KafkaQuotaReq } from "./types";
import type { KafkaConnectCluster, KafkaConnectorInfo, KafkaConnectPlugin, KafkaConnectorSaveReq, KafkaConnectValidation, KafkaConnectActionReq, KafkaKsqlReq, KafkaKsqlResult, KafkaKsqlLists, KafkaKsqlStarted, KafkaRedpandaState, KafkaDebugBundle } from "./types";
import type { BrokerInfo, BrokerMessage, BrokerTailReq, BrokerTailState, KafkaCreateTopicReq, KafkaDeleteRecordsReq, KafkaExportReq, KafkaExportRes, KafkaGroup, KafkaGroupInfo, KafkaPublishReq, KafkaReadReq, KafkaReadRes, KafkaResetReq, KafkaEditOffsetsReq, KafkaOffsetPlan, KafkaDeleteOffsetsReq, KafkaTopicGroup, KafkaScanReq, KafkaClusterInfo, KafkaBrokerDetail, KafkaReassignReq, KafkaPartitionMove, KafkaReassignment, KafkaElection, KafkaMetricsReq, KafkaMetricsRes, KafkaSchemaCreateReq, KafkaSchemaDeleteReq, KafkaSchemaList, KafkaSchemaSubjectInfo, KafkaSchemaVersion, KafkaSerdeConfig, KafkaTopic, KafkaTopicInfo } from "./types";
import type { RabbitBinding, RabbitConnection, RabbitExchange, RabbitExchangeInfo, RabbitExchangeReq, RabbitGetReq, RabbitOverview, RabbitPublishReq, RabbitQueue, RabbitQueueInfo, RabbitQueueReq } from "./types";
import type { BrokerReadRes, NATSAccount, NATSBucket, NATSConsumer, NATSEntryRes, NATSKeys, NATSPublishReq, NATSReadReq, NATSReply, NATSStream } from "./types";
import type { CodeSearchRes, CodeSearchStatus, Experience, ExperienceReport, ExperienceReportReq, ExpStatus, KnowCopy, KnowHealth, KnowInboxEntry, KnowItem, KnowProposal, KnowProposeReq, KnowProposals, PreferencesRes, ProjectKnowledgeReq, ProjectKnowledgeRes, SaveKnowledgeReq, SaveKnowledgeRes, SavePreferenceReq, SavePreferenceRes } from "./types";
import type { CodeGraphReq, CodeGraphRes, CodeGraphStatus } from "./types";
import type { GateResult, StageArtefact, StageArtefactReq, WorkflowGateReq, WorkflowList, PurposeList, ArchiveSpecReq, SpecConvertPlan, SpecConvertReq, SpecConverted, CreateSpecReq, CreateStoryReq, DecisionReq, RemoveDecisionReq, RepoFileChange, RepoFilePick, SaveStoryReq, SpecApprovalReq, SpecChoice, SpecCreated, SpecCrossReview, SpecCrossReviewReq, CrossReviewPromptReq, CrossReviewPrompt, CrossReviewAnswer, SpecDraft, SpecDraftCheck, SpecDraftCreated, SpecDraftFile, SpecMark, SpecRun, SpecRunStart, SpecSet, SpecsEvent, SpecStatusReq, SpecWorktree, SpecWorktreeInfo, SpecWorktreeRemoved, SpecWorktreeRemoveReq, SpecWorktreeReq, SpecWorktreeState, StoryCrossReviewReq, StoryRun, ToggleACReq, WorktreeOverlap } from "./spec-types";
import type { FromTemplate, ImportedPage, PublishTarget, PagePublish, PageRef, PageTemplate } from "./pages-types";
import type { Backlink, NewPage, Page, PageHit, PageMeta, PageSearchReq, PageVersion, PageVersionDoc, PagesChange, PagesInfo, SavePageReq, SavePageRes, Space, SpacePatch, TreeItem } from "./pages-types";
import type { MeiUIReq, PluginEntry } from "./types";
import type { CheckDraft, CheckPack, CheckStat, CheckTry } from "./types";
import type { TermShell } from "./types";

export interface Api {
  ping(): Promise<string>;
  /** This boot's kernel plugin audit, in the core's order (US-P23.1.2). */
  pluginAudit(): Promise<PluginEntry[]>;
  // repos
  listRecentRepos(): Promise<Repo[]>;
  /** The project of the conversations outside any project (the Start screen's chat); never in listRecentRepos. */
  globalRepo(): Promise<Repo>;
  openRepo(path: string, lazy?: boolean): Promise<Repo>;
  activateRepo(id: string): Promise<Repo>;
  unloadRepo(id: string): Promise<Repo>;
  /** The folder picker (several folders at once): the projects it opened, and the folders that failed ("name: why"). */
  /** ⌘O: folders become projects; files come back in `files` for the plain editor; folders of repositories in `workspaces` (the open sheet asks). */
  pickRepo(): Promise<{ repos: Repo[]; files?: string[]; failed?: string[]; workspaces?: WorkspaceHint[] }>;
  /** A folder dropped / handed over by Finder: a remembered choice is replayed; a folder of repositories comes back as `hint` (nothing opened). */
  openFolder(path: string): Promise<FolderOpen>;
  /** What a folder holds (the open sheet; "Look deeper" = depth 3). */
  scanFolder(path: string, depth: number): Promise<WorkspaceHint>;
  /** Opens the sheet's choice and remembers it for the folder. */
  openWorkspace(req: OpenWorkspaceReq): Promise<WorkspaceOpen>;
  /** The remembered folders, the most recently opened first. */
  workspaces(): Promise<Workspace[]>;
  /** "Forget this folder": its next open shows the sheet again. */
  forgetWorkspace(id: string): Promise<void>;
  /** Rename or recolour a workspace (its chip's menu); "" keeps the field. */
  updateWorkspace(id: string, name: string, color: string): Promise<Workspace>;
  /** Starts an open workspace's folder watcher ("gm:workspace" events); returns what changed while it was closed (US-P6.2.2). */
  watchWorkspace(id: string): Promise<WorkspaceEvent[]>;
  /** Stops it: the workspace's group was closed. */
  unwatchWorkspace(id: string): Promise<void>;
  /** Adds a repository, ticked and registered lazily; outside the folder it is linked (US-P6.3.1). Also the "New repository in …" toast's Open. */
  addWorkspaceRepo(id: string, path: string): Promise<WorkspaceOpen>;
  /** The toast's Ignore: remembered unticked, not offered again (US-P6.2.2). */
  ignoreWorkspaceRepo(id: string, path: string): Promise<WorkspaceOpen>;
  /** "Clone from URL" (US-P6.3.1): into the workspace's folder as name ("" = from the URL), git's progress as "clone" events; then it joins lazily. */
  cloneIntoWorkspace(id: string, url: string, name: string): Promise<WorkspaceOpen>;
  /** Stops the clone running into the workspace; its half-made folder goes. */
  cancelWorkspaceClone(id: string): Promise<void>;
  /** A project tab dropped on a workspace's group (confirmed when it leaves another): it joins toId. */
  moveWorkspaceRepo(repoId: string, toId: string): Promise<WorkspaceOpen>;
  /** "Remove from Workspace": the membership only, its files untouched; unticked, re-scans don't bring it back. */
  removeWorkspaceRepo(id: string, repoId: string): Promise<Workspace>;
  /** AI-proposed repositories (US-P6.3.2): the cards waiting; Add clones or links (US-P6.3.1); Dismiss puts the target on the ignore list. */
  repoProposals(): Promise<RepoProposal[]>;
  acceptRepoProposal(id: string): Promise<WorkspaceOpen>;
  dismissRepoProposal(id: string): Promise<Workspace>;
  /** A new project card's Create (US-P6.4.2): the folder, git init, README.md with the brief; it joins the workspace or opens alone. */
  createNewProject(id: string, name: string, brief: string, role: string, product: boolean): Promise<WorkspaceOpen>;
  /** An Idea Brief's "Create POC repo" (US-P67.3.4/AC4): the new project card for convId, the brief as its brief; nothing is made before its Create. */
  proposeBriefProject(repoId: string, convId: string, name: string, brief: string): Promise<RepoProposal>;
  /** An Idea Brief saved as an artifact (US-P67.3.4/AC1): a Markdown file artifact. */
  saveBriefArtifact(repoId: string, name: string, md: string): Promise<import("./types").Artifact>;
  /** "Describe as Product…" (US-P6.2.3): makes the workspace's product (or returns the one it has). */
  describeWorkspaceAsProduct(id: string): Promise<ProductFromWorkspace>;
  /** The folder watcher's events. */
  onWorkspace(h: (e: WorkspaceEvent) => void): Promise<() => void>;
  pickFolder(title: string): Promise<string>;
  cloneRepo(url: string, parentDir: string): Promise<Repo>;
  removeRecentRepo(id: string): Promise<void>;
  /** Missing project id's folder is now at path (renamed, moved): it keeps its ID and setup. */
  relinkRepo(id: string, path: string): Promise<Repo>;
  setRepoAlias(id: string, alias: string): Promise<Repo>;
  /** Where a project in no product reads its SDD tasks and docs (P91); none = Melaio. A product's choice wins over it. */
  setRepoSources(id: string, task?: TaskSource, doc?: DocSource): Promise<Repo>;
  /** The ids of the projects whose repository is, as the forge names it now, host/path (renamed or moved since cloned). */
  mrLinkRepos(host: string, path: string): Promise<string[]>;
  checkout(repoId: string, branch: string): Promise<Repo>;
  branches(repoId: string): Promise<BranchList>;
  /** origin's default branch (origin/HEAD), else main / master (US-P37.4.1 AC1). */
  defaultBranch(repoId: string): Promise<string>;
  createBranch(repoId: string, name: string, from: string): Promise<Repo>;
  aiStatus(refresh: boolean): Promise<AIStatus>;
  syncRepo(repoId: string): Promise<SyncResult>;
  // forge hosts
  listForgeHosts(): Promise<ForgeHost[]>;
  addForgeHost(h: Partial<ForgeHost>, token: string): Promise<ForgeHost>;
  removeForgeHost(id: string): Promise<void>;
  /** Asks the forge's API who the saved token belongs to. */
  checkForgeHost(id: string): Promise<ForgeCheck>;
  // reviews
  listMRs(repoId: string, filter: MRFilter): Promise<MR[]>;
  openReview(repoId: string, req: OpenReviewReq): Promise<Review>;
  /** Files that would conflict when the MR merges into its target (fetches the target, computed locally). */
  mrConflicts(repoId: string, mrId: string): Promise<MRConflicts>;
  /** Checks out the MR's source branch and merges its target into it; stops on conflicts. Never pushes. */
  resolveMRLocally(repoId: string, mrId: string): Promise<MRMergeRes>;
  /** "Resolve locally" with a strategy (update the source, a new branch, or a merge preview); stops on conflicts, never pushes. */
  resolveMR(repoId: string, mrId: string, req: ResolveMRReq): Promise<MRFlowRes>;
  /** Applies an MR onto another target on a new branch (cherry-pick or merge); stops on conflicts, never pushes. */
  cloneMR(repoId: string, mrId: string, req: CloneMRReq): Promise<MRFlowRes>;
  /** The MR's commits, oldest first (the forge's list, else the git range). */
  mrCommits(repoId: string, mrId: string): Promise<MRCommitList>;
  /** CloneMR without a merge request: applies one branch onto another target on a new branch; stops on conflicts, never pushes. */
  cloneBranch(repoId: string, req: CloneBranchReq): Promise<MRFlowRes>;
  /** What `source` has that `target` doesn't, oldest first (branch-to-branch equivalent of mrCommits). */
  branchCommits(repoId: string, source: string, target: string): Promise<MRCommitList>;
  /** Pushes one branch to origin and sets its upstream — never forced. */
  pushBranch(repoId: string, branch: string): Promise<void>;
  /** `signal` (diff, grep, log): aborting it cancels the call in the core too (the git process stops). */
  diff(repoId: string, reviewId: string, o: DiffOptions, signal?: AbortSignal): Promise<FileDiff[]>;
  /** One file of the review, e.g. with more context ("Show more context" / "Show whole file"). */
  diffOne(repoId: string, reviewId: string, path: string, o: DiffOptions): Promise<FileDiff>;
  diffBlame(repoId: string, reviewId: string, reqs: BlameLinesReq[]): Promise<FileBlame[]>;
  fingerprint(repoId: string): Promise<string>;
  markViewed(repoId: string, reviewId: string, path: string, viewed: boolean): Promise<void>;
  listComments(repoId: string, reviewId: string): Promise<Comment[]>;
  /** Every local scan note of one file, from all Source scopes (`source:*`) and Changes (`changes:`); each keeps its reviewId. */
  sourceNotes(repoId: string, path: string): Promise<Comment[]>;
  upsertComment(repoId: string, c: Partial<Comment>): Promise<Comment>;
  deleteComment(repoId: string, reviewId: string, id: string): Promise<void>;
  /** Links a scan note to the conversation that discusses it (US-P70.2.1); returns the updated note. */
  setSourceNoteConv(repoId: string, reviewId: string, noteId: string, convId: string): Promise<Comment>;
  setSourceNoteFix(repoId: string, reviewId: string, noteId: string, fix: "" | "fixing" | "fixed"): Promise<Comment>;
  resolveThread(repoId: string, reviewId: string, threadId: string, resolved: boolean): Promise<void>;
  submitReview(repoId: string, req: SubmitReq): Promise<SubmitRes>;
  exportNotes(repoId: string, reviewId: string): Promise<string>;
  saveNotes(repoId: string, reviewId: string): Promise<string>;
  // history
  listFiles(repoId: string): Promise<string[]>;
  /** What listFiles leaves out — git-ignored files, "dir/" for a wholly ignored folder — shown dimmed in the tree. */
  listIgnored(repoId: string): Promise<string[]>;
  /** One folder's entries (paths from the project root, "name/" for folders): an ignored folder opened in the tree. */
  listDir(repoId: string, rel: string): Promise<string[]>;
  cachedMRs(repoId: string, filter: MRFilter): Promise<MR[]>;
  /** The new MR form's draft; issue (the task's, US-P11.1.5/AC3) is a line of the description. */
  mrDraft(repoId: string, source: string, target: string, issue?: string): Promise<MRDraft>;
  createMR(repoId: string, req: CreateMRReq): Promise<MR>;
  updateMR(repoId: string, req: UpdateMRReq): Promise<MR>;
  /** Who approved the merge request and whether you may merge it. */
  mrMergeInfo(repoId: string, mrId: string): Promise<MRMergeInfo>;
  /** Merges it on the forge (you clicked Merge); refused when its head moved since you looked. */
  mergeMR(repoId: string, req: MergeMRReq): Promise<MR>;
  grep(repoId: string, req: GrepReq, signal?: AbortSignal): Promise<GrepRes>;
  readFile(repoId: string, rev: string, path: string): Promise<FileContent>;
  writeFile(repoId: string, req: WriteFileReq): Promise<FileContent>;
  status(repoId: string): Promise<WorkStatus>;
  stage(repoId: string, paths: string[]): Promise<void>;
  unstage(repoId: string, paths: string[]): Promise<void>;
  discard(repoId: string, paths: string[]): Promise<void>;
  commit(repoId: string, req: CommitReq): Promise<HeadInfo>;
  push(repoId: string, force: boolean): Promise<string>;
  stash(repoId: string, message: string): Promise<void>;
  startAssist(repoId: string, req: AssistReq): Promise<AssistJob>;
  /** Stores a file pasted / dropped into an AI composer (data: base64). */
  saveAttachment(name: string, mime: string, data: string): Promise<Attachment>;
  /** The native open panel: the chosen files are stored as attachments. */
  pickAttachments(): Promise<PickAttachmentsRes>;
  attachmentData(id: string): Promise<AttachmentBlob>;
  deleteAttachment(id: string): Promise<void>;
  /** An artifact card's Download (US-P28.2.1): the save dialog, the artifact's name the default, then its bytes
   *  copied there. "" = cancelled; fails "…no longer available" when its bytes are gone. */
  saveArtifactAs(id: string): Promise<string>;
  /** An artifact card's Open for a type Melaio has no viewer for (US-P28.2.2/AC4): the file in the OS's app for it. */
  openArtifact(id: string): Promise<void>;
  /** A file artifact's bytes (base64) for its viewer in the split view (US-P28.2.2); fails "…no longer available"
   *  when they are gone, "…too large…" over 20 MB. */
  artifactData(id: string): Promise<string>;
  // knowledge: documents of a Beework task (scope "task") or a project ("repo") the AI consults
  knowledge(scope: KnowledgeScope, owner: string): Promise<KnowledgeDoc[]>;
  /** The native open panel (several files): adds the chosen documents. */
  pickKnowledge(scope: KnowledgeScope, owner: string): Promise<KnowledgeRes>;
  /** Adds files by path (a native drop from Finder). */
  addKnowledge(scope: KnowledgeScope, owner: string, paths: string[]): Promise<KnowledgeRes>;
  /** Adds a document dropped or pasted into the list (data: base64). */
  addKnowledgeData(scope: KnowledgeScope, owner: string, name: string, data: string): Promise<KnowledgeDoc>;
  /** Saves the name, the "when to use" note and the mode. */
  updateKnowledge(d: KnowledgeDoc): Promise<KnowledgeDoc>;
  deleteKnowledge(scope: KnowledgeScope, owner: string, id: string): Promise<void>;
  /** A document's text for the preview drawer (the first 2 MB). */
  readKnowledge(scope: KnowledgeScope, owner: string, id: string): Promise<FileContent>;
  /** Shows the document in Finder, or (open) opens it with its default app. */
  revealKnowledge(scope: KnowledgeScope, owner: string, id: string, open: boolean): Promise<void>;
  /** Scenes (US-P75.1.1): the project's scenes and recipes (.melaio/scenes) and the files that can't be used. */
  scenes(repoId: string): Promise<SceneSet>;
  /** The disk the scenes' data snapshots take (US-P75.1.3/AC8), against the limit. */
  sceneSnapshots(repoId: string): Promise<SceneSnapshotUsage>;
  /** Saves answers seen in traffic as a scene's mock rules; the core masks secrets and writes the bodies to files (US-P75.2.2/AC4). */
  sceneMocksFromTraffic(repoId: string, req: SceneMocksReq): Promise<SceneMocksSaved>;
  /** What the mocks of the project's open scene instances matched, and the requests none did (US-P75.2.2/AC5, AC8). */
  sceneMockStats(repoId: string): Promise<SceneMockStat[]>;
  /** The person finished a scene's manual step in the pane: the core goes on (US-P75.2.1/AC5). */
  sceneActorContinue(instanceId: string): Promise<void>;
  sceneActorUp(instanceId: string, actor: string): Promise<SceneActor>;
  /** Opens (or reuses) the scene's dev instance and shows the actor's tab in the project's pane (US-P75.3.2); layer progress arrives as "scene" events. */
  sceneOpen(repoId: string, name: string, params: Record<string, unknown>, actor: string): Promise<ScenePane>;
  sceneSetActor(instanceId: string, actor: string): Promise<ScenePane>;
  sceneSetParams(instanceId: string, params: Record<string, unknown>): Promise<ScenePane>;
  sceneResetLayer(instanceId: string, layer: "data" | "at"): Promise<ScenePane>;
  sceneEnd(instanceId: string): Promise<void>;
  sceneStopRepo(repoId: string): Promise<void>;
  sceneInstances(repoId: string): Promise<SceneRunning[]>;
  /** The scene a file pins ("" none). */
  sceneFor(repoId: string, path: string): Promise<string>;
  sceneSaveAs(instanceId: string, name: string, steps: boolean): Promise<SceneDraftFile[]>;
  onScene(handler: (e: SceneEvent) => void): () => void;
  /** The AI saved scene files (scene_save): they arrive as a proposal (US-P75.3.3/AC4). */
  onSceneProposal(handler: (e: SceneProposal) => void): () => void;
  /** Links a Beedesign frame to a scene ("" unlinks); the saved design (US-P75.3.3/AC6). */
  setBeeFrameScene(repoId: string, designId: string, frameId: string, scene: string): Promise<BeeDesign>;
  /** The frames linked to a scene. */
  sceneFrames(repoId: string, scene: string): Promise<SceneFrame[]>;
  /** The prompt of "Implement this frame" (AC7): the core writes the words. */
  beeFrameImplementPrompt(repoId: string, designId: string, frameId: string): Promise<string>;
  /** The prompt of "New scene with AI" (AC9). */
  sceneNewPrompt(repoId: string): Promise<string>;
  /** A Beepost flow proposed from the last manual step's traffic; saves and runs nothing (US-P75.2.1/AC6). */
  sceneDeriveActor(instanceId: string): Promise<SceneDerived>;
  /** Previews: a file's bytes (an image, an HTML page), at most 20 MB — a document's original, a project file (working tree), a loose file. */
  knowledgeData(scope: KnowledgeScope, owner: string, id: string): Promise<AttachmentBlob>;
  fileData(repoId: string, path: string): Promise<AttachmentBlob>;
  looseFileData(path: string): Promise<AttachmentBlob>;
  assistJob(repoId: string, jobId: string): Promise<AssistJob>;
  cancelAssist(repoId: string, jobId: string): Promise<void>;
  /** Answers a question / permission request the running assistant waits on. */
  answerAssist(repoId: string, jobId: string, askId: string, ans: AssistAnswer): Promise<void>;
  /** Delegate (US-P32.3.2): Mei answers the asks waiting on the user in this conversation, or in every conversation. */
  setMeiDelegate(req: MeiDelegateReq): Promise<MeiDelegate>;
  /** Takes back one of Mei's decisions for the conversation's later turns. */
  undoMeiDecision(repoId: string, convId: string, id: string): Promise<void>;
  /** A read-only second opinion from the model tagged in a message (US-P26.2.2). */
  consultAsk(req: ConsultReq): Promise<Consult>;
  /** Translates a selected passage through the backend's Translator (US-P30.1.1). */
  translate(req: TranslateReq): Promise<Translation>;
  /** Sends a message into a running turn (Claude Code takes it mid-turn); false: send it as the next turn. */
  steerAssist(repoId: string, jobId: string, steerId: string, text: string): Promise<boolean>;
  /** Stops one background task of a running turn (US-P47.1.1); rejects when its CLI can't stop it. */
  killBgTask(repoId: string, jobId: string, taskId: string): Promise<void>;
  /** A background task's output from the window's own offset (-1: its tail) — the agent's reading is not moved (US-P47.1.2). */
  bgTaskOutput(repoId: string, jobId: string, taskId: string, from: number): Promise<BgOutput>;
  /** A turn's background tasks changed (pushed by the backend, US-P47.1.1). */
  onAssist(h: (e: AssistEvent) => void): () => void;
  /** A conversation's session as the core keeps it. */
  assistConv(repoId: string, convId: string): Promise<ConvView>;
  /** A finished turn's trace as it was saved (US-P24.2.4); empty when the debug mode was off. */
  assistTrace(repoId: string, convId: string, turn: string): Promise<TraceEvent[]>;
  /** A finished turn as the scenario "Save as agent test" writes (US-P74.2.2), from its saved trace. */
  draftAgentTest(repoId: string, convId: string, turn: string): Promise<AgentRecording>;
  /** Writes it as .melaio/tests/agent/<name>.json; a scenario of that name stays. */
  saveAgentTest(repoId: string, convId: string, turn: string, name: string): Promise<AgentRecording>;
  /** Starts the conversation's next turn in a fresh session: clear carries nothing, the other reasons the core's digest. */
  leaveAssist(repoId: string, convId: string, reason: "clear" | "account" | "context" | "lost" | "manual" | "cache" | "mode" | "stage"): Promise<ConvView>;
  /** Gives the new conversation `to` the core's digest of `from` as the hand-over its first turn carries; `from` is not changed (US-P23.10.2).
   *  purpose is what `to` is for, why the reason the card gave: the summary is written for that work. */
  carryAssist(repoId: string, from: string, to: string, purpose?: string, why?: string): Promise<ConvView>;
  /** After a usage limit: the core sends the conversation's last message again at `at` (ISO); "" cancels. */
  scheduleAssist(repoId: string, convId: string, at: string): Promise<ConvView>;
  /** A chat turn the core started by itself — Mei's message, a scheduled retry (US-P55.3.1): the app follows it. */
  onAssistTurn(h: (t: ConvTurn) => void): () => void;
  /** Forge events the conversation holding their MR only observes (US-P49.2.1/AC2): one line each, with "Send to agent". */
  onForgeNote(h: (n: ForgeNote) => void): () => void;
  /** "Send to agent" on a forge event's line: the core hands it to the agent of its MR's owner (US-P49.2.1/AC3). */
  forgeSend(note: ForgeNote): Promise<void>;
  /** Takes back the conversation's permission to read the project's past conversations (its tab closed, or revoked). */
  revokeHistory(repoId: string, convId: string): Promise<void>;
  /** Kills a closed conversation's background jobs (job_run, US-P47.2.1). */
  closeConvJobs(repoId: string, convId: string): Promise<void>;
  /** Whether a background job's notice wakes the idle conversation ("wakeup") or waits for its next turn ("quiet", US-P47.2.2/AC3). */
  setJobWake(repoId: string, convId: string, mode: "wakeup" | "quiet"): Promise<ConvView>;
  /** Saved conversations of a project, newest first, without their content; `query` matches title and content. */
  aiChats(repoId: string, query: string): Promise<AIChat[]>;
  /** Shared project/task conversation history query; filters run before pagination. */
  convHistory(query: HistoryQuery): Promise<HistoryPage>;
  aiChat(repoId: string, id: string): Promise<AIChat>;
  saveAIChat(repoId: string, chat: AIChat): Promise<void>;
  renameAIChat(repoId: string, id: string, title: string): Promise<void>;
  deleteAIChat(repoId: string, id: string): Promise<void>;
  /** Mei's own conversations, app-wide: no project needed (US-P42.1.1); repoId is "". */
  meiChats(query: string): Promise<AIChat[]>;
  meiChat(id: string): Promise<AIChat>;
  saveMeiChat(chat: AIChat): Promise<void>;
  renameMeiChat(id: string, title: string): Promise<void>;
  deleteMeiChat(id: string): Promise<void>;
  /** The user's conversation badges (label + color), oldest first. */
  badges(): Promise<ConvBadge[]>;
  /** Creates a badge (ID "") or renames / recolors one. */
  saveBadge(b: ConvBadge): Promise<ConvBadge>;
  /** Deletes a badge and takes it off every conversation. */
  deleteBadge(id: string): Promise<void>;
  /** Every conversation's badges, by conversation id. */
  convBadges(): Promise<Record<string, string[]>>;
  /** Puts a badge on a conversation (on) or takes it off. */
  setConvBadge(convId: string, badgeId: string, on: boolean): Promise<void>;
  /** A conversation's saved outputs (answers saved to a repo or as docs), by its id: a project chat's, a team run's. */
  convOutputs(convId: string): Promise<SavedOutput[]>;
  addConvOutput(convId: string, o: SavedOutput): Promise<SavedOutput[]>;
  removeConvOutput(convId: string, id: string): Promise<SavedOutput[]>;
  /** Files the outputs kept in localStorage before (a:<repo>:<chat>, l:<task>:<run>) on their conversations; says how many. */
  importConvOutputs(legacy: Record<string, SavedOutput[]>): Promise<number>;
  /** A "path:line" from terminal output → a project path, or an absolute one outside it (a Go dependency…). */
  resolveSource(repoId: string, dir: string, path: string, hint: string): Promise<string>;
  runConfigs(repoId: string): Promise<RunConfigList>;
  saveRunConfig(repoId: string, c: Partial<RunConfig>): Promise<RunConfig>;
  deleteRunConfig(repoId: string, id: string): Promise<void>;
  setRunDefault(repoId: string, kind: "start" | "test", id: string): Promise<void>;
  /** Watch settings of a configuration (detected ones too), kept in .melaio/run.json. */
  setRunWatch(repoId: string, id: string, w: WatchCfg): Promise<void>;
  /** What turning watch on starts from (defaults, .air.toml / nodemon settings; whether the command already watches). */
  suggestWatch(repoId: string, id: string): Promise<WatchSuggestion>;
  /** Runs a configuration under watch as a terminal session (termWrite / termResize / termClose take its id). */
  runWatchStart(repoId: string, configId: string, cols: number, rows: number): Promise<TermSession>;
  /** Rebuild and restart a watched run now. */
  runWatchRestart(id: string): Promise<void>;
  onRunWatch(handler: (e: RunWatchEvent) => void): () => void;
  // Debugger (Go, Delve): a debug session is a watched run's terminal session under dlv.
  debugStart(repoId: string, configId: string, cols: number, rows: number): Promise<TermSession>;
  /** Debugs Go tests of one package (go test -c, then the test binary with -test.run). */
  debugTestStart(repoId: string, req: DebugTestReq, cols: number, rows: number): Promise<TermSession>;
  /** Debugs the project's page: js-debug attaches to the browser Melaio runs for it (US-P33.2.3). */
  debugBrowser(repoId: string): Promise<string>;
  debugControl(id: string, action: DebugAction, threadId?: number): Promise<void>;
  debugThreads(id: string): Promise<DebugThread[]>;
  debugStack(id: string, threadId: number, start: number, levels: number): Promise<DebugStack>;
  debugScopes(id: string, frameId: number): Promise<DebugScope[]>;
  debugVariables(id: string, ref: number): Promise<DebugVar[]>;
  debugEvaluate(id: string, expr: string, frameId: number, context: "watch" | "repl" | "hover"): Promise<DebugVar>;
  /** Mutes (or unmutes) every breakpoint of a project for its debug sessions; the breakpoints are kept. */
  setBreakpointsMuted(repoId: string, muted: boolean): Promise<void>;
  debugSessions(): Promise<DebugSession[]>;
  onDebug(handler: (e: DebugEvent) => void): () => void;
  /** A project's breakpoints: repo-relative file → breakpoints. */
  breakpoints(repoId: string): Promise<Record<string, Breakpoint[]>>;
  /** Replaces one file's breakpoints (saved, and sent to live debug sessions); returns them normalized. */
  setBreakpoints(repoId: string, file: string, bps: Breakpoint[]): Promise<Breakpoint[]>;
  dlvInfo(): Promise<DlvInfo>;
  /** js-debug (Node): installed or not; re-download replaces the cached copy (progress goes nowhere: it is quick). */
  jsDebugInfo(): Promise<JSDebugInfo>;
  jsDebugRedownload(): Promise<JSDebugInfo>;
  /** Browser pane (P33): opens the project's Chrome, Chromium or Edge, or reuses it; with none found, `tried` lists the paths (US-P33.1.1/AC3). */
  openBrowser(repoId: string): Promise<BrowserInfo>;
  browserSession(repoId: string): Promise<BrowserInfo>;
  /** Chrome of Melaio, Settings › AI › Web (US-P85.1.2/AC2): the browser it runs or would run; none found, `tried` lists the paths. Starts nothing. */
  webBrowserInfo(): Promise<WebBrowser>;
  /** Starts Chrome of Melaio when it isn't running and brings its window up, windowState normal (US-P85.1.2/AC3). */
  openWebBrowser(): Promise<WebBrowser>;
  /** Closes Chrome of Melaio and deletes its profile (_web); the Browser pane's profiles stay (US-P85.1.2/AC4). */
  resetWebBrowser(): Promise<void>;
  /** The project's browser tool level and auto-raise flag, each level's cost and, with conv, its own level (US-P38.1.2). */
  browserTools(repoId: string, conv?: string): Promise<BrowserTools>;
  setBrowserTools(repoId: string, level: BrowserLevel, autoRaise: boolean): Promise<BrowserTools>;
  /** One conversation's own level from its next turn; "" = back to the project's. */
  setConvBrowserLevel(repoId: string, conv: string, level: BrowserLevel | ""): Promise<BrowserTools>;
  /** The project's newest Deep-level browser session as one self-contained HTML file; its path (US-P38.3.2/AC4). */
  browserTraceExport(repoId: string): Promise<string>;
  closeBrowser(repoId: string): Promise<void>;
  /** The file picker for the browser to open; "" = cancelled. */
  pickBrowser(): Promise<string>;
  /** The project's browser went away on its own (US-P33.1.1/AC5). */
  onBrowser(handler: (e: BrowserEvent) => void): () => void;
  /** The loopback WebSocket the pane draws a project's tab through (US-P33.1.2, NFR-P33.2). */
  browserMirror(repoId: string): Promise<BrowserMirror>;
  // Beework (tasks across repositories)
  tasks(): Promise<Task[]>;
  saveTask(t: Partial<Task>): Promise<Task>;
  deleteTask(id: string): Promise<void>;
  /** Board: puts a task in a column, before `before` ("" = at the end). */
  moveTask(id: string, status: TaskStatus, before: string): Promise<Task>;
  /** Answers an AI's "is it done?" (accept → Done). */
  resolveDone(id: string, accept: boolean): Promise<Task>;
  mcpInfo(): Promise<MCPInfo>;
  setMCP(enabled: boolean, rotate: boolean): Promise<MCPInfo>;
  taskEvent(id: string, e: Partial<TaskEvent>): Promise<Task>;
  taskStatus(id: string): Promise<TaskRepoStatus[]>;
  taskSwitch(id: string, repoIds: string[]): Promise<TaskResult[]>;
  taskSync(id: string, repoIds: string[]): Promise<TaskResult[]>;
  taskCommit(id: string, commits: TaskCommit[]): Promise<TaskResult[]>;
  taskPush(id: string, repoIds: string[]): Promise<TaskResult[]>;
  /** Sets the specs (and stories) a task works on, by id; [] detaches them (US-P22.5.1). */
  setTaskSpecs(id: string, specs: SpecRef[]): Promise<Task>;
  /** The tasks that reference a spec, for the spec's screen (US-P22.5.1 AC4). */
  specTasks(repoId: string, specId: string): Promise<SpecTask[]>;
  // Agent Builder
  crewTeams(): Promise<CrewTeam[]>;
  saveCrewTeam(t: CrewTeam): Promise<CrewTeam>;
  crewExperts(): Promise<CrewExpert[]>;
  saveCrewExpert(e: CrewExpert): Promise<CrewExpert>;
  deleteCrewExpert(id: string): Promise<void>;
  /** .beebot files (US-P90.3.1): a bot (an expert) or a hive (a team) as JSON; a preview writes nothing, an import makes new ids. */
  exportBot(expertId: string): Promise<string>;
  exportHive(teamId: string): Promise<string>;
  previewBeebot(data: string): Promise<Beebot>;
  importBeebot(data: string): Promise<BeebotImport>;
  /** A bot's own chat (US-P90.4.1): its one thread (created on first open); a message starts its turn in the background
   *  (poll botChat while busy); asks are answered here; a lesson from the chat goes into the expert's lessons. */
  botChat(expertId: string): Promise<BotChat>;
  sendBotMessage(expertId: string, text: string): Promise<BotChat>;
  answerBotAsk(expertId: string, askId: string, ans: AssistAnswer): Promise<void>;
  stopBot(expertId: string): Promise<void>;
  learnBotLesson(expertId: string, rule: string): Promise<CrewExpert>;
  /** Every bot's status and track record for the Hive (US-P90.4.2). */
  botStatuses(): Promise<BotStatus[]>;
  /** An expert's work log, oldest first, and removing one line of it (US-P64.1.1). */
  crewDossier(expertId: string): Promise<CrewDossierEntry[]>;
  deleteCrewDossierEntry(expertId: string, entryId: string): Promise<void>;
  /** An expert's track record by area, derived from its work log (US-P64.2.1/AC7). */
  crewAreas(expertId: string): Promise<CrewArea[]>;
  /** Accepts a candidate lesson (a sleep merge supersedes its targets, a remove deletes them) and returns the fresh expert (US-P64.1.2/3). */
  acceptCrewLesson(expertId: string, rule: string): Promise<CrewExpert>;
  /** The user rejected or reverted a team's change to a file; `run` is the run key taskId#thread (US-P64.1.2). */
  crewCorrection(run: string, repoId: string, path: string): Promise<void>;
  deleteCrewTeam(teamId: string): Promise<void>;
  setDefaultCrewTeam(teamId: string): Promise<void>;
  setTaskCrewTeam(taskId: string, teamId: string): Promise<Task>;
  /** Makes a task follow a workflow at a stage, moves it to another stage, or stops (null) — US-P61.2.1. */
  setTaskWorkflow(taskId: string, follows: { id: string; stage: string } | null): Promise<Task>;
  recentCrewRuns(): Promise<CrewRun[]>;
  crewHistory(taskId: string): Promise<CrewRun[]>;
  /** A task's conversations with its Lead are threads ("" = the first one); each has its own run. */
  crewRun(taskId: string, thread: string): Promise<CrewRun | null>;
  /** Turns a worker off (or on) in one conversation: the Lead may not delegate to it; the team is unchanged. */
  setCrewAgentOff(taskId: string, thread: string, agentId: string, off: boolean): Promise<CrewRun>;
  /** Your message straight to one worker of the running team, as a teammate's send_message from "user" (US-P52.3.2);
   *  refused (an error saying why) when the worker hasn't run, is off or has no session, or the team isn't working. */
  sendCrewMessage(taskId: string, thread: string, to: string, text: string): Promise<CrewRun>;
  /** Runs a slash command as is in one idle worker's session, on a harness that has them (US-P53.2.1); resolves once
   *  that turn is over. Refused (an error saying why) on Codex or Grok, a session that ran out of context, or a busy worker. */
  crewAgentCommand(taskId: string, thread: string, agentId: string, line: string): Promise<CrewCommandRes>;
  /** Drops one worker's session (/handoff): its next turn starts fresh with a hand-over of its work saying `why`; nothing runs now. */
  resetCrewAgent(taskId: string, thread: string, agentId: string, why: string): Promise<CrewRun>;
  /** Switches one worker's account, model and effort for this run, from its next turn ("" keeps one, "default" = its
   *  agent's; the saved team is unchanged). Another account drops its session: the next turn starts with a hand-over. */
  setCrewAgentModel(taskId: string, thread: string, agentId: string, providerId: string, model: string, effort: string): Promise<CrewRun>;
  /** A conversation's team run changed (pushed by the backend): read it again with crewRun. */
  onCrew(h: (e: CrewEvent) => void): () => void;
  startCrew(taskId: string, req: CrewStartReq): Promise<CrewRun>;
  stopCrew(taskId: string, thread: string): Promise<void>;
  answerCrew(taskId: string, thread: string, askId: string, ans: AssistAnswer): Promise<void>;
  decideCrew(taskId: string, thread: string, add: boolean, save?: boolean): Promise<void>;
  /** A proposal of several agents: those in ids join the team. */
  pickCrew(taskId: string, thread: string, ids: string[], save?: string[]): Promise<void>;
  /** Answers the waiting ask, or picks the waiting proposal, with the second opinion's suggestion (US-P26.3.1). */
  applyCrewConsult(taskId: string, thread: string, consultId: string): Promise<void>;
  applyCrew(taskId: string, thread: string): Promise<TaskResult[]>;
  discardCrew(taskId: string, thread: string): Promise<void>;
  /** What the conversation's team changed, read from its Lead's branch (the chunk review). */
  crewChanges(taskId: string, thread: string): Promise<CrewChange[]>;
  /** A team's change to a file (base → after) merged into the checkout's text (ours); rejects when both changed the same lines. */
  mergeCrewFile(ours: string, base: string, after: string): Promise<string>;
  /** Ends a reviewed run: nothing is merged, the team's worktrees and branches go. */
  closeCrew(taskId: string, thread: string): Promise<void>;
  /** Retries the conversation's last message at `at` (ISO; after a usage limit); "" cancels. In memory: quitting drops it. */
  scheduleCrew(taskId: string, thread: string, at: string): Promise<CrewRun>;
  localModels(): Promise<LocalModel[]>;
  /** The session capability matrix: what each runtime can do with a session (P31, US-P31.1.2). */
  runtimeCaps(): Promise<RuntimeCaps[]>;
  /** The conversation modes, Code first (P67, US-P67.1.1): from core, never kept in the app. */
  convModes(): Promise<ConvMode[]>;
  /** The bar each kind of team worker is held to, by kind (what core puts in its system prompt). */
  crewRoleStandards(): Promise<Record<string, string>>;
  /** The sections each kind of team worker's report must have, by kind (US-P52.2.3; core flags what a report lacks). */
  crewRoleReports(): Promise<Record<string, string[]>>;
  /** Starts sub-sessions of a conversation (P31, US-P31.2.1): each its own turn, runtime and checkout; the tree has them at once. */
  sessionSpawn(repoId: string, req: SessionSpawnReq): Promise<Session[]>;
  /** Sends text into a running sub-session's turn (its transcript records it). */
  sessionSteer(sessionId: string, text: string): Promise<void>;
  /** Stops a sub-session's process and those of its sub-sessions. */
  sessionCancel(sessionId: string, reason: string): Promise<void>;
  /** Continues an ended (cancelled or failed) sub-session on its runtime. */
  sessionResume(repoId: string, sessionId: string): Promise<Session>;
  /** A conversation's tree of sub-sessions (null: it has none yet). */
  sessionTree(conversationId: string): Promise<SessionNode | null>;
  /** A session's transcript file, oldest first (US-P31.4.1). */
  sessionTranscript(sessionId: string): Promise<SessionLine[]>;
  /** The reports, questions and endings a session sent, oldest first (US-P31.4.1). */
  sessionReports(sessionId: string): Promise<SessionMessage[]>;
  /** A session changed (pushed): patch its tree row or append a line of its transcript (US-P31.4.1). */
  onSession(h: (e: SessionUpdate) => void): () => void;
  /** A running conversation went stuck (pushed once per stuck spell, US-P50.1.1). */
  onWatchdog(h: (e: WatchdogEvent) => void): () => void;
  /** Git tools: undo, conflicts, rebase, cherry-pick, stashes, tags, bisect, cleanup… (see GitOpReq). */
  gitOp(repoId: string, req: GitOpReq): Promise<GitOpRes>;
  /** @mentions: what the AI gets for them (validated in the core; paths never leave their project). */
  resolveMentions(ms: Mention[]): Promise<MentionPayload>;
  /** Likely target folders for a request — heuristics, no AI call. */
  suggestMentions(req: MentionSuggestReq): Promise<MentionSuggestion[]>;
  products(): Promise<Product[]>;
  saveProduct(p: Product): Promise<Product>;
  deleteProduct(id: string): Promise<void>;
  /** Jira/Confluence Cloud connections (P91): the token never comes back, only hasToken. */
  integrations(): Promise<Integration[]>;
  /** Saves a connection (no id adds one; token "" keeps the saved one). */
  saveIntegration(req: IntegrationSaveReq): Promise<Integration>;
  /** Signs in with a connection (saved or being edited): the account's display name. */
  testIntegration(req: IntegrationSaveReq, signal?: AbortSignal): Promise<string>;
  /** Adds (id "") or signs in again a connection through Atlassian's browser sign-in. */
  signInIntegration(req: IntegrationSaveReq, signal?: AbortSignal): Promise<Integration>;
  /** Deletes a connection and its token; products that used it go back to Melaio. */
  deleteIntegration(id: string): Promise<void>;
  /** The Integration center's catalog: every kind of connection with its group and status (US-P105.1.1). */
  integrationCatalog(): Promise<IntegrationEntry[]>;
  /** What an AI run is told about a product ("" repoId = the product as a whole; "" productId = the product of repoId). */
  productContext(productId: string, repoId: string): Promise<string>;
  /** Finds the service contracts of the product's repositories again (Products' Rescan, US-P48.4.1); the product with them. */
  rescanContracts(productId: string): Promise<Product>;
  /** Misc notes: the developer's quick scratch notes, pinned first, then the newest. */
  notes(): Promise<Note[]>;
  /** Saves a note (id "" creates); returns it with its id and dates. */
  saveNote(n: Note): Promise<Note>;
  deleteNote(id: string): Promise<void>;
  /** Mei's schedules (US-P32.3.3): the prompts she runs at a time while the app is open, soonest first. */
  meiSchedules(): Promise<MeiSchedule[]>;
  /** The experts' latest weekly 1:1 in Mei's inbox, null when none (US-P64.3.2/AC5). */
  meiOneOnOne(): Promise<MeiOneOnOneEvent | null>;
  meiWatch(): Promise<MeiWatch>;
  setMeiWatch(req: MeiWatchReq): Promise<MeiWatch>;
  /** Mei's voice (US-P106.1.1): what she calls herself and the user, each person's name, and her tone notes. */
  meiVoice(): Promise<MeiVoice>;
  /** Replaces the voice store; over its limits it rejects and changes nothing. */
  saveMeiVoice(v: MeiVoice): Promise<void>;
  /** What Mei remembered this run (US-P106.3.1), oldest first, and Undo. */
  meiVoiceLog(): Promise<MeiVoiceChangeLine[]>;
  undoMeiVoice(id: string): Promise<MeiVoiceChangeLine>;
  onMeiVoiceChange(h: (e: MeiVoiceChangeLine) => void): () => void;
  onMeiWatch(h: (w: MeiWatch) => void): () => void;
  /** Each change of an agent in a Melaio terminal, from its hooks (US-P21.1.1). */
  onAgentState(h: (s: AgentState) => void): () => void;
  /** Settings Mei may change (US-P55.5.1): the catalog with what is ticked, her change log (oldest first), Undo, and the event for a new or undone change. */
  meiSettings(): Promise<MeiSetting[]>;
  meiSettingLog(): Promise<MeiSettingChange[]>;
  undoMeiSetting(id: string): Promise<MeiSettingChange>;
  onMeiSetting(h: (c: MeiSettingChange) => void): () => void;
  /** Mei's Telegram bot (US-P55.4.1): its token in the vault, the chat paired by /start <code>. */
  meiTelegram(): Promise<MeiTelegram>;
  /** Saves the bot's token once Telegram accepts it, and starts pairing; "" removes the bot. */
  setMeiTelegramToken(token: string): Promise<MeiTelegram>;
  /** A new 6-digit code to send the bot as /start <code>. */
  pairMeiTelegram(): Promise<MeiTelegram>;
  /** Forgets the paired chat; the token stays. */
  unpairMeiTelegram(): Promise<MeiTelegram>;
  /** A message of the paired Telegram chat — the user's, then Mei's answer — for the panel to show. */
  onMeiTelegram(h: (m: MeiTelegramMsg) => void): () => void;
  saveMeiSchedule(s: MeiSchedule): Promise<MeiSchedule>;
  deleteMeiSchedule(id: string): Promise<void>;
  /** Tells the backend whether Mei is on screen: while she is hidden no schedule runs (AC3). */
  setMeiHidden(hidden: boolean): Promise<void>;
  /** A schedule finished (it ran, or failed): its final row. */
  onMeiSchedule(h: (s: MeiSchedule) => void): () => void;
  /** Beesketches: Excalidraw drawing boards kept in the app data dir, the most recently edited first. */
  beesketches(): Promise<BeesketchMeta[]>;
  beesketch(id: string): Promise<Beesketch>;
  /** Saves a board (id "" creates); the scene is its Excalidraw scene. */
  saveBeesketch(b: Beesketch): Promise<Beesketch>;
  deleteBeesketch(id: string): Promise<void>;
  /** What the window made of an AI's drawing operation: the new scene (JSON), a line for the model, or why it failed. */
  beesketchOpDone(opId: string, scene: string, result: string, errText: string): Promise<void>;
  /** AI drawing operations and new boards arrive here; the window applies them and hands back the scene. */
  onBeesketch(handler: (e: BeesketchEvent) => void): () => void;
  /** A library sent back from the Excalidraw library site (melaio://libraries), for the canvas to install. */
  onBeesketchLibrary(handler: (l: BeesketchLibrary) => void): () => void;
  /** D2 boards: the D2Board tool's editable diagrams, kept in the app data dir. */
  d2boards(): Promise<D2BoardMeta[]>;
  d2board(id: string): Promise<D2Board>;
  /** Saves a board (id "" creates): its D2 source, node geometry and camera. */
  saveD2Board(b: D2Board): Promise<D2Board>;
  deleteD2Board(id: string): Promise<void>;
  /** A D2 board changed outside the screen (an AI's save from the core). */
  onD2Board(handler: (e: D2BoardEvent) => void): () => void;
  /** BeeDesign: the repo's UI mockups, design/<id>.bee.json; the core is their only writer. */
  beedesigns(repoId: string): Promise<BeeDesignMeta[]>;
  beedesign(repoId: string, id: string): Promise<BeeDesign>;
  /** The design's CSS variables, as the core parses its token files (US-P63.2.1). */
  beedesignTokens(repoId: string, id: string): Promise<BeeTokenSet>;
  createBeeDesign(repoId: string, name: string, tokens?: string[]): Promise<BeeDesign>;
  /** Writes a design: HTML sanitized, ids given; refused when d.rev is older than the file's. */
  saveBeeDesign(repoId: string, d: BeeDesign): Promise<BeeDesignSaved>;
  /** Changes elements of one frame by data-bd-id; all edits apply or none do. */
  patchBeeDesign(repoId: string, designId: string, frame: string, edits: BeeDesignEdit[]): Promise<BeeDesignPatch>;
  /** What the window made of an AI's render: the frame as a PNG (base64), or why it failed. */
  beedesignOpDone(opId: string, png: string, errText: string, report: string): Promise<void>;
  /** A design was saved by the core or changed outside Melaio. */
  onBeeDesign(handler: (e: BeeDesignEvent) => void): () => void;
  /** The core asks whether melaio-viz blocks can be drawn (US-P78.2.1). */
  onVizCheck(handler: (op: VizCheckOp) => void): () => void;
  /** What lib/viz made of those blocks, one result each in order, or why the window couldn't check. */
  vizCheckDone(opId: string, results: VizChecked[], errText: string): Promise<void>;
  /** AI usage analytics: one report for a period and scope (tokens, cost, runs, tool calls; breakdowns). Whole days; at most a year. */
  aiUsage(req: AIUsageReq): Promise<AIUsageReport>;
  /** The feature report (US-P18.2.1): one row per Melaio AI feature over AI usage's period and filters. */
  featureReport(req: AIUsageReq): Promise<FeatureReport>;
  nativeBenchmark(): Promise<NativeBenchmark>;
  /** The recorded runs of a period, newest first. */
  aiUsageRuns(req: AIUsageReq, limit: number, offset: number): Promise<AIUsageRun[]>;
  /** LLM efficiency (P8): two sets of runs side by side — every metric with n, a 90 % interval and a verdict. */
  efficiency(req: EfficiencyReq): Promise<EfficiencyReport>;
  /** The setup changes of a period (noticed, or marked by hand) and the setups they name. */
  setupTimeline(req: SetupTimelineReq): Promise<SetupTimeline>;
  /** Marks a change Melaio can't see (a tutorial applied by hand); repoId "" = every project. */
  markSetupChange(repoId: string, note: string): Promise<SetupChange>;
  /** Names a setup ("baseline"); "" clears it. */
  labelSetup(id: string, label: string): Promise<void>;
  noteSetupChange(id: string, note: string): Promise<void>;
  /** What is recorded and from where (Melaio's runs, the terminal session logs). */
  ingestStatus(): Promise<IngestStatus>;
  /** Reads the terminal session logs now (normally every 30 s). */
  ingestNow(): Promise<void>;
  setTerminalSessions(on: boolean): Promise<void>;
  /** Experiments (P8): a change watched for N runs, then kept or reverted; repoId "" = every project. Running ones carry their progress. */
  experiments(repoId: string): Promise<Experiment[]>;
  startExperiment(req: ExperimentReq): Promise<Experiment>;
  /** keep | revert (Melaio turns back what it can; the rest comes back to open) | end. */
  decideExperiment(id: string, decision: "keep" | "revert" | "end"): Promise<ExperimentDecision>;
  deleteExperiment(id: string): Promise<void>;
  /** The closed experiments as Markdown ("What worked here"), for a page. */
  experimentsMarkdown(repoId: string): Promise<string>;
  /** Benchmarks (US-P8.3.1): a project's done stories a benchmark can replay, each with its change (or why it can't). */
  benchmarkStories(repoId: string): Promise<BenchTask[]>;
  /** The estimate before starting: the originals' tokens and cost × k × 2. */
  planBenchmark(req: BenchReq): Promise<BenchPlan>;
  /** Replays the stories under setup A and B in private worktrees, within the budget: an experiment of kind benchmark. */
  startBenchmark(req: BenchReq): Promise<Experiment>;
  /** Stops the replays; the runs done so far are kept. */
  cancelBenchmark(id: string): Promise<void>;
  /** Insights (P8): what the numbers prove, each with its comparison; dismissed ones left out. */
  insights(req: InsightsReq): Promise<Insight[]>;
  /** Hides an insight for 30 days. */
  dismissInsight(key: string): Promise<void>;
  /** Run ledger (Phase 0): per run, what the prompt offered vs what the harness read / edited, outcomes and corrections. Records only. */
  ledger(req: LedgerReq): Promise<LedgerReport>;
  ledgerRun(id: string): Promise<LedgerRun>;
  /** Tells the ledger what the UI saw of a run: accepted / rejected proposals, the commit, a "no" follow-up. Best effort, never throws. */
  ledgerNote(runId: string, note: LedgerNote): Promise<void>;
  /** Writes the period's runs to a JSON or CSV file; resolves to its path. */
  ledgerExport(req: LedgerReq): Promise<string>;
  /** Repo map (Phase 1): the ranked outline a prompt gets; the index builds in the background ("repomap" events). */
  repoMap(repoId: string, req: RepoMapReq): Promise<RepoMapRes>;
  repoMapStatus(repoId: string): Promise<RepoMapStatus>;
  repoMapRefresh(repoId: string): Promise<void>;
  onRepoMap(h: (e: RepoMapEvent) => void): Promise<() => void>;
  /** The project's tool-group usage evidence, with the user's pruned and restored marks (US-P34.2.2). */
  toolGroups(repoId: string): Promise<ToolGroupEvidence[]>;
  /** Ask a pruned tool group back: a new session is offered it again and it is never pruned again (US-P34.2.2/AC4). */
  restoreToolGroup(repoId: string, group: string): Promise<ToolGroupEvidence[]>;
  /** Code search (Phase 2): the index the AI's first turn and its search_code / find_symbol tools use. */
  codeSearch(repoId: string, req: { query: string; limit?: number }): Promise<CodeSearchRes>;
  codeSearchStatus(repoId: string): Promise<CodeSearchStatus>;
  codeSearchRefresh(repoId: string): Promise<void>;
  /** Project knowledge (US-LM.4.1): the items a prompt about a query or these files gets. */
  projectKnowledge(repoId: string, req: ProjectKnowledgeReq): Promise<ProjectKnowledgeRes>;
  /** Project knowledge (US-LM.4.2): appends the item on the user's click, or adds its evidence to one / supersedes one. */
  saveKnowledge(repoId: string, req: SaveKnowledgeReq): Promise<SaveKnowledgeRes>;
  /** The health panel (US-P27.2.2): read-only; nothing is written until the user acts on an item. */
  knowledgeHealth(repoId: string): Promise<KnowHealth>;
  /** Appends a tombstone line for the item. */
  forgetKnowledge(repoId: string, id: string): Promise<SaveKnowledgeRes>;
  /** Current items that may say the same or the opposite (US-LM.4.2/AC3), overlapping files first. */
  similarKnowledge(repoId: string, req: ProjectKnowledgeReq): Promise<KnowItem[]>;
  /** Preferences (US-LM.9.1): the user's always-on items, what a prompt gets. */
  preferences(): Promise<PreferencesRes>;
  /** Preferences (US-LM.9.1): adds one, edits it, supersedes it, or forgets it. */
  savePreference(req: SavePreferenceReq): Promise<SavePreferenceRes>;
  /** US-P32.2.2: what this Mei conversation shows about how the user works; writes nothing. */
  learnMe(repoId: string, convId: string): Promise<LearnMeRes>;
  /** Learn (US-P32.4.2): carries a Mei conversation to the account and model it moves to; polled and canceled as a turn. */
  startLearn(repoId: string, convId: string, req: LearnReq): Promise<AssistJob>;
  /** What a finished run taught (US-LM.4.3), read from its outcome in the ledger; writes nothing. */
  proposeKnowledge(repoId: string, req: KnowProposeReq): Promise<KnowProposals>;
  /** The knowledge inbox (US-P27.2.3), newest first: proposals and drafts kept on this machine until Save or Dismiss. */
  knowledgeInbox(repoId: string): Promise<KnowInboxEntry[]>;
  /** Keeps the save dialog's unsaved draft in the knowledge inbox. */
  draftKnowledge(repoId: string, p: KnowProposal): Promise<KnowInboxEntry>;
  /** Hides an inbox row (it stays, dismissed); nothing is written. */
  dismissKnowledgeInbox(repoId: string, id: string): Promise<void>;
  /** Drops an inbox row from this machine's database; the knowledge file is never touched. */
  deleteKnowledgeInbox(repoId: string, id: string): Promise<void>;
  /** The product items of the product's other repositories that say what a draft says (US-P27.2.3/AC5); writes nothing. */
  knowledgeCopies(repoId: string, statement: string): Promise<KnowCopy[]>;
  /** The user hid a model-free fact proposal (US-P34.3.2): it isn't offered again until a new conversation shows the failure. */
  dismissFactProposal(repoId: string, key: string): Promise<void>;
  /** What a finished turn taught about how the user wants the AI to work (US-LM.9.2); writes nothing. */
  proposePreference(repoId: string, req: KnowProposeReq): Promise<KnowProposals>;
  /** Experience (US-LM.5.2): the lessons of a project, with the runs that repeated them and how many had the warning. */
  experienceReport(req: ExperienceReportReq): Promise<ExperienceReport>;
  /** The user's verdict on a lesson: confirmed, dismissed or back to candidate (a promoted one can only be dismissed). */
  setExperienceStatus(id: string, status: ExpStatus): Promise<Experience>;
  /** "Save as rule" saved a lesson: the experience keeps pointing at the item it became. */
  linkExperience(id: string, knowId: string): Promise<Experience>;
  /** Code graph (Phase 3): one view of a repository's files, symbols and edges, rendered as text for the assistant and the Graph screen. */
  graphQuery(repoId: string, req: CodeGraphReq): Promise<CodeGraphRes>;
  graphStatus(repoId: string): Promise<CodeGraphStatus>;
  graphBuild(repoId: string): Promise<void>;
  aiProviders(): Promise<AIProvider[]>;
  providerQuota(id: string): Promise<ProviderQuota>;
  saveAIProvider(req: AIProviderSave): Promise<AIProvider>;
  deleteAIProvider(id: string): Promise<void>;
  /** The shell command that signs a provider's account in (run it in a terminal). */
  aiProviderLogin(id: string): Promise<string>;
  /** The key or token saved for a provider, read from the Keychain when the user asks to see it. */
  aiProviderSecret(id: string): Promise<string>;
  testAIProvider(id: string, model: string): Promise<AIProviderTest>;
  /** The models a provider can run (vendor API, Codex CLI, or aliases + a known list for sign-ins); cached 10 min unless force. */
  providerModels(req: ProviderModelsReq): Promise<ModelList>;
  /** The model services Melaio knows (OpenRouter, DeepSeek, Kimi, GLM, Ollama…) and where each keeps each wire. */
  providerServices(): Promise<ServiceInfo[]>;
  /** Coding CLIs installed on this Mac that no provider runs on yet. */
  detectProviders(): Promise<DetectedCLI[]>;
  /** Adds a provider on a CLI's default sign-in (or returns the one already on it). */
  connectCLI(harness: AIHarness): Promise<AIProvider>;
  /** Which wires a service or URL speaks with this key (no tokens spent), and its models. */
  probeProvider(req: ProbeReq): Promise<ProbeRes>;
  /** Asks Economy's worker model one tiny question. */
  testEconomy(prefs: EconomyPrefs): Promise<AIProviderTest>;
  startProviderLogin(id: string): Promise<ProviderLogin>;
  providerLoginStatus(loginId: string): Promise<ProviderLogin>;
  submitProviderLoginCode(loginId: string, code: string): Promise<void>;
  openProviderLoginLink(loginId: string, browser: string): Promise<void>;
  cancelProviderLogin(loginId: string): Promise<void>;
  /** Diff of one file between two revisions ("" = working tree). context -1 = no context lines. */
  compareFile(repoId: string, leftRev: string, leftPath: string, rightRev: string, rightPath: string, o: DiffOptions): Promise<FileDiff>;
  fileHistory(repoId: string, path: string, limit: number): Promise<FileRev[]>;
  log(repoId: string, req: LogReq, signal?: AbortSignal): Promise<GraphCommit[]>;
  commitDetail(repoId: string, sha: string): Promise<CommitDetail>;
  blame(repoId: string, req: BlameReq): Promise<BlameRes>;
  traceLine(repoId: string, req: TraceReq): Promise<TraceEntry[]>;
  searchHistory(repoId: string, req: SearchReq): Promise<Commit[]>;
  // AI review
  aiTools(refresh: boolean): Promise<AITools>;
  startAIReview(repoId: string, req: AIReviewReq): Promise<AIJob>;
  aiJob(repoId: string, reviewId: string): Promise<AIJob | null>;
  cancelAIReview(repoId: string, reviewId: string): Promise<void>;
  testAI(engine: string): Promise<AITestResult>;
  aiConfig(): Promise<AIConfigInfo>;
  aiFlows(): Promise<AIFlowsRes>;
  saveGlobalRules(text: string): Promise<void>;
  initRepoRules(repoId: string): Promise<string>;
  initGit(repoId: string): Promise<Repo>;
  // docs
  docs(repoId: string): Promise<DocInfo[]>;
  readDoc(repoId: string, path: string): Promise<DocPayload>;
  saveDoc(repoId: string, req: DocSaveReq): Promise<DocPayload>;
  searchDocs(repoId: string, query: string, limit: number): Promise<DocHit[]>;
  resolveDocLinks(repoId: string, from: string, targets: string[]): Promise<Record<string, string>>;
  docAsset(repoId: string, from: string, src: string): Promise<string>;
  createDoc(repoId: string, dir: string, name: string): Promise<string>;
  renameDoc(repoId: string, path: string, newName: string): Promise<DocRenameRes>;
  // AI Docs: a document written section by section (internal/core/docai.go)
  docAITemplates(repoId: string): Promise<DocAITemplates>;
  startDocAI(repoId: string, req: DocAIStartReq): Promise<DocAIRun>;
  docAIRun(runId: string): Promise<DocAIRun>;
  docAIRuns(repoId: string): Promise<DocAIRun[]>;
  /** Document runs the chat proposed (US-P12.7.1): the cards waiting or already started. */
  docRunProposals(): Promise<DocRunProposal[]>;
  /** A card's Start: the run follows its template, targets and purpose, with what the user edited (req). */
  startDocRunProposal(id: string, req: DocAIStartReq): Promise<DocAIRun>;
  /** Close a card: nothing ran, or its link is no longer wanted. */
  dismissDocRunProposal(id: string): Promise<void>;
  docAIAct(runId: string, req: DocAIActReq): Promise<DocAIRun>;
  deleteDocAIRun(runId: string): Promise<void>;
  /** The project's docs to write or refresh, planned by the AI. */
  planProjectDocs(repoId: string, req: DocAIPlanReq): Promise<DocAIPlan>;
  /** Docs whose sources changed since they were written. */
  docAIStale(repoId: string): Promise<DocAIStaleDoc[]>;
  /** "Write like our docs": a purpose's saved style samples and the ones Melaio proposes. */
  docAIStyle(repoId: string, purpose: string): Promise<DocAIStyle>;
  /** Saves a purpose's style samples (1–3 paths; none = off) in the project's profile. */
  saveDocAIStyle(repoId: string, purpose: string, samples: string[]): Promise<DocAIStyle>;
  ruleCheck(repoId: string, path: string): Promise<string>;
  scanCheckPack(repoId: string): Promise<CheckPack>;
  newScanCheck(repoId: string, layer: "user" | "repo", id: string): Promise<string>;
  customizeScanCheck(repoId: string, id: string, layer: "user" | "repo"): Promise<string>;
  /** Each check's counts of the last 30 days (only those with counts). */
  scanCheckStats(repoId: string): Promise<CheckStat[]>;
  /** Adds `- line` under `## Ignore` of the check in the repo layer (copied down first); returns the repo path written. */
  ignoreScanCheck(repoId: string, checkId: string, line: string): Promise<string>;
  /** Drafts a check from a review comment; writes no file. */
  draftScanCheck(repoId: string, reviewId: string, commentId: string): Promise<CheckDraft>;
  resetScanCheck(repoId: string, layer: "user" | "repo", path: string): Promise<void>;
  tryScanCheck(repoId: string, id: string): Promise<CheckTry>;
  ruleSets(): Promise<RuleSetConfig>;
  saveRuleSet(set: RuleSet): Promise<RuleSet>;
  deleteRuleSet(id: string): Promise<void>;
  assignRuleSet(repoId: string, setId: string): Promise<void>;
  pickRuleFiles(): Promise<RuleItem[]>;
  // code intelligence (language servers)
  codeServers(repoId: string): Promise<CodeServer[]>;
  /** The languages the editor knows (language packs): file names, mode, comment markers, servers. */
  languagePacks(): Promise<LanguagePack[]>;
  /** Reads the user's language packs again: their folder and the ones with a problem. */
  reloadLanguagePacks(): Promise<LanguagePackState>;
  /** The marketplace's language plugins, each with its state here. */
  pluginCatalog(): Promise<MarketPlugin[]>;
  /** Downloads and verifies a plugin (size, checksum, signature) and says what it would run; nothing is installed. */
  pluginPreview(id: string): Promise<PluginPreview>;
  /** Installs (or updates) the plugin whose preview had this sha256; another file is refused. */
  installPlugin(id: string, sha256: string): Promise<LanguagePackState>;
  uninstallPlugin(id: string): Promise<LanguagePackState>;
  /** Marketplace packs (US-P7.1.2): clones/reads and validates; installs nothing. */
  previewPack(req: import("./types").PackInstallReq): Promise<import("./types").PackPreview>;
  /** req.sha256 must be the preview's: the core refuses an install without it or when the tree changed. */
  installPack(req: import("./types").PackInstallReq): Promise<import("./types").InstalledPack>;
  packs(): Promise<import("./types").InstalledPack[]>;
  /** The marketplace catalogue (US-P7.3.1): fetched only when the core's cache is older than a day or refresh is true; a network failure comes back as offline/error. */
  packCatalogue(refresh: boolean): Promise<import("./types").PackCatalogue>;
  /** An installed pack's report and files (US-P7.3.1). */
  packPage(id: string, version: string): Promise<import("./types").PackPreview>;
  /** The installed theme packs' themes, for Settings › Appearance (US-P7.2.2). */
  packThemes(): Promise<import("./types").PackTheme[]>;
  /** The enabled packs' crew presets and Beepost collections for a project ("" = the app toggle only) (US-P7.2.3). */
  packCrews(repoId: string): Promise<import("./types").PackCrew[]>;
  packCollections(repoId: string): Promise<import("./types").PackCollection[]>;
  /** The enabled plugin packs' webview panels for a project ("" = the app toggle only) (US-P60.2.3). */
  packPanels(repoId: string): Promise<import("./types").PackPanel[]>;
  /** A panel's entry HTML, read from its pack's folder; refused when the pack is off, changed or gone. */
  packPanelHTML(repoId: string, pack: string, panel: string): Promise<string>;
  /** The list after. */
  uninstallPack(id: string, version: string): Promise<import("./types").InstalledPack[]>;
  /** Enables one version of a pack for every project (version "" turns the pack off app-wide). */
  setPackApp(id: string, version: string): Promise<import("./types").InstalledPack[]>;
  /** The project's .melaio/packs.yaml and what it makes active, dropped or missing. */
  projectPacks(repoId: string): Promise<import("./types").ProjectPacks>;
  /** Writes the project's entry for a pack ("" removes it: follow the app toggle). */
  setProjectPack(repoId: string, id: string, version: string, state: import("./types").ProjectPackState): Promise<import("./types").ProjectPacks>;
  /** Installs a missing entry from its source. */
  installProjectPack(repoId: string, id: string, version: string): Promise<import("./types").InstalledPack>;
  onPacks(h: (e: import("./types").PacksEvent) => void): Promise<() => void>;
  startCodeServer(repoId: string, serverId: string): Promise<CodeSession>;
  /** A language server on a private, detached checkout of rev (reused per commit) — code navigation in a review, nothing checked out. rev "" = startCodeServer. */
  startCodeServerAt(repoId: string, serverId: string, rev: string): Promise<CodeSession>;
  /** Where the identifier at a place is declared, implemented, called and used at a revision ("" = working tree): parsed Go, else a comment-aware text scan. Abortable. */
  symbolSearch(repoId: string, req: SymbolSearchReq, signal?: AbortSignal): Promise<SymbolSearchRes>;
  sendCodeServer(session: string, msg: string): Promise<void>;
  stopCodeServer(session: string): Promise<void>;
  /** Messages and exits from every running language server. */
  onCodeServer(handler: (e: CodeServerEvent) => void): () => void;
  // terminal
  /** Agent terminals (US-P21.2.1): the CLIs installed (claude, codex); the ones Melaio keeps; open one; resume one whose process ended
   *  (a new pane id); send one a prompt once it is idle (refused while blocked, waits up to 60 s); forget a closed tab's. */
  agentTermCLIs(): Promise<string[]>;
  agentTerms(): Promise<AgentTerm[]>;
  agentTermStart(req: AgentTermReq, cols: number, rows: number): Promise<AgentTerm>;
  agentTermResume(id: string, cols: number, rows: number): Promise<AgentTerm>;
  agentTermSend(id: string, text: string): Promise<void>;
  agentTermForget(id: string): Promise<void>;
  /** "Run in terminal" (AC5): an agent terminal, or headless with the reason. */
  agentLaunchMode(req: AgentLaunchReq): Promise<AgentLaunch>;
  /** Removes an agent terminal's worktree (git worktree remove); with uncommitted changes nothing is removed unless discard (AC6). */
  agentTermRemoveWorktree(id: string, discard: boolean): Promise<AgentTermRemoved>;
  /** shell: a path from termShells, or "" for the default shell. */
  termStart(repoId: string, shell: string, cols: number, rows: number): Promise<TermSession>;
  /** The shells installed here, the default first. */
  termShells(): Promise<TermShell[]>;
  localHistory(repoId: string, path: string): Promise<LocalVersion[]>;
  processes(): Promise<ProcList>;
  listeningPorts(): Promise<ProcPort[]>;
  explainProcess(pid: number): Promise<ProcWhy>;
  processDetails(pid: number): Promise<ProcDetails>;
  /** Processes by a port (":8080") or a file / folder path. */
  findProcesses(query: string): Promise<ProcHit[]>;
  signalProcess(pid: number, sig: string): Promise<void>;
  reniceProcess(pid: number, nice: number): Promise<void>;
  containers(): Promise<Container[]>;
  containerAction(id: string, action: string): Promise<void>;
  // BeeRuntime: the VM this machine's engine runs in (US-SBOX.6.2/AC2).
  beerRuntimeVMStatus(): Promise<BeeRuntimeVM>;
  beerRuntimeStart(): Promise<void>;
  beerRuntimeStop(): Promise<void>;
  beerRuntimeSetResources(cpus: number, memoryMiB: number): Promise<void>;
  // The Docker tool (env: "local", "ssh:<vault id>", "ssh:cfg:<alias>").
  dockerHost(env: string): Promise<DockerHost>;
  dockerContainers(env: string, all: boolean): Promise<DockerContainer[]>;
  dockerInspect(env: string, id: string): Promise<DockerDetail>;
  dockerAction(env: string, id: string, action: string): Promise<void>;
  dockerRemove(env: string, id: string, force: boolean, volumes: boolean): Promise<void>;
  dockerLogs(env: string, id: string, tail: number): Promise<string>;
  dockerImages(env: string): Promise<DockerImage[]>;
  dockerNetworks(env: string): Promise<DockerNetwork[]>;
  dockerVolumes(env: string): Promise<DockerVolume[]>;
  /** login: a vault login to sign in to the registry with ("": none). */
  dockerPull(env: string, ref: string, login: string): Promise<void>;
  dockerRemoveImage(env: string, ref: string, force: boolean): Promise<void>;
  dockerRemoveNetwork(env: string, id: string): Promise<void>;
  dockerRemoveVolume(env: string, name: string, force: boolean): Promise<void>;
  /** what: containers | images | networks | volumes */
  dockerPrune(env: string, what: string): Promise<DockerPruned>;
  dockerStats(env: string, id: string): Promise<DockerUsage>;
  /** A stack's compose files (the ones its containers' labels name). */
  dockerComposeFiles(env: string, project: string): Promise<DockerComposeFile[]>;
  /** Writes one of them — refused when it no longer holds old (what was read). */
  dockerSaveComposeFile(env: string, project: string, path: string, old: string, text: string): Promise<void>;
  readLines(repoId: string, reqs: LineReq[]): Promise<FileLines[]>;
  /** A file outside the project a language server points at (read-only). */
  readExternal(repoId: string, path: string): Promise<FileContent>;
  // Loose files (any text file, outside a project)
  readLooseFile(path: string): Promise<LooseFile>;
  /** A loose file decoded as the given encoding ("" = guess): a log in GBK, say. */
  readLooseFileEnc(path: string, encoding: string): Promise<LooseFile>;
  writeLooseFile(path: string, text: string, encoding: string, baseMtime: number, force: boolean): Promise<LooseFile>;
  /** One sheet of an .xlsx / .xlsm file ("" = the first). */
  readLooseSheet(path: string, sheet: string): Promise<SheetBook>;
  /** Applies cell edits, keeping the rest of the workbook; returns the file's new mtime. */
  writeLooseSheet(path: string, edits: SheetEdit[], baseMtime: number, force: boolean): Promise<number>;
  /** An archive's entries (.zip, .jar, .apk, .docx; .tar, .tar.gz). */
  readLooseArchive(path: string): Promise<ArchiveList>;
  /** Writes an archive into a new folder under dir; returns where it went. */
  extractLooseArchive(path: string, dir: string): Promise<ArchiveExtract>;
  /** Saves a picture (base64 PNG) as a new file; returns its path ("" = cancelled). */
  saveImageAs(name: string, dir: string, data: string): Promise<string>;
  looseFileMtime(path: string): Promise<number>;
  pickTextFiles(): Promise<string[]>;
  saveTextFileAs(name: string, dir: string): Promise<string>;
  takeOpenRequests(): Promise<OpenRequest[]>;
  /** A Beepost Hub page's one-time source (melaio://beepost/hub?src=…), read once. */
  hubOpenFetch(src: string): Promise<import("./types").HubOpen>;
  /** The quit question: the core asks through onQuitAsk; quitShown false = too late, the native dialog asks. */
  busy(): Promise<BusyItem[]>;
  onQuitAsk(handler: (items: BusyItem[]) => void): () => void;
  /** Keeps the screen on and the computer awake (like a video playing), or lets them sleep again. */
  /** system: the computer doesn't sleep; display: the screen stays on too (implies system). */
  keepAwake(system: boolean, display: boolean): Promise<void>;
  quitShown(): Promise<boolean>;
  quitAnswer(quit: boolean): Promise<void>;
  vaultList(): Promise<VaultEntry[]>;
  vaultSave(req: { entry: Partial<VaultEntry> & { kind: VaultKind }; change: VaultChange }): Promise<VaultEntry>;
  vaultDelete(id: string): Promise<void>;
  /** API-CONN-COLOR: this account's own colour for a connection (#rrggbb, "" none); web server only. */
  dbConnColor(id: string, color: string): Promise<void>;
  /** Moves entries to another tier (local, personal or a team), rewriting references (P94). */
  vaultMove(ids: string[], scope: "local" | "personal" | "team", teamId?: string): Promise<void>;
  /** Encrypted folders of the synced vaults, names opened by the core (P102). */
  vaultFolders(): Promise<VaultFolder[]>;
  /** Creates (id "") or renames a folder. */
  vaultSaveFolder(f: VaultFolder): Promise<VaultFolder>;
  /** Removes a folder; its items stay, without a folder. */
  vaultDeleteFolder(id: string): Promise<void>;
  /** The trash of the synced vaults, read from melaio.com each time (US-P102.4.1). */
  vaultTrash(): Promise<VaultTrashItem[]>;
  /** Brings a trashed item back into its vault (and its folder, while that exists). */
  vaultRestore(ref: VaultTrashRef): Promise<VaultEntry>;
  /** Deletes trashed items for good; returns how many went. */
  vaultPurge(refs: VaultTrashRef[]): Promise<number>;
  /** Queued changes and the last successful sync (P94). */
  vaultSync(): Promise<VaultSyncStatus>;
  /** Makes a new key for a team and re-encrypts its entries (P94). */
  vaultRotateKey(teamId: string): Promise<number>;
  /** Makes a new key for a team and names the members it couldn't reach, with why (P106, US-P106.4.2 AC3). */
  vaultRotateKeyReport(teamId: string): Promise<VaultRotation>;
  /** A team's members waiting for a Confirm, codes computed on this Mac (US-P106.4.2 AC1). */
  vaultWaitingMembers(): Promise<VaultWaitingTeam[]>;
  /** Wraps the team key held here for a waiting member and sends it (US-P106.4.2 AC1). */
  vaultConfirmMember(teamId: string, userId: string): Promise<void>;
  /** Members auto-confirmed while the app is open, for the notice (US-P106.4.2 AC2). */
  vaultAutoConfirm(): Promise<VaultConfirmedMember[]>;
  /** Turns auto-confirm on or off for one team on this Mac; off by default (US-P106.4.2 AC2). */
  vaultSetAutoConfirm(teamId: string, on: boolean): Promise<void>;
  /** Turns the team's own auto-confirm on or off on melaio.com, the owner only; the state is read back from melaio.com (P106, US-P106.6.1). */
  vaultSetTeamAutoConfirm(teamId: string, on: boolean): Promise<VaultTeamAutoConfirm>;
  /** Browsers paired with the account: pending ones wait for a fingerprint check (P96). */
  vaultDevices(): Promise<VaultDevice[]>;
  vaultApproveDevice(id: string): Promise<void>;
  vaultRevokeDevice(id: string): Promise<void>;
  /** When the account's recovery key was made, or null (P105). */
  vaultRecovery(): Promise<{ createdAt: string; keyVersion: number } | null>;
  /** Makes a recovery key and returns its text, shown once; saved by vaultSaveRecovery. */
  vaultNewRecovery(): Promise<string>;
  /** Saves the key just made once its last 4 characters are typed back. */
  vaultSaveRecovery(lastFour: string): Promise<void>;
  vaultCancelRecovery(): Promise<void>;
  /** Whether this Mac uses the account keyring (P106), or the passphrase to ask for first. */
  vaultKeyring(): Promise<VaultKeyringState>;
  /** Opens the account keyring with the vault passphrase, or sets it up when the account has none. */
  vaultOpenAccount(passphrase: string): Promise<VaultKeyringState>;
  vaultSecret(id: string, field: VaultField): Promise<string>;
  /** What a private key is (type, fingerprint, public key…), pasted or a file; the key never comes back. */
  vaultInspectKey(req: { key?: string; keyFile?: string; passphrase?: string }): Promise<KeyInfo>;
  /** A new key pair, kept in the keychain. */
  vaultGenerateKey(req: KeyGenReq): Promise<VaultEntry>;
  /** The open panel for a private key file ("" = cancelled). */
  vaultPickKeyFile(): Promise<string>;
  /** ~/.ssh/known_hosts; query ("host" or "host:port") also finds that host's hashed lines. */
  knownHosts(query?: string): Promise<KnownHost[]>;
  knownHostRemove(line: number, fingerprint: string): Promise<void>;
  sshConfigHosts(): Promise<SSHHost[]>;
  sshStart(repoId: string, req: SSHReq, cols: number, rows: number): Promise<TermSession>;
  /** SSH › SFTP: a folder on a host ("" = where it starts), signing in with the host's saved key or
   *  password the first time. host: a vault id, or "cfg:<alias>" for a ~/.ssh/config Host. Abortable. */
  sftpList(host: string, dir: string, signal?: AbortSignal): Promise<SFTPListing>;
  sftpMkdir(host: string, path: string): Promise<void>;
  sftpRename(host: string, from: string, to: string): Promise<void>;
  /** A file, or a folder with everything in it (a link: the link only). */
  sftpDelete(host: string, path: string, dir: boolean): Promise<void>;
  /** A text file on the host, to edit in the app (UTF-8, up to 5 MB). */
  sftpReadFile(host: string, path: string): Promise<SFTPFile>;
  /** Writes an edited file back. base: the hash it was opened with — when the host's copy changed
   *  (or was deleted) since, nothing is written and the error says so; "" writes regardless. */
  sftpWriteFile(host: string, path: string, content: string, base: string): Promise<SFTPFile>;
  /** Starts a download or upload; resolves its id. Progress and the end: onSFTP. Downloads never replace a file. */
  sftpTransfer(req: SFTPTransferReq): Promise<string>;
  sftpCancel(id: string): Promise<void>;
  sftpClose(host: string): Promise<void>;
  /** Files or folders to upload (open panel); [] = cancelled. */
  sftpPickUpload(): Promise<string[]>;
  /** A folder on this Mac ("" = home), hidden files included (SSH › SFTP, the left side). */
  localList(dir: string): Promise<LocalListing>;
  /** Renames a file or folder on this Mac; never replaces one. */
  localRename(from: string, to: string): Promise<void>;
  onSFTP(handler: (e: SFTPEvent) => void): () => void;
  // Database tool: connections are vault entries of kind "db" (password in the Keychain).
  /** Connects with a connection as it's being edited; change.password undefined: the saved one. */
  dbTest(req: { entry: Partial<VaultEntry> & { kind: "db" }; change: VaultChange }, signal?: AbortSignal): Promise<DBInfo>;
  /** Opens a saved connection (through its SSH host when it has one); later calls reuse it. */
  dbOpen(id: string, signal?: AbortSignal): Promise<DBInfo>;
  /** PostgreSQL: the server's databases (each opens on its own when browsed); [] for engines whose tree shows them all. */
  dbDatabases(id: string): Promise<string[]>;
  /** database: PostgreSQL's database to work in ("" = the connection's own). */
  dbTree(id: string, database: string): Promise<DBSchema[]>;
  dbTable(id: string, database: string, schema: string, name: string): Promise<DBTableInfo>;
  dbRows(id: string, req: DBRowsReq, signal?: AbortSignal): Promise<DBResult>;
  dbCount(id: string, req: DBRowsReq, signal?: AbortSignal): Promise<number>;
  /** A column's values with the filter (columns value, n), the most frequent first — at most req.limit (default 100). Abortable. */
  dbDistinct(id: string, req: DBRowsReq, col: string, signal?: AbortSignal): Promise<DBResult>;
  /** Every row of a table (with its filter and sort) or of a query into the file at req.path, streamed by the backend — no row limit. token names it for dbExportProgress. Abortable (the file is removed). */
  dbExport(id: string, token: string, req: DBExportReq, signal?: AbortSignal): Promise<DBExportRes>;
  /** The rows a running export has written so far. */
  dbExportProgress(token: string): Promise<number>;
  /** SQL from a query tab, statement by statement on its own session (session: the tab's id); stops at the first error (that result has it). Abortable. */
  dbExec(id: string, session: string, database: string, sql: string, limit: number, signal?: AbortSignal): Promise<DBResult[]>;
  /** The grid's edits in one transaction; resolves the rows changed. */
  dbApply(id: string, req: DBEditReq): Promise<number>;
  /** An AI action on a query tab's SQL: an answer in words and (sql) the SQL it gives — nothing runs. Abortable. */
  dbAI(req: DBAIReq, signal?: AbortSignal): Promise<DBAIRes>;
  /** The Database tool's history (runs and grid saves), the newest first; conn "" = every connection's. */
  dbHistory(conn: string, limit: number): Promise<DBHistoryEntry[]>;
  /** Keeps a query tab's run in the history; resolves it as kept (with its id). */
  dbAddHistory(h: DBHistoryEntry): Promise<DBHistoryEntry>;
  /** The Data grid's column rules, kept in the app's database; null when never saved. */
  dbColRules(): Promise<DBColRule[] | null>;
  /** Replaces the Data grid's column rules. */
  saveDBColRules(rules: DBColRule[]): Promise<void>;
  /** The rows an UPDATE or DELETE would touch (up to 200), with the new values beside them, on the tab's session — nothing changes. Abortable. */
  dbPreviewDML(id: string, session: string, database: string, sql: string, signal?: AbortSignal): Promise<DBResult>;
  /** What saving the grid's edits would run (dbApply's statements, values written in) and what to know first — nothing runs. */
  dbPlanEdits(id: string, req: DBEditReq): Promise<DBPlan>;
  /** What saving the structure editor's draft would run (planned against the table as it is now) and what undoes it — nothing runs. */
  dbPlanAlter(id: string, draft: DBTableDraft): Promise<DBPlan>;
  /** Runs the draft's changes, planned again (in one transaction on PostgreSQL and SQLite); History keeps them. */
  dbAlter(id: string, draft: DBTableDraft): Promise<DBPlan>;
  /** Two schemas' tables compared (the same engine): what the target needs to be like the source. Abortable. */
  dbDiffSchema(req: DBSyncReq, signal?: AbortSignal): Promise<DBSchemaDiff>;
  /** What syncing the picked tables would run on the target (and what undoes it) — nothing runs. */
  dbPlanSync(req: DBSyncReq): Promise<DBPlan>;
  /** Syncs the picked tables: planned again against both schemas as they are, then run on the target; History keeps it. */
  dbSync(req: DBSyncReq): Promise<DBPlan>;
  /** A word looked for in every table's text columns of a schema, a few rows per table. Abortable. */
  dbSearchData(id: string, req: DBSearchReq, signal?: AbortSignal): Promise<DBSearchRes>;
  /** A schema's functions, procedures, triggers and sequences (for the tree). */
  dbObjects(id: string, database: string, schema: string): Promise<DBSchemaObject[]>;
  /** A file to import read through: columns, a sample, rows, guessed types, encoding. Abortable. */
  dbImportPreview(o: DBImportOpts, signal?: AbortSignal): Promise<DBImportPreview>;
  /** A previewed file's rows into a table, in batches; token names it for dbImportProgress. Abortable (the batches done stay). */
  dbImport(id: string, token: string, req: DBImportReq, signal?: AbortSignal): Promise<DBImportRes>;
  /** The rows a running import has sent. */
  dbImportProgress(token: string): Promise<number>;
  /** A schema's tables to a .sql file (DDL, rows or both); token names it for dbExportProgress. Abortable (the file is removed). */
  dbDump(id: string, token: string, req: DBDumpReq, signal?: AbortSignal): Promise<DBDumpRes>;
  /** A .sql / .sql.gz file run statement by statement (a restore, or any script); token names it for dbExportProgress. Abortable. */
  dbRunScript(id: string, token: string, req: DBScriptReq, signal?: AbortSignal): Promise<DBScriptRes>;
  /** Asks for a SQL file to run (.sql or .sql.gz); "" = cancelled. */
  dbPickScriptFile(): Promise<string>;
  /** PostgreSQL's monitor: the sessions of a database, its locks, one reading of its counters (rates are the difference of two), its biggest tables. */
  dbActivity(id: string, database: string): Promise<DBSession[]>;
  dbLocks(id: string, database: string): Promise<DBLockRow[]>;
  dbDashboard(id: string, database: string): Promise<DBDashStats>;
  dbTopTables(id: string, database: string): Promise<DBTableSize[]>;
  /** Cancels a session's running query, or (end) closes the session; refused on a read-only connection. */
  dbTerminate(id: string, database: string, pid: number, end: boolean): Promise<void>;
  /** API-DB-CH-MONITOR: one view of a ClickHouse database's activity — its running queries, mutations, merges or tables' storage. */
  chMonitor<V extends keyof CHMonRows>(id: string, database: string, view: V): Promise<CHMonRows[V][]>;
  /** API-DB-CH-QUERYLOG: what ran in a ClickHouse database, from system.query_log — query by query (history) or grouped by normalized_query_hash (top); only the connection's own ClickHouse user's. */
  chQueryLog<V extends keyof CHLogRows>(id: string, database: string, view: V, f: CHLogReq): Promise<CHLogRows[V][]>;
  /** API-DB-CH-KILL: kills a query running in a ClickHouse database (its query_id) or one of its mutations (its mutation_id). */
  chKill(id: string, database: string, kind: "query" | "mutation", target: string): Promise<void>;
  /** API-DB-CH-TABLE-STATS: a ClickHouse table's engine, keys, size on disk, compression by column and partitions. */
  chTableStats(id: string, database: string, schema: string, table: string): Promise<CHTableStats>;
  /** Tables copied between schemas of the same engine; token names it for dbExportProgress. Abortable (the batches done stay). */
  dbTransfer(token: string, req: DBTransferReq, signal?: AbortSignal): Promise<DBTransferRes>;
  /** A reviewed transfer: reads both sides and binds a plan; writes nothing. */
  dbAnalyzeTransfer(req: DBAnalyzeTransferReq): Promise<DBAnalyzeTransferRes>;
  /** A reviewed seed: reads the catalogs and binds a recipe; generates nothing. */
  dbAnalyzeSeed(req: DBAnalyzeSeedReq): Promise<DBAnalyzeSeedRes>;
  /** The first generated rows of a reviewed seed plan; writes nothing. */
  dbPreviewSeed(planId: string, digest: string): Promise<DBSeedPreview>;
  /** A reviewed subset: reads the catalogs and binds a traversal plan; reads no rows and writes nothing. */
  dbAnalyzeSubset(req: DBAnalyzeSubsetReq): Promise<DBAnalyzeSubsetRes>;
  /** A reviewed subset's closure, read without writing; an incomplete preview names the cap that stopped it. */
  dbPreviewSubset(req: DBPreviewSubsetReq): Promise<DBSubsetPreview>;
  /** A reviewed masking recipe: reads the catalog and binds a plan; reads no rows and writes nothing. */
  dbAnalyzeMask(req: DBAnalyzeMaskReq): Promise<DBAnalyzeMaskRes>;
  /** A reviewed masking plan's masked sample, read without writing; the key comes from Vault/Keychain. */
  dbPreviewMask(req: DBPreviewMaskReq): Promise<DBMaskPreview>;
  /** Creates a masking key in Vault/Keychain and returns only its reference. */
  dbGenerateMaskKey(req: DBMaskKeyReq): Promise<DBMaskKeyRes>;
  /** One table of a reviewed masking plan into a file, masked before it is written; token names it for dbExportProgress. Abortable (the file is removed). */
  dbExportMask(token: string, req: DBExportMaskReq, signal?: AbortSignal): Promise<DBExportMaskRes>;
  /** One table of a reviewed seed plan into a file — the values a run would insert, without writing to the database; token names it for dbExportProgress. Abortable (the file is removed). */
  dbExportSeed(token: string, req: DBSeedExportReq, signal?: AbortSignal): Promise<DBExportRes>;
  /** Starts a reviewed plan as a run the backend owns; requestId makes a retry the same run. */
  dbStartOperation(req: DBStartOperationReq): Promise<DBOperationRun>;
  /** Starts a reviewed seed plan as a run the backend owns; requestId makes a retry the same run. */
  dbStartSeedOperation(req: DBStartOperationReq): Promise<DBOperationRun>;
  /** One run's state, counters and report. */
  dbOperation(id: string): Promise<DBOperationRun>;
  /** Asks a run to stop; batches already committed stay. */
  dbCancelOperation(id: string): Promise<DBOperationRun>;
  /** The newest runs, newest first. */
  dbOperationRuns(limit: number): Promise<DBOperationRun[]>;
  /** The saved recipes, the newest change first. */
  dbRecipes(): Promise<DBRecipe[]>;
  /** One saved recipe. */
  dbRecipe(id: string): Promise<DBRecipe>;
  /** Saves a recipe: a new one gets an id and revision 1, an existing one takes the next revision. */
  dbSaveRecipe(r: DBRecipe): Promise<DBRecipe>;
  /** Saves a copy under a new id and name. */
  dbDuplicateRecipe(id: string, name: string): Promise<DBRecipe>;
  /** Renames a recipe; its configuration and revision stay. */
  dbRenameRecipe(id: string, name: string): Promise<DBRecipe>;
  /** Removes a saved recipe; runs it made keep their own snapshot. */
  dbDeleteRecipe(id: string): Promise<void>;
  /** A recipe file: the recipe and the connections it names. No credential is in it. */
  dbExportRecipe(id: string): Promise<DBRecipeFile>;
  /** Saves a recipe file, remapping its connection ids; missing lists the ones this machine has no vault entry for. */
  dbImportRecipe(req: DBRecipeImportReq): Promise<DBRecipeImportRes>;
  /** My scripts, kept on the server for the signed-in account (API-DB-SCRIPT-LIST), the newest change first. */
  dbScripts(): Promise<DBSavedScript[]>;
  /** Saves one (API-DB-SCRIPT-SAVE): an id the account doesn't have yet creates it, otherwise it updates it. */
  dbSaveScript(s: DBSavedScript): Promise<DBSavedScript>;
  /** Removes one (API-DB-SCRIPT-DELETE). */
  dbDeleteScript(id: string): Promise<void>;
  /** The dashboards I own or that are shared with me (API-DB-BOARD-LIST). */
  dbBoards(): Promise<DBBoard[]>;
  /** Creates or changes one of mine (API-DB-BOARD-SAVE). */
  dbSaveBoard(b: DBBoardSave): Promise<DBBoard>;
  /** Removes one of mine (API-DB-BOARD-DELETE). */
  dbDeleteBoard(id: string): Promise<void>;
  /** The accounts and roles a dashboard can be shared with (API-DB-BOARD-PEOPLE). */
  dbBoardPeople(): Promise<DBBoardPeople>;
  /** Runs one tile for me, with the filter values given (API-DB-BOARD-RUN); fresh: past the cache. */
  dbRunBoard(id: string, tile: number, params: Record<string, string>, fresh: boolean): Promise<DBBoardRun>;
  /** What lets me share (API-PERM-ME: the server-wide switch and my grants); undefined where there is no sharing (the desktop app). */
  shareAccess(): Promise<ShareAccess | undefined>;
  /** A snapshot link of picked rows (API-SHARE-CREATE). */
  shareCreate(req: ShareCreateReq): Promise<ShareCreated>;
  /** The rows a share link opens (API-SHARE-OPEN). */
  shareOpen(token: string): Promise<ShareOpened>;
  /** My share links (API-SHARE-LIST, US-P4.2.3). */
  shareList(): Promise<MyShare[]>;
  /** Removes one of my share links — Stop for a ref link (API-SHARE-DELETE). */
  shareDelete(id: string): Promise<void>;
  /** How many days a finished run's report is kept. */
  dbOperationRetention(): Promise<number>;
  /** Changes it (1 to 3650 days). */
  dbSetOperationRetention(days: number): Promise<number>;
  /** Two tables' rows matched by a key — only in one, the other, or not alike (sampled when big). Abortable. */
  dbCompare(req: DBCompareReq, signal?: AbortSignal): Promise<DBCompareRes>;
  /** One of them's definition, as the engine gives it. */
  dbObjectDDL(id: string, database: string, schema: string, o: DBSchemaObject): Promise<string>;
  /** What each statement can do (read, tx, unknown, write, ddl) and why to ask before it runs — nothing runs. */
  dbClassify(driver: string, sql: string): Promise<DBStmt[]>;
  dbEndSession(id: string, session: string): Promise<void>;
  dbClose(id: string): Promise<void>;
  /** The connections open now: one idle 30 minutes is closed by Melaio. */
  dbOpenIds(): Promise<string[]>;
  /** The open panel for a SQLite file ("" = cancelled). */
  dbPickFile(): Promise<string>;
  /** Asks for a file to import (CSV, TSV, JSON, JSON lines, XLSX); "" = cancelled. */
  dbPickImportFile(): Promise<string>;
  // Redis connections (driver "redis"): the key browser, the workbench, INFO and Pub/Sub. db: the database index.
  redisScan(id: string, req: RedisScanReq, signal?: AbortSignal): Promise<RedisScanRes>;
  redisKey(id: string, req: RedisKeyReq, signal?: AbortSignal): Promise<RedisKeyValue>;
  /** The browser's edits: one command, or several as MULTI … EXEC; rejects with the first error. */
  redisCmd(id: string, req: RedisCmdReq): Promise<RedisValue[]>;
  /** The workbench: a command a line (redis-cli quoting), in order. Abortable. */
  redisExec(id: string, db: number, text: string, signal?: AbortSignal): Promise<RedisExecRes[]>;
  redisInfo(id: string): Promise<RedisInfo>;
  /** Starts a Pub/Sub listener; resolves its id. */
  redisSubscribe(id: string, channels: string[], patterns: string[]): Promise<string>;
  /** What the listener heard after seq `after`. */
  redisMessages(id: string, sub: string, after: number): Promise<RedisSubState>;
  redisUnsubscribe(id: string, sub: string): Promise<void>;
  /** Elasticsearch connections (driver "elasticsearch"): one request to the REST API — any status is an answer. Abortable. */
  esRequest(id: string, req: ESRequest, signal?: AbortSignal): Promise<ESResponse>;
  /** S3 connections (driver "s3"): list buckets (or report ListBuckets denied). Abortable. */
  s3Buckets(id: string, signal?: AbortSignal): Promise<S3BucketList>;
  /** S3 connections: verify a bucket exists and is accessible (HeadBucket). Abortable. */
  s3CheckBucket(id: string, bucket: string, signal?: AbortSignal): Promise<S3Bucket>;
  /** S3: one page (up to 1,000) of a bucket's folders and objects under req.prefix, from req.token. Abortable. */
  s3Objects(id: string, req: S3ListReq, signal?: AbortSignal): Promise<S3ObjectList>;
  /** S3: an object's HeadObject answer (content-type, ETag, metadata) and its tags. Abortable. */
  s3Head(id: string, bucket: string, key: string, signal?: AbortSignal): Promise<S3ObjectHead>;
  /** S3: an object up to 1 MB as text or an image (base64). Abortable. */
  s3Preview(id: string, bucket: string, key: string, signal?: AbortSignal): Promise<S3Preview>;
  /** S3: a presigned GET (read) or PUT (replace) link that lasts req.seconds; read only refuses PUT. Abortable. */
  s3Presign(req: S3PresignReq, signal?: AbortSignal): Promise<string>;
  /** S3: replaces an object's content type, Cache-Control and user metadata (copy in place, bytes kept); resolves the new head. Abortable. */
  s3SetMeta(req: S3MetaReq, signal?: AbortSignal): Promise<S3ObjectHead>;
  /** S3: replaces an object's tags (at most 10); an empty set removes them all. A read only connection refuses. */
  s3SetTags(req: S3TagsReq): Promise<void>;
  /** S3: what a delete would remove — a prefix (ending in /) with everything under it (the screen says how many first). Abortable. */
  s3DeletePreview(req: S3DeleteReq, signal?: AbortSignal): Promise<string[]>;
  /** S3: deletes those objects (in batches of 1,000, on the server); resolves how many. A read only connection refuses. */
  s3Delete(req: S3DeleteReq): Promise<number>;
  /** S3: copies keys (objects or prefixes) to dstBucket/dstPrefix; move deletes the sources once every copy is done. Resolves how many. */
  s3Copy(req: S3CopyReq): Promise<number>;
  /** S3: renames one object (copy, then delete the old key). */
  s3Rename(req: S3RenameReq): Promise<void>;
  /** S3: makes a folder marker — an empty object whose key ends in /; resolves the key. */
  s3Mkdir(id: string, bucket: string, key: string): Promise<string>;
  /** S3: makes a bucket (name, region). */
  s3CreateBucket(id: string, name: string, region: string): Promise<S3Bucket>;
  /** S3: deletes an empty bucket; a bucket with objects is refused and nothing in it is deleted. */
  s3DeleteBucket(id: string, bucket: string): Promise<void>;
  /** S3: starts an upload (files and folders into bucket/prefix); resolves its id. Progress and the end: onS3. */
  s3Transfer(req: S3TransferReq): Promise<string>;
  /** S3: the keys an upload would replace (to ask before); a read only connection refuses the upload. */
  s3UploadConflicts(req: S3TransferReq): Promise<string[]>;
  /** S3: stops a running transfer (a multipart upload is aborted, a download leaves no file); its end comes through onS3 with error "canceled". */
  s3Cancel(id: string): Promise<void>;
  /** S3: files or folders to upload (open panel); [] = cancelled. */
  s3PickUpload(): Promise<string[]>;
  onS3(handler: (e: S3Event) => void): () => void;
  /** Files and folders dragged from Finder onto a bucket view (the window's native drop, windows.go). */
  onS3Drop(handler: (d: S3Drop) => void): () => void;
  // Network tool: where a connection breaks, layer by layer.
  /** DNS → TCP → TLS → HTTP / SSH for a URL, host:port or user@host. */
  netDiagnose(req: NetReq, signal?: AbortSignal): Promise<NetReport>;
  /** The routers on the way to a host (traceroute / tracert). */
  netRoute(host: string, signal?: AbortSignal): Promise<NetRoute>;
  // Brokers tool: message broker connections (Vault entries of kind "broker"; Kafka now, NATS and RabbitMQ next).
  /** Connects with a connection being edited and says what it reached. Abortable. */
  brokerTest(req: { entry: Partial<VaultEntry> & { kind: "broker" }; change: VaultChange }, signal?: AbortSignal): Promise<BrokerInfo>;
  brokerOpen(id: string, signal?: AbortSignal): Promise<BrokerInfo>;
  brokerClose(id: string): Promise<void>;
  kafkaTopics(id: string, signal?: AbortSignal): Promise<KafkaTopic[]>;
  kafkaTopic(id: string, name: string, signal?: AbortSignal): Promise<KafkaTopicInfo>;
  kafkaCreateTopic(id: string, req: KafkaCreateTopicReq): Promise<void>;
  kafkaDeleteTopic(id: string, name: string): Promise<void>;
  kafkaAddPartitions(id: string, name: string, add: number): Promise<void>;
  /** value null: back to the cluster's default. */
  kafkaSetTopicConfig(id: string, topic: string, key: string, value: string | null): Promise<void>;
  /** Deletes every message the topic holds now. */
  kafkaPurgeTopic(id: string, name: string): Promise<void>;
  kafkaGroups(id: string, signal?: AbortSignal): Promise<KafkaGroup[]>;
  kafkaGroup(id: string, name: string, signal?: AbortSignal): Promise<KafkaGroupInfo>;
  kafkaDeleteGroup(id: string, name: string): Promise<void>;
  /** Moves an empty group's committed offsets. */
  kafkaResetOffsets(id: string, req: KafkaResetReq): Promise<void>;
  /** US-P111.4.1: moves an empty group's offset partition by partition (preview: only where they'd go). */
  kafkaEditOffsets(id: string, req: KafkaEditOffsetsReq): Promise<KafkaOffsetPlan[]>;
  /** Deletes a group's committed offsets on a topic or one of its partitions. */
  kafkaDeleteOffsets(id: string, req: KafkaDeleteOffsetsReq): Promise<void>;
  /** The groups with offsets on a topic (its Consumers tab). Abortable. */
  kafkaTopicGroups(id: string, topic: string, signal?: AbortSignal): Promise<KafkaTopicGroup[]>;
  /** US-P111.5.1 — the cluster: version, controller, counts, the partitions that aren't healthy. Abortable. */
  kafkaCluster(id: string, signal?: AbortSignal): Promise<KafkaClusterInfo>;
  /** A broker's configs by source, its log dirs and topics by size. Abortable. */
  kafkaBroker(id: string, broker: number, signal?: AbortSignal): Promise<KafkaBrokerDetail>;
  /** Sets a dynamic config on a broker; null deletes it. */
  kafkaSetBrokerConfig(id: string, broker: number, key: string, value: string | null): Promise<void>;
  /** Several of a topic's configs in one change; null: back to the default. */
  kafkaSetTopicConfigs(id: string, topic: string, set: Record<string, string | null>): Promise<void>;
  /** Moves a topic's partitions (or only works out the moves, req.preview). */
  kafkaReassign(id: string, req: KafkaReassignReq): Promise<KafkaPartitionMove[]>;
  /** A topic's partitions still moving. Abortable. */
  kafkaReassignments(id: string, topic: string, signal?: AbortSignal): Promise<KafkaReassignment[]>;
  /** partitions []: all of the topic's moves. */
  kafkaCancelReassign(id: string, topic: string, partitions: number[]): Promise<void>;
  kafkaElectLeaders(id: string, topic: string): Promise<KafkaElection[]>;
  kafkaCloneTopic(id: string, from: string, to: string): Promise<void>;
  kafkaRecreateTopic(id: string, name: string): Promise<void>;
  /** A topic's markdown note ("": none). Abortable. */
  kafkaTopicNote(id: string, topic: string, signal?: AbortSignal): Promise<string>;
  /** "" deletes the note. */
  kafkaSaveTopicNote(id: string, topic: string, note: string): Promise<void>;
  /** Throughput from the connection's Prometheus. Abortable. */
  kafkaMetrics(id: string, req: KafkaMetricsReq, signal?: AbortSignal): Promise<KafkaMetricsRes>;
  // US-P111.6.1: the Security page and a topic's ACLs tab (each needs Security).
  kafkaACLs(id: string, filter: KafkaACLFilter, signal?: AbortSignal): Promise<KafkaACLList>;
  kafkaTopicACLs(id: string, topic: string, signal?: AbortSignal): Promise<KafkaACLList>;
  kafkaCreateACL(id: string, acl: KafkaACL): Promise<void>;
  kafkaDeleteACL(id: string, acl: KafkaACL): Promise<void>;
  kafkaScramUsers(id: string, signal?: AbortSignal): Promise<KafkaScramUser[]>;
  kafkaScramSave(id: string, req: KafkaScramReq): Promise<void>;
  kafkaScramDelete(id: string, user: string, mechanism: string): Promise<void>;
  kafkaQuotas(id: string, signal?: AbortSignal): Promise<KafkaQuota[]>;
  kafkaSetQuota(id: string, req: KafkaQuotaReq): Promise<void>;
  kafkaDeleteQuota(id: string, entity: KafkaQuotaEntity[]): Promise<void>;
  /** US-P111.7.1: the connection's Connect clusters with their connectors; one that doesn't answer has its error, the others still list. */
  kafkaConnectClusters(id: string): Promise<KafkaConnectCluster[]>;
  kafkaConnector(id: string, cluster: string, name: string): Promise<KafkaConnectorInfo>;
  kafkaConnectPlugins(id: string, cluster: string): Promise<KafkaConnectPlugin[]>;
  /** errors by field, from /connector-plugins/{plugin}/config/validate; Save saves only when there is none. */
  kafkaConnectorValidate(id: string, req: KafkaConnectorSaveReq): Promise<KafkaConnectValidation>;
  kafkaConnectorSave(id: string, req: KafkaConnectorSaveReq): Promise<KafkaConnectValidation>;
  kafkaConnectorAction(id: string, req: KafkaConnectActionReq): Promise<void>;
  kafkaKsqlInfo(id: string): Promise<KafkaKsqlLists>;
  kafkaKsql(id: string, req: KafkaKsqlReq): Promise<KafkaKsqlResult[]>;
  /** a SELECT or PRINT: poll its rows with brokerTailMessages, stop it with brokerUntail. */
  kafkaKsqlStream(id: string, req: KafkaKsqlReq): Promise<KafkaKsqlStarted>;
  kafkaKsqlTerminate(id: string, query: string): Promise<void>;
  kafkaRedpanda(id: string): Promise<KafkaRedpandaState>;
  kafkaTransformDelete(id: string, name: string): Promise<void>;
  kafkaDebugBundleStart(id: string): Promise<KafkaDebugBundle>;
  /** where the bundle was saved ("": the save was cancelled); on the web, the file's name. */
  kafkaDebugBundleDownload(id: string, filename: string): Promise<string>;
  kafkaPublish(id: string, req: KafkaPublishReq): Promise<BrokerMessage>;
  /** Messages already in a topic, oldest first. Abortable. */
  kafkaRead(id: string, req: KafkaReadReq, signal?: AbortSignal): Promise<KafkaReadRes>;
  /** The connection's Schema Registry subjects (configured false: it names none). Abortable. */
  kafkaSchemas(id: string, signal?: AbortSignal): Promise<KafkaSchemaList>;
  kafkaSchemaSubject(id: string, subject: string, signal?: AbortSignal): Promise<KafkaSchemaSubjectInfo>;
  kafkaSchemaCreate(id: string, req: KafkaSchemaCreateReq): Promise<KafkaSchemaVersion>;
  kafkaSchemaDelete(id: string, req: KafkaSchemaDeleteReq): Promise<void>;
  /** subject "": the global level; level "": the subject follows the global one. Resolves the level now set. */
  kafkaSchemaSetCompat(id: string, subject: string, level: string): Promise<string>;
  /** US-P111.2.2: the connection's masking rules and .proto files (abortable); saving replaces them (needs DDL). */
  kafkaSerdeConfig(id: string, signal?: AbortSignal): Promise<KafkaSerdeConfig>;
  kafkaSaveSerdeConfig(id: string, cfg: KafkaSerdeConfig): Promise<KafkaSerdeConfig>;
  /** Starts a live tail; resolves its id. */
  brokerTail(id: string, req: BrokerTailReq): Promise<string>;
  /** What the tail heard after seq `after`. */
  brokerTailMessages(id: string, tail: string, after: number): Promise<BrokerTailState>;
  brokerUntail(id: string, tail: string): Promise<void>;
  /** US-P111.3.1: starts a filtered scan on the server (a filter that doesn't parse rejects, with its line and column); poll it with brokerTailMessages (its counts in scan), stop it with brokerUntail. */
  kafkaScan(id: string, req: KafkaScanReq): Promise<string>;
  /** Writes messages as JSON or CSV: Melaio One asks where, the web downloads it (needs Export). Abortable. */
  kafkaExport(id: string, req: KafkaExportReq, signal?: AbortSignal): Promise<KafkaExportRes>;
  /** Deletes a partition's messages before an offset or a time (needs Write); resolves its start offset now. */
  kafkaDeleteRecords(id: string, req: KafkaDeleteRecordsReq): Promise<number>;
  // NATS connections (driver "nats"): JetStream's streams, consumers and key-value; publish and request (tails: brokerTail on subjects).
  natsAccount(id: string, signal?: AbortSignal): Promise<NATSAccount>;
  natsStreams(id: string, signal?: AbortSignal): Promise<NATSStream[]>;
  natsStream(id: string, name: string, signal?: AbortSignal): Promise<NATSStream>;
  /** create: a new stream; otherwise changes the one of that name. */
  natsSaveStream(id: string, s: Partial<NATSStream> & { name: string }, create: boolean): Promise<void>;
  natsDeleteStream(id: string, name: string): Promise<void>;
  /** subject "": every message. */
  natsPurgeStream(id: string, name: string, subject: string): Promise<void>;
  /** Messages stored in a stream, oldest first (offset: the sequence). Abortable. */
  natsRead(id: string, req: NATSReadReq, signal?: AbortSignal): Promise<BrokerReadRes>;
  natsDeleteMsg(id: string, stream: string, seq: number): Promise<void>;
  natsConsumers(id: string, stream: string, signal?: AbortSignal): Promise<NATSConsumer[]>;
  natsSaveConsumer(id: string, stream: string, c: Partial<NATSConsumer> & { name: string }): Promise<void>;
  natsDeleteConsumer(id: string, stream: string, name: string): Promise<void>;
  natsBuckets(id: string, signal?: AbortSignal): Promise<NATSBucket[]>;
  natsSaveBucket(id: string, b: Partial<NATSBucket> & { name: string }): Promise<void>;
  natsDeleteBucket(id: string, name: string): Promise<void>;
  natsKeys(id: string, bucket: string, signal?: AbortSignal): Promise<NATSKeys>;
  natsEntry(id: string, bucket: string, key: string, signal?: AbortSignal): Promise<NATSEntryRes>;
  /** Resolves the key's new revision. */
  natsPut(id: string, bucket: string, key: string, value: string, bin: boolean): Promise<number>;
  /** purge: its history goes too. */
  natsDeleteKey(id: string, bucket: string, key: string, purge: boolean): Promise<void>;
  natsPublish(id: string, req: NATSPublishReq): Promise<BrokerMessage>;
  /** Sends and waits for one answer. Abortable. */
  natsRequest(id: string, req: NATSPublishReq, signal?: AbortSignal): Promise<NATSReply>;
  // RabbitMQ connections (driver "rabbitmq"): the management API's overview, queues, exchanges, bindings, connections; publishing over AMQP (tails: brokerTail with topics = [exchange, …binding keys]).
  rabbitOverview(id: string, signal?: AbortSignal): Promise<RabbitOverview>;
  rabbitQueues(id: string, signal?: AbortSignal): Promise<RabbitQueue[]>;
  rabbitQueue(id: string, name: string, signal?: AbortSignal): Promise<RabbitQueueInfo>;
  rabbitSaveQueue(id: string, req: RabbitQueueReq): Promise<void>;
  rabbitDeleteQueue(id: string, name: string): Promise<void>;
  /** Deletes the messages ready in the queue. */
  rabbitPurgeQueue(id: string, name: string): Promise<void>;
  /** Messages from the queue's front (remove false: they go back). */
  rabbitGet(id: string, req: RabbitGetReq): Promise<BrokerReadRes>;
  rabbitExchanges(id: string, signal?: AbortSignal): Promise<RabbitExchange[]>;
  rabbitExchange(id: string, name: string, signal?: AbortSignal): Promise<RabbitExchangeInfo>;
  rabbitSaveExchange(id: string, req: RabbitExchangeReq): Promise<void>;
  rabbitDeleteExchange(id: string, name: string): Promise<void>;
  rabbitBind(id: string, b: Pick<RabbitBinding, "source" | "destination" | "destinationType" | "routingKey">): Promise<void>;
  rabbitUnbind(id: string, b: RabbitBinding): Promise<void>;
  rabbitConnections(id: string, signal?: AbortSignal): Promise<RabbitConnection[]>;
  rabbitCloseConnection(id: string, name: string): Promise<void>;
  /** Rejects when no queue got it (published as mandatory, with a confirm). */
  rabbitPublish(id: string, req: RabbitPublishReq): Promise<BrokerMessage>;
  localVersionText(repoId: string, path: string, id: string): Promise<string>;
  termWrite(id: string, data: string): Promise<void>;
  termResize(id: string, cols: number, rows: number): Promise<void>;
  /** The program in a terminal's foreground (core.TermProc, US-P21.2.2): name, and the script when it is an interpreter; name "" = unknown. */
  termForeground(id: string): Promise<TermProc>;
  termClose(id: string): Promise<void>;
  /** Records a terminal's output (escape sequences stripped, never its input) to a log file; returns the path. */
  termRecord(id: string, name: string, on: boolean): Promise<string>;
  termLogDir(): Promise<string>;
  /** The recordings, newest first, with what each one is (Logs in the SSH workspace). */
  termLogs(): Promise<TermLog[]>;
  termLogRead(path: string): Promise<TermLogText>;
  termLogDelete(paths: string[]): Promise<void>;
  // Beepost: HTTP requests, flows, environments (the UI's JSON, kept by the core)
  beeItems(): Promise<BeeItem[]>;
  beeSave(it: Partial<BeeItem> & { kind: BeeKind }): Promise<BeeItem>;
  /** A folder goes with everything in it. */
  beeDelete(id: string): Promise<void>;
  /** The project's Beepost notebooks under .melaio/beepost (US-P97.1.1): validated, with the hash they were read at. */
  repoBeeCollections(repoId: string): Promise<import("./types").RepoCollectionFile[]>;
  /** Writes a notebook (text = its JSON), atomically; the file after. */
  repoBeeCollectionWrite(repoId: string, file: string, text: string): Promise<import("./types").RepoCollectionFile>;
  /** The same, only while the file is still the bytes hashed base ("" any): else a "beepost-conflict" error (US-P97.1.3). */
  repoBeeCollectionWriteIf(repoId: string, file: string, text: string, base: string): Promise<import("./types").RepoCollectionFile>;
  /** Makes .melaio/beepost/<slug>.json (an env under env/) holding one request, flow or environment; the file. */
  repoBeeCollectionCreate(repoId: string, name: string, kind: string): Promise<import("./types").RepoCollectionFile>;
  repoBeeCollectionDelete(repoId: string, file: string): Promise<void>;
  /** A document as a file's bytes in base64 (US-P97.6): Markdown, HTML, or a PDF made by the PDF engine. */
  exportDocument(req: import("./types").DocumentExportReq): Promise<import("./types").DocumentExport>;
  /** Sends a request from the core (no CORS); no answer at all comes back in `error`. Abortable. */
  beeSend(req: BeeSendReq, signal?: AbortSignal): Promise<BeeResponse>;
  /** Empty service lists services; otherwise returns that service's methods. Abortable. */
  beeGRPCDiscover(req: BeeSendReq, service: string, signal?: AbortSignal): Promise<BeeGRPCDiscovery>;
  /** An interactive WebSocket / SSE session (US-P20.3.3) under the window's id, open until beeStreamClose (or the server
   *  ends it); what comes and goes arrives through onBee ("session"). The answer is the handshake's; error: it didn't open. */
  beeStreamOpen(id: string, req: BeeSendReq, signal?: AbortSignal): Promise<BeeResponse>;
  beeStreamSend(id: string, text: string): Promise<void>;
  /** A WebSocket ping frame; it and its pong show in the log. */
  beeStreamPing(id: string): Promise<void>;
  beeStreamClose(id: string): Promise<void>;
  /** The requests sent, newest first (secret headers masked). */
  beeHistory(limit: number): Promise<BeeHistoryEntry[]>;
  beeClearHistory(): Promise<void>;
  /** A request's saved versions, newest first: who saved each (you, an AI, a restore), when, and its content. */
  beeVersions(itemId: string): Promise<BeeVersion[]>;
  /** Makes a version the request's content again (saved, and kept as a new version); the request as saved. */
  beeRestoreVersion(itemId: string, versionId: string): Promise<BeeItem>;
  /** Forgets the OAuth2 tokens kept (in the Keychain): the next request signs in again. */
  beeForgetTokens(): Promise<void>;
  /** A folder's or collection's last runs (US-P20.4.1), newest first. */
  beeRuns(root: string): Promise<BeeRunRecord[]>;
  /** Keeps a run (the newest 20 of its folder or collection stay); resolves it as kept — masked, capped. */
  beeSaveRun(r: Omit<BeeRunRecord, "id" | "at">): Promise<BeeRunRecord>;
  /** A cookie jar (US-P20.3.4, kept in the Keychain): what it holds, by domain, path and name. */
  beeCookies(jar: string): Promise<BeeCookie[]>;
  /** Changes a jar; what it holds then. A cookie that isn't valid changes nothing. */
  beeEditCookies(jar: string, e: BeeCookieEdit): Promise<BeeCookie[]>;
  /** An AI over MCP: items it saved, runs it asks for (bee_run) and stops. */
  onBee(handler: (e: BeeEvent) => void): () => void;
  /** A run an AI asked for: what came back (JSON), or why it couldn't run. */
  beeRunDone(id: string, result: string, error: string): Promise<void>;
  /** Intercept (US-P35.1.1): a project's browser-pane queue — what waits, and what went on without the user. */
  beeIntercept(repoID: string): Promise<BeeIntercept>;
  /** Turns Intercept on (response: stop the answers too), or off, which forwards what waited (US-P35.1.1/AC5). */
  setBeeIntercept(repoID: string, on: boolean, response: boolean): Promise<BeeIntercept>;
  /** Lets a stopped message go with the user's edits (US-P35.1.1/AC2, AC4). */
  beeInterceptForward(repoID: string, id: string, e: BeeInterceptEdit): Promise<void>;
  /** Refuses a stopped message: the page sees a network error (US-P35.1.1/AC3). */
  beeInterceptDrop(repoID: string, id: string): Promise<void>;
  /** Traffic (US-P35.1.2): a project's captured requests and responses, newest first, with the filters the Site map sets. */
  beeTraffic(repoID: string, f: BeeTrafficFilter): Promise<BeeTrafficList>;
  /** One captured request whole: headers and bodies (US-P35.1.2/AC3). */
  beeTrafficDetail(repoID: string, id: string): Promise<BeeTrafficEntry>;
  /** Removes the captured requests the filters match; how many went (US-P35.1.2/AC4). */
  deleteBeeTraffic(repoID: string, f: BeeTrafficFilter): Promise<number>;
  /** Removes every captured request of a project (US-P35.1.2/AC4). */
  clearBeeTraffic(repoID: string): Promise<void>;
  /** Target scope (US-P35.4.1): the hosts and paths a project's Beepost sends to — what a send is judged by (AC1, AC3). */
  beeScope(repoID: string): Promise<BeeScope>;
  saveBeeScope(sc: BeeScope): Promise<BeeScope>;
  /** Match & Replace (US-P35.4.2): a project's rules that rewrite traffic as it goes by, in order (AC1, AC4). */
  beeRules(repoID: string): Promise<BeeRules>;
  saveBeeRules(rs: BeeRules): Promise<BeeRules>;
  /** Runs rules, saved or not, on a sample and names those that changed it; nothing is sent (AC2). */
  previewBeeRules(req: { repoId?: string; rules: BeeRule[]; sample: BeeRuleSample }): Promise<BeeRulesPreview>;
  /** A change an AI asked to run on a database (db_execute), to allow or refuse — or (cancel) given up on. */
  onDBAsk(handler: (e: DBAskEvent) => void): () => void;
  /** The user's answer to an ask: allow runs exactly the SQL it showed, once. */
  dbAskDone(id: string, allow: boolean): Promise<void>;
  /** Where the assistant's app_go sends the app: the screen to open (US-P32.3.1/AC1). */
  onAppGo(handler: (g: AppGo) => void): () => void;
  /** Mei's asks to the window ("mei:ui": app_snapshot, US-P41.2.1); each is answered with answerMeiUI. */
  onMeiUI(handler: (r: MeiUIReq) => void): () => void;
  /** The window's answer to one ask: its result, or why it failed (err). */
  answerMeiUI(id: string, result: string, err: string): Promise<void>;
  /** Output (base64) and exits of every terminal. */
  onTerm(handler: (e: TermEvent) => void): () => void;
  // app
  getSettings(): Promise<Settings>;
  saveSettings(s: Settings): Promise<Settings>;
  /** Changes only the fields the patch names, against the latest saved settings; null clears one (US-P14.1.2). */
  patchSettings(p: SettingsPatch): Promise<Settings>;
  /** Settings › Network (US-P44.4.1): the pool with each item's health, numbers and the tools on it; each tool's binding. */
  networkStatus(): Promise<NetworkStatus>;
  /** One request through pool item id: its time and public IP, or its error; shown, never saved. */
  testProxyItem(id: string): Promise<ProxyTest>;
  /** Removes pool item id; the tools bound to it move to `to` ("" = drop it). Refused while tools use it and confirm is false (US-P44.1.1). */
  deleteProxyItem(id: string, to: string, confirm: boolean): Promise<Settings>;
  gitVersion(): Promise<string>;
  /** git ls-remote origin: does the repository's remote answer with this machine's credentials. */
  checkRemote(repoId: string): Promise<RemoteCheck>;
  /** The Melaio account (optional): who is signed in to melaio.com. */
  account(): Promise<Account>;
  /** The signed-in account's teams (P94); empty when signed out. */
  teams(): Promise<VaultTeam[]>;
  /** Managing teams (P94) — free while Melaio has no plans. */
  teamCreate(name: string): Promise<VaultTeam>;
  teamRename(teamId: string, name: string): Promise<VaultTeam>;
  teamDelete(teamId: string): Promise<void>;
  teamMembers(teamId: string): Promise<TeamMember[]>;
  teamInvites(teamId: string): Promise<TeamInvite[]>;
  /** Invites an address; the answer carries `link`, to copy it when email is off. */
  teamInvite(teamId: string, email: string, role: "member" | "admin"): Promise<TeamInvite>;
  teamSetRole(teamId: string, userId: string, role: VaultTeamRole): Promise<void>;
  teamRemove(teamId: string, userId: string): Promise<void>;
  teamLeave(teamId: string): Promise<void>;
  /** Signs in on melaio.com in the browser; resolves once the site sends the browser back to Melaio. */
  signIn(): Promise<Account>;
  signOut(): Promise<void>;
  dataDir(): Promise<string>;
  openURL(url: string): Promise<void>;
  /** A system notification (window in the background); clicking it emits gm:notify-open with `target`. */
  notify(id: string, title: string, subtitle: string, body: string, target: string): Promise<void>;
  /** The attention inbox's notification (US-P21.3.1): as notify, with its sound on or off. */
  notifyAgent(id: string, title: string, subtitle: string, body: string, target: string, sound: boolean): Promise<void>;
  /** The Dock badge: a count, 0 removes it. */
  setBadge(n: number): Promise<void>;
  revealPath(path: string): Promise<void>;
  /** Opens a file on this Mac in its app (the text editor when none claims it). */
  openLocal(path: string): Promise<void>;
  /** Selects the file in Finder. */
  showInFinder(path: string): Promise<void>;
  /** Makes a folder inside a project. */
  createDir(repoId: string, rel: string): Promise<void>;
  /** File tree: what a delete would remove (git state, Trash available). */
  previewDelete(repoId: string, rels: string[]): Promise<DeletePreview>;
  /** Moves paths to the Trash; permanent (no Trash on this OS) only after a second confirmation. */
  deletePaths(repoId: string, rels: string[], permanent: boolean): Promise<DeleteRes>;
  renamePath(repoId: string, from: string, to: string): Promise<void>;
  /** Copies a file next to itself ("name copy.ext"); resolves the copy's path. */
  duplicatePath(repoId: string, rel: string): Promise<string>;
  /** File tree paste: copies srcs into toDir ("" = the root): project paths, or with outside absolute paths (files
   *  copied in Finder). Resolves the copies' paths ("name copy.ext" when the name is taken). */
  copyPaths(repoId: string, srcs: string[], toDir: string, outside: boolean): Promise<string[]>;
  /** The file paths on the system clipboard (files copied in Finder); [] when it holds none. */
  clipboardFiles(): Promise<string[]>;
  copyText(text: string): Promise<boolean>;
  // in-app updates (app_update.go)
  updateState(): Promise<UpdateInfo>;
  /** Asks melaio.com for the latest release now. */
  updateCheck(): Promise<UpdateInfo>;
  /** Downloads and verifies the update in the background; progress arrives through onUpdate. */
  updateDownload(): Promise<void>;
  /** Quits Melaio and installs the downloaded update; the new version opens by itself. */
  updateInstall(): Promise<void>;
  onUpdate(h: (u: UpdateInfo) => void): Promise<() => void>;
  // spec-driven development (internal/specs)
  /** The project's spec folders and user stories (one US-*.md per story); a summary without the criteria. */
  specs(repoId: string): Promise<SpecSet>;
  /** specs() past an outside task source's 60-second cache: the SDD screen's Refresh (US-P91.3.2/AC4). */
  refreshSpecs(repoId: string): Promise<SpecSet>;
  /** Where the project's stories are stuck, one root cause each, most stories held up first (US-P79.1.2). */
  specBlockers(repoId: string): Promise<SpecBlockerReport>;
  /** The blocker scan, each blocker explained by one read-only AI turn in numbered steps; no blocker, no AI turn (US-P79.2.1). */
  diagnoseBlockers(repoId: string): Promise<SpecBlockerDiagnosis>;
  /** One folder's stories with their acceptance criteria. */
  specDetail(repoId: string, folder: string): Promise<SpecSet>;
  /** The conversation each story's implementation runs in. */
  storyRuns(repoId: string): Promise<StoryRun[]>;
  /** Points a story at its conversation; an empty convId forgets it. */
  setStoryRun(repoId: string, run: StoryRun): Promise<void>;
  /** Copies the runs the UI kept in localStorage in once (kept ones win). */
  importStoryRuns(runs: Record<string, Record<string, string>>): Promise<void>;
  /** The model or team each spec folder implements with (US-P22.4.1). */
  specChoices(repoId: string): Promise<SpecChoice[]>;
  /** Saves a spec folder's choice; both empty forgets it. */
  setSpecChoice(repoId: string, choice: SpecChoice): Promise<void>;
  /** The worktree a spec's stories run in, and whether it is still there (US-P37.4.1 AC6). */
  specWorktreeOf(repoId: string, folder: string): Promise<SpecWorktreeState>;
  /** A file in a spec's own worktree, where a chat implementing its story edits the code (missing: not there). */
  readSpecWorktreeFile(repoId: string, folder: string, path: string): Promise<FileContent>;
  writeSpecWorktreeFile(repoId: string, folder: string, path: string, text: string): Promise<void>;
  /** Makes (or reuses) a spec's own worktree on its branch (US-P37.4.1). */
  ensureSpecWorktree(repoId: string, req: SpecWorktreeReq): Promise<SpecWorktree>;
  /** The project's spec worktrees and their state (US-P37.4.2 AC1, AC5). */
  specWorktrees(repoId: string): Promise<SpecWorktreeInfo[]>;
  /** Cleans up a clean, merged spec worktree; anything else is kept with the reason (US-P37.4.2 AC2). */
  removeSpecWorktree(repoId: string, req: SpecWorktreeRemoveReq): Promise<SpecWorktreeRemoved>;
  /** Merges a spec's branch into its base in the main checkout (the user clicked Merge); returns the base's new head. */
  mergeSpecWorktree(repoId: string, folder: string): Promise<string>;
  /** Other spec worktrees sharing files with a story about to start (US-P37.4.2 AC3). */
  specWorktreeOverlaps(repoId: string, storyId: string): Promise<WorktreeOverlap[]>;
  /** The prompt that implements one story, from the core (one copy, shared with the benchmark). */
  specImplementPrompt(repoId: string, storyId: string): Promise<string>;
  /** Play all in the core (US-P102.1.2): starts the folder's run, held by the Orchestrator, or returns the one going. */
  startSpecRun(repoId: string, folder: string): Promise<SpecRun>;
  /** A Play all run as kept: the story it runs and the decisions so far. */
  specRun(id: string): Promise<SpecRun>;
  /** The spec folder's run going, else its last one (US-P102.3.3/AC4); null when it never ran. */
  latestSpecRun(repoId: string, folder: string): Promise<SpecRun | null>;
  /** No story of the run starts any more; the one running carries on. */
  stopSpecRun(id: string): Promise<SpecRun>;
  /** Stop in the Orchestrator's conversation (US-P102.3.2/AC1): the story running ends its turn, then the run stops. */
  pauseSpecRun(id: string): Promise<SpecRun>;
  /** A stopped run goes on from the next story (US-P102.3.2/AC1). */
  resumeSpecRun(id: string): Promise<SpecRun>;
  /** A story still to do doesn't run in this run (US-P102.3.2/AC2). */
  skipSpecRunStory(id: string, story: string): Promise<SpecRun>;
  /** A blocked story back to todo; the run starts it next (US-P102.3.2/AC3). */
  rerunSpecRunStory(id: string, story: string): Promise<SpecRun>;
  /** A question for the Orchestrator, answered in its conversation (US-P102.3.2/AC4). */
  askSpecRun(id: string, question: string): Promise<SpecRun>;
  /** Spec files changed (a write, or the file watcher). */
  onSpecsChanged(h: (e: SpecsEvent) => void): Promise<() => void>;
  /** The project's tests as a tree (US-P71.1.2); core builds the index on the first call and keeps it fresh. */
  testTree(repoId: string): Promise<TestTree>;
  /** The Test tab shows (on) or leaves (off) the tree: core's watcher polls only while it shows. */
  testsWatch(repoId: string, on: boolean): Promise<void>;
  /** The one test detector (core): the tests a file's text declares. */
  detectTests(lang: TestSym["lang"], text: string, path?: string): Promise<TestSym[]>;
  /** The tree of a project changed: read `testTree` again. */
  onTests(h: (e: { repoId: string; paths: string[] }) => void): Promise<() => void>;
  /** Runs tests (any item ids: group, file, suite, case); the run engine (US-P71.2.1) reports on `onTestRun`. */
  testRun(repoId: string, req: TestRunReq): Promise<TestRunInfo>;
  testStop(repoId: string, runId: string): Promise<void>;
  testsAffected(repoId: string, base: string, opts: TestAffectedOpts): Promise<TestAffected>;
  /** Why an edit of a test file weakens it ("assert removed", "skip added"…); [] = not weakened (US-P71.4.1). */
  testsWeakened(path: string, before: string, after: string): Promise<string[]>;
  /** Starts the Fix with AI loop of a conversation on these test items; testFix reads it. */
  testFixStart(repoId: string, conv: string, items: string[]): Promise<TestFixLoop>;
  testFix(repoId: string, conv: string): Promise<TestFixLoop>;
  /** Ends the loop (a no-op when the core already did). */
  testFixEnd(repoId: string, conv: string): Promise<void>;
  testCoverage(repoId: string, path: string): Promise<TestCoverageInfo>;
  testsGaps(repoId: string, base: string): Promise<TestGaps>;
  /** The kept runs of a project (newest first) and the flaky items (US-P71.2.3). */
  testHistory(repoId: string): Promise<TestHistory>;
  /** A kept run's own results, also after a restart. */
  testRunResults(repoId: string, runId: string): Promise<TestRunDetail>;
  /** An item's last `n` results, newest first. */
  testItemHistory(repoId: string, itemId: string, n: number): Promise<TestHistResult[]>;
  /** The files that changed since the item last passed; runId "" = its newest failure. */
  testSinceLastPass(repoId: string, itemId: string, runId: string): Promise<TestSincePass>;
  /** A file's text when the item passed (`from` and `ref` as testSinceLastPass gave them). */
  testPassVersion(repoId: string, path: string, from: string, ref: string): Promise<string>;
  /** A security finding into the project's baseline with why (US-P73.1.2/AC3): it no longer fails its rule. */
  acceptSecurityFinding(repoId: string, rule: string, endpoint: string, reason: string): Promise<SecAccepted>;
  /** A security finding out of the project's baseline (US-P73.1.2/AC4): it counts again. */
  removeSecurityAccepted(repoId: string, rule: string, endpoint: string): Promise<void>;
  /** The captured traffic the passive security rules read (US-P73.1.2/AC6). */
  securityTraffic(repoId: string): Promise<SecTraffic>;
  /** The project's attack surface: its endpoints and their state per active pack (US-P73.3.1). */
  secSurface(repoId: string): Promise<SecSurface>;
  /** The project's security report as Markdown, its evidence masked (US-P73.1.2/AC7). */
  securityReport(repoId: string): Promise<string>;
  /** A finding's Discuss / Fix prompt: its rule, endpoints and masked evidence, and the turn's instructions, at most 2,000 tokens (US-P73.3.2/AC1). */
  securityFindingPrompt(repoId: string, item: string, endpoints: string[]): Promise<string>;
  /** What an active pack would send, its hosts and whether they are confirmed (US-P73.2.1/AC2, AC3). */
  securityPlan(repoId: string, pack: string): Promise<SecPlan>;
  /** Confirms a host for 24h: local ones one click, others with the name typed exactly and authorization ticked (US-P73.2.1/AC3). */
  confirmSecurityHost(repoId: string, req: { host: string; typed?: string; authorized?: boolean }): Promise<SecHost>;
  /** The project's active-run audit log, newest first (US-P73.2.1/AC7). */
  securityAudit(repoId: string): Promise<SecAudit[]>;
  /** A read-only core terminal session that replays then streams the run's raw output. */
  testRunTerm(repoId: string, runId: string, cols: number, rows: number): Promise<TermSession>;
  onTestRun(h: (e: TestRunEvent) => void): Promise<() => void>;
  /** Mei started a whole spec (spec_run): one conversation per story, with the model or team and the fallback she chose. */
  onSpecRun(h: (e: SpecRunStart) => void): Promise<() => void>;
  /** Changes a story's status in its frontmatter; resolves the new set. */
  setStoryStatus(repoId: string, req: SpecStatusReq): Promise<SpecSet>;
  /** Makes specs/<id>-<slug>/spec.md (draft). Every spec write below rejects with a SpecConflict cause when the file changed since `base`. */
  createSpec(repoId: string, req: CreateSpecReq): Promise<SpecCreated>;
  /** Adds a story to a spec with the next id in its FR. */
  createStory(repoId: string, req: CreateStoryReq): Promise<SpecCreated>;
  /** Writes a story's form fields (frontmatter and criteria). */
  saveStory(repoId: string, req: SaveStoryReq): Promise<SpecSet>;
  /** Ticks or unticks one acceptance criterion. */
  toggleAC(repoId: string, req: ToggleACReq): Promise<SpecSet>;
  /** Sets a spec.md's status: draft or approved; approving also adds "- <today> · Approved" to its ## Decisions, in the same write. */
  setSpecStatus(repoId: string, req: SpecApprovalReq): Promise<SpecSet>;
  /** Adds "- <day> · Q → A" to a spec's or story's ## Decisions. */
  appendDecision(repoId: string, req: DecisionReq): Promise<SpecSet>;
  /** Removes one decision line from a spec's or story's ## Decisions. */
  removeDecision(repoId: string, req: RemoveDecisionReq): Promise<SpecSet>;
  /** Checks a spec the AI drafted from an idea (nothing is written): size, Out of scope, testable criteria, order. */
  checkSpecDraft(repoId: string, files: SpecDraftFile[]): Promise<SpecDraftCheck>;
  /** Renders a structured draft (spec + stories + AC) and checks it; nothing is written (US-P22.3.4). */
  checkSpecDraftReq(repoId: string, req: SpecDraft): Promise<SpecDraftCheck>;
  /** Writes the structured draft the idea chat previewed: spec.md and one story file each, status draft. */
  createSpecDraft(repoId: string, req: SpecDraft): Promise<SpecDraftCreated>;
  /** What installing the SDD guide would write (specs/README.md, AGENTS.md, CLAUDE.md, the /spec skill); nothing is written. */
  sddGuidePreview(repoId: string): Promise<RepoFileChange[]>;
  /** Writes the picked guide files and previews again; rejects with "changed since the preview" when one changed meanwhile. */
  installSDDGuide(repoId: string, picks: RepoFilePick[]): Promise<RepoFileChange[]>;
  /** Moves a spec folder into <specs dir>/_archive/; rejects with a SpecActive cause when stories still run or wait for review (force: archive anyway). */
  archiveSpec(repoId: string, req: ArchiveSpecReq): Promise<SpecSet>;
  /** Moves an archived spec folder back. */
  unarchiveSpec(repoId: string, folder: string): Promise<SpecSet>;
  /** What converting a Spec Kit or Kiro spec to Melaio's format would write (US-P103.3.1); nothing is written. */
  previewConvertSpec(repoId: string, req: SpecConvertReq): Promise<SpecConvertPlan>;
  /** Writes it once its check has no problem, then keeps or archives the original; no paths when nothing was written. */
  convertSpec(repoId: string, req: SpecConvertReq): Promise<SpecConverted>;
  /** This machine's pins and last opens of the project's spec folders. */
  specMarks(repoId: string): Promise<SpecMark[]>;
  /** The workflows a conversation of the repository can follow: built-in and the project's own (US-P61.2.1). */
  repoWorkflows(repoId: string): Promise<WorkflowList>;
  /** The purposes a conversation of the repository can be for, and the one a new one starts in (US-P23.10.2). */
  repoPurposes(repoId: string): Promise<PurposeList>;
  /** Names the purpose a new conversation of the repository starts in, in its project.json; "" = the default (US-P23.10.2). */
  setRepoPurpose(repoId: string, purpose: string): Promise<PurposeList>;
  /** Writes the files of a workflow proposal the user accepted into .melaio/workflows; the core checks them again first,
   *  and rejects when one is not valid or changed since it was proposed (US-P61.3.1). Resolves to the paths written. */
  writeWorkflowDraft(repoId: string, files: RepoFileChange[]): Promise<string[]>;
  /** Runs one stage's gate for "Next stage"; changes nothing. */
  runWorkflowGate(repoId: string, req: WorkflowGateReq): Promise<GateResult>;
  /** The file a stage leaves, from its template (US-P61.2.2): where it goes and its text when it isn't there yet. Writes nothing. */
  stageArtefact(repoId: string, req: StageArtefactReq): Promise<StageArtefact>;
  /** Pins or unpins spec folders (by folder name). */
  pinSpecs(repoId: string, folders: string[], pinned: boolean): Promise<void>;
  /** Remembers a spec folder was opened now (the side list shows the last 7 days). */
  specOpened(repoId: string, folder: string): Promise<void>;
  /** Cross review (US-P37.2.1): another model, or a team's Lead, reads a spec folder and answers a verdict; it changes nothing. */
  specCrossReview(repoId: string, req: SpecCrossReviewReq): Promise<SpecCrossReview>;
  /** Cross review of a story's code (US-P37.2.2): another model or team reads its diff; it changes nothing. */
  specCrossReviewStory(repoId: string, req: StoryCrossReviewReq): Promise<SpecCrossReview>;
  /** The cross reviews kept of a spec folder (story "" = the folder's own), newest first (US-P37.3.1). */
  crossReviews(repoId: string, folder: string, story: string): Promise<SpecCrossReview[]>;
  /** Stops the cross review running on a spec folder or a story (US-P37.3.2): its card then says it was stopped. */
  cancelCrossReview(repoId: string, folder: string, story: string): Promise<void>;
  /** The prompt a cross review sends in its own conversation — or a story's empty review, kept (no chat then). */
  specCrossReviewPrompt(repoId: string, req: CrossReviewPromptReq): Promise<CrossReviewPrompt>;
  /** Keeps a conversation's cross review answer as the card's review. */
  saveCrossReviewAnswer(repoId: string, a: CrossReviewAnswer): Promise<SpecCrossReview>;
  // Docs pages (internal/pages, docs.db)
  /** Where docs.db is, and the error when it couldn't be opened. */
  pagesInfo(): Promise<PagesInfo>;
  /** The spaces; the first call creates "Personal" with its Welcome page. */
  spaces(): Promise<Space[]>;
  createSpace(name: string, key: string, icon: string): Promise<Space>;
  updateSpace(id: string, patch: SpacePatch): Promise<Space>;
  archiveSpace(id: string, archived: boolean): Promise<void>;
  /** Only an archived space; its pages go with it. */
  deleteSpace(id: string): Promise<void>;
  spaceKeyFor(name: string): Promise<string>;
  pageTree(spaceId: string): Promise<TreeItem[]>;
  getPage(id: string): Promise<Page>;
  createPage(req: NewPage): Promise<Page>;
  /** An Idea Brief saved to Pages (US-P67.3.4/AC3): a page of the space, Melaio turning the Markdown into its document. */
  createPageFromMarkdown(spaceId: string, title: string, md: string): Promise<Page>;
  savePage(req: SavePageReq): Promise<SavePageRes>;
  setPageMeta(id: string, meta: PageMeta): Promise<Page>;
  /** Under parentId ("" = root), after afterId ("" = first). */
  movePage(id: string, parentId: string, afterId: string): Promise<TreeItem>;
  archivePage(id: string, archived: boolean): Promise<void>;
  /** Only an archived page; its subtree goes with it. */
  deletePage(id: string): Promise<void>;
  duplicatePage(id: string, children: boolean): Promise<Page>;
  pageVersions(id: string): Promise<PageVersion[]>;
  pageVersion(id: string, version: number): Promise<PageVersionDoc>;
  restorePageVersion(id: string, version: number): Promise<Page>;
  pageBacklinks(kind: string, ref: string): Promise<Backlink[]>;
  searchPages(req: PageSearchReq): Promise<PageHit[]>;
  /** A batch in one transaction (an import): client ids, parents earlier in the batch, origins. */
  createPages(batch: NewPage[]): Promise<string[]>;
  /** Stores the page's last export record (null removes it). */
  setPagePublish(id: string, p: PagePublish | null): Promise<void>;
  /** Export paths in a repo, used to serialize page mentions. */
  pagePublishTargets(repoPath: string): Promise<PublishTarget[]>;
  /** Pages imported from files of a repo (absolute repo path), by their origin — for a re-import. */
  pagesImportedIn(repoPath: string): Promise<ImportedPage[]>;
  pageRefs(ids: string[]): Promise<PageRef[]>;
  /** Pages by title for "@" (the given space first, then recently edited). */
  findPages(query: string, spaceId: string, limit: number): Promise<PageRef[]>;
  pageTemplates(spaceId: string, repoId: string): Promise<PageTemplate[]>;
  /** Stores a file for pages (base64); resolves its name (an image's src is "melaio-file:<name>"). */
  putPageFile(name: string, data: string): Promise<string>;
  pageFileData(name: string): Promise<{ mime: string; data: string }>;
  /** Writes a stored page file into a repository (Publish); true when it wrote. */
  copyPageFileToRepo(name: string, repoPath: string, rel: string): Promise<boolean>;
  /** Writes a diagram's SVG into an assets/ folder of a repository (Publish); true when it wrote. */
  writeRepoAsset(repoPath: string, rel: string, svg: string): Promise<boolean>;
  /** The window has page edits not saved yet: quitting waits for them ("gm:flush-pages"). */
  setPagesDirty(dirty: boolean): Promise<void>;
  /** Pending page edits are saved: a quit that waited goes on. */
  pagesFlushed(): Promise<void>;
  onFlushPages(h: () => void): Promise<() => void>;
  createPageFromTemplate(req: FromTemplate): Promise<Page>;
  onPages(h: (c: PagesChange) => void): Promise<() => void>;
}

/** One message of the paired Telegram chat (Go: core.MeiTelegramMsg). */
export interface MeiTelegramMsg {
  chat: number;
  /** The paired chat's name: the tag above the message. */
  name?: string;
  role: "user" | "mei";
  text: string;
  /** Mei's turn failed: text says why. */
  failed?: boolean;
  at: string;
}

/** Mei's Telegram bot as Settings › Mei shows it (Go: core.MeiTelegram, US-P55.4.1). */
export interface MeiTelegram {
  hasToken: boolean;
  /** The bot's username, from getMe. */
  bot?: string;
  paired: boolean;
  /** The paired chat's name. */
  chat?: string;
  /** While pairing: the 6 digits to send as /start <code>, and when they stop working. */
  code?: string;
  codeUntil?: string;
  /** The long poll's last error; empty while it works. */
  error?: string;
}

/** The updater's state (Go: UpdateInfo). */
export interface UpdateInfo {
  current: string;
  /** What's new in the version that runs (its built-in release notes). */
  currentNotes?: string;
  latest?: string;
  notes?: string;
  pubDate?: string;
  size?: number;
  available: boolean;
  phase: "idle" | "checking" | "available" | "downloading" | "ready" | "installing" | "error";
  done?: number;
  error?: string;
  checkedAt?: string;
  /** Why this copy can't update itself ("" or absent when it can). */
  blocked?: string;
}

// Go's time.Time can't decode "" (a new object's "not saved yet" stamp): drop empty *At fields so they arrive as zero times.
const clean = (v: unknown): unknown => {
  if (Array.isArray(v)) return v.map(clean);
  if (!v || typeof v !== "object" || Object.getPrototypeOf(v) !== Object.prototype) return v;
  const out: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(v)) if (!(x === "" && /At$/.test(k))) out[k] = clean(x);
  return out;
};
/** Calls in flight, per method: each holds a request on the app's main thread, so a pile of them freezes the
 *  window. The freeze log (lib/freezelog.ts) names them. */
export const ipcFlying = new Map<string, number>();
const track = <P extends Promise<unknown>>(m: string, p: P): P => {
  ipcFlying.set(m, (ipcFlying.get(m) ?? 0) + 1);
  const off = () => { const n = (ipcFlying.get(m) ?? 1) - 1; if (n > 0) ipcFlying.set(m, n); else ipcFlying.delete(m); };
  p.then(off, off);
  return p;
};
// Read-only calls the app fans out by the hundred (a tree's folders, every open file, every project's history,
// every saved tab): at most this many of each fly at once, the rest wait here in the page, in order, where they
// hold nothing on the app's main thread. Only these: a long call (a dialog, a terminal) would hold a slot.
const GATED: Record<string, number> = { ListDir: 8, ReadFile: 8, ConvHistory: 6, AIChat: 6 };
const gates = new Map<string, { n: number; q: (() => void)[] }>();
function gated<T>(m: string, run: () => Promise<T>): Promise<T> {
  const max = GATED[m];
  if (!max) return run();
  const g = gates.get(m) ?? { n: 0, q: [] as (() => void)[] };
  gates.set(m, g);
  const go = () => {
    g.n++;
    const p = run();
    const done = () => { g.n--; g.q.shift()?.(); };
    p.then(done, done);
    return p;
  };
  if (g.n < max) return go();
  return new Promise<T>((res, rej) => g.q.push(() => { go().then(res, rej); }));
}
const call = <T,>(m: string, ...args: unknown[]) => gated(m, () => track(m, Call.ByName(`main.AppService.${m}`, ...args.map(clean))) as Promise<T>);
// A call the caller can abort: Wails cancels the Go method's context (its git process is killed).
// The promise then rejects with a CancelError — see isCancelled.
const callC = <T,>(signal: AbortSignal | undefined, m: string, ...args: unknown[]) => {
  const p = track(m, Call.ByName(`main.AppService.${m}`, ...args.map(clean)));
  if (signal) {
    const abort = () => { void p.cancel(); };
    if (signal.aborted) abort();
    else { signal.addEventListener("abort", abort, { once: true }); p.then(() => signal.removeEventListener("abort", abort), () => signal.removeEventListener("abort", abort)); }
  }
  return p as Promise<T>;
};
/** True when a call failed because it was aborted (not an error to show). */
export const isCancelled = (e: unknown) => e instanceof Error && e.name === "CancelError";
/** Database calls: their errors are explained with the database's own codes (E-DB-…), never git's. */
const dbErr = (e: unknown): never => {
  const err = e instanceof Error ? e : new Error(typeof e === "object" && e && "message" in e ? String((e as { message: unknown }).message) : String(e));
  if (!isCancelled(err)) (err as Error & { scope?: string }).scope = "db";
  throw err;
};
// Go encodes nil slices as null; list endpoints always resolve to an array.
const list = <T,>(p: Promise<T[] | null>) => p.then((v) => (Array.isArray(v) ? v : []));
const normPackPreview = (x: import("./types").PackPreview): import("./types").PackPreview => ({ ...x, files: x.files ?? [], report: { ...x.report, contents: x.report.contents ?? {}, errors: x.report.errors ?? [], warnings: x.report.warnings ?? [], inert: (x.report.inert ?? []).map((i) => ({ ...i, files: i.files ?? [] })), manifest: { ...x.report.manifest, contents: x.report.manifest.contents ?? {}, compatible: x.report.manifest.compatible ?? [] } } });
const normProjectPacks = (x: import("./types").ProjectPacks): import("./types").ProjectPacks => ({ ...x, entries: x.entries ?? [], active: x.active ?? [], dropped: x.dropped ?? [], missing: x.missing ?? [] });
const fixTask = (t: Task): Task => ({ ...t, repos: t.repos ?? [], log: t.log ?? [] });

const wailsApi: Api = {
  ping: () => call("Ping"),
  pluginAudit: () => list(call<PluginEntry[]>("PluginAudit")).then((l) => l.map((e) => ({ ...e, provides: e.provides ?? [], missing: e.missing ?? [] }))),
  listRecentRepos: () => list(call("ListRecentRepos")),
  globalRepo: () => call("GlobalRepo"),
  openRepo: (p, lazy = false) => call(lazy ? "OpenRepoLazy" : "OpenRepo", p),
  activateRepo: (id) => call("ActivateRepo", id),
  unloadRepo: (id) => call("UnloadRepo", id),
  pickRepo: () => call("PickRepo"),
  openFolder: (p) => call<FolderOpen>("OpenFolder", p).then((r) => ({ ...r, repos: r.repos ?? [] })),
  scanFolder: (p, d) => call("ScanFolder", p, d),
  openWorkspace: (q) => call<WorkspaceOpen>("OpenWorkspace", q).then((r) => ({ ...r, repos: r.repos ?? [] })),
  workspaces: () => list(call<Workspace[]>("Workspaces")).then((ws) => ws.map((w) => ({ ...w, repos: w.repos ?? [] }))),
  forgetWorkspace: (id) => call("ForgetWorkspace", id),
  updateWorkspace: (id, name, color) => call<Workspace>("UpdateWorkspace", id, name, color).then((w) => ({ ...w, repos: w.repos ?? [] })),
  watchWorkspace: (id) => list(call<WorkspaceEvent[]>("WatchWorkspace", id)),
  unwatchWorkspace: (id) => call("UnwatchWorkspace", id),
  addWorkspaceRepo: (id, p) => call<WorkspaceOpen>("AddWorkspaceRepo", id, p).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  ignoreWorkspaceRepo: (id, p) => call<WorkspaceOpen>("IgnoreWorkspaceRepo", id, p).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  cloneIntoWorkspace: (id, u, n) => call<WorkspaceOpen>("CloneIntoWorkspace", id, u, n).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  cancelWorkspaceClone: (id) => call("CancelWorkspaceClone", id),
  moveWorkspaceRepo: (rid, to) => call<WorkspaceOpen>("MoveWorkspaceRepo", rid, to).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  removeWorkspaceRepo: (id, rid) => call<Workspace>("RemoveWorkspaceRepo", id, rid).then((w) => ({ ...w, repos: w.repos ?? [] })),
  repoProposals: () => list(call<RepoProposal[]>("RepoProposals")),
  acceptRepoProposal: (id) => call<WorkspaceOpen>("AcceptRepoProposal", id).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  dismissRepoProposal: (id) => call<Workspace>("DismissRepoProposal", id).then((w) => ({ ...w, repos: w.repos ?? [] })),
  createNewProject: (id, name, brief, role, product) => call<WorkspaceOpen>("CreateNewProject", id, name, brief, role, product).then((r) => ({ ...r, repos: r.repos ?? [], workspace: { ...r.workspace, repos: r.workspace.repos ?? [] } })),
  proposeBriefProject: (repoId, convId, name, brief) => call<RepoProposal>("ProposeBriefProject", repoId, convId, name, brief),
  saveBriefArtifact: (repoId, name, md) => call("SaveBriefArtifact", repoId, name, md),
  describeWorkspaceAsProduct: (id) => call<ProductFromWorkspace>("DescribeWorkspaceAsProduct", id).then((r) => ({ ...r, skipped: r.skipped ?? [], product: { ...r.product, repos: r.product.repos ?? [], links: r.product.links ?? [] } })),
  onWorkspace: async (h) => Events.On("gm:workspace", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as WorkspaceEvent); }),
  pickFolder: (t) => call("PickFolder", t),
  cloneRepo: (u, d) => call("CloneRepo", u, d),
  removeRecentRepo: (id) => call("RemoveRecentRepo", id),
  relinkRepo: (id, path) => call("RelinkRepo", id, path),
  setRepoAlias: (id, a) => call("SetRepoAlias", id, a),
  setRepoSources: (id, t, d) => call("SetRepoSources", id, t ?? null, d ?? null),
  mrLinkRepos: (h, p) => call<string[] | null>("MRLinkRepos", h, p).then((ids) => ids ?? []),
  checkout: (r, b) => call("Checkout", r, b),
  branches: (r) => call<BranchList>("Branches", r).then((b) => ({ ...b, branches: b.branches ?? [] })),
  defaultBranch: (r) => call<string>("DefaultBranch", r).then((x) => x ?? ""),
  createBranch: (r, n, f) => call("CreateBranch", r, n, f),
  aiStatus: (r) => call<AIStatus>("AIStatus", r).then((x) => ({ ...x, tests: x.tests ?? {}, runs: x.runs ?? [] })),
  syncRepo: (r) => call("SyncRepo", r),
  listForgeHosts: () => list(call("ListForgeHosts")),
  addForgeHost: (h, t) => call("AddForgeHost", h, t),
  removeForgeHost: (id) => call("RemoveForgeHost", id),
  checkForgeHost: (id) => call("CheckForgeHost", id),
  listMRs: (r, f) => list(call("ListMRs", r, f)),
  cachedMRs: (r, f) => list(call("CachedMRs", r, f)),
  mrDraft: (r, s, t, issue) => call<MRDraft>("MRDraft", r, s, t, issue ?? "").then((d) => ({ ...d, targets: d.targets ?? [], commits: d.commits ?? [] })),
  createMR: (r, q) => call("CreateMR", r, q),
  updateMR: (r, q) => call("UpdateMR", r, q),
  mrMergeInfo: (r, id) => call<MRMergeInfo>("MRMergeInfo", r, id).then((i) => ({ ...i, approvedBy: i.approvedBy ?? [] })),
  mergeMR: (r, q) => call("MergeMR", r, q),
  openReview: (r, q) => call<Review>("OpenReview", r, q).then((rv) => ({ ...rv, files: rv.files ?? [] })),
  mrConflicts: (r, id) => call<MRConflicts>("MRConflicts", r, id).then((x) => ({ ...x, files: x.files ?? [] })),
  resolveMRLocally: (r, id) => call<MRMergeRes>("ResolveMRLocally", r, id).then((x) => ({ ...x, conflicts: x.conflicts ?? [] })),
  resolveMR: (r, id, q) => call<MRFlowRes>("ResolveMR", r, id, q).then((x) => ({ ...x, conflicts: x.conflicts ?? [], steps: x.steps ?? [] })),
  cloneMR: (r, id, q) => call<MRFlowRes>("CloneMR", r, id, q).then((x) => ({ ...x, conflicts: x.conflicts ?? [], steps: x.steps ?? [] })),
  mrCommits: (r, id) => call<MRCommitList>("MRCommits", r, id).then((x) => ({ ...x, commits: (x.commits ?? []).map((c) => ({ ...c, parents: c.parents ?? [] })) })),
  cloneBranch: (r, q) => call<MRFlowRes>("CloneBranch", r, q).then((x) => ({ ...x, conflicts: x.conflicts ?? [], steps: x.steps ?? [] })),
  branchCommits: (r, source, target) => call<MRCommitList>("BranchCommits", r, source, target).then((x) => ({ ...x, commits: (x.commits ?? []).map((c) => ({ ...c, parents: c.parents ?? [] })) })),
  pushBranch: (r, b) => call("PushBranch", r, b),
  diff: (r, id, o, sig) => list(callC<FileDiff[]>(sig, "Diff", r, id, o)).then((fs) => fs.map((f) => ({ ...f, hunks: f.hunks ?? [] }))),
  diffOne: (r, id, p, o) => call<FileDiff>("DiffOne", r, id, p, o).then((f) => ({ ...f, hunks: f.hunks ?? [] })),
  diffBlame: (r, id, q) => list(call("DiffBlame", r, id, q)),
  fingerprint: (r) => call("Fingerprint", r),
  markViewed: (r, id, p, v) => call("MarkViewed", r, id, p, v),
  listComments: (r, id) => list(call("ListComments", r, id)),
  sourceNotes: (r, p) => list(call("SourceNotes", r, p)),
  upsertComment: (r, c) => call("UpsertComment", r, c),
  deleteComment: (r, id, c) => call("DeleteComment", r, id, c),
  setSourceNoteConv: (r, rv, id, cv) => call("SetSourceNoteConv", r, rv, id, cv),
  setSourceNoteFix: (r, rv, id, fix) => call("SetSourceNoteFix", r, rv, id, fix),
  resolveThread: (r, id, t, v) => call("ResolveThread", r, id, t, v),
  submitReview: (r, q) => call("SubmitReview", r, q),
  exportNotes: (r, id) => call("ExportNotes", r, id),
  saveNotes: (r, id) => call("SaveNotes", r, id),
  listFiles: (r) => list(call("ListFiles", r)),
  listIgnored: (r) => list(call("ListIgnored", r)),
  listDir: (r, rel) => list(call("ListDir", r, rel)),
  grep: (r, q, sig) => callC<GrepRes>(sig, "Grep", r, q).then((x) => ({ ...x, matches: x.matches ?? [] })),
  // A missing file comes back as { missing: true } (no failed call in the log); callers still see a rejection.
  readFile: (r, rev, p) => call<FileContent>("ReadFile", r, rev, p).then((f) => {
    if (f.missing) throw new Error(rev ? `${p} does not exist at ${rev.slice(0, 7)}` : `cannot read ${p}: it does not exist in the working tree`);
    return f;
  }),
  writeFile: (r, q) => call("WriteFile", r, q),
  status: (r) => call<WorkStatus>("Status", r).then((x) => ({ ...x, entries: x.entries ?? [] })),
  stage: (r, p) => call("Stage", r, p),
  unstage: (r, p) => call("Unstage", r, p),
  discard: (r, p) => call("Discard", r, p),
  commit: (r, q) => call("Commit", r, q),
  push: (r, f) => call("Push", r, f),
  stash: (r, m) => call("Stash", r, m),
  startAssist: (r, q) => call<AssistJob>("StartAssist", r, q).then((j) => ({ ...j, progress: j.progress ?? [] })),
  saveAttachment: (n, m, d) => call("SaveAttachment", n, m, d),
  pickAttachments: () => call<PickAttachmentsRes>("PickAttachments").then((r) => ({ ...r, attachments: r?.attachments ?? [] })),
  attachmentData: (id) => call("AttachmentData", id),
  deleteAttachment: (id) => call("DeleteAttachment", id),
  saveArtifactAs: (id) => call<string>("SaveArtifactAs", id),
  openArtifact: (id) => call("OpenArtifact", id),
  artifactData: (id) => call<string>("ArtifactData", id),
  knowledge: (s, o) => call<KnowledgeDoc[] | null>("Knowledge", s, o).then((l) => l ?? []),
  pickKnowledge: (s, o) => call<KnowledgeRes>("PickKnowledge", s, o).then((r) => ({ ...r, docs: r?.docs ?? [] })),
  addKnowledge: (s, o, p) => call<KnowledgeRes>("AddKnowledge", s, o, p).then((r) => ({ ...r, docs: r?.docs ?? [] })),
  addKnowledgeData: (s, o, n, d) => call("AddKnowledgeData", s, o, n, d),
  updateKnowledge: (d) => call("UpdateKnowledge", d),
  deleteKnowledge: (s, o, id) => call("DeleteKnowledge", s, o, id),
  readKnowledge: (s, o, id) => call("ReadKnowledge", s, o, id),
  revealKnowledge: (s, o, id, open) => call("RevealKnowledge", s, o, id, open),
  scenes: (r) => call<SceneSet>("Scenes", r).then((s) => ({ ...s, scenes: s?.scenes ?? [], recipes: s?.recipes ?? {} })),
  sceneActorContinue: (i) => call<void>("SceneActorContinue", i),
  sceneActorUp: (i, a) => call<SceneActor>("SceneActorUp", i, a),
  sceneOpen: (r, n, p, a) => call<ScenePane>("SceneOpen", r, n, p, a),
  sceneSetActor: (i, a) => call<ScenePane>("SceneSetActor", i, a),
  sceneSetParams: (i, p) => call<ScenePane>("SceneSetParams", i, p),
  sceneResetLayer: (i, l) => call<ScenePane>("SceneResetLayer", i, l),
  sceneEnd: (i) => call<void>("SceneEnd", i),
  sceneStopRepo: (r) => call<void>("SceneStopRepo", r),
  sceneInstances: (r) => call<SceneRunning[]>("SceneInstances", r).then((l) => l ?? []),
  sceneFor: (r, p) => call<string>("SceneFor", r, p),
  setBeeFrameScene: (r, d, f, s) => call<BeeDesign>("SetBeeFrameScene", r, d, f, s),
  sceneFrames: (r, s) => call<SceneFrame[]>("SceneFrames", r, s).then((l) => l ?? []),
  beeFrameImplementPrompt: (r, d, f) => call<string>("BeeFrameImplementPrompt", r, d, f),
  sceneNewPrompt: (r) => call<string>("SceneNewPrompt", r),
  sceneSaveAs: (i, n, s) => call<SceneDraftFile[]>("SceneSaveAs", i, n, s).then((l) => l ?? []),
  sceneDeriveActor: (i) => call<SceneDerived>("SceneDeriveActor", i).then((d) => ({ ...d, requests: d?.requests ?? [] })),
  sceneSnapshots: (r) => call<SceneSnapshotUsage>("SceneSnapshots", r).then((u) => ({ ...u, scenes: u?.scenes ?? [] })),
  sceneMocksFromTraffic: (r, req) => call<SceneMocksSaved>("SceneMocksFromTraffic", r, req).then((s) => ({ ...s, rules: s?.rules ?? [], bodies: s?.bodies ?? [] })),
  sceneMockStats: (r) => call<SceneMockStat[]>("SceneMockStats", r).then((l) => (l ?? []).map((s) => ({ ...s, rules: s.rules ?? [], unmocked: s.unmocked ?? [] }))),
  knowledgeData: (s, o, id) => call("KnowledgeData", s, o, id),
  fileData: (r, p) => call("FileData", r, p),
  looseFileData: (p) => call("LooseFileData", p),
  assistJob: (r, id) => call<AssistJob>("AssistJob", r, id).then((j) => ({ ...j, progress: j.progress ?? [], result: j.result ? { ...j.result, edits: j.result.edits ?? [] } : undefined })),
  cancelAssist: (r, id) => call("CancelAssist", r, id),
  answerAssist: (r, id, ask, ans) => call("AnswerAssist", r, id, ask, ans),
  setMeiDelegate: (req) => call<MeiDelegate>("SetMeiDelegate", req),
  undoMeiDecision: (r, c, id) => call("UndoMeiDecision", r, c, id),
  consultAsk: (req) => call<Consult>("ConsultAsk", req),
  translate: (req) => call<Translation>("Translate", req).then((r) => ({ ...r, sentences: r.sentences ?? [], dict: r.dict ?? [] })),
  steerAssist: (r, id, steer, text) => call("SteerAssist", r, id, steer, text),
  forgeSend: (n) => call("ForgeSend", n),
  killBgTask: (r, id, task) => call("KillBgTask", r, id, task),
  bgTaskOutput: (r, id, task, from) => call("BgTaskOutput", r, id, task, from),
  onAssist: (h) => Events.On("assist", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as AssistEvent); }),
  assistConv: (r, c) => call<ConvView>("AssistConv", r, c),
  assistTrace: (r, c, t) => call<TraceEvent[] | null>("AssistTrace", r, c, t).then((l) => l ?? []),
  draftAgentTest: (r, c, t) => call<AgentRecording>("DraftAgentTest", r, c, t),
  saveAgentTest: (r, c, t, n) => call<AgentRecording>("SaveAgentTest", r, c, t, n),
  leaveAssist: (r, c, why) => call<ConvView>("LeaveAssist", r, c, why),
  carryAssist: (r, from, to, purpose, why) => call<ConvView>("CarryAssist", r, from, to, purpose ?? "", why ?? ""),
  scheduleAssist: (r, c, at) => call<ConvView>("ScheduleAssist", r, c, at),
  onAssistTurn: (h) => Events.On("assist:turn", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as ConvTurn); }),
  onForgeNote: (h) => Events.On("forge:note", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as ForgeNote); }),
  revokeHistory: (r, c) => call("RevokeHistory", r, c),
  closeConvJobs: (r, c) => call("CloseConvJobs", r, c),
  setJobWake: (r, c, m) => call<ConvView>("SetJobWake", r, c, m),
  aiChats: (r, q) => call<AIChat[] | null>("AIChats", r, q).then((l) => l ?? []),
  convHistory: (q) => call<HistoryPage>("ConvHistory", q).then((r) => ({ ...r, items: r.items ?? [], total: r.total ?? 0 })),
  aiChat: (r, id) => call<AIChat>("AIChat", r, id),
  saveAIChat: (r, c) => call("SaveAIChat", r, c),
  renameAIChat: (r, id, t) => call("RenameAIChat", r, id, t),
  deleteAIChat: (r, id) => call("DeleteAIChat", r, id),
  meiChats: (q) => call<AIChat[] | null>("MeiChats", q).then((l) => l ?? []),
  meiChat: (id) => call<AIChat>("MeiChat", id),
  saveMeiChat: (c) => call("SaveMeiChat", c),
  renameMeiChat: (id, t) => call("RenameMeiChat", id, t),
  deleteMeiChat: (id) => call("DeleteMeiChat", id),
  badges: () => call<ConvBadge[] | null>("Badges").then((l) => l ?? []),
  saveBadge: (b) => call("SaveBadge", b),
  deleteBadge: (id) => call("DeleteBadge", id),
  convBadges: () => call<Record<string, string[]> | null>("ConvBadges").then((m) => m ?? {}),
  setConvBadge: (convId, badgeId, on) => call("SetConvBadge", convId, badgeId, on),
  convOutputs: (c) => call<SavedOutput[] | null>("ConvOutputs", c).then((l) => l ?? []),
  addConvOutput: (c, o) => call<SavedOutput[] | null>("AddConvOutput", c, o).then((l) => l ?? []),
  removeConvOutput: (c, id) => call<SavedOutput[] | null>("RemoveConvOutput", c, id).then((l) => l ?? []),
  importConvOutputs: (legacy) => call<number>("ImportConvOutputs", legacy),
  resolveSource: (r, d, p, h) => call("ResolveSource", r, d, p, h),
  runConfigs: (r) => call<RunConfigList>("RunConfigs", r).then((l) => ({ ...l, configs: l.configs ?? [] })),
  saveRunConfig: (r, c) => call("SaveRunConfig", r, { id: "", name: "", kind: "start", command: "", source: "custom", tool: "sh", ...c }),
  deleteRunConfig: (r, id) => call("DeleteRunConfig", r, id),
  setRunDefault: (r, k, id) => call("SetRunDefault", r, k, id),
  setRunWatch: (r, id, w) => call("SetRunWatch", r, id, w),
  suggestWatch: (r, id) => call("SuggestWatch", r, id),
  runWatchStart: (r, id, c, n) => call("RunWatchStart", r, id, c, n),
  runWatchRestart: (id) => call("RunWatchRestart", id),
  onRunWatch: (h) => Events.On("runwatch", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as RunWatchEvent); }),
  debugStart: (r, id, c, n) => call("DebugStart", r, id, c, n),
  debugTestStart: (r, q, c, n) => call("DebugTestStart", r, q, c, n),
  debugBrowser: (r) => call("DebugBrowser", r),
  debugControl: (id, a, th) => call("DebugControl", id, a, th ?? 0),
  debugThreads: (id) => list<DebugThread>(call("DebugThreads", id)),
  debugStack: (id, th, s, n) => call<DebugStack>("DebugStack", id, th, s, n).then((x) => ({ ...x, frames: x.frames ?? [] })),
  debugScopes: (id, f) => list<DebugScope>(call("DebugScopes", id, f)),
  debugVariables: (id, ref) => list<DebugVar>(call("DebugVariables", id, ref)),
  debugEvaluate: (id, e, f, ctx) => call("DebugEvaluate", id, e, f, ctx),
  setBreakpointsMuted: (r, m) => call("SetBreakpointsMuted", r, m),
  debugSessions: () => list<DebugSession>(call("DebugSessions")).then((l) => l.map((s) => ({ ...s, bps: s.bps ?? {} }))),
  onDebug: (h) => Events.On("debug", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as DebugEvent); }),
  breakpoints: (r) => call<Record<string, Breakpoint[]> | null>("Breakpoints", r).then((x) => x ?? {}),
  setBreakpoints: (r, f, b) => list<Breakpoint>(call("SetBreakpoints", r, f, b)),
  dlvInfo: () => call("DlvInfo"),
  jsDebugInfo: () => call("JSDebugInfo"),
  jsDebugRedownload: () => call("JSDebugRedownload"),
  openBrowser: (r) => call<BrowserInfo>("OpenBrowser", r).then((b) => ({ ...b, tried: b.tried ?? [] })),
  browserSession: (r) => call<BrowserInfo>("BrowserSession", r).then((b) => ({ ...b, tried: b.tried ?? [] })),
  webBrowserInfo: () => call<WebBrowser>("WebBrowserInfo"),
  openWebBrowser: () => call<WebBrowser>("OpenWebBrowser"),
  resetWebBrowser: () => call<void>("ResetWebBrowser"),
  browserTools: (r, conv) => call<BrowserTools>("BrowserTools", r, conv ?? "").then((b) => ({ ...b, levels: b.levels ?? [] })),
  setBrowserTools: (r, level, autoRaise) => call<BrowserTools>("SetBrowserTools", r, level, autoRaise).then((b) => ({ ...b, levels: b.levels ?? [] })),
  setConvBrowserLevel: (r, conv, level) => call<BrowserTools>("SetConvBrowserLevel", r, conv, level).then((b) => ({ ...b, levels: b.levels ?? [] })),
  browserTraceExport: (r) => call<string>("BrowserTraceExport", r),
  closeBrowser: (r) => call("CloseBrowser", r),
  pickBrowser: () => call("PickBrowser"),
  onBrowser: (h) => Events.On("browser", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as BrowserEvent); }),
  browserMirror: (r) => call<BrowserMirror>("BrowserMirror", r),
  tasks: () => list<Task>(call("Tasks")).then((ts) => ts.map(fixTask)),
  saveTask: (t) => call<Task>("SaveTask", { repos: [], branch: "", name: "", ...t }).then(fixTask),
  deleteTask: (id) => call("DeleteTask", id),
  moveTask: (id, st, before) => call<Task>("MoveTask", id, st, before).then(fixTask),
  resolveDone: (id, accept) => call<Task>("ResolveDone", id, accept).then(fixTask),
  mcpInfo: () => call<MCPInfo>("MCPInfo"),
  setMCP: (on, rotate) => call<MCPInfo>("SetMCP", on, rotate),
  taskEvent: (id, e) => call<Task>("TaskEvent", id, { text: "", ...e, at: e.at ?? new Date().toISOString() }).then(fixTask),
  taskStatus: (id) => list(call("TaskStatus", id)),
  taskSwitch: (id, r) => list(call("TaskSwitch", id, r)),
  taskSync: (id, r) => list(call("TaskSync", id, r)),
  taskCommit: (id, c) => list(call("TaskCommit", id, c)),
  taskPush: (id, r) => list(call("TaskPush", id, r)),
  setTaskSpecs: (id, specs) => call<Task>("SetTaskSpecs", id, specs).then(fixTask),
  specTasks: (r, specId) => list<SpecTask>(call("SpecTasks", r, specId)),
  crewTeams: () => call<CrewTeam[] | null>("CrewTeams").then((x) => x ?? []),
  saveCrewTeam: (t) => call<CrewTeam>("SaveCrewTeam", t),
  crewExperts: () => call<CrewExpert[] | null>("CrewExperts").then((x) => x ?? []),
  saveCrewExpert: (e) => call<CrewExpert>("SaveCrewExpert", e),
  deleteCrewExpert: (id) => call<void>("DeleteCrewExpert", id),
  exportBot: (expertId) => call<string>("ExportBot", expertId),
  exportHive: (teamId) => call<string>("ExportHive", teamId),
  previewBeebot: (data) => call<Beebot>("PreviewBeebot", data),
  importBeebot: (data) => call<BeebotImport>("ImportBeebot", data),
  botChat: (expertId) => call<BotChat>("BotChat", expertId),
  sendBotMessage: (expertId, text) => call<BotChat>("SendBotMessage", expertId, text),
  answerBotAsk: (expertId, askId, ans) => call<void>("AnswerBotAsk", expertId, askId, ans),
  stopBot: (expertId) => call<void>("StopBot", expertId),
  learnBotLesson: (expertId, rule) => call<CrewExpert>("LearnBotLesson", expertId, rule),
  botStatuses: () => call<BotStatus[] | null>("BotStatuses").then((x) => x ?? []),
  crewDossier: (expertId) => call<CrewDossierEntry[] | null>("CrewDossier", expertId).then((x) => x ?? []),
  deleteCrewDossierEntry: (expertId, entryId) => call<void>("DeleteCrewDossierEntry", expertId, entryId),
  crewAreas: (expertId) => call<CrewArea[] | null>("CrewAreas", expertId).then((x) => x ?? []),
  acceptCrewLesson: (expertId, rule) => call<CrewExpert>("AcceptCrewLesson", expertId, rule),
  crewCorrection: (run, repoId, path) => call<void>("CrewCorrection", run, repoId, path),
  deleteCrewTeam: (id) => call<void>("DeleteCrewTeam", id),
  setDefaultCrewTeam: (id) => call<void>("SetDefaultCrewTeam", id),
  setTaskCrewTeam: (taskId, teamId) => call<Task>("SetTaskCrewTeam", taskId, teamId),
  setTaskWorkflow: (taskId, follows) => call<Task>("SetTaskWorkflow", taskId, follows),
  recentCrewRuns: () => call<CrewRun[] | null>("RecentCrewRuns").then((x) => x ?? []),
  crewHistory: (id) => call<CrewRun[] | null>("CrewHistory", id).then((x) => x ?? []),
  crewRun: (id, th) => call<CrewRun | null>("CrewRun", id, th),
  setCrewAgentOff: (id, th, agent, off) => call<CrewRun>("SetCrewAgentOff", id, th, agent, off),
  sendCrewMessage: (id, th, to, text) => call<CrewRun>("SendCrewMessage", id, th, to, text),
  crewAgentCommand: (id, th, agent, line) => call<CrewCommandRes>("CrewAgentCommand", id, th, agent, line),
  resetCrewAgent: (id, th, agent, why) => call<CrewRun>("ResetCrewAgent", id, th, agent, why),
  setCrewAgentModel: (id, th, agent, pv, model, effort) => call<CrewRun>("SetCrewAgentModel", id, th, agent, pv, model, effort),
  onCrew: (h) => Events.On("crew", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as CrewEvent); }),
  startCrew: (id, req) => call<CrewRun>("StartCrew", id, { ...req, mentions: req.mentions ?? [] }),
  stopCrew: (id, th) => call("StopCrew", id, th),
  answerCrew: (id, th, ask, ans) => call("AnswerCrew", id, th, ask, ans),
  decideCrew: (id, th, add, save = false) => call("DecideCrew", id, th, add, save),
  pickCrew: (id, th, ids, save = []) => call("PickCrew", id, th, ids, save),
  applyCrewConsult: (id, th, consult) => call("ApplyCrewConsult", id, th, consult),
  applyCrew: (id, th) => call<TaskResult[]>("ApplyCrew", id, th).then((r) => r ?? []),
  discardCrew: (id, th) => call("DiscardCrew", id, th),
  crewChanges: (id, th) => call<CrewChange[]>("CrewChanges", id, th).then((r) => r ?? []),
  mergeCrewFile: (ours, base, after) => call<string>("MergeCrewFile", ours, base, after),
  closeCrew: (id, th) => call("CloseCrew", id, th),
  scheduleCrew: (id, th, at) => call<CrewRun>("ScheduleCrew", id, th, at),
  localModels: () => call<LocalModel[]>("LocalModels").then((r) => r ?? []),
  runtimeCaps: () => call<RuntimeCaps[]>("RuntimeCaps").then((r) => r ?? []),
  convModes: () => call<ConvMode[]>("ConvModes").then((r) => r ?? []),
  crewRoleStandards: () => call<Record<string, string>>("CrewRoleStandards").then((r) => r ?? {}),
  crewRoleReports: () => call<Record<string, string[]>>("CrewRoleReports").then((r) => r ?? {}),
  sessionSpawn: (r, q) => call<Session[]>("SessionSpawn", r, q).then((x) => x ?? []),
  sessionSteer: (id, text) => call<void>("SessionSteer", id, text),
  sessionCancel: (id, why) => call<void>("SessionCancel", id, why),
  sessionResume: (r, id) => call<Session>("SessionResume", r, id),
  sessionTree: (id) => call<SessionNode | null>("SessionTree", id),
  sessionTranscript: (id) => call<SessionLine[] | null>("SessionTranscript", id).then((x) => x ?? []),
  sessionReports: (id) => call<SessionMessage[] | null>("SessionReports", id).then((x) => x ?? []),
  onSession: (h) => Events.On("session", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SessionUpdate); }),
  onWatchdog: (h) => Events.On("watchdog", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as WatchdogEvent); }),
  gitOp: (r, q) => call<GitOpRes>("GitOp", r, q),
  resolveMentions: (ms) => call<MentionPayload>("ResolveMentions", ms).then((p) => ({ ...p, items: p.items ?? [] })),
  suggestMentions: (q) => list(call("SuggestMentions", q)),
  products: () => call<Product[] | null>("Products").then((r) => (r ?? []).map((p) => ({ ...p, repos: p.repos ?? [], links: p.links ?? [] }))),
  saveProduct: (p) => call("SaveProduct", p),
  deleteProduct: (id) => call("DeleteProduct", id),
  integrations: () => call<Integration[] | null>("Integrations").then((r) => r ?? []),
  saveIntegration: (q) => call("SaveIntegration", q),
  testIntegration: (q, sig) => callC<string>(sig, "TestIntegration", q),
  signInIntegration: (q, sig) => callC<Integration>(sig, "SignInIntegration", q),
  deleteIntegration: (id) => call("DeleteIntegration", id),
  integrationCatalog: () => call<IntegrationEntry[] | null>("IntegrationCatalog").then((r) => r ?? []),
  productContext: (productId, repoId) => call("ProductContext", productId, repoId),
  rescanContracts: (productId) => call<Product>("RescanContracts", productId).then((p) => ({ ...p, repos: p.repos ?? [], links: p.links ?? [] })),
  notes: () => call<Note[] | null>("Notes").then((r) => r ?? []),
  saveNote: (n) => call("SaveNote", n),
  deleteNote: (id) => call("DeleteNote", id),
  meiSchedules: () => call<MeiSchedule[] | null>("MeiSchedules").then((r) => r ?? []),
  saveMeiSchedule: (s) => call("SaveMeiSchedule", s),
  deleteMeiSchedule: (id) => call("DeleteMeiSchedule", id),
  setMeiHidden: (hidden) => call("SetMeiHidden", hidden),
  meiOneOnOne: () => call<MeiOneOnOneEvent | null>("MeiOneOnOne"),
  meiWatch: () => call<MeiWatch>("MeiWatch"),
  setMeiWatch: (req) => call<MeiWatch>("SetMeiWatch", req),
  meiVoice: () => call<MeiVoice>("MeiVoice"),
  saveMeiVoice: (v) => call("SaveMeiVoice", v),
  meiVoiceLog: () => call<MeiVoiceChangeLine[]>("MeiVoiceLog"),
  undoMeiVoice: (id) => call<MeiVoiceChangeLine>("UndoMeiVoice", id),
  onMeiVoiceChange: (h) => Events.On("mei:voice", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiVoiceChangeLine); }),
  meiSettings: () => call<MeiSetting[]>("MeiSettings"),
  meiSettingLog: () => call<MeiSettingChange[]>("MeiSettingLog"),
  undoMeiSetting: (id) => call<MeiSettingChange>("UndoMeiSetting", id),
  onMeiSetting: (h) => Events.On("mei:setting", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiSettingChange); }),
  onMeiWatch: (h) => Events.On("mei:watch", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiWatch); }),
  onAgentState: (h) => Events.On("agent:state", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as AgentState); }),
  meiTelegram: () => call<MeiTelegram>("MeiTelegram"),
  setMeiTelegramToken: (token) => call<MeiTelegram>("SetMeiTelegramToken", token),
  pairMeiTelegram: () => call<MeiTelegram>("PairMeiTelegram"),
  unpairMeiTelegram: () => call<MeiTelegram>("UnpairMeiTelegram"),
  onMeiTelegram: (h) => Events.On("mei:telegram", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiTelegramMsg); }),
  onMeiSchedule: (h) => Events.On("mei:schedule", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiSchedule); }),
  beesketches: () => call<BeesketchMeta[] | null>("Beesketches").then((r) => r ?? []),
  beesketch: (id) => call("Beesketch", id),
  saveBeesketch: (b) => call("SaveBeesketch", b),
  deleteBeesketch: (id) => call("DeleteBeesketch", id),
  beesketchOpDone: (opId, scene, result, errText) => call("BeesketchOpDone", opId, scene, result, errText),
  d2boards: () => call<D2BoardMeta[] | null>("D2Boards").then((r) => r ?? []),
  d2board: (id) => call("D2Board", id),
  saveD2Board: (b) => call("SaveD2Board", b),
  deleteD2Board: (id) => call("DeleteD2Board", id),
  beedesigns: (repoId) => call<BeeDesignMeta[] | null>("BeeDesigns", repoId).then((r) => r ?? []),
  beedesign: (repoId, id) => call("BeeDesign", repoId, id),
  beedesignTokens: (repoId, id) => call<BeeTokenSet>("BeeDesignTokens", repoId, id).then((r) => ({ ...r, tokens: r.tokens ?? [] })),
  createBeeDesign: (repoId, name, tokens) => call("CreateBeeDesign", repoId, name, tokens ?? []),
  saveBeeDesign: (repoId, d) => call<BeeDesignSaved>("SaveBeeDesign", repoId, d).then((r) => ({ ...r, removed: r.removed ?? [] })),
  patchBeeDesign: (repoId, designId, frame, edits) => call<BeeDesignPatch>("PatchBeeDesign", repoId, designId, frame, edits).then((r) => ({ ...r, changed: r.changed ?? [], newIds: r.newIds ?? [], removed: r.removed ?? [] })),
  beedesignOpDone: (opId, png, errText, report) => call("BeedesignOpDone", opId, png, errText, report),
  aiUsage: (q) => call<AIUsageReport>("AIUsage", q).then(fixUsage),
  featureReport: (q) => call<FeatureReport>("FeatureReport", q).then(fixFeatureReport),
  nativeBenchmark: () => call<NativeBenchmark>("NativeBenchmark").then((b) => ({ results: (b?.results ?? []).map((l) => ({ ...l, stale: l.stale ?? [] })) })),
  aiUsageRuns: (q, n, o) => list(call("AIUsageRuns", q, n, o)),
  efficiency: (q) => call<EfficiencyReport>("Efficiency", q).then(fixEfficiency),
  setupTimeline: (q) => call<SetupTimeline>("SetupTimeline", q).then((r) => ({ changes: (r.changes ?? []).map((c) => ({ ...c, diff: c.diff ?? [] })), setups: r.setups ?? {} })),
  markSetupChange: (id, note) => call<SetupChange>("MarkSetupChange", id, note),
  labelSetup: (id, label) => call<void>("LabelSetup", id, label),
  noteSetupChange: (id, note) => call<void>("NoteSetupChange", id, note),
  ingestStatus: () => call<IngestStatus>("IngestStatus").then((r) => ({ ...r, sources: r.sources ?? [] })),
  ingestNow: () => call<void>("IngestNow"),
  setTerminalSessions: (on) => call<void>("SetTerminalSessions", on),
  experiments: (repoId) => call<Experiment[]>("Experiments", repoId).then((l) => (l ?? []).map(fixExperiment)),
  startExperiment: (req) => call<Experiment>("StartExperiment", req).then(fixExperiment),
  decideExperiment: (id, decision) => call<ExperimentDecision>("DecideExperiment", id, decision).then((r) => ({ experiment: fixExperiment(r.experiment), undone: r.undone ?? [], open: r.open ?? [], failed: r.failed ?? [] })),
  deleteExperiment: (id) => call<void>("DeleteExperiment", id),
  experimentsMarkdown: (repoId) => call<string>("ExperimentsMarkdown", repoId),
  benchmarkStories: (repoId) => call<BenchTask[]>("BenchmarkStories", repoId).then((l) => (l ?? []).map((t) => ({ ...t, tests: t.tests ?? [] }))),
  planBenchmark: (req) => call<BenchPlan>("PlanBenchmark", req).then((p) => ({ ...p, tasks: (p.tasks ?? []).map((t) => ({ ...t, tests: t.tests ?? [] })), problems: p.problems ?? [] })),
  startBenchmark: (req) => call<Experiment>("StartBenchmark", req).then(fixExperiment),
  cancelBenchmark: (id) => call<void>("CancelBenchmark", id),
  insights: (q) => call<Insight[]>("Insights", q).then((l) => (l ?? []).map((x) => ({ ...x, action: x.action ?? {} }))),
  dismissInsight: (key) => call<void>("DismissInsight", key),
  ledger: (q) => call<LedgerReport>("Ledger", q).then((r) => ({ ...r, runs: r.runs ?? [], byWeek: r.byWeek ?? [] })),
  ledgerRun: (id) => call<LedgerRun>("LedgerRun", id).then((r) => ({ ...r, files: r.files ?? [] })),
  ledgerNote: (id, n) => call<void>("LedgerNote", id, n).catch(() => undefined),
  ledgerExport: (q) => call<string>("LedgerExport", q),
  repoMap: (id, q) => call<RepoMapRes>("RepoMap", id, q).then((r) => ({ ...r, files: r.files ?? [] })),
  repoMapStatus: (id) => call<RepoMapStatus>("RepoMapStatus", id),
  repoMapRefresh: (id) => call<void>("RepoMapRefresh", id),
  toolGroups: (id) => call<ToolGroupEvidence[] | null>("ToolGroups", id).then((r) => r ?? []),
  restoreToolGroup: (id, group) => call<ToolGroupEvidence[] | null>("RestoreToolGroup", id, group).then((r) => r ?? []),
  codeSearch: (id, req) => call<CodeSearchRes>("CodeSearch", id, req).then((r) => ({ ...r, hits: r.hits ?? [] })),
  codeSearchStatus: (id) => call<CodeSearchStatus>("CodeSearchStatus", id),
  codeSearchRefresh: (id) => call<void>("CodeSearchRefresh", id),
  projectKnowledge: (id, req) => call<ProjectKnowledgeRes>("ProjectKnowledge", id, req).then((r) => ({ ...r, items: r.items ?? [] })),
  saveKnowledge: (id, req) => call<SaveKnowledgeRes>("SaveKnowledge", id, req),
  knowledgeHealth: (id) => call<KnowHealth>("KnowledgeHealth", id).then((h) => ({ ...h, stale: h.stale ?? [], contradicted: h.contradicted ?? [], duplicate: h.duplicate ?? [], neverUsed: h.neverUsed ?? [], overBudget: h.overBudget ?? [], teammates: h.teammates ?? [] })),
  forgetKnowledge: (id, kid) => call<SaveKnowledgeRes>("ForgetKnowledge", id, kid),
  similarKnowledge: (id, req) => call<KnowItem[] | null>("SimilarKnowledge", id, req).then((r) => r ?? []),
  preferences: () => call<PreferencesRes>("Preferences").then((r) => ({ ...r, items: r.items ?? [] })),
  savePreference: (req) => call<SavePreferenceRes>("SavePreference", req),
  learnMe: (r, c) => call<LearnMeRes | null>("LearnMe", r, c).then((x) => ({ conversation: x?.conversation ?? c, ideas: x?.ideas ?? [], note: x?.note, model: x?.model, tokens: x?.tokens, costUsd: x?.costUsd })),
  startLearn: (r, c, req) => call<AssistJob>("StartLearn", r, c, req).then((j) => ({ ...j, progress: j.progress ?? [] })),
  proposeKnowledge: (id, req) => call<KnowProposals | null>("ProposeKnowledge", id, req).then((r) => ({ runId: req.runId, ...r, proposals: r?.proposals ?? [] })),
  knowledgeInbox: (id) => call<KnowInboxEntry[] | null>("KnowledgeInbox", id).then((r) => (r ?? []).map((e) => ({ ...e, proposal: { ...e.proposal, nearby: e.proposal.nearby ?? [] } }))),
  draftKnowledge: (id, p) => call<KnowInboxEntry>("DraftKnowledge", id, p),
  dismissKnowledgeInbox: (id, rid) => call<void>("DismissKnowledgeInbox", id, rid),
  deleteKnowledgeInbox: (id, rid) => call<void>("DeleteKnowledgeInbox", id, rid),
  knowledgeCopies: (id, statement) => call<KnowCopy[] | null>("KnowledgeCopies", id, statement).then((r) => r ?? []),
  dismissFactProposal: (id, key) => call<void>("DismissFactProposal", id, key),
  proposePreference: (id, req) => call<KnowProposals | null>("ProposePreference", id, req).then((r) => ({ runId: req.runId, ...r, proposals: r?.proposals ?? [] })),
  experienceReport: (req) => call<ExperienceReport | null>("ExperienceReport", req).then((r) => ({ on: r?.on ?? true, items: r?.items ?? [] })),
  setExperienceStatus: (id, status) => call<Experience>("SetExperienceStatus", id, status),
  linkExperience: (id, knowId) => call<Experience>("LinkExperience", id, knowId),
  graphQuery: (id, req) => call<CodeGraphRes>("GraphQuery", id, req),
  graphStatus: (id) => call<CodeGraphStatus>("GraphStatus", id),
  graphBuild: (id) => call<void>("GraphBuild", id),
  onRepoMap: async (h) => Events.On("repomap", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as RepoMapEvent); }),
  aiProviders: () => call<AIProvider[] | null>("AIProviders").then((r) => (r ?? []).map((p) => ({ ...p, models: p.models ?? [] }))),
  providerQuota: (id) => call<ProviderQuota>("ProviderQuota", id),
  saveAIProvider: (q) => call("SaveAIProvider", q),
  deleteAIProvider: (id) => call("DeleteAIProvider", id),
  aiProviderLogin: (id) => call("AIProviderLogin", id),
  aiProviderSecret: (id) => call("AIProviderSecret", id),
  testAIProvider: (id, m) => call("TestAIProvider", id, m),
  providerModels: (req) => call<ModelList>("ListProviderModels", req).then((l) => ({ ...l, models: l.models ?? [] })),
  providerServices: () => call<ServiceInfo[] | null>("ProviderServices").then((r) => (r ?? []).map((s) => ({ ...s, endpoints: s.endpoints ?? {}, models: s.models ?? [] }))),
  testEconomy: (prefs) => call("TestEconomy", prefs),
  detectProviders: () => call<DetectedCLI[] | null>("DetectProviders").then((r) => r ?? []),
  connectCLI: (h) => call<AIProvider>("ConnectCLI", h).then((p) => ({ ...p, models: p.models ?? [] })),
  probeProvider: (req) => call<ProbeRes>("ProbeProvider", req).then((r) => ({ ...r, endpoints: r.endpoints ?? {}, checks: r.checks ?? [], models: { ...r.models, models: r.models?.models ?? [] } })),
  startProviderLogin: (id) => call<ProviderLogin>("StartProviderLogin", id).then((l) => ({ ...l, browsers: l.browsers ?? [] })),
  providerLoginStatus: (id) => call<ProviderLogin>("ProviderLoginStatus", id).then((l) => ({ ...l, browsers: l.browsers ?? [] })),
  submitProviderLoginCode: (id, code) => call("SubmitProviderLoginCode", id, code),
  openProviderLoginLink: (id, b) => call("OpenProviderLoginLink", id, b),
  cancelProviderLogin: (id) => call("CancelProviderLogin", id),
  compareFile: (r, lr, lp, rr, rp, o) => call<FileDiff>("CompareFile", r, lr, lp, rr, rp, o).then((f) => ({ ...f, hunks: f.hunks ?? [] })),
  fileHistory: (r, p, n) => list(call("FileHistory", r, p, n)),
  log: (r, q, sig) => list<GraphCommit>(callC(sig, "Log", r, q)).then((cs) => cs.map((c) => ({ ...c, parents: c.parents ?? [], refs: c.refs ?? [] }))),
  commitDetail: (r, s) => call<CommitDetail>("CommitDetail", r, s).then((d) => ({ ...d, files: d.files ?? [], parents: d.parents ?? [], refs: d.refs ?? [] })),
  blame: (r, q) => call("Blame", r, q),
  traceLine: (r, q) => list(call<TraceEntry[]>("TraceLine", r, q)).then((es) => es.map((e) => ({ ...e, hunks: e.hunks ?? [] }))),
  searchHistory: (r, q) => list(call("SearchHistory", r, q)),
  aiTools: (r) => call("AITools", r),
  startAIReview: (r, q) => call<AIJob>("StartAIReview", r, q).then((j) => ({ ...j, progress: j.progress ?? [], steps: j.steps ?? [] })),
  aiJob: (r, id) => call<AIJob | null>("AIJob", r, id).then((j) => (j ? { ...j, progress: j.progress ?? [], steps: j.steps ?? [] } : null)),
  cancelAIReview: (r, id) => call("CancelAIReview", r, id),
  testAI: (e) => call("TestAI", e),
  aiFlows: () => call<{ flows: AIFlow[] | null; nodes: AINodeType[] | null }>("AIFlows").then((r) => ({ flows: r.flows ?? [], nodes: r.nodes ?? [] })),
  aiConfig: () => call<AIConfigInfo>("AIConfig").then((c) => ({ ...c, repos: c.repos ?? [] })),
  saveGlobalRules: (t) => call("SaveGlobalRules", t),
  initRepoRules: (r) => call("InitRepoRules", r),
  initGit: (r) => call("InitGit", r),
  docs: (r) => call<DocInfo[]>("Docs", r).then((x) => x ?? []),
  readDoc: (r, p) => call<DocPayload>("ReadDoc", r, p).then(docFix),
  saveDoc: (r, q) => call<DocPayload>("SaveDoc", r, q).then(docFix),
  searchDocs: (r, q, n) => call<DocHit[]>("SearchDocs", r, q, n).then((x) => x ?? []),
  resolveDocLinks: (r, f, t) => call<Record<string, string>>("ResolveDocLinks", r, f, t).then((x) => x ?? {}),
  docAsset: (r, f, s) => call("DocAsset", r, f, s),
  createDoc: (r, d, n) => call("CreateDoc", r, d, n),
  renameDoc: (r, p, n) => call<DocRenameRes>("RenameDoc", r, p, n).then((x) => ({ ...x, skipped: x.skipped ?? [] })),
  docAITemplates: (r) => call<DocAITemplates>("DocAITemplates", r).then((x) => ({ ...x, templates: (x.templates ?? []).map((t) => ({ ...t, sections: t.sections ?? [] })), languages: x.languages ?? ["en"] })),
  startDocAI: (r, q) => call<DocAIRun>("StartDocAI", r, q).then(docAIFix),
  docAIRun: (id) => call<DocAIRun>("DocAIRun", id).then(docAIFix),
  docAIRuns: (r) => call<DocAIRun[] | null>("DocAIRuns", r).then((l) => (l ?? []).map(docAIFix)),
  docRunProposals: () => list(call<DocRunProposal[] | null>("DocRunProposals")),
  startDocRunProposal: (id, q) => call<DocAIRun>("StartDocRunProposal", id, q).then(docAIFix),
  dismissDocRunProposal: (id) => call<void>("DismissDocRunProposal", id),
  docAIAct: (id, q) => call<DocAIRun>("DocAIAct", id, q).then(docAIFix),
  deleteDocAIRun: (id) => call<void>("DeleteDocAIRun", id),
  planProjectDocs: (r, q) => call<DocAIPlan>("PlanProjectDocs", r, q).then((p) => ({ ...p, items: p.items ?? [] })),
  docAIStale: (r) => call<DocAIStaleDoc[] | null>("DocAIStale", r).then((l) => (l ?? []).map((d) => ({ ...d, changed: d.changed ?? [] }))),
  docAIStyle: (r, p) => call<DocAIStyle>("DocAIStyle", r, p).then((x) => ({ ...x, samples: x.samples ?? [], proposed: x.proposed ?? [] })),
  saveDocAIStyle: (r, p, s) => call<DocAIStyle>("SaveDocAIStyle", r, p, s).then((x) => ({ ...x, samples: x.samples ?? [], proposed: x.proposed ?? [] })),
  ruleCheck: (r, p) => call("RuleCheck", r, p),
  scanCheckPack: (r) => call("ScanCheckPack", r),
  newScanCheck: (r, layer, id) => call("NewScanCheck", r, layer, id),
  customizeScanCheck: (r, id, layer) => call("CustomizeScanCheck", r, id, layer),
  scanCheckStats: (r) => call("ScanCheckStats", r),
  ignoreScanCheck: (r, id, line) => call("IgnoreScanCheck", r, id, line),
  draftScanCheck: (r, rev, c) => call("DraftScanCheck", r, rev, c),
  resetScanCheck: (r, layer, path) => call("ResetScanCheck", r, layer, path),
  tryScanCheck: (r, id) => call("TryScanCheck", r, id),
  ruleSets: () => call<RuleSetConfig>("RuleSets").then((c) => ({ sets: (c.sets ?? []).map((s) => ({ ...s, items: s.items ?? [] })), default: c.default ?? "", repos: c.repos ?? {} })),
  saveRuleSet: (s) => call<RuleSet>("SaveRuleSet", s).then((x) => ({ ...x, items: x.items ?? [] })),
  deleteRuleSet: (id) => call("DeleteRuleSet", id),
  assignRuleSet: (r, s) => call("AssignRuleSet", r, s),
  pickRuleFiles: () => call<RuleItem[]>("PickRuleFiles").then((x) => x ?? []),
  pluginCatalog: () => call<MarketPlugin[]>("PluginCatalog").then((x) => x ?? []),
  pluginPreview: (id) => call<PluginPreview>("PluginPreview", id).then((x) => ({ ...x, extensions: x.extensions ?? [], fileNames: x.fileNames ?? [], commands: x.commands ?? [] })),
  installPlugin: (id, sha) => call<LanguagePackState>("InstallPlugin", id, sha).then((x) => ({ ...x, errors: x.errors ?? [] })),
  uninstallPlugin: (id) => call<LanguagePackState>("UninstallPlugin", id).then((x) => ({ ...x, errors: x.errors ?? [] })),
  previewPack: (req) => call<import("./types").PackPreview>("PreviewPack", req).then(normPackPreview),
  packPage: (id, version) => call<import("./types").PackPreview>("PackPage", id, version).then(normPackPreview),
  packCatalogue: (refresh) => call<import("./types").PackCatalogue>("PackCatalogue", refresh).then((x) => ({ ...x, packs: (x.packs ?? []).map((p) => ({ ...p, versions: p.versions ?? [], tags: p.tags ?? [] })) })),
  installPack: (req) => call<import("./types").InstalledPack>("InstallPack", req),
  packs: () => call<import("./types").InstalledPack[]>("Packs").then((x) => x ?? []),
  packThemes: () => call<import("./types").PackTheme[]>("PackThemes").then((x) => x ?? []),
  packCrews: (r) => call<import("./types").PackCrew[]>("PackCrews", r).then((x) => (x ?? []).map((c) => ({ ...c, roles: c.roles ?? [], crews: c.crews ?? [] }))),
  packCollections: (r) => call<import("./types").PackCollection[]>("PackCollections", r).then((x) => x ?? []),
  packPanels: (r) => call<import("./types").PackPanel[]>("PackPanels", r).then((x) => (x ?? []).map((p) => ({ ...p, slots: p.slots ?? [] }))),
  packPanelHTML: (r, pack, panel) => call<string>("PackPanelHTML", r, pack, panel),
  uninstallPack: (id, version) => call<import("./types").InstalledPack[]>("UninstallPack", id, version).then((x) => x ?? []),
  setPackApp: (id, version) => call<import("./types").InstalledPack[]>("SetPackApp", id, version).then((x) => x ?? []),
  projectPacks: (repoId) => call<import("./types").ProjectPacks>("ProjectPacks", repoId).then(normProjectPacks),
  setProjectPack: (repoId, id, version, state) => call<import("./types").ProjectPacks>("SetProjectPack", repoId, id, version, state).then(normProjectPacks),
  installProjectPack: (repoId, id, version) => call<import("./types").InstalledPack>("InstallProjectPack", repoId, id, version),
  onPacks: async (h) => Events.On("gm:packs", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as import("./types").PacksEvent); }),
  reloadLanguagePacks: () => call<LanguagePackState>("ReloadLanguagePacks").then((x) => ({ ...x, errors: x.errors ?? [] })),
  languagePacks: () => call<LanguagePack[]>("LanguagePacks").then((x) => (x ?? []).map((p) => ({ ...p, extensions: p.extensions ?? [], fileNames: p.fileNames ?? [], servers: p.servers ?? [] }))),
  codeServers: (r) => call<CodeServer[]>("CodeServers", r).then((x) => (x ?? []).map((c) => ({ ...c, languages: c.languages ?? [], exts: c.exts ?? [] }))),
  startCodeServer: (r, id) => call("StartCodeServer", r, id),
  startCodeServerAt: (r, id, rev) => call("StartCodeServerAt", r, id, rev),
  symbolSearch: (r, q, sig) => callC<SymbolSearchRes>(sig, "SymbolSearch", r, q).then((x) => ({ ...x, hits: x.hits ?? [] })),
  sendCodeServer: (s, m) => call("SendCodeServer", s, m),
  stopCodeServer: (s) => call("StopCodeServer", s),
  onCodeServer: (h) => Events.On("lsp", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as CodeServerEvent); }),
  agentTermCLIs: () => call<string[] | null>("AgentTermCLIs").then((x) => x ?? []),
  agentTerms: () => call<AgentTerm[] | null>("AgentTerms").then((x) => x ?? []),
  agentTermStart: (req, c, n) => call("AgentTermStart", req, c, n),
  agentTermResume: (id, c, n) => call("AgentTermResume", id, c, n),
  agentTermSend: (id, text) => call("AgentTermSend", id, text),
  agentTermForget: (id) => call("AgentTermForget", id),
  agentLaunchMode: (req) => call("AgentLaunchMode", req),
  agentTermRemoveWorktree: (id, discard) => call("AgentTermRemoveWorktree", id, discard),
  termStart: (r, s, c, n) => call("TermStart", r, s, c, n),
  termShells: () => call<TermShell[] | null>("TermShells").then((x) => x ?? []),
  processes: () => call<ProcList>("Processes").then((x) => ({ ...x, procs: x.procs ?? [] })),
  listeningPorts: () => call<ProcPort[]>("ListeningPorts").then((x) => x ?? []),
  explainProcess: (pid) => call<ProcWhy>("ExplainProcess", pid).then((w) => ({ ...w, chain: w.chain ?? [], children: w.children ?? [], ports: w.ports ?? [], warnings: w.warnings ?? [] })),
  processDetails: (pid) => call<ProcDetails>("ProcessDetails", pid).then((d) => ({ ...d, files: d.files ?? [], sockets: d.sockets ?? [], warnings: d.warnings ?? [] })),
  findProcesses: (q) => call<ProcHit[]>("FindProcesses", q).then((x) => x ?? []),
  signalProcess: (pid, sig) => call("SignalProcess", pid, sig),
  reniceProcess: (pid, n) => call("ReniceProcess", pid, n),
  containers: () => call<Container[]>("Containers").then((x) => x ?? []),
  containerAction: (id, a) => call("ContainerAction", id, a),
  beerRuntimeVMStatus: () => call<BeeRuntimeVM>("BeeRuntimeVMStatus"),
  beerRuntimeStart: () => call("BeeRuntimeStart"),
  beerRuntimeStop: () => call("BeeRuntimeStop"),
  beerRuntimeSetResources: (cpus, mem) => call("BeeRuntimeSetResources", cpus, mem),
  dockerHost: (env) => call<DockerHost>("DockerHost", env),
  dockerContainers: (env, all) => call<DockerContainer[]>("DockerContainers", env, all).then((x) => x ?? []),
  dockerInspect: (env, id) => call<DockerDetail>("DockerInspect", env, id),
  dockerAction: (env, id, a) => call("DockerAction", env, id, a),
  dockerRemove: (env, id, force, volumes) => call("DockerRemove", env, id, force, volumes),
  dockerLogs: (env, id, tail) => call<string>("DockerLogs", env, id, tail).then((x) => x ?? ""),
  dockerImages: (env) => call<DockerImage[]>("DockerImages", env).then((x) => x ?? []),
  dockerNetworks: (env) => call<DockerNetwork[]>("DockerNetworks", env).then((x) => x ?? []),
  dockerVolumes: (env) => call<DockerVolume[]>("DockerVolumes", env).then((x) => x ?? []),
  dockerPull: (env, ref, login) => call("DockerPull", env, ref, login),
  dockerRemoveImage: (env, ref, force) => call("DockerRemoveImage", env, ref, force),
  dockerRemoveNetwork: (env, id) => call("DockerRemoveNetwork", env, id),
  dockerRemoveVolume: (env, name, force) => call("DockerRemoveVolume", env, name, force),
  dockerPrune: (env, what) => call<DockerPruned>("DockerPrune", env, what),
  dockerStats: (env, id) => call<DockerUsage>("DockerStats", env, id),
  dockerComposeFiles: (env, project) => call<DockerComposeFile[]>("DockerComposeFiles", env, project).then((x) => x ?? []),
  dockerSaveComposeFile: (env, project, path, old, text) => call("DockerSaveComposeFile", env, project, path, old, text),
  readLines: (r, q) => call<FileLines[]>("ReadLines", r, q).then((x) => x ?? []),
  readExternal: (r, p) => call("ReadExternal", r, p),
  readLooseFile: (p) => call("ReadLooseFile", p),
  readLooseFileEnc: (p, enc) => call<LooseFile>("ReadLooseFileEnc", p, enc),
  writeLooseFile: (p, t, enc, m, f) => call("WriteLooseFile", p, t, enc, m, f),
  readLooseSheet: (p, s) => call<SheetBook>("ReadLooseSheet", p, s),
  writeLooseSheet: (p, e, m, f) => call<number>("WriteLooseSheet", p, e, m, f),
  readLooseArchive: (p) => call<ArchiveList>("ReadLooseArchive", p),
  extractLooseArchive: (p, d) => call<ArchiveExtract>("ExtractLooseArchive", p, d),
  saveImageAs: (n, d, b) => call<string>("SaveImageAs", n, d, b),
  looseFileMtime: (p) => call("LooseFileMtime", p),
  pickTextFiles: () => call<string[]>("PickTextFiles").then((r) => r ?? []),
  saveTextFileAs: (n, d) => call("SaveTextFileAs", n, d),
  takeOpenRequests: () => call<OpenRequest[]>("TakeOpenRequests").then((r) => r ?? []),
  hubOpenFetch: (src) => call<import("./types").HubOpen>("HubOpenFetch", src),
  busy: () => call<BusyItem[]>("Busy").then((x) => x ?? []),
  keepAwake: (system, display) => call("KeepAwake", system, display),
  onQuitAsk: (h) => Events.On("gm:quit-ask", (e) => { const d = (Array.isArray(e.data) ? e.data[0] : e.data) as { items?: BusyItem[] } | undefined; h(d?.items ?? []); }),
  quitShown: () => call<boolean>("QuitShown").then((x) => !!x),
  quitAnswer: (q) => call("QuitAnswer", q),
  vaultList: () => call<VaultEntry[]>("VaultList").then((x) => x ?? []),
  vaultSave: (q) => call("VaultSave", q),
  vaultDelete: (id) => call("VaultDelete", id),
  // API-CONN-COLOR
  dbConnColor: (id, color) => call("DBConnColor", id, color),
  vaultMove: (ids, scope, teamId) => call("VaultMove", ids, scope, teamId ?? ""),
  vaultFolders: () => call<VaultFolder[]>("VaultFolders").then((x) => x ?? []),
  vaultSaveFolder: (f) => call<VaultFolder>("VaultSaveFolder", f),
  vaultDeleteFolder: (id) => call("VaultDeleteFolder", id),
  vaultTrash: () => call<VaultTrashItem[]>("VaultTrash").then((x) => x ?? []),
  vaultRestore: (ref) => call<VaultEntry>("VaultRestore", ref),
  vaultPurge: (refs) => call<number>("VaultPurge", refs),
  vaultSync: () => call<VaultSyncStatus>("VaultSync"),
  vaultRotateKey: (teamId) => call<number>("VaultRotateKey", teamId),
  vaultRotateKeyReport: (teamId) => call<VaultRotation>("VaultRotateKeyReport", teamId).then((r) => ({ version: r.version ?? 0, missed: r.missed ?? [] })),
  vaultWaitingMembers: () => call<VaultWaitingTeam[]>("VaultWaitingMembers").then((x) => (x ?? []).map((t) => ({ ...t, members: t.members ?? [], noKeyring: t.noKeyring ?? [] }))),
  vaultConfirmMember: (teamId, userId) => call("VaultConfirmMember", teamId, userId),
  vaultAutoConfirm: () => call<VaultConfirmedMember[]>("VaultAutoConfirm").then((x) => x ?? []),
  vaultSetAutoConfirm: (teamId, on) => call("VaultSetAutoConfirm", teamId, on),
  vaultSetTeamAutoConfirm: (teamId, on) => call<VaultTeamAutoConfirm>("VaultSetTeamAutoConfirm", teamId, on),
  vaultDevices: () => call<VaultDevice[]>("VaultDevices").then((x) => x ?? []),
  vaultApproveDevice: (id) => call("VaultApproveDevice", id),
  vaultRevokeDevice: (id) => call("VaultRevokeDevice", id),
  vaultRecovery: () => call<{ createdAt: string; keyVersion: number } | null>("VaultRecovery").then((x) => x ?? null),
  vaultNewRecovery: () => call<string>("VaultNewRecovery"),
  vaultSaveRecovery: (last) => call("VaultSaveRecovery", last),
  vaultCancelRecovery: () => call("VaultCancelRecovery"),
  vaultKeyring: () => call<VaultKeyringState>("VaultKeyring"),
  vaultOpenAccount: (pass) => call<VaultKeyringState>("VaultOpenAccount", pass),
  vaultSecret: (id, f) => call("VaultSecret", id, f),
  vaultInspectKey: (q) => call("VaultInspectKey", q),
  vaultGenerateKey: (q) => call("VaultGenerateKey", q),
  vaultPickKeyFile: () => call<string>("VaultPickKeyFile").then((p) => p ?? ""),
  knownHosts: (q = "") => call<KnownHost[]>("KnownHosts", q).then((x) => x ?? []),
  knownHostRemove: (line, fp) => call("KnownHostRemove", line, fp),
  sshConfigHosts: () => call<SSHHost[]>("SSHConfigHosts").then((x) => x ?? []),
  sshStart: (r, q, c, n) => call("SSHStart", r, q, c, n),
  sftpList: (h, d, sig) => callC<SFTPListing>(sig, "SFTPList", h, d).then((l) => ({ ...l, entries: l.entries ?? [] })),
  sftpMkdir: (h, p) => call("SFTPMkdir", h, p),
  sftpRename: (h, a, b) => call("SFTPRename", h, a, b),
  sftpDelete: (h, p, d) => call("SFTPDelete", h, p, d),
  sftpReadFile: (h, p) => call<SFTPFile>("SFTPReadFile", h, p),
  sftpWriteFile: (h, p, c, b) => call<SFTPFile>("SFTPWriteFile", h, p, c, b),
  sftpTransfer: (q) => call("SFTPTransfer", q),
  sftpCancel: (id) => call("SFTPCancel", id),
  sftpClose: (h) => call("SFTPClose", h),
  sftpPickUpload: () => call<string[]>("SFTPPickUpload").then((r) => r ?? []),
  localList: (d) => call<LocalListing>("LocalList", d).then((l) => ({ ...l, entries: l.entries ?? [] })),
  localRename: (a, b) => call("LocalRename", a, b),
  onSFTP: (h) => Events.On("sftp", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SFTPEvent); }),
  dbTest: (q, sig) => callC<DBInfo>(sig, "DBTest", q).catch(dbErr),
  dbOpen: (id, sig) => callC<DBInfo>(sig, "DBOpen", id).catch(dbErr),
  dbDatabases: (id) => call<string[] | null>("DBDatabases", id).then((x) => x ?? []).catch(dbErr),
  dbTree: (id, db) => call<DBSchema[] | null>("DBTree", id, db).then((x) => (x ?? []).map((s) => ({ ...s, objects: s.objects ?? [] }))).catch(dbErr),
  dbTable: (id, db, s, n) => call<DBTableInfo>("DBTable", id, db, s, n).then(fixTable).catch(dbErr),
  dbRows: (id, q, sig) => callC<DBResult>(sig, "DBRows", id, q).then(fixResult).catch(dbErr),
  dbCount: (id, q, sig) => callC<number>(sig, "DBCount", id, q).catch(dbErr),
  dbDistinct: (id, q, col, sig) => callC<DBResult>(sig, "DBDistinct", id, q, col).then(fixResult).catch(dbErr),
  dbExport: (id, t, q, sig) => callC<DBExportRes>(sig, "DBExport", id, t, q).catch(dbErr),
  dbExportProgress: (t) => call<number>("DBExportProgress", t),
  dbExec: (id, s, db, sql, n, sig) => callC<DBResult[] | null>(sig, "DBExec", id, s, db, sql, n).then((x) => (x ?? []).map(fixResult)).catch(dbErr),
  dbApply: (id, q) => call<number>("DBApply", id, q).catch(dbErr),
  dbPreviewDML: (id, s, db, sql, sig) => callC<DBResult>(sig, "DBPreviewDML", id, s, db, sql).then(fixResult).catch(dbErr),
  dbPlanEdits: (id, q) => call<DBPlan>("DBPlanEdits", id, q).then((p) => ({ ...p, statements: p.statements ?? [], warnings: p.warnings ?? [], rollback: p.rollback ?? [] })).catch(dbErr),
  dbPlanAlter: (id, t) => call<DBPlan>("DBPlanAlter", id, t).then((p) => ({ ...p, statements: p.statements ?? [], warnings: p.warnings ?? [], rollback: p.rollback ?? [] })).catch(dbErr),
  dbAlter: (id, t) => call<DBPlan>("DBAlter", id, t).then((p) => ({ ...p, statements: p.statements ?? [], warnings: p.warnings ?? [], rollback: p.rollback ?? [] })).catch(dbErr),
  dbDiffSchema: (q, sig) => callC<DBSchemaDiff>(sig, "DBDiffSchema", q).then((d) => ({ ...d, tables: d.tables ?? [], renames: d.renames ?? [] })).catch(dbErr),
  dbPlanSync: (q) => call<DBPlan>("DBPlanSync", q).then((p) => ({ ...p, statements: p.statements ?? [], warnings: p.warnings ?? [], rollback: p.rollback ?? [] })).catch(dbErr),
  dbSync: (q) => call<DBPlan>("DBSync", q).then((p) => ({ ...p, statements: p.statements ?? [], warnings: p.warnings ?? [], rollback: p.rollback ?? [] })).catch(dbErr),
  dbObjects: (id, db, s) => call<DBSchemaObject[] | null>("DBObjects", id, db, s).then((x) => x ?? []).catch(dbErr),
  dbImportPreview: (o, sig) => callC<DBImportPreview>(sig, "DBImportPreview", o).then((p) => ({ ...p, columns: p.columns ?? [], types: p.types ?? [], sample: p.sample ?? [] })).catch(dbErr),
  dbImport: (id, t, q, sig) => callC<DBImportRes>(sig, "DBImport", id, t, q).catch(dbErr),
  dbImportProgress: (t) => call<number>("DBImportProgress", t),
  dbDump: (id, t, q, sig) => callC<DBDumpRes>(sig, "DBDump", id, t, q).catch(dbErr),
  dbRunScript: (id, t, q, sig) => callC<DBScriptRes>(sig, "DBRunScript", id, t, q).catch(dbErr),
  dbPickScriptFile: () => call<string>("DBPickScriptFile").then((p) => p ?? ""),
  dbActivity: (id, db) => call<DBSession[]>("DBActivity", id, db).then((r) => (r ?? []).map((s) => ({ ...s, blockedBy: s.blockedBy ?? [] }))).catch(dbErr),
  dbLocks: (id, db) => call<DBLockRow[]>("DBLocks", id, db).then((r) => (r ?? []).map((l) => ({ ...l, blockedBy: l.blockedBy ?? [] }))).catch(dbErr),
  dbDashboard: (id, db) => call<DBDashStats>("DBDashboard", id, db).then((s) => ({ ...s, states: s.states ?? {} })).catch(dbErr),
  dbTopTables: (id, db) => call<DBTableSize[]>("DBTopTables", id, db).then((r) => r ?? []).catch(dbErr),
  dbTerminate: (id, db, pid, end) => call<void>("DBTerminate", id, db, pid, end).catch(dbErr),
  // API-DB-CH-MONITOR
  chMonitor: (id, db, view) => call<never[]>("CHMonitor", id, db, view).then((r) => r ?? []).catch(dbErr),
  // API-DB-CH-QUERYLOG
  chQueryLog: (id, db, view, f) => call<never[]>("CHQueryLog", id, db, view, f).then((r) => r ?? []).catch(dbErr),
  // API-DB-CH-KILL
  chKill: (id, db, kind, target) => call<void>("CHKill", id, db, kind, target).catch(dbErr),
  // API-DB-CH-TABLE-STATS
  chTableStats: (id, db, schema, table) => call<CHTableStats>("CHTableStats", id, db, schema, table).then((s) => ({ ...s, columns: s.columns ?? [], top: s.top ?? [] })).catch(dbErr),
  dbTransfer: (t, q, sig) => callC<DBTransferRes>(sig, "DBTransfer", t, q).catch(dbErr),
  dbAnalyzeTransfer: (q) => call<DBAnalyzeTransferRes>("DBAnalyzeTransfer", q).catch(dbErr),
  dbAnalyzeSeed: (q) => call<DBAnalyzeSeedRes>("DBAnalyzeSeed", q).catch(dbErr),
  dbPreviewSeed: (id, digest) => call<DBSeedPreview>("DBPreviewSeed", id, digest).catch(dbErr),
  dbAnalyzeSubset: (q) => call<DBAnalyzeSubsetRes>("DBAnalyzeSubset", q).catch(dbErr),
  dbPreviewSubset: (q) => call<DBSubsetPreview>("DBPreviewSubset", q).catch(dbErr),
  dbAnalyzeMask: (q) => call<DBAnalyzeMaskRes>("DBAnalyzeMask", q).catch(dbErr),
  dbPreviewMask: (q) => call<DBMaskPreview>("DBPreviewMask", q).catch(dbErr),
  dbGenerateMaskKey: (q) => call<DBMaskKeyRes>("DBGenerateMaskKey", q).catch(dbErr),
  dbExportMask: (t, q, sig) => callC<DBExportMaskRes>(sig, "DBExportMask", t, q).catch(dbErr),
  dbExportSeed: (t, q, sig) => callC<DBExportRes>(sig, "DBExportSeed", t, q).catch(dbErr),
  dbStartOperation: (q) => call<DBOperationRun>("DBStartOperation", q).catch(dbErr),
  dbStartSeedOperation: (q) => call<DBOperationRun>("DBStartSeedOperation", q).catch(dbErr),
  dbOperation: (id) => call<DBOperationRun>("DBOperation", id).catch(dbErr),
  dbCancelOperation: (id) => call<DBOperationRun>("DBCancelOperation", id).catch(dbErr),
  dbOperationRuns: (n) => call<DBOperationRun[] | null>("DBOperationRuns", n).then((x) => x ?? []).catch(dbErr),
  dbRecipes: () => call<DBRecipe[] | null>("DBRecipes").then((x) => x ?? []).catch(dbErr),
  dbRecipe: (id) => call<DBRecipe>("DBRecipe", id).catch(dbErr),
  dbSaveRecipe: (r) => call<DBRecipe>("DBSaveRecipe", r).catch(dbErr),
  dbDuplicateRecipe: (id, name) => call<DBRecipe>("DBDuplicateRecipe", id, name).catch(dbErr),
  dbRenameRecipe: (id, name) => call<DBRecipe>("DBRenameRecipe", id, name).catch(dbErr),
  dbDeleteRecipe: (id) => call<void>("DBDeleteRecipe", id).catch(dbErr),
  dbExportRecipe: (id) => call<DBRecipeFile>("DBExportRecipe", id).catch(dbErr),
  dbImportRecipe: (q) => call<DBRecipeImportRes>("DBImportRecipe", q).catch(dbErr),
  dbScripts: () => call<DBSavedScript[] | null>("DBScripts").then((x) => x ?? []).catch(dbErr),
  dbSaveScript: (s) => call<DBSavedScript>("DBSaveScript", s).catch(dbErr),
  dbDeleteScript: (id) => call<void>("DBDeleteScript", id).catch(dbErr),
  dbBoards: () => list(call<DBBoard[] | null>("DBBoards")).catch(dbErr),
  dbSaveBoard: (b) => call<DBBoard>("DBSaveBoard", b).catch(dbErr),
  dbDeleteBoard: (id) => call<void>("DBDeleteBoard", id).catch(dbErr),
  dbBoardPeople: () => call<DBBoardPeople>("DBBoardPeople").catch(dbErr),
  dbRunBoard: (id, tile, params, fresh) => call<DBBoardRun>("DBRunBoard", id, tile, params, fresh).then((x) => ({ ...x, result: fixResult(x.result) })).catch(dbErr),
  shareAccess: () => call<ShareAccess>("ShareAccess").catch(() => undefined),
  shareCreate: (q) => call<ShareCreated>("ShareCreate", q),
  shareOpen: (token) => call<ShareOpened>("ShareOpen", token).then((s) => ({ ...s, columns: s.columns ?? [], rows: s.rows ?? [], masked: s.masked ?? [] })),
  shareList: () => list(call<MyShare[] | null>("ShareList")),
  shareDelete: (id) => call<void>("ShareDelete", id),
  dbOperationRetention: () => call<number>("DBOperationRetention"),
  dbSetOperationRetention: (d) => call<number>("DBSetOperationRetention", d),
  dbCompare: (q, sig) => callC<DBCompareRes>(sig, "DBCompare", q).then((r) => ({ ...r, columns: r.columns ?? [], added: r.added ?? [], removed: r.removed ?? [], modified: (r.modified ?? []).map((m) => ({ ...m, changes: m.changes ?? [] })) })).catch(dbErr),
  dbObjectDDL: (id, db, s, o) => call<string>("DBObjectDDL", id, db, s, o).catch(dbErr),
  dbSearchData: (id, q, sig) => callC<DBSearchRes>(sig, "DBSearchData", id, q).then((r) => ({ ...r, hits: (r.hits ?? []).map((h) => ({ ...h, looked: h.looked ?? [], found: fixResult(h.found) })), failed: r.failed ?? [] })).catch(dbErr),
  dbAI: (q, sig) => callC<DBAIRes>(sig, "DBAI", q).catch(dbErr),
  dbHistory: (c, n) => call<DBHistoryEntry[] | null>("DBHistory", c, n).then((x) => x ?? []),
  dbAddHistory: (h) => call<DBHistoryEntry>("DBAddHistory", h),
  dbColRules: () => call<DBColRule[] | null>("DBColRules"),
  saveDBColRules: (r) => call("SaveDBColRules", r),
  dbClassify: (d, sql) => call<DBStmt[] | null>("DBClassify", d, sql).then((x) => x ?? []),
  dbEndSession: (id, s) => call("DBEndSession", id, s),
  dbClose: (id) => call("DBClose", id),
  dbOpenIds: () => call<string[] | null>("DBOpenIDs").then((l) => l ?? []),
  dbPickFile: () => call<string>("DBPickFile").then((p) => p ?? ""),
  dbPickImportFile: () => call<string>("DBPickImportFile").then((p) => p ?? ""),
  redisScan: (id, q, sig) => callC<RedisScanRes>(sig, "RedisScan", id, q).then((r) => ({ ...r, keys: r.keys ?? [] })).catch(dbErr),
  redisKey: (id, q, sig) => callC<RedisKeyValue>(sig, "RedisKey", id, q).catch(dbErr),
  redisCmd: (id, q) => call<RedisValue[] | null>("RedisCmd", id, q).then((x) => x ?? []).catch(dbErr),
  redisExec: (id, db, t, sig) => callC<RedisExecRes[] | null>(sig, "RedisExec", id, db, t).then((x) => x ?? []).catch(dbErr),
  redisInfo: (id) => call<RedisInfo>("RedisInfo", id).then((r) => ({ ...r, sections: (r.sections ?? []).map((s) => ({ ...s, fields: s.fields ?? [] })) })).catch(dbErr),
  redisSubscribe: (id, c, p) => call<string>("RedisSubscribe", id, c, p).catch(dbErr),
  redisMessages: (id, s, a) => call<RedisSubState>("RedisMessages", id, s, a).then((r) => ({ ...r, messages: r.messages ?? [] })),
  redisUnsubscribe: (id, s) => call("RedisUnsubscribe", id, s),
  esRequest: (id, q, sig) => callC<ESResponse>(sig, "ESRequest", id, q).then((r) => ({ ...r, body: r.body ?? "" })).catch(dbErr),
  s3Buckets: (id, sig) => callC<S3BucketList>(sig, "S3Buckets", id).then((r) => ({ ...r, buckets: r.buckets ?? [] })).catch(dbErr),
  s3CheckBucket: (id, bucket, sig) => callC<S3Bucket>(sig, "S3CheckBucket", id, bucket).catch(dbErr),
  s3Objects: (id, q, sig) => callC<S3ObjectList>(sig, "S3Objects", id, q).then((r) => ({ ...r, prefixes: r.prefixes ?? [], objects: r.objects ?? [] })).catch(dbErr),
  s3Head: (id, b, k, sig) => callC<S3ObjectHead>(sig, "S3Head", id, b, k).then((h) => ({ ...h, metadata: h.metadata ?? {}, tags: h.tags ?? [], tagsSupported: h.tagsSupported ?? true })).catch(dbErr),
  s3Preview: (id, b, k, sig) => callC<S3Preview>(sig, "S3Preview", id, b, k).catch(dbErr),
  s3Presign: (q, sig) => callC<string>(sig, "S3Presign", q).catch(dbErr),
  s3SetMeta: (q, sig) => callC<S3ObjectHead>(sig, "S3SetMeta", q).then((h) => ({ ...h, metadata: h.metadata ?? {}, tags: h.tags ?? [], tagsSupported: h.tagsSupported ?? true })).catch(dbErr),
  s3SetTags: (q) => call<void>("S3SetTags", q).catch(dbErr),
  s3DeletePreview: (q, sig) => callC<string[]>(sig, "S3DeletePreview", q).then((r) => r ?? []).catch(dbErr),
  s3Delete: (q) => call<number>("S3Delete", q).catch(dbErr),
  s3Copy: (q) => call<number>("S3Copy", q).catch(dbErr),
  s3Rename: (q) => call<void>("S3Rename", q).catch(dbErr),
  s3Mkdir: (id, b, k) => call<string>("S3Mkdir", id, b, k).catch(dbErr),
  s3CreateBucket: (id, name, region) => call<S3Bucket>("S3CreateBucket", id, name, region).catch(dbErr),
  s3DeleteBucket: (id, b) => call<void>("S3DeleteBucket", id, b).catch(dbErr),
  s3Transfer: (q) => call<string>("S3Transfer", q).catch(dbErr),
  s3Cancel: (id) => call<void>("S3CancelTransfer", id),
  s3UploadConflicts: (q) => call<string[]>("S3UploadConflicts", q).then((r) => r ?? []).catch(dbErr),
  s3PickUpload: () => call<string[]>("S3PickUpload").then((r) => r ?? []),
  onS3: (h) => Events.On("s3", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as S3Event); }),
  onS3Drop: (h) => Events.On("s3:drop", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h({ target: d.target, paths: d.paths ?? [] } as S3Drop); }),
  netDiagnose: (q, sig) => callC<NetReport>(sig, "NetDiagnose", q).then((r) => ({ ...r, steps: r.steps ?? [] })),
  netRoute: (h, sig) => callC<NetRoute>(sig, "NetRoute", h).then((r) => ({ ...r, hops: r.hops ?? [] })),
  brokerTest: (q, sig) => callC<BrokerInfo>(sig, "BrokerTest", q).then((i) => ({ ...i, nodes: i.nodes ?? [] })).catch(dbErr),
  brokerOpen: (id, sig) => callC<BrokerInfo>(sig, "BrokerOpen", id).then((i) => ({ ...i, nodes: i.nodes ?? [] })).catch(dbErr),
  brokerClose: (id) => call("BrokerClose", id),
  kafkaTopics: (id, sig) => callC<KafkaTopic[] | null>(sig, "KafkaTopics", id).then((x) => x ?? []).catch(dbErr),
  kafkaTopic: (id, n, sig) => callC<KafkaTopicInfo>(sig, "KafkaTopic", id, n).then((r) => ({ ...r, partitions: (r.partitions ?? []).map((p) => ({ ...p, replicas: p.replicas ?? [], isr: p.isr ?? [] })), configs: r.configs ?? [] })).catch(dbErr),
  kafkaCreateTopic: (id, q) => call<void>("KafkaCreateTopic", id, q).catch(dbErr),
  kafkaDeleteTopic: (id, n) => call<void>("KafkaDeleteTopic", id, n).catch(dbErr),
  kafkaAddPartitions: (id, n, add) => call<void>("KafkaAddPartitions", id, n, add).catch(dbErr),
  kafkaSetTopicConfig: (id, t, k, v) => call<void>("KafkaSetTopicConfig", id, t, k, v).catch(dbErr),
  kafkaPurgeTopic: (id, n) => call<void>("KafkaPurgeTopic", id, n).catch(dbErr),
  kafkaGroups: (id, sig) => callC<KafkaGroup[] | null>(sig, "KafkaGroups", id).then((x) => (x ?? []).map((g) => ({ ...g, topics: g.topics ?? [] }))).catch(dbErr),
  kafkaGroup: (id, n, sig) => callC<KafkaGroupInfo>(sig, "KafkaGroup", id, n).then((r) => ({ ...r, group: { ...r.group, topics: r.group.topics ?? [] }, members: (r.members ?? []).map((m) => ({ ...m, assigned: m.assigned ?? [] })), offsets: r.offsets ?? [] })).catch(dbErr),
  kafkaDeleteGroup: (id, n) => call<void>("KafkaDeleteGroup", id, n).catch(dbErr),
  kafkaResetOffsets: (id, q) => call<void>("KafkaResetOffsets", id, q).catch(dbErr),
  kafkaEditOffsets: (id, q) => call<KafkaOffsetPlan[] | null>("KafkaEditOffsets", id, q).then((x) => x ?? []).catch(dbErr),
  kafkaDeleteOffsets: (id, q) => call<void>("KafkaDeleteOffsets", id, q).catch(dbErr),
  kafkaTopicGroups: (id, t, sig) => callC<KafkaTopicGroup[] | null>(sig, "KafkaTopicGroups", id, t).then((x) => (x ?? []).map((g) => ({ ...g, offsets: g.offsets ?? [] }))).catch(dbErr),
  kafkaCluster: (id, sig) => callC<KafkaClusterInfo>(sig, "KafkaCluster", id).then((c) => ({ ...c, brokers: c.brokers ?? [], problems: c.problems ?? [] })).catch(dbErr),
  kafkaBroker: (id, b, sig) => callC<KafkaBrokerDetail>(sig, "KafkaBroker", id, b).then((d) => ({ ...d, configs: d.configs ?? [], dirs: d.dirs ?? [], topics: d.topics ?? [] })).catch(dbErr),
  kafkaSetBrokerConfig: (id, b, k, v) => call<void>("KafkaSetBrokerConfig", id, b, k, v).catch(dbErr),
  kafkaSetTopicConfigs: (id, t, set) => call<void>("KafkaSetTopicConfigs", id, t, set).catch(dbErr),
  kafkaReassign: (id, q) => call<KafkaPartitionMove[] | null>("KafkaReassign", id, q).then((x) => x ?? []).catch(dbErr),
  kafkaReassignments: (id, t, sig) => callC<KafkaReassignment[] | null>(sig, "KafkaReassignments", id, t).then((x) => x ?? []).catch(dbErr),
  kafkaCancelReassign: (id, t, ps) => call<void>("KafkaCancelReassign", id, t, ps).catch(dbErr),
  kafkaElectLeaders: (id, t) => call<KafkaElection[] | null>("KafkaElectLeaders", id, t).then((x) => x ?? []).catch(dbErr),
  kafkaCloneTopic: (id, from, to) => call<void>("KafkaCloneTopic", id, from, to).catch(dbErr),
  kafkaRecreateTopic: (id, n) => call<void>("KafkaRecreateTopic", id, n).catch(dbErr),
  kafkaTopicNote: (id, t, sig) => callC<{ note?: string }>(sig, "KafkaTopicNote", id, t).then((x) => x?.note ?? "").catch(dbErr),
  kafkaSaveTopicNote: (id, t, n) => call<void>("KafkaSaveTopicNote", id, t, n).catch(dbErr),
  kafkaMetrics: (id, q, sig) => callC<KafkaMetricsRes>(sig, "KafkaMetrics", id, q).then((r) => ({ ...r, metrics: r.metrics ?? [] })).catch(dbErr),
  kafkaACLs: (id, f, sig) => callC<KafkaACLList>(sig, "KafkaACLs", id, f).then((l) => ({ ...l, acls: l.acls ?? [] })).catch(dbErr),
  kafkaTopicACLs: (id, t, sig) => callC<KafkaACLList>(sig, "KafkaTopicACLs", id, t).then((l) => ({ ...l, acls: l.acls ?? [] })).catch(dbErr),
  kafkaCreateACL: (id, a) => call<void>("KafkaCreateACL", id, a).catch(dbErr),
  kafkaDeleteACL: (id, a) => call<void>("KafkaDeleteACL", id, a).catch(dbErr),
  kafkaScramUsers: (id, sig) => callC<KafkaScramUser[] | null>(sig, "KafkaScramUsers", id).then((u) => (u ?? []).map((x) => ({ ...x, mechanisms: x.mechanisms ?? [] }))).catch(dbErr),
  kafkaScramSave: (id, r) => call<void>("KafkaScramSave", id, r).catch(dbErr),
  kafkaScramDelete: (id, u, m) => call<void>("KafkaScramDelete", id, u, m).catch(dbErr),
  kafkaQuotas: (id, sig) => callC<KafkaQuota[] | null>(sig, "KafkaQuotas", id).then((q) => (q ?? []).map((x) => ({ entity: x.entity ?? [], values: x.values ?? {} }))).catch(dbErr),
  kafkaSetQuota: (id, r) => call<void>("KafkaSetQuota", id, r).catch(dbErr),
  kafkaDeleteQuota: (id, e) => call<void>("KafkaDeleteQuota", id, e).catch(dbErr),
  kafkaConnectClusters: (id) => call<KafkaConnectCluster[]>("KafkaConnectClusters", id).then((r) => (r ?? []).map((c) => ({ ...c, connectors: (c.connectors ?? []).map((k) => ({ ...k, tasks: k.tasks ?? [] })) }))).catch(dbErr),
  kafkaConnector: (id, c, n) => call<KafkaConnectorInfo>("KafkaConnector", id, c, n).then((r) => ({ ...r, tasks: r.tasks ?? [], config: r.config ?? {} })).catch(dbErr),
  kafkaConnectPlugins: (id, c) => call<KafkaConnectPlugin[]>("KafkaConnectPlugins", id, c).then((r) => r ?? []).catch(dbErr),
  kafkaConnectorValidate: (id, r) => call<KafkaConnectValidation>("KafkaConnectorValidate", id, r).then((v) => ({ ...v, errors: v.errors ?? {} })).catch(dbErr),
  kafkaConnectorSave: (id, r) => call<KafkaConnectValidation>("KafkaConnectorSave", id, r).then((v) => ({ ...v, errors: v.errors ?? {} })).catch(dbErr),
  kafkaConnectorAction: (id, r) => call<void>("KafkaConnectorAction", id, r).catch(dbErr),
  kafkaKsqlInfo: (id) => call<KafkaKsqlLists>("KafkaKsqlInfo", id).then((r) => ({ ...r, streams: r.streams ?? [], tables: r.tables ?? [], queries: r.queries ?? [] })).catch(dbErr),
  kafkaKsql: (id, r) => call<KafkaKsqlResult[]>("KafkaKsql", id, r).then((v) => v ?? []).catch(dbErr),
  kafkaKsqlStream: (id, r) => call<KafkaKsqlStarted>("KafkaKsqlStream", id, r).catch(dbErr),
  kafkaKsqlTerminate: (id, q) => call<void>("KafkaKsqlTerminate", id, q).catch(dbErr),
  kafkaRedpanda: (id) => call<KafkaRedpandaState>("KafkaRedpanda", id).then((r) => ({ ...r, transforms: (r.transforms ?? []).map((t) => ({ ...t, outputs: t.outputs ?? [], partitions: t.partitions ?? [] })) })).catch(dbErr),
  kafkaTransformDelete: (id, n) => call<void>("KafkaTransformDelete", id, n).catch(dbErr),
  kafkaDebugBundleStart: (id) => call<KafkaDebugBundle>("KafkaDebugBundleStart", id).catch(dbErr),
  kafkaDebugBundleDownload: (id, f) => call<string>("KafkaDebugBundleDownload", id, f).catch(dbErr),
  kafkaPublish: (id, q) => call<BrokerMessage>("KafkaPublish", id, q).catch(dbErr),
  kafkaRead: (id, q, sig) => callC<KafkaReadRes>(sig, "KafkaRead", id, q).then((r) => ({ ...r, messages: r.messages ?? [] })).catch(dbErr),
  kafkaSchemas: (id, sig) => callC<KafkaSchemaList>(sig, "KafkaSchemas", id).then((l) => ({ ...l, subjects: l.subjects ?? [] })).catch(dbErr),
  kafkaSchemaSubject: (id, s, sig) => callC<KafkaSchemaSubjectInfo>(sig, "KafkaSchemaSubject", id, s)
    .then((i) => ({ ...i, versions: (i.versions ?? []).map((v) => ({ ...v, references: v.references ?? [] })) })).catch(dbErr),
  kafkaSchemaCreate: (id, q) => call<KafkaSchemaVersion>("KafkaSchemaCreate", id, q).catch(dbErr),
  kafkaSchemaDelete: (id, q) => call<void>("KafkaSchemaDelete", id, q).catch(dbErr),
  kafkaSchemaSetCompat: (id, s, l) => call<string>("KafkaSchemaSetCompat", id, s, l).catch(dbErr),
  kafkaSerdeConfig: (id, sig) => callC<KafkaSerdeConfig>(sig, "KafkaSerdeConfig", id).then((c) => ({ ...c, masks: c.masks ?? [], protos: c.protos ?? [], types: c.types ?? [] })).catch(dbErr),
  kafkaSaveSerdeConfig: (id, cfg) => call<KafkaSerdeConfig>("KafkaSerdeConfigSave", id, cfg).then((c) => ({ ...c, masks: c.masks ?? [], protos: c.protos ?? [], types: c.types ?? [] })).catch(dbErr),
  brokerTail: (id, q) => call<string>("BrokerTail", id, q).catch(dbErr),
  brokerTailMessages: (id, t, a) => call<BrokerTailState>("BrokerTailMessages", id, t, a).then((r) => ({ ...r, messages: r.messages ?? [] })),
  brokerUntail: (id, t) => call("BrokerUntail", id, t),
  kafkaScan: (id, q) => call<string>("KafkaScan", id, q).catch(dbErr),
  kafkaExport: (id, q, sig) => callC<KafkaExportRes>(sig, "KafkaExport", id, q).catch(dbErr),
  kafkaDeleteRecords: (id, q) => call<number>("KafkaDeleteRecords", id, q).catch(dbErr),
  natsAccount: (id, sig) => callC<NATSAccount>(sig, "NATSAccount", id).catch(dbErr),
  natsStreams: (id, sig) => callC<NATSStream[] | null>(sig, "NATSStreams", id).then((x) => (x ?? []).map((s) => ({ ...s, subjects: s.subjects ?? [] }))).catch(dbErr),
  natsStream: (id, n, sig) => callC<NATSStream>(sig, "NATSStream", id, n).then((s) => ({ ...s, subjects: s.subjects ?? [] })).catch(dbErr),
  natsSaveStream: (id, s, create) => call<void>("NATSSaveStream", id, s, create).catch(dbErr),
  natsDeleteStream: (id, n) => call<void>("NATSDeleteStream", id, n).catch(dbErr),
  natsPurgeStream: (id, n, subj) => call<void>("NATSPurgeStream", id, n, subj).catch(dbErr),
  natsRead: (id, q, sig) => callC<BrokerReadRes>(sig, "NATSRead", id, q).then((r) => ({ ...r, messages: r.messages ?? [] })).catch(dbErr),
  natsDeleteMsg: (id, s, seq) => call<void>("NATSDeleteMsg", id, s, seq).catch(dbErr),
  natsConsumers: (id, s, sig) => callC<NATSConsumer[] | null>(sig, "NATSConsumers", id, s).then((x) => x ?? []).catch(dbErr),
  natsSaveConsumer: (id, s, c) => call<void>("NATSSaveConsumer", id, s, c).catch(dbErr),
  natsDeleteConsumer: (id, s, n) => call<void>("NATSDeleteConsumer", id, s, n).catch(dbErr),
  natsBuckets: (id, sig) => callC<NATSBucket[] | null>(sig, "NATSBuckets", id).then((x) => x ?? []).catch(dbErr),
  natsSaveBucket: (id, b) => call<void>("NATSSaveBucket", id, b).catch(dbErr),
  natsDeleteBucket: (id, n) => call<void>("NATSDeleteBucket", id, n).catch(dbErr),
  natsKeys: (id, b, sig) => callC<NATSKeys>(sig, "NATSKeys", id, b).then((r) => ({ ...r, keys: r.keys ?? [] })).catch(dbErr),
  natsEntry: (id, b, k, sig) => callC<NATSEntryRes>(sig, "NATSEntry", id, b, k).then((r) => ({ ...r, history: r.history ?? [] })).catch(dbErr),
  natsPut: (id, b, k, v, bin) => call<number>("NATSPut", id, b, k, v, bin).catch(dbErr),
  natsDeleteKey: (id, b, k, purge) => call<void>("NATSDeleteKey", id, b, k, purge).catch(dbErr),
  natsPublish: (id, q) => call<BrokerMessage>("NATSPublish", id, q).catch(dbErr),
  natsRequest: (id, q, sig) => callC<NATSReply>(sig, "NATSRequest", id, q).catch(dbErr),
  rabbitOverview: (id, sig) => callC<RabbitOverview>(sig, "RabbitOverview", id).then((o) => ({ ...o, vhosts: o.vhosts ?? [], nodes: o.nodes ?? [] })).catch(dbErr),
  rabbitQueues: (id, sig) => callC<RabbitQueue[] | null>(sig, "RabbitQueues", id).then((x) => x ?? []).catch(dbErr),
  rabbitQueue: (id, n, sig) => callC<RabbitQueueInfo>(sig, "RabbitQueue", id, n).then((r) => ({ ...r, bindings: r.bindings ?? [], consumers: r.consumers ?? [] })).catch(dbErr),
  rabbitSaveQueue: (id, q) => call<void>("RabbitSaveQueue", id, q).catch(dbErr),
  rabbitDeleteQueue: (id, n) => call<void>("RabbitDeleteQueue", id, n).catch(dbErr),
  rabbitPurgeQueue: (id, n) => call<void>("RabbitPurgeQueue", id, n).catch(dbErr),
  rabbitGet: (id, q) => call<BrokerReadRes>("RabbitGet", id, q).then((r) => ({ ...r, messages: r.messages ?? [] })).catch(dbErr),
  rabbitExchanges: (id, sig) => callC<RabbitExchange[] | null>(sig, "RabbitExchanges", id).then((x) => x ?? []).catch(dbErr),
  rabbitExchange: (id, n, sig) => callC<RabbitExchangeInfo>(sig, "RabbitExchange", id, n).then((r) => ({ ...r, bindings: r.bindings ?? [], incoming: r.incoming ?? [] })).catch(dbErr),
  rabbitSaveExchange: (id, q) => call<void>("RabbitSaveExchange", id, q).catch(dbErr),
  rabbitDeleteExchange: (id, n) => call<void>("RabbitDeleteExchange", id, n).catch(dbErr),
  rabbitBind: (id, b) => call<void>("RabbitBind", id, { ...b, propertiesKey: "" }).catch(dbErr),
  rabbitUnbind: (id, b) => call<void>("RabbitUnbind", id, b).catch(dbErr),
  rabbitConnections: (id, sig) => callC<RabbitConnection[] | null>(sig, "RabbitConnections", id).then((x) => x ?? []).catch(dbErr),
  rabbitCloseConnection: (id, n) => call<void>("RabbitCloseConnection", id, n).catch(dbErr),
  rabbitPublish: (id, q) => call<BrokerMessage>("RabbitPublish", id, q).catch(dbErr),
  localHistory: (r, p) => call<LocalVersion[]>("LocalHistory", r, p).then((x) => x ?? []),
  localVersionText: (r, p, id) => call("LocalVersionText", r, p, id),
  termWrite: (id, d) => call("TermWrite", id, d),
  termResize: (id, c, n) => call("TermResize", id, c, n),
  termForeground: (id) => call<TermProc>("TermForeground", id).then((p) => p ?? { name: "" }),
  termClose: (id) => call("TermClose", id),
  termRecord: (id, name, on) => call<string>("TermRecord", id, name, on).then((p) => p ?? ""),
  termLogDir: () => call<string>("TermLogDir").then((p) => p ?? ""),
  termLogs: () => call<TermLog[]>("TermLogs").then((x) => x ?? []),
  termLogRead: (p) => call("TermLogRead", p),
  termLogDelete: (ps) => call("TermLogDelete", ps),
  beeItems: () => call<BeeItem[]>("BeeItems").then((x) => x ?? []),
  beeSave: (it) => call("SaveBeeItem", it),
  beeDelete: (id) => call("DeleteBeeItem", id),
  repoBeeCollections: (r) => call<import("./types").RepoCollectionFile[]>("RepoBeeCollections", r).then((x) => x ?? []),
  repoBeeCollectionWrite: (r, file, text) => call<import("./types").RepoCollectionFile>("WriteRepoBeeCollection", r, file, text),
  repoBeeCollectionWriteIf: (r, file, text, base) => call<import("./types").RepoCollectionFile>("WriteRepoBeeCollectionIf", r, file, text, base),
  repoBeeCollectionCreate: (r, name, kind) => call<import("./types").RepoCollectionFile>("CreateRepoBeeCollection", r, name, kind),
  repoBeeCollectionDelete: (r, file) => call("DeleteRepoBeeCollection", r, file),
  exportDocument: (q) => call<import("./types").DocumentExport>("ExportDocument", q),
  beeSend: (q, sig) => callC<BeeResponse>(sig, "BeeSend", q).then((r) => ({ ...r, headers: r.headers ?? [] })),
  beeGRPCDiscover: (q, service, sig) => callC<BeeGRPCDiscovery>(sig, "BeeGRPCDiscover", q, service).then((r) => ({ services: r.services ?? [], methods: r.methods ?? [] })),
  beeStreamOpen: (id, q, sig) => callC<BeeResponse>(sig, "BeeStreamOpen", id, q).then((r) => ({ ...r, headers: r?.headers ?? [] })),
  beeStreamSend: (id, text) => call("BeeStreamSend", id, text),
  beeStreamPing: (id) => call("BeeStreamPing", id),
  beeStreamClose: (id) => call("BeeStreamClose", id),
  beeHistory: (n) => call<BeeHistoryEntry[]>("BeeHistory", n).then((x) => (x ?? []).map((h) => ({ ...h, req: { ...h.req, headers: h.req.headers ?? [] }, res: { ...h.res, headers: h.res.headers ?? [] } }))),
  beeClearHistory: () => call("ClearBeeHistory"),
  beeVersions: (itemId) => call<BeeVersion[]>("BeeVersions", itemId).then((x) => x ?? []),
  beeRestoreVersion: (itemId, versionId) => call<BeeItem>("RestoreBeeVersion", itemId, versionId),
  beeForgetTokens: () => call("BeeForgetTokens"),
  beeRuns: (root) => call<BeeRunRecord[]>("BeeRuns", root).then((x) => (x ?? []).map((r) => ({ ...r, items: r.items ?? [] }))),
  beeSaveRun: (r) => call<BeeRunRecord>("SaveBeeRun", r).then((x) => ({ ...x, items: x.items ?? [] })),
  beeCookies: (jar) => call<BeeCookie[]>("BeeCookies", jar).then((x) => x ?? []),
  beeEditCookies: (jar, e) => call<BeeCookie[]>("EditBeeCookies", jar, e).then((x) => x ?? []),
  onBee: (h) => Events.On("bee", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as BeeEvent); }),
  onBeesketch: (h) => Events.On("beesketch", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as BeesketchEvent); }),
  onBeesketchLibrary: (h) => Events.On("beesketch:library", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as BeesketchLibrary); }),
  onD2Board: (h) => Events.On("d2board", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as D2BoardEvent); }),
  onBeeDesign: (h) => Events.On("beedesign", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as BeeDesignEvent); }),
  onVizCheck: (h) => Events.On("viz", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as VizCheckOp); }),
  vizCheckDone: (opId, results, errText) => call("VizCheckDone", opId, results, errText),
  beeRunDone: (id, r, err) => call("BeeRunDone", id, r, err),
  beeIntercept: (repoID) => call<BeeIntercept>("BeeIntercept", repoID).then((x) => ({ ...x, pending: x.pending ?? [] })),
  setBeeIntercept: (repoID, on, response) => call<BeeIntercept>("SetBeeIntercept", repoID, on, response).then((x) => ({ ...x, pending: x.pending ?? [] })),
  beeInterceptForward: (repoID, id, e) => call("BeeInterceptForward", repoID, id, e),
  beeInterceptDrop: (repoID, id) => call("BeeInterceptDrop", repoID, id),
  beeTraffic: (repoID, f) => call<BeeTrafficList>("BeeTraffic", repoID, f).then((x) => ({ ...x, rows: x.rows ?? [], hosts: x.hosts ?? [], mimes: x.mimes ?? [] })),
  beeTrafficDetail: (repoID, id) => call<BeeTrafficEntry>("BeeTrafficDetail", repoID, id),
  deleteBeeTraffic: (repoID, f) => call<number>("DeleteBeeTraffic", repoID, f),
  clearBeeTraffic: (repoID) => call("ClearBeeTraffic", repoID),
  beeScope: (repoID) => call<BeeScope>("BeeScope", repoID).then((x) => ({ ...x, include: x.include ?? [], exclude: x.exclude ?? [] })),
  saveBeeScope: (sc) => call<BeeScope>("SaveBeeScope", sc).then((x) => ({ ...x, include: x.include ?? [], exclude: x.exclude ?? [] })),
  beeRules: (repoID) => call<BeeRules>("BeeRules", repoID).then((x) => ({ ...x, rules: x.rules ?? [] })),
  saveBeeRules: (rs) => call<BeeRules>("SaveBeeRules", rs).then((x) => ({ ...x, rules: x.rules ?? [] })),
  previewBeeRules: (req) => call<BeeRulesPreview>("PreviewBeeRules", req).then((x) => ({ ...x, hits: x.hits ?? [] })),
  onDBAsk: (h) => Events.On("dbask", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as DBAskEvent); }),
  dbAskDone: (id, allow) => call("DBAskDone", id, allow),
  onAppGo: (h) => Events.On("app:go", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as AppGo); }),
  onSceneProposal: (h) => Events.On("scene:proposal", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SceneProposal); }),
  onScene: (h) => Events.On("scene", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SceneEvent); }),
  onMeiUI: (h) => Events.On("mei:ui", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as MeiUIReq); }),
  answerMeiUI: (id, result, err) => call("AnswerMeiUI", id, result, err),
  onTerm: (h) => Events.On("term", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as TermEvent); }),
  getSettings: () => call("GetSettings"),
  saveSettings: (s) => call("SaveSettings", s),
  patchSettings: (p) => call("PatchSettings", p),
  networkStatus: () => call("NetworkStatus"),
  testProxyItem: (id) => call("TestProxyItem", id),
  deleteProxyItem: (id, to, confirm) => call("DeleteProxyItem", id, to, confirm),
  gitVersion: () => call("GitVersion"),
  checkRemote: (id) => call("CheckRemote", id),
  account: () => call("Account"),
  teams: () => call<VaultTeam[]>("Teams").then((x) => x ?? []),
  teamCreate: (name) => call<VaultTeam>("TeamCreate", name),
  teamRename: (teamId, name) => call<VaultTeam>("TeamRename", teamId, name),
  teamDelete: (teamId) => call("TeamDelete", teamId),
  teamMembers: (teamId) => call<TeamMember[]>("TeamMembers", teamId).then((x) => x ?? []),
  teamInvites: (teamId) => call<TeamInvite[]>("TeamInvites", teamId).then((x) => x ?? []),
  teamInvite: (teamId, email, role) => call<TeamInvite>("TeamInvite", teamId, email, role),
  teamSetRole: (teamId, userId, role) => call("TeamSetRole", teamId, userId, role),
  teamRemove: (teamId, userId) => call("TeamRemove", teamId, userId),
  teamLeave: (teamId) => call("TeamLeave", teamId),
  signIn: () => call("SignIn"),
  signOut: () => call("SignOut"),
  dataDir: () => call("DataDir"),
  openURL: (u) => call("OpenURL", u),
  notify: (id, t, st, b, target) => call("Notify", id, t, st, b, target),
  notifyAgent: (id, t, st, b, target, sound) => call("NotifyAgent", id, t, st, b, target, sound),
  setBadge: (n) => call("SetBadge", n),
  revealPath: (p) => call("RevealPath", p),
  openLocal: (p) => call("OpenLocal", p),
  showInFinder: (p) => call("ShowInFinder", p),
  createDir: (r, p) => call("CreateDir", r, p),
  previewDelete: (r, ps) => call("PreviewDelete", r, ps),
  deletePaths: (r, ps, perm) => call("DeletePaths", r, ps, perm),
  renamePath: (r, a, b) => call("RenamePath", r, a, b),
  duplicatePath: (r, p) => call("DuplicatePath", r, p),
  copyPaths: (r, srcs, to, outside) => call("CopyPaths", r, srcs, to, outside),
  clipboardFiles: () => call("ClipboardFiles"),
  copyText: (t) => call("CopyText", t),
  updateState: () => call("UpdateState"),
  updateCheck: () => call("UpdateCheck"),
  updateDownload: () => call("UpdateDownload"),
  updateInstall: () => call("UpdateInstall"),
  onUpdate: async (h) => Events.On("gm:update", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as UpdateInfo); }),
  specs: (r) => call<SpecSet>("Specs", r).then(specFix),
  refreshSpecs: (r) => call<SpecSet>("RefreshSpecs", r).then(specFix),
  specBlockers: (r) => call<SpecBlockerReport>("SpecBlockers", r).then((x) => ({
    at: x.at,
    blockers: (x.blockers ?? []).map((b) => ({ ...b, affected: b.affected ?? [], evidence: b.evidence ?? [], steps: b.steps ?? [] })),
  })),
  diagnoseBlockers: (r) => call<SpecBlockerDiagnosis>("DiagnoseBlockers", r).then((x) => ({
    ...x,
    blockers: (x.blockers ?? []).map((b) => ({ ...b, affected: b.affected ?? [], evidence: b.evidence ?? [], steps: b.steps ?? [] })),
  })),
  specDetail: (r, folder) => call<SpecSet>("SpecDetail", r, folder).then(specFix),
  storyRuns: (r) => call<StoryRun[]>("StoryRuns", r).then((x) => x ?? []),
  setStoryRun: (r, run) => call("SetStoryRun", r, run),
  importStoryRuns: (runs) => call("ImportStoryRuns", runs),
  specChoices: (r) => call<SpecChoice[]>("SpecChoices", r).then((x) => x ?? []),
  setSpecChoice: (r, choice) => call("SetSpecChoice", r, choice),
  specWorktreeOf: (r, folder) => call<SpecWorktreeState>("SpecWorktreeOf", r, folder),
  readSpecWorktreeFile: (r, folder, path) => call<FileContent>("ReadSpecWorktreeFile", r, folder, path),
  writeSpecWorktreeFile: (r, folder, path, text) => call("WriteSpecWorktreeFile", r, folder, path, text),
  ensureSpecWorktree: (r, req) => call<SpecWorktree>("EnsureSpecWorktree", r, req),
  specWorktrees: (r) => call<SpecWorktreeInfo[]>("SpecWorktrees", r),
  removeSpecWorktree: (r, req) => call<SpecWorktreeRemoved>("RemoveSpecWorktree", r, req),
  mergeSpecWorktree: (r, folder) => call<string>("MergeSpecWorktree", r, folder),
  specWorktreeOverlaps: (r, story) => call<WorktreeOverlap[]>("SpecWorktreeOverlaps", r, story),
  specImplementPrompt: (r, storyId) => call<string>("SpecImplementPrompt", r, storyId).then((x) => x ?? ""),
  startSpecRun: (r, folder) => call<SpecRun>("StartSpecRun", r, folder),
  specRun: (id) => call<SpecRun>("SpecRun", id),
  latestSpecRun: (r, folder) => call<SpecRun | null>("LatestSpecRun", r, folder),
  stopSpecRun: (id) => call<SpecRun>("StopSpecRun", id),
  pauseSpecRun: (id) => call<SpecRun>("PauseSpecRun", id),
  resumeSpecRun: (id) => call<SpecRun>("ResumeSpecRun", id),
  skipSpecRunStory: (id, story) => call<SpecRun>("SkipSpecRunStory", id, story),
  rerunSpecRunStory: (id, story) => call<SpecRun>("RerunSpecRunStory", id, story),
  askSpecRun: (id, question) => call<SpecRun>("AskSpecRun", id, question),
  onSpecsChanged: async (h) => Events.On("specs:changed", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SpecsEvent); }),
  testTree: (r) => call<TestTree>("TestTree", r).then((t) => ({ ...t, groups: t?.groups ?? [] })),
  testsWatch: (r, on) => call<void>("TestsWatch", r, on),
  detectTests: (lang, text, path) => call<TestSym[]>("DetectTests", lang, text, path ?? "").then((x) => x ?? []),
  onTests: async (h) => Events.On("tests", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as { repoId: string; paths: string[] }); }),
  testRun: (r, q) => call<TestRunInfo>("TestRun", r, q),
  testStop: (r, id) => call<void>("TestStop", r, id),
  testsAffected: (r, base, o) => call<TestAffected>("TestsAffected", r, base, o),
  // Go's nil slice (nothing weakened) arrives as null.
  testsWeakened: (p, b, a) => call<string[] | null>("TestsWeakened", p, b, a).then((x) => x ?? []),
  testFixStart: (r, c, items) => call<TestFixLoop>("TestFixStart", r, c, items),
  testFix: (r, c) => call<TestFixLoop>("TestFix", r, c),
  testFixEnd: (r, c) => call<void>("TestFixEnd", r, c),
  testCoverage: (r, p) => call<TestCoverageInfo>("TestCoverage", r, p),
  testsGaps: (r, base) => call<TestGaps>("TestsGaps", r, base),
  testHistory: (r) => call<TestHistory>("TestHistory", r).then((h) => ({ ...h, runs: h?.runs ?? [], flaky: h?.flaky ?? [] })),
  testRunResults: (r, id) => call<TestRunDetail>("TestRunResults", r, id).then((d) => ({ ...d, results: d?.results ?? [] })),
  testItemHistory: (r, id, n) => call<TestHistResult[]>("TestItemHistory", r, id, n).then((x) => x ?? []),
  testSinceLastPass: (r, id, run) => call<TestSincePass>("TestSinceLastPass", r, id, run).then((x) => ({ ...x, files: x?.files ?? [] })),
  testPassVersion: (r, p, from, ref) => call<string>("TestPassVersion", r, p, from, ref),
  acceptSecurityFinding: (r, rule, endpoint, reason) => call<SecAccepted>("AcceptSecurityFinding", r, rule, endpoint, reason),
  removeSecurityAccepted: (r, rule, endpoint) => call<void>("RemoveSecurityAccepted", r, rule, endpoint),
  securityTraffic: (r) => call<SecTraffic>("SecurityTraffic", r),
  secSurface: (r) => call<SecSurface>("SecSurface", r),
  securityReport: (r) => call<string>("SecurityReport", r),
  securityFindingPrompt: (r, item, endpoints) => call<string>("SecurityFindingPrompt", r, item, endpoints),
  securityPlan: (r, pack) => call<SecPlan>("SecurityPlan", r, pack),
  confirmSecurityHost: (r, req) => call<SecHost>("ConfirmSecurityHost", r, req),
  securityAudit: (r) => call<SecAudit[] | null>("SecurityAudit", r).then((x) => x ?? []),
  testRunTerm: (r, id, c, n) => call("TestRunTerm", r, id, c, n),
  onTestRun: async (h) => Events.On("testrun", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as TestRunEvent); }),
  onSpecRun: async (h) => Events.On("specs:run", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as SpecRunStart); }),
  setStoryStatus: (r, req) => call<SpecSet>("SetStoryStatus", r, req).then(specFix),
  createSpec: (r, req) => call<SpecCreated>("CreateSpec", r, req).then((c) => ({ ...c, set: specFix(c.set) })),
  createStory: (r, req) => call<SpecCreated>("CreateStory", r, req).then((c) => ({ ...c, set: specFix(c.set) })),
  saveStory: (r, req) => call<SpecSet>("SaveStory", r, req).then(specFix),
  toggleAC: (r, req) => call<SpecSet>("ToggleAC", r, req).then(specFix),
  setSpecStatus: (r, req) => call<SpecSet>("SetSpecStatus", r, req).then(specFix),
  appendDecision: (r, req) => call<SpecSet>("AppendDecision", r, req).then(specFix),
  removeDecision: (r, req) => call<SpecSet>("RemoveDecision", r, req).then(specFix),
  checkSpecDraft: (r, files) => call<SpecDraftCheck>("CheckSpecDraft", r, files),
  checkSpecDraftReq: (r, req) => call<SpecDraftCheck>("CheckSpecDraftReq", r, req),
  createSpecDraft: (r, req) => call<SpecDraftCreated>("CreateSpecDraft", r, req),
  sddGuidePreview: (r) => list(call<RepoFileChange[]>("SDDGuidePreview", r)),
  installSDDGuide: (r, picks) => list(call<RepoFileChange[]>("InstallSDDGuide", r, picks)),
  archiveSpec: (r, req) => call<SpecSet>("ArchiveSpec", r, req).then(specFix),
  unarchiveSpec: (r, folder) => call<SpecSet>("UnarchiveSpec", r, folder).then(specFix),
  previewConvertSpec: (r, req) => call<SpecConvertPlan>("PreviewConvertSpec", r, req),
  convertSpec: (r, req) => call<SpecConverted>("ConvertSpec", r, req).then((x) => ({ ...x, paths: x.paths ?? [], set: specFix(x.set) })),
  specMarks: (r) => list(call<SpecMark[]>("SpecMarks", r)),
  repoWorkflows: (r) => call<WorkflowList>("RepoWorkflows", r),
  repoPurposes: (r) => call<PurposeList>("RepoPurposes", r),
  setRepoPurpose: (r, p) => call<PurposeList>("SetRepoPurpose", r, p),
  writeWorkflowDraft: (r, files) => list(call<string[]>("WriteWorkflowDraft", r, files)),
  runWorkflowGate: (r, req) => call<GateResult>("RunWorkflowGate", r, req),
  stageArtefact: (r, req) => call<StageArtefact>("StageArtefact", r, req),
  pinSpecs: (r, folders, pinned) => call("PinSpecs", r, folders, pinned),
  specOpened: (r, folder) => call("SpecOpened", r, folder),
  specCrossReview: (r, req) => call<SpecCrossReview>("CrossReviewSpec", r, req),
  specCrossReviewStory: (r, req) => call<SpecCrossReview>("CrossReviewStory", r, req),
  crossReviews: (r, folder, story) => list(call<SpecCrossReview[]>("CrossReviews", r, folder, story)),
  cancelCrossReview: (r, folder, story) => call("CancelCrossReview", r, folder, story),
  specCrossReviewPrompt: (r, req) => call<CrossReviewPrompt>("CrossReviewPrompt", r, req),
  saveCrossReviewAnswer: (r, a) => call<SpecCrossReview>("SaveCrossReviewAnswer", r, a),
  pagesInfo: () => call("PagesInfo"),
  spaces: () => call<Space[]>("Spaces").then((x) => x ?? []),
  createSpace: (n, k, i) => call("CreateSpace", n, k, i),
  updateSpace: (id, p) => call("UpdateSpace", id, p),
  archiveSpace: (id, a) => call("ArchiveSpace", id, a),
  deleteSpace: (id) => call("DeleteSpace", id),
  spaceKeyFor: (n) => call("SpaceKeyFor", n),
  pageTree: (s) => call<TreeItem[]>("PageTree", s).then((x) => x ?? []),
  getPage: (id) => call("GetPage", id),
  createPage: (req) => call("CreatePage", { id: "", icon: "", doc: "", isTemplate: false, reason: "", ...req }),
  createPageFromMarkdown: (spaceId, title, md) => call("CreatePageFromMarkdown", spaceId, title, md),
  savePage: (req) => call("SavePage", { reason: "", label: "", ...req }),
  setPageMeta: (id, m) => call("SetPageMeta", id, m),
  movePage: (id, p, a) => call("MovePage", id, p, a),
  archivePage: (id, a) => call("ArchivePage", id, a),
  deletePage: (id) => call("DeletePage", id),
  duplicatePage: (id, c) => call("DuplicatePage", id, c),
  pageVersions: (id) => call<PageVersion[]>("PageVersions", id).then((x) => x ?? []),
  pageVersion: (id, v) => call("PageVersion", id, v),
  restorePageVersion: (id, v) => call("RestorePageVersion", id, v),
  pageBacklinks: (k, r) => call<Backlink[]>("PageBacklinks", k, r).then((x) => x ?? []),
  searchPages: (req) => call<PageHit[]>("SearchPages", { spaceId: "", status: "", templates: false, limit: 30, ...req }).then((x) => x ?? []),
  createPages: (b) => call<string[]>("CreatePages", b.map((n) => ({ id: "", icon: "", doc: "", isTemplate: false, reason: "", ...n }))).then((x) => x ?? []),
  setPagePublish: (id, p) => call("SetPagePublish", id, p),
  pagePublishTargets: (r) => call<PublishTarget[]>("PagePublishTargets", r).then((x) => x ?? []),
  pagesImportedIn: (r) => call<ImportedPage[]>("PagesImportedIn", r).then((x) => x ?? []),
  pageRefs: (ids) => call<PageRef[]>("PageRefs", ids).then((x) => x ?? []),
  findPages: (q, s, n) => call<PageRef[]>("FindPages", q, s, n).then((x) => x ?? []),
  pageTemplates: (s, r) => call<PageTemplate[]>("PageTemplates", s, r).then((x) => x ?? []),
  putPageFile: (n, d) => call("PutPageFile", n, d),
  pageFileData: (n) => call("PageFileData", n),
  copyPageFileToRepo: (n, r, rel) => call("CopyPageFileToRepo", n, r, rel),
  writeRepoAsset: (r, rel, svg) => call("WriteRepoAsset", r, rel, svg),
  setPagesDirty: (d) => call("SetPagesDirty", d),
  pagesFlushed: () => call("PagesFlushed"),
  onFlushPages: async (h) => Events.On("gm:flush-pages", () => h()),
  createPageFromTemplate: (req) => call("CreatePageFromTemplate", req),
  onPages: async (h) => Events.On("gm:pages", (e) => { const d = Array.isArray(e.data) ? e.data[0] : e.data; if (d) h(d as PagesChange); }),
};

/** Go nil slices arrive as null; a summary story has no ac at all. */
function specFix(s: SpecSet): SpecSet {
  return {
    folders: (s.folders ?? []).map((f) => ({ ...f, ids: f.ids ?? [] })),
    stories: (s.stories ?? []).map((x) => ({ ...x, ...(x.ac ? { ac: x.ac } : {}) })),
    problems: s.problems ?? [],
    ...(s.storyFields?.length ? { storyFields: s.storyFields } : {}),
  };
}

let connected = false;

// Development (vite in a browser, or VITE_MOCK=1) falls back to mock data.
// A release build never does: it keeps asking the core while it starts, and if
// the core never answers, calls fail with real errors instead of fake projects.
const detect: Promise<Api> = (async () => {
  if (import.meta.env.VITE_MOCK === "1") return wailsApi; // the web build ships no mock data
  const until = Date.now() + (import.meta.env.DEV ? 800 : 20_000);
  do {
    try {
      const pong = await Promise.race([wailsApi.ping(), new Promise<never>((_, rej) => setTimeout(() => rej(new Error("timeout")), 1500))]);
      if (pong === "pong") { connected = true; return wailsApi; }
    } catch { /* not up yet */ }
    if (!import.meta.env.DEV) await new Promise((r) => setTimeout(r, 300));
  } while (!import.meta.env.DEV && Date.now() < until);
  return wailsApi;
})();

/** api.<method>() waits for detection, then calls the real backend or the mock. */
export const api: Api = new Proxy({} as Api, {
  get: (_t, k: keyof Api) => (...args: unknown[]) => detect.then((b) => (b[k] as (...a: unknown[]) => unknown)(...args)),
});

export const backendReady = detect.then(() => connected);

/** A readable one-liner with a code, e.g. "Nothing to commit. … (E-NOTHING-TO-COMMIT)". errRaw keeps the original. */
export { errText as errMsg, errRaw } from "./errors";

function fixResult(r: DBResult): DBResult {
  return { ...r, columns: r.columns ?? [], rows: r.rows ?? [] };
}

function fixTable(t: DBTableInfo): DBTableInfo {
  return { ...t, columns: t.columns ?? [], indexes: (t.indexes ?? []).map((i) => ({ ...i, columns: i.columns ?? [] })), foreignKeys: (t.foreignKeys ?? []).map((f) => ({ ...f, columns: f.columns ?? [], refColumns: f.refColumns ?? [] })) };
}

/** Go nil slices arrive as null. */
function fixUsage(r: AIUsageReport): AIUsageReport {
  return { ...r, days: r.days ?? [], byProvider: r.byProvider ?? [], byModel: r.byModel ?? [], byAgent: r.byAgent ?? [], byKind: r.byKind ?? [], byProject: r.byProject ?? [], byProduct: r.byProduct ?? [], byTool: r.byTool ?? [],
    byProviderModel: (r.byProviderModel ?? []).map((m) => ({ ...m, economyCalls: m.economyCalls ?? 0, economyTokens: m.economyTokens ?? 0, economyCostUsd: m.economyCostUsd ?? 0, economyCostUnknown: m.economyCostUnknown ?? 0 })),
    economy: r.economy ?? { calls: 0, keptOut: 0, tokens: 0, costUsd: 0, costUnknown: 0 } };
}

function fixFeatureReport(r: FeatureReport): FeatureReport {
  return { ...r, rows: (r.rows ?? []).map((w) => ({ ...w, used: { ...w.used, neverCalled: w.used.neverCalled ?? [] } })) };
}

function fixExperiment(e: Experiment): Experiment {
  const p = e.progress;
  return {
    ...e, guards: e.guards ?? [], diff: e.diff ?? [], revert: e.revert ?? [], keep: e.keep ?? [],
    bench: e.bench && { ...e.bench, tasks: (e.bench.tasks ?? []).map((t) => ({ ...t, tests: t.tests ?? [] })), runs: e.bench.runs ?? [] },
    progress: p && { ...p, guards: p.guards ?? [], guardsWorse: p.guardsWorse ?? [], confounders: (p.confounders ?? []).map((c) => ({ ...c, diff: c.diff ?? [] })) },
  };
}

function fixEfficiency(r: EfficiencyReport): EfficiencyReport {
  const side = (s: EfficiencyReport["a"]) => ({ ...s, parts: s.parts ?? [], sample: s.sample ?? [] });
  return { a: side(r.a), b: side(r.b), metrics: r.metrics ?? [] };
}

function docFix(d: DocPayload): DocPayload {
  return { ...d, tags: d.tags ?? [], headings: d.headings ?? [], outbound: d.outbound ?? [], backlinks: d.backlinks ?? [], broken: d.broken ?? [] };
}

function docAIFix(r: DocAIRun): DocAIRun {
  return {
    ...r, progress: r.progress ?? [], sources: r.sources ?? [], outlineIssues: r.outlineIssues ?? [],
    outline: { ...r.outline, sections: (r.outline?.sections ?? []).map((s) => ({ ...s, sources: s.sources ?? [] })), questions: r.outline?.questions ?? [] },
    sections: (r.sections ?? []).map((s) => ({ ...s, blocks: s.blocks ?? [], issues: s.issues ?? [] })),
  };
}
