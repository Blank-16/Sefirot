export interface DocumentHeading {
  level: number;
  text: string;
}

export interface DocumentRelationship {
  target: string;
  type: string;
}

export interface Backlink {
  path: string;
  title: string;
}

export interface TreeNode {
  name: string;
  path: string;
  type: "folder" | "note";
  title?: string;
  children?: TreeNode[];
}

export interface NoteResponse {
  path: string;
  title: string;
  content: string;
  renderedHtml: string;
  isMarkdown: boolean;
  backlinks: Backlink[];
  summary: string;
  summaryShort: string;
  summaryDetail: string;
  headings: DocumentHeading[];
  description: string;
  type: string;
  tags: string[];
  contentHash: string;
  updatedAt: string;
}

export interface SaveNoteRequest {
  path: string;
  content: string;
  isMarkdown: boolean;
  createOnly?: boolean;
  expectedHash?: string;
  force?: boolean;
}

export interface SaveMarkdownOptions {
  createOnly?: boolean;
  expectedHash?: string;
  force?: boolean;
}

export interface RenameRequest {
  oldPath: string;
  newPath: string;
}

export interface DeleteNoteResponse {
  ok: boolean;
  trashId: string;
}

export interface SearchResult {
  path: string;
  title: string;
  snippet: string;
  updatedAt: string;
}

export interface AISearchResponse {
  protocol?: string;
  query: string;
  results: SearchResult[];
  instruction?: string;
}

export interface TagCount {
  tag: string;
  count: number;
}

export interface RecentNote {
  path: string;
  title: string;
  summary: string;
  updatedAt: string;
}

export interface SemanticResult {
  path: string;
  title: string;
  summary: string;
  similarity: number;
}

export interface SemanticStatus {
  enabled: boolean;
  provider: string;
  model: string;
  indexed: number;
  pending: number;
  error: string;
}

export interface SemanticSearchResponse {
  mode: "semantic";
  model: string;
  results: SemanticResult[];
}

export interface HybridSearchResult {
  path: string;
  title: string;
  snippet: string;
  score: number;
  semanticSimilarity: number;
}

export interface HybridSearchResponse {
  mode: "hybrid";
  results: HybridSearchResult[];
  lexicalAvailable: boolean;
  semanticAvailable: boolean;
  semanticNote: string;
}

export interface GraphNode {
  id: string;
  path: string;
  title: string;
  summary: string;
  summaryShort: string;
  description: string;
  type: string;
  tags: string[];
  degree: number;
}

export interface GraphEdge {
  source: string;
  target: string;
  type: string;
  types: string[];
}

export interface GraphPayload {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export interface GraphSettings {
  scope?: "global" | "local";
  depth?: number;
  showTags?: boolean;
  showOrphans?: boolean;
  arrows?: boolean;
  textFade?: number;
  nodeSize?: number;
  linkWidth?: number;
  centerForce?: number;
  repelForce?: number;
  linkForce?: number;
  linkDistance?: number;
}

export interface ContextNote {
  path: string;
  title: string;
  summary: string;
  summaryShort?: string;
  summaryDetail?: string;
  headings?: DocumentHeading[];
  description?: string;
  type?: string;
  tags?: string[];
}

export interface AIContextResponse {
  protocol: string;
  current: ContextNote;
  backlinks: ContextNote[];
  linkedDocuments: ContextNote[];
  relationships: GraphEdge[];
  truncated: boolean;
  contextLimit: number;
  instruction: string;
}

export type MacroDefinition = string | [string, number];

export interface Settings {
  theme: "dark" | "light";
  tabs: string[];
  researchDocs: string[];
  macros: Record<string, MacroDefinition>;
  doiLookup: boolean;
  editorNoWrap: boolean;
  graph: GraphSettings;
}

export type ReadingStatus = "unread" | "reading" | "read" | "archived";

export type MetadataOrigin =
  | "manual"
  | "bibtex"
  | "ris"
  | "crossref"
  | "bibtex-edited"
  | "ris-edited"
  | "crossref-edited";

export interface ResearchPaper {
  id: number;
  title: string;
  authors: string[];
  abstract: string;
  doi: string;
  publication: string;
  publishedAt: string;
  url: string;
  keywords: string[];
  sourceFile: string;
  readingStatus: ReadingStatus;
  personalNotes: string;
  metadataOrigin: MetadataOrigin;
  entryType?: string;
  citeKey?: string;
  sourceRecord?: string;
  createdAt: string;
  updatedAt: string;
}

export type ResearchPaperInput = Partial<Omit<ResearchPaper, "id" | "createdAt" | "updatedAt">> & {
  title: string;
};

export interface Citation {
  id: number;
  paperId: number;
  citedPaperId?: number;
  citationText: string;
  locator: string;
  origin: "manual" | "extracted" | "ai";
  createdAt: string;
}

export interface Annotation {
  id: number;
  paperId: number;
  page: number;
  quote: string;
  note: string;
  origin: "manual" | "extracted" | "ai";
  createdAt: string;
  updatedAt: string;
}

export interface ResearchPaperDetail {
  paper: ResearchPaper;
  citations: Citation[];
  annotations: Annotation[];
}

export interface DuplicateReference {
  title: string;
  doi: string;
  existingId: number;
}

export interface ReferenceImportReport {
  format: string;
  imported: ResearchPaper[];
  duplicates: DuplicateReference[];
  errors: string[];
}

export interface DOILookupResponse {
  duplicate: boolean;
  paper: ResearchPaper;
}

export type ReferenceFormat = "bibtex" | "ris";
export type BibliographyStyle = "apa" | "ieee" | "plain";

export interface BrokenLink {
  source: string;
  target: string;
}

export interface AmbiguousLink {
  source: string;
  target: string;
  candidates: string[];
}

export interface IntegrityReport {
  notes: number;
  brokenLinks: BrokenLink[];
  ambiguousLinks: AmbiguousLink[];
  orphans: string[];
}

export interface TrashItem {
  id: string;
  path: string;
  deletedAt: string;
  size: number;
}

export interface TrashListResponse {
  items: TrashItem[];
  retentionDays: number;
}

export interface RevisionItem {
  id: number;
  path: string;
  createdAt: string;
  contentHash: string;
}

export interface AgentRun {
  id: number;
  profile: string;
  workingDirectory: string;
  startedAt: string;
  endedAt?: string;
  status: string;
  exitCode: number;
}

export interface ObsidianSyncConflict {
  path: string;
  reason: string;
}

export interface ObsidianSyncReport {
  mode: "import" | "export" | "sync" | string;
  dryRun: boolean;
  imported: string[];
  exported: string[];
  unchanged: number;
  skippedRawHtml: string[];
  conflicts: ObsidianSyncConflict[];
  errors: string[];
  lastSyncAt?: string;
}

export interface GitRepoStatus {
  gitAvailable: boolean;
  isRepo: boolean;
  branch?: string;
  remote?: string;
  dirty: boolean;
  changes: number;
  ahead: number;
  behind: number;
  error?: string;
}

export interface ObsidianStatus {
  obsidianVaultPath: string;
  syncAssets: boolean;
  lastSyncAt?: string;
  trackedFiles: number;
  pathValid: boolean;
  pathError: string;
  vaultPath: string;
  obsidianGit: GitRepoStatus;
  vaultGit: GitRepoStatus;
}

export interface ObsidianConfigRequest {
  obsidianVaultPath: string;
  syncAssets: boolean;
}

export interface ObsidianConfigResponse {
  obsidianVaultPath: string;
  syncAssets: boolean;
  lastSyncAt?: string;
  trackedFiles: number;
}

export interface ObsidianSyncRequest {
  mode: "import" | "export" | "sync";
  dryRun?: boolean;
}

export interface ObsidianGitRequest {
  target: "obsidian" | "vault";
  action: "init" | "commit" | "pull" | "push" | "status" | string;
  message?: string;
}

export interface TerminalProfile {
  id: string;
  label: string;
  available: string | boolean;
}

export interface TerminalConfig {
  token?: string;
  profiles: TerminalProfile[];
  platform: string;
  inWSL: boolean;
  defaultProfile: string;
}

export interface TerminalSession {
  id: string;
  profile: string;
  startedAt: string;
  attached: boolean;
}

export interface TerminalSessionsResponse {
  sessions: TerminalSession[];
  idleTimeoutMinutes: number;
}

export interface TerminalStartResponse {
  id: string;
}

export interface TerminalTicketResponse {
  ticket: string;
}

export interface ResolveResponse {
  path: string;
  candidates: string[];
}

export interface HealthResponse {
  status: string;
  notes: number;
  links: number;
  database: string;
  index: string;
}

export interface ImportReport {
  imported: string[];
  skipped: string[];
  indexErrors: string[];
  count: number;
}

export type VaultEventType =
  | "note-updated"
  | "note-deleted"
  | "tree-changed"
  | "research-updated"
  | "sync-status";

export interface VaultEvent {
  type: VaultEventType;
  path?: string;
  timestamp?: string;
  payload?: unknown;
}
