// Docs pages (Go: internal/pages, docs.db): spaces of block documents
// (ProseMirror JSON), page trees, versions and search.

export interface Space {
  id: string;
  key: string;
  name: string;
  icon: string;
  kind: string;
  homePageId: string;
  archivedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface SpacePatch { name?: string; key?: string; icon?: string; homePageId?: string }

export type PageStatus = "draft" | "in_review" | "published" | "archived";

export interface TreeItem {
  id: string;
  parentId: string;
  position: string;
  title: string;
  icon: string;
  status: PageStatus;
  isTemplate: boolean;
  archived: boolean;
  updatedAt: string;
}

export interface PagePublish { repoPath: string; filePath: string; lastHash: string; publishedAt: string }

export interface Page {
  id: string;
  spaceId: string;
  parentId: string;
  position: string;
  title: string;
  icon: string;
  status: PageStatus;
  isTemplate: boolean;
  /** ProseMirror JSON, as text. */
  doc: string;
  version: number;
  words: number;
  archivedAt?: string;
  createdAt: string;
  updatedAt: string;
  publish?: PagePublish;
  /** Where an import copied it from (information, not a link kept in sync). */
  origin?: PageOrigin;
}

/** The repo file a page was imported from (US-P2.3.1); `repo` is the repository's absolute path. */
export interface PageOrigin { repo: string; path: string; hash: string; at: string }

export interface NewPage { id?: string; publish?: PagePublish; origin?: PageOrigin; spaceId: string; parentId: string; afterId: string; title: string; icon?: string; doc?: string; isTemplate?: boolean; reason?: string }

export type VersionReason = "create" | "autosave" | "manual" | "restore" | "import" | "publish" | "ai" | "conflict";

export interface SavePageReq { id: string; baseVersion: number; title: string; doc: string; reason?: VersionReason; label?: string; /** Import's Replace content: the file it now comes from. */ origin?: PageOrigin }
/** The saved page — or, with conflict, the stored one (another window saved first). */
export interface SavePageRes { page: Page; conflict: boolean }

export interface PageMeta { icon?: string; status?: PageStatus; isTemplate?: boolean }

export interface PageVersion { version: number; title: string; reason: VersionReason; label?: string; size: number; createdAt: string; savedAt: string }
export interface PageVersionDoc extends PageVersion { doc: string }

export interface Backlink { pageId: string; spaceId: string; title: string; icon: string; blockId?: string; excerpt: string }

export interface PageSearchReq { query: string; spaceId?: string; status?: string; templates?: boolean; limit?: number }
/** A search hit; snippet marks matches with \x02…\x03. */
export interface PageHit { pageId: string; spaceId: string; parentId: string; title: string; icon: string; status: PageStatus; isTemplate: boolean; snippet: string; blockId?: string; titleHit: boolean }

export interface PagesInfo { path: string; error?: string; fullText: boolean }

/** "gm:pages": what a write touched, so other windows refresh. */
export interface PagesChange { spaceId: string; pageIds?: string[]; kind: "spaces" | "tree" | "page" }

/** An exported page's path, used to serialize page mentions. */
export interface PublishTarget { pageId: string; filePath: string }
/** A page imported from a file of a repo (its origin path and hash). */
export interface ImportedPage { pageId: string; spaceId: string; title: string; path: string; hash: string; archived: boolean }
/** What a page mention shows (current title and icon). */
export interface PageRef { id: string; spaceId: string; title: string; icon: string; deleted: boolean }

/** One page a template creates; title and doc may hold {{title}}, {{date}}, {{space}}. */
export interface TemplatePage { title: string; icon: string; doc: string; children?: TemplatePage[] }
/** A page template: built in ("builtin:<id>", read-only) or a page marked as template (its id). */
export interface PageTemplate { id: string; name: string; description: string; icon: string; group: string; pages: TemplatePage[] }
export interface FromTemplate { templateId: string; spaceId: string; parentId: string; afterId: string; title: string; /** the open project, so a pack template is found */ repoId?: string }
