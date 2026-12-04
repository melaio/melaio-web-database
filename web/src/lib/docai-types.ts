// AI Docs (internal/docgen, internal/core/docai.go): templates, outlines,
// runs and the author's actions. Mirrors the Go JSON shapes.
export type DocShape = "prose" | "list" | "steps" | "table" | "diagram" | "tasks" | "code";
export interface DocTemplateSection {
  heading: string; intent: string; shape: DocShape; optional?: boolean;
  /** A diagram section: the kind it draws ("" = recommended). */
  diagram?: string;
  /** Its reading level (intro | overview | concepts | detail | operations); unset = the one before it. */
  level?: string;
  /** Who it serves: consumer (callers) | maintainer; unset = everyone. */
  for?: string;
}
/** A diagram kind (docgen.Diagrams): Mermaid underneath, picked by the shape of what is shown. */
export interface DocDiagramKind { id: string; name: string; use: string; header: string; budget: number }
/** A section the author picked to write; a heading the template lacks adds a diagram of that kind. */
export interface DocSectionPick { heading: string; diagram?: string }
export interface DocTemplate {
  id: string; name: string; description: string; type: string; path: string; idPrefix?: string; free?: boolean;
  /** author: from a brief and sources · code: from the repository's code (Code → Doc). */
  mode: "author" | "code";
  /** "quote": the lead is a blockquote under the title. */
  lead?: string;
  /** The purposes it serves (DocPurpose ids); absent = reference. */
  purposes?: string[];
  sections: DocTemplateSection[]; guide?: string; source: "builtin" | "repo" | "pack"; file?: string; /** the pack's name, for source "pack" */ pack?: string;
}
/** Who a document is for (docgen.Purpose): its stages (a P11 workflow) and how it writes. */
export interface DocPurposeStage { verb: string; label?: string; gate: string }
export interface DocPurpose {
  id: string; name: string; description: string; stages: DocPurposeStage[]; source: "builtin" | "repo"; file?: string;
  profile: { shapes?: DocShape[]; words?: number; target?: number; diagrams?: boolean; visuals?: boolean; kinds?: string[]; citations: "inline" | "collapsed"; guide?: string; outline?: string[]; section?: string[];
    /** "pass": the model rewrites AI tells once per section (explainer, stakeholder); "lint" or unset: only reported. */
    voice?: "lint" | "pass";
    /** Voice rules the project turns off (`.melaio/templates` profile). */
    mute?: string[];
    /** "Write like our docs": 1–3 Markdown files of the project whose style runs of this purpose follow. */
    samples?: string[] };
}
/** "Write like our docs" for one purpose (core.DocAIStyle): the saved samples runs use, the ones Melaio proposes
 * (most edited by people, never a document it generated) and the project file that keeps the choice. */
export interface DocAIStyle { purpose: string; samples: string[]; proposed: string[]; file?: string }
export interface DocAITemplates { templates: DocTemplate[]; purposes?: DocPurpose[]; problems?: string[]; languages: string[]; diagrams: DocDiagramKind[] }
export interface DocOutlineSection {
  id: string; heading: string; intent: string; shape: DocShape; diagram?: string; level?: string; sources?: string[];
  /** Reference runs: the ids of the coverage items this section must contain. */
  coverage?: string[];
}
export interface DocOutline { title: string; lead: string; sections: DocOutlineSection[]; questions?: string[] }
/** An item a reference document must contain — a route, an exported symbol, a table, a configuration key or an
 * event — read from the code itself (docgen.CoverageItem). */
export interface DocCoverageItem { id: string; kind: "route" | "symbol" | "table" | "config" | "event"; name: string; file?: string; line?: number; covered: boolean }
export interface DocIssue { rule: string; level: "error" | "warn" | "info"; message: string; line?: number }
export interface DocAISourceRef { kind: "file" | "knowledge" | "text"; path?: string; id?: string; name?: string; text?: string }
/** Another document in the same set: it exists or is being written (US-P12.2.1). */
export interface DocLayerDoc { path: string; title: string; purpose?: string; targets: string[] }
export interface DocAIStartReq {
  templateId: string; title: string; brief: string; lang: string; path?: string; sources: DocAISourceRef[]; provider?: string; model?: string;
  /** A Team space agent writes ("teamId/agentId"): its account, model and instructions; provider / model, when set, win. */
  agentId?: string;
  /** The sections to write; empty = the template decides. With update, only these are rewritten or added. */
  sections?: DocSectionPick[];
  /** For readers outside the team (a partner): no code references, as short as the facts allow. */
  handover?: boolean;
  /** Who the document is for (a DocPurpose id); absent = reference. The template must serve it. */
  purpose?: string;
  /** Code → Doc: files, folders or a route/symbol to document; the writer reads the code from there. */
  targets?: string[];
  /** The other documents being written in the same set (US-P12.2.1); links may point at them before they exist. */
  set?: DocLayerDoc[];
  autoOutline?: boolean;
  /** Accept each section that passes the checks (sections with errors still stop). */
  autoAccept?: boolean;
  /** Rewrite the existing document at path against the code as it is now. */
  update?: boolean;
  /** Update the document for only the coverage items it lacks (US-P12.5.1); implies update. */
  fillGaps?: boolean;
  /** Where the document goes: "repo" (the default) writes the Markdown file at path; "page" writes nothing into the
   * repository — the run keeps the document in `doc` and Melaio makes a page of it in Pages (spaceId: the space). */
  dest?: DocAIDest;
  spaceId?: string;
}
/** Where an AI doc goes: a Markdown file in the repository, or a page in Pages (Melaio's own docs). */
export type DocAIDest = "repo" | "page";
export interface DocAISource { id: string; kind: string; name: string; path?: string; chars: number; cut?: boolean; blob?: string }
export type DocAISectionState = "pending" | "writing" | "proposed" | "accepted" | "skipped";
export interface DocAISection {
  id: string; heading: string; shape: DocShape; state: DocAISectionState;
  markdown?: string; preview?: string; blocks?: string[]; issues?: DocIssue[]; score?: number; fixes?: number; note?: string; error?: string;
  /** The voice pass: the section before the model rewrote its AI tells, and the tells left after. */
  voiceBefore?: string; voice?: number;
}
export type DocAIState = "outlining" | "outline" | "writing" | "review" | "done" | "failed" | "paused" | "canceled";
export interface DocAIRun {
  id: string; repoId: string; templateId: string; templateName: string; title: string; brief: string; lang: string; path: string;
  provider?: string; model?: string; agentId?: string; agentName?: string; picks?: DocSectionPick[]; handover?: boolean; purpose?: string; state: DocAIState; outline: DocOutline; outlineIssues?: DocIssue[];
  mode: "author" | "code"; targets?: string[]; set?: DocLayerDoc[]; autoOutline?: boolean; autoAccept?: boolean; update?: boolean;
  /** Reference runs: every item the document must contain, and whether it already does (US-P12.5.1). */
  coverage?: DocCoverageItem[];
  /** An update run that fills the missing coverage items only. */
  fillGaps?: boolean;
  sources: DocAISource[]; sections: DocAISection[]; current?: string; written: boolean; progress: string[]; error?: string;
  /** AI tells left in the whole document after its sections' voice passes. */
  voice: number;
  /** "Write like our docs": the style samples of the run's purpose when it started. */
  samples?: string[];
  costUsd: number; calls: number; createdAt: string; updatedAt: string;
  /** Page runs: the space, the page made of the document (once made), and the document so far — as a file would hold it. */
  dest?: DocAIDest; spaceId?: string; pageId?: string; doc?: string;
  /** Files made of the document with "Make artifact" (US-P28.1.2), oldest first. */
  artifacts?: DocAIArtifact[];
  /** A done or stopped run fetched alone: the formats "Make artifact" offers (pdf only with an engine), and the
   * accepted document as Markdown — title, lead, accepted sections — what an artifact holds. */
  exports?: DocExportFormat[]; export?: string;
}
export type DocExportFormat = "markdown" | "html" | "pdf";
/** An artifact made of a run's document (core.DocAIArtifact): `path` is the file in Melaio's data folder. */
export interface DocAIArtifact {
  id: string; kind: "file" | "ref"; name: string; mime: string; size?: number; pages?: number;
  format: DocExportFormat; path: string; createdAt: string;
}
export type DocAIAction = "approve-outline" | "revise-outline" | "accept" | "accept-all" | "rewrite" | "skip" | "resume" | "cancel" | "page" | "artifact";
/** `page`: records the page made of a page run's document (pageId). `artifact`: a file of the accepted document in
 * `format` (html: `html`, the rendered `export`). */
export interface DocAIActReq { action: DocAIAction; sectionId?: string; outline?: DocOutline; note?: string; markdown?: string; pageId?: string; format?: DocExportFormat; html?: string }

// Code → Doc: a plan for the whole project, and documents the code moved away from.
export interface DocAIPlanReq { provider?: string; model?: string; lang?: string }
export interface DocAIPlanItem {
  templateId: string; title: string; path: string; targets: string[]; why?: string; exists?: boolean;
  /** Who it is for (docgen.Audience*): newcomers | reference | stakeholders | operators. */
  audience?: string;
  /** Its doc purpose (a DocPurpose id); absent = reference. */
  purpose?: string;
  /** One code line that justifies the item, e.g. "internal/order/status.go: 6 statuses". */
  evidence?: string;
  /** "one page", "34 endpoints", "2 tables". */
  size?: string;
  diagrams?: string[];
  /** The sections to write, with the diagram kind picked from the signals. */
  sections?: DocSectionPick[];
  /** An existing document is "stale" or "fresh" (the drift check). */
  state?: "stale" | "fresh";
}
export interface DocAIPlan { items: DocAIPlanItem[]; costUsd: number; warnings?: string[] }
/** Who writes a document: an account and model ("" = the assistant's, Settings › AI), or a Team space agent. */
export interface DocAIWriter { provider?: string; model?: string; agentId?: string }
export interface DocAIStaleDoc {
  path: string; title: string; templateId: string; targets?: string[]; changed: string[]; missing?: string[]; sources: number;
  /** Reference documents (US-P12.5.1): items the code has and the document lacks, and items it covered that the code
   * no longer has. */
  missingItems?: DocCoverageItem[]; removedItems?: DocCoverageItem[];
}
