import type {
  AgentRun,
  AIContextResponse,
  AISearchResponse,
  Annotation,
  BibliographyStyle,
  Citation,
  DeleteNoteResponse,
  DOILookupResponse,
  GraphPayload,
  HealthResponse,
  HybridSearchResponse,
  ImportReport,
  IntegrityReport,
  NoteResponse,
  ObsidianConfigRequest,
  ObsidianConfigResponse,
  ObsidianGitRequest,
  ObsidianStatus,
  ObsidianSyncReport,
  ObsidianSyncRequest,
  RecentNote,
  ReferenceFormat,
  ReferenceImportReport,
  RenameRequest,
  ResearchPaper,
  ResearchPaperDetail,
  ResearchPaperInput,
  ResolveResponse,
  RevisionItem,
  SaveMarkdownOptions,
  SaveNoteRequest,
  SearchResult,
  SemanticSearchResponse,
  SemanticStatus,
  Settings,
  TagCount,
  TerminalConfig,
  TerminalSessionsResponse,
  TerminalStartResponse,
  TerminalTicketResponse,
  TrashListResponse,
  TreeNode,
} from "./types";

const DEV_TOKEN_STORAGE_KEY = "sefirot-dev-token";

const SENSITIVE_GET_PATHS = new Set([
  "/api/terminal/sessions",
  "/api/sync/obsidian/status",
  "/api/research/export",
  "/api/export",
]);

const PUBLIC_GET_PATHS = new Set(["/api/health"]);

const MUTATING_METHODS = new Set(["POST", "PUT", "DELETE", "PATCH"]);

export class ApiError extends Error {
  readonly status: number;
  readonly data?: unknown;

  constructor(message: string, status: number, data?: unknown) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.data = data;
  }
}

export function getApiBase(): string {
  const configured = process.env.NEXT_PUBLIC_API_URL ?? "";
  return configured.replace(/\/+$/, "");
}

export function getVaultToken(): string {
  if (typeof document !== "undefined") {
    const meta = document.querySelector<HTMLMetaElement>('meta[name="vault-token"]');
    const content = meta?.content?.trim();
    if (content) return content;
  }
  if (typeof window !== "undefined") {
    try {
      return window.localStorage.getItem(DEV_TOKEN_STORAGE_KEY)?.trim() ?? "";
    } catch {
      return "";
    }
  }
  return "";
}

export function getVaultPath(): string {
  if (typeof document === "undefined") return "";
  const meta = document.querySelector<HTMLMetaElement>('meta[name="vault-path"]');
  return meta?.content?.trim() ?? "";
}

export function buildApiUrl(
  path: string,
  params?: Record<string, string | number | boolean | undefined | null>,
): string {
  const normalizedPath = path.startsWith("/") ? path : `/${path}`;
  const base = getApiBase();
  const search = new URLSearchParams();
  if (params) {
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== null && value !== "") {
        search.set(key, String(value));
      }
    }
  }
  const query = search.toString();
  return `${base}${normalizedPath}${query ? `?${query}` : ""}`;
}

export type ResponseType = "json" | "text" | "blob";

export interface ApiFetchOptions {
  method?: string;
  body?: unknown;
  headers?: HeadersInit;
  signal?: AbortSignal;
  params?: Record<string, string | number | boolean | undefined | null>;
  responseType?: ResponseType;
  auth?: boolean;
  contentType?: string;
}

function shouldAttachToken(method: string, path: string, explicitAuth?: boolean): boolean {
  if (explicitAuth === true) return true;
  if (explicitAuth === false) return false;
  if (MUTATING_METHODS.has(method.toUpperCase())) return true;
  const cleanPath = path.split("?")[0] ?? path;
  if (PUBLIC_GET_PATHS.has(cleanPath)) return false;
  if (SENSITIVE_GET_PATHS.has(cleanPath)) return true;
  return cleanPath.startsWith("/api/") && getVaultToken() !== "";
}

function isRawBody(value: unknown): value is BodyInit {
  if (typeof value === "string") return true;
  if (typeof FormData !== "undefined" && value instanceof FormData) return true;
  if (typeof Blob !== "undefined" && value instanceof Blob) return true;
  if (typeof URLSearchParams !== "undefined" && value instanceof URLSearchParams) return true;
  if (typeof ArrayBuffer !== "undefined" && value instanceof ArrayBuffer) return true;
  if (ArrayBuffer.isView(value)) return true;
  return false;
}

async function parseErrorResponse(response: Response): Promise<ApiError> {
  const contentType = response.headers.get("content-type") ?? "";
  let message = `Request failed (${response.status})`;
  let data: unknown;

  if (contentType.includes("application/json")) {
    try {
      data = await response.json();
      if (data && typeof data === "object" && "error" in data && typeof data.error === "string") {
        message = data.error;
      }
    } catch {
      data = undefined;
    }
  } else {
    try {
      const text = (await response.text()).trim();
      if (text) message = text;
    } catch {
      // Keep fallback message.
    }
  }

  return new ApiError(message, response.status, data);
}

export async function apiFetch<T = unknown>(
  path: string,
  options: ApiFetchOptions = {},
): Promise<T> {
  const method = (options.method ?? "GET").toUpperCase();
  const headers = new Headers(options.headers);
  const responseType = options.responseType ?? "json";

  if (shouldAttachToken(method, path, options.auth)) {
    const token = getVaultToken();
    if (token && !headers.has("X-Vault-Token")) {
      headers.set("X-Vault-Token", token);
    }
  }

  let body: BodyInit | undefined;
  if (options.body !== undefined) {
    if (isRawBody(options.body)) {
      body = options.body;
      if (options.contentType && !headers.has("Content-Type")) {
        headers.set("Content-Type", options.contentType);
      }
    } else {
      body = JSON.stringify(options.body);
      if (!headers.has("Content-Type")) {
        headers.set("Content-Type", options.contentType ?? "application/json");
      }
    }
  } else if (options.contentType && !headers.has("Content-Type")) {
    headers.set("Content-Type", options.contentType);
  }

  const url = buildApiUrl(path, options.params);
  const response = await fetch(url, {
    method,
    headers,
    body,
    signal: options.signal,
  });

  if (!response.ok) {
    throw await parseErrorResponse(response);
  }

  if (response.status === 204) {
    return undefined as T;
  }

  if (responseType === "blob") {
    return (await response.blob()) as T;
  }
  if (responseType === "text") {
    return (await response.text()) as T;
  }

  const text = await response.text();
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

// Notes & Tree
export function getTree(signal?: AbortSignal): Promise<TreeNode> {
  return apiFetch<TreeNode>("/api/tree", { signal });
}

export function getNote(path: string, signal?: AbortSignal): Promise<NoteResponse> {
  return apiFetch<NoteResponse>("/api/notes", { params: { path }, signal });
}

export function saveNote(req: SaveNoteRequest, signal?: AbortSignal): Promise<NoteResponse> {
  return apiFetch<NoteResponse>("/api/notes", { method: "POST", body: req, signal });
}

export function saveMarkdown(
  path: string,
  content: string,
  options: SaveMarkdownOptions = {},
  signal?: AbortSignal,
): Promise<NoteResponse> {
  return apiFetch<NoteResponse>("/api/notes/markdown", {
    method: "PUT",
    params: {
      path,
      createOnly: options.createOnly ? "true" : undefined,
      expectedHash: options.expectedHash,
      force: options.force ? "true" : undefined,
    },
    body: content,
    contentType: "text/markdown; charset=utf-8",
    signal,
  });
}

export function createFolder(path: string, signal?: AbortSignal): Promise<{ path: string }> {
  return apiFetch<{ path: string }>("/api/folders", {
    method: "POST",
    body: { path },
    signal,
  });
}

export function renameNote(req: RenameRequest, signal?: AbortSignal): Promise<{ path: string }> {
  return apiFetch<{ path: string }>("/api/notes/rename", {
    method: "POST",
    body: req,
    signal,
  });
}

export function deleteNote(path: string, signal?: AbortSignal): Promise<DeleteNoteResponse> {
  return apiFetch<DeleteNoteResponse>("/api/notes", {
    method: "DELETE",
    params: { path },
    signal,
  });
}

// Search, Semantic, Graph & Context
export function searchNotes(query: string, signal?: AbortSignal): Promise<SearchResult[]> {
  return apiFetch<SearchResult[]>("/api/search", { params: { q: query }, signal });
}

export function aiSearch(query: string, signal?: AbortSignal): Promise<AISearchResponse> {
  return apiFetch<AISearchResponse>("/api/ai/search", { params: { q: query }, signal });
}

export function getSemanticStatus(signal?: AbortSignal): Promise<SemanticStatus> {
  return apiFetch<SemanticStatus>("/api/semantic/status", { signal });
}

export function semanticSearch(
  query: string,
  signal?: AbortSignal,
): Promise<SemanticSearchResponse> {
  return apiFetch<SemanticSearchResponse>("/api/semantic/search", { params: { q: query }, signal });
}

export function hybridSearch(query: string, signal?: AbortSignal): Promise<HybridSearchResponse> {
  return apiFetch<HybridSearchResponse>("/api/hybrid/search", { params: { q: query }, signal });
}

export function resolveLink(target: string, signal?: AbortSignal): Promise<ResolveResponse> {
  return apiFetch<ResolveResponse>("/api/resolve", { params: { target }, signal });
}

export function getGraph(path?: string, signal?: AbortSignal): Promise<GraphPayload> {
  return apiFetch<GraphPayload>("/api/graph", { params: { path }, signal });
}

export function getAIContext(path: string, signal?: AbortSignal): Promise<AIContextResponse> {
  return apiFetch<AIContextResponse>("/api/ai/context", { params: { path }, signal });
}

export function getTags(signal?: AbortSignal): Promise<TagCount[]> {
  return apiFetch<TagCount[]>("/api/tags", { signal });
}

export function getRecent(signal?: AbortSignal): Promise<RecentNote[]> {
  return apiFetch<RecentNote[]>("/api/recent", { signal });
}

// Revisions, Trash, Integrity & Agent Runs
export function getRevisions(path: string, signal?: AbortSignal): Promise<RevisionItem[]> {
  return apiFetch<RevisionItem[]>("/api/notes/revisions", { params: { path }, signal });
}

export function restoreRevision(
  path: string,
  revisionId: number,
  signal?: AbortSignal,
): Promise<NoteResponse> {
  return apiFetch<NoteResponse>("/api/notes/restore", {
    method: "POST",
    body: { path, revisionId },
    signal,
  });
}

export function getTrash(signal?: AbortSignal): Promise<TrashListResponse> {
  return apiFetch<TrashListResponse>("/api/trash", { signal });
}

export function restoreTrash(
  id: string,
  path?: string,
  signal?: AbortSignal,
): Promise<{ path: string }> {
  return apiFetch<{ path: string }>("/api/trash/restore", {
    method: "POST",
    body: path ? { id, path } : { id },
    signal,
  });
}

export function purgeTrash(id: string, signal?: AbortSignal): Promise<{ ok: boolean }> {
  return apiFetch<{ ok: boolean }>("/api/trash", {
    method: "DELETE",
    params: { id },
    signal,
  });
}

export function getIntegrity(signal?: AbortSignal): Promise<IntegrityReport> {
  return apiFetch<IntegrityReport>("/api/integrity", { signal });
}

export function getAgentRuns(limit = 20, signal?: AbortSignal): Promise<AgentRun[]> {
  return apiFetch<AgentRun[]>("/api/agents/runs", { params: { limit }, signal });
}

// Settings
export function getSettings(signal?: AbortSignal): Promise<Settings> {
  return apiFetch<Settings>("/api/settings", { signal });
}

export function saveSettings(settings: Settings, signal?: AbortSignal): Promise<Settings> {
  return apiFetch<Settings>("/api/settings", {
    method: "PUT",
    body: settings,
    signal,
  });
}

// Research & References
export function listResearch(signal?: AbortSignal): Promise<{ items: ResearchPaper[] }> {
  return apiFetch<{ items: ResearchPaper[] }>("/api/research", { signal });
}

export function createResearchPaper(
  paper: ResearchPaperInput,
  signal?: AbortSignal,
): Promise<ResearchPaper> {
  return apiFetch<ResearchPaper>("/api/research", { method: "POST", body: paper, signal });
}

export function getResearchPaper(
  id: number,
  signal?: AbortSignal,
): Promise<ResearchPaperDetail> {
  return apiFetch<ResearchPaperDetail>(`/api/research/${id}`, { signal });
}

export function updateResearchPaper(
  id: number,
  paper: ResearchPaperInput,
  signal?: AbortSignal,
): Promise<ResearchPaper> {
  return apiFetch<ResearchPaper>(`/api/research/${id}`, {
    method: "PUT",
    body: paper,
    signal,
  });
}

export function deleteResearchPaper(id: number, signal?: AbortSignal): Promise<void> {
  return apiFetch<void>(`/api/research/${id}`, { method: "DELETE", signal });
}

export function getResearchCitations(
  id: number,
  signal?: AbortSignal,
): Promise<{ items: Citation[] }> {
  return apiFetch<{ items: Citation[] }>(`/api/research/${id}/citations`, { signal });
}

export function addResearchCitation(
  id: number,
  citation: { citedPaperId?: number; citationText: string; locator?: string },
  signal?: AbortSignal,
): Promise<Citation> {
  return apiFetch<Citation>(`/api/research/${id}/citations`, {
    method: "POST",
    body: citation,
    signal,
  });
}

export function deleteResearchCitation(
  id: number,
  citationId: number,
  signal?: AbortSignal,
): Promise<void> {
  return apiFetch<void>(`/api/research/${id}/citations/${citationId}`, {
    method: "DELETE",
    signal,
  });
}

export function getResearchAnnotations(
  id: number,
  signal?: AbortSignal,
): Promise<{ items: Annotation[] }> {
  return apiFetch<{ items: Annotation[] }>(`/api/research/${id}/annotations`, { signal });
}

export function addResearchAnnotation(
  id: number,
  annotation: { page: number; quote?: string; note: string },
  signal?: AbortSignal,
): Promise<Annotation> {
  return apiFetch<Annotation>(`/api/research/${id}/annotations`, {
    method: "POST",
    body: annotation,
    signal,
  });
}

export function deleteResearchAnnotation(
  id: number,
  annotationId: number,
  signal?: AbortSignal,
): Promise<void> {
  return apiFetch<void>(`/api/research/${id}/annotations/${annotationId}`, {
    method: "DELETE",
    signal,
  });
}

export function uploadResearchPDF(
  id: number,
  file: File | Blob,
  signal?: AbortSignal,
): Promise<ResearchPaper> {
  const formData = new FormData();
  formData.append("pdf", file);
  return apiFetch<ResearchPaper>(`/api/research/${id}/pdf`, {
    method: "POST",
    body: formData,
    signal,
  });
}

export function importResearchReferences(
  content: string,
  format?: ReferenceFormat,
  signal?: AbortSignal,
): Promise<ReferenceImportReport> {
  return apiFetch<ReferenceImportReport>("/api/research/import", {
    method: "POST",
    params: { format },
    body: content,
    contentType: "text/plain; charset=utf-8",
    signal,
  });
}

export function exportResearchReferences(
  format: ReferenceFormat = "bibtex",
  ids?: number[],
  signal?: AbortSignal,
): Promise<string> {
  return apiFetch<string>("/api/research/export", {
    params: {
      format,
      ids: ids && ids.length > 0 ? ids.join(",") : undefined,
    },
    responseType: "text",
    auth: true,
    signal,
  });
}

export function getResearchBibliography(
  style: BibliographyStyle = "apa",
  ids?: number[],
  signal?: AbortSignal,
): Promise<string> {
  return apiFetch<string>("/api/research/bibliography", {
    params: {
      style,
      ids: ids && ids.length > 0 ? ids.join(",") : undefined,
    },
    responseType: "text",
    signal,
  });
}

export function lookupResearchDOI(doi: string, signal?: AbortSignal): Promise<DOILookupResponse> {
  return apiFetch<DOILookupResponse>("/api/research/lookup-doi", {
    method: "POST",
    body: { doi },
    signal,
  });
}

// Obsidian Sync & Git
export function getObsidianStatus(signal?: AbortSignal): Promise<ObsidianStatus> {
  return apiFetch<ObsidianStatus>("/api/sync/obsidian/status", {
    auth: true,
    signal,
  });
}

export function saveObsidianConfig(
  config: ObsidianConfigRequest,
  signal?: AbortSignal,
): Promise<ObsidianConfigResponse> {
  return apiFetch<ObsidianConfigResponse>("/api/sync/obsidian/config", {
    method: "POST",
    body: config,
    signal,
  });
}

export function runObsidianSync(
  req: ObsidianSyncRequest,
  signal?: AbortSignal,
): Promise<ObsidianSyncReport> {
  return apiFetch<ObsidianSyncReport>("/api/sync/obsidian", {
    method: "POST",
    body: req,
    signal,
  });
}

export function runObsidianGit(
  req: ObsidianGitRequest,
  signal?: AbortSignal,
): Promise<ObsidianStatus | Record<string, unknown>> {
  return apiFetch<ObsidianStatus | Record<string, unknown>>("/api/sync/obsidian/git", {
    method: "POST",
    body: req,
    signal,
  });
}

// Terminal
export function getTerminalConfig(signal?: AbortSignal): Promise<TerminalConfig> {
  return apiFetch<TerminalConfig>("/api/terminal/config", { signal });
}

export function startTerminal(
  profile: string,
  signal?: AbortSignal,
): Promise<TerminalStartResponse> {
  return apiFetch<TerminalStartResponse>("/api/terminal/start", {
    method: "POST",
    body: { profile },
    signal,
  });
}

export function stopTerminal(id: string, signal?: AbortSignal): Promise<{ stopped: boolean }> {
  return apiFetch<{ stopped: boolean }>("/api/terminal/stop", {
    method: "POST",
    body: { id },
    signal,
  });
}

export function getTerminalSessions(signal?: AbortSignal): Promise<TerminalSessionsResponse> {
  return apiFetch<TerminalSessionsResponse>("/api/terminal/sessions", {
    auth: true,
    signal,
  });
}

export function getTerminalTicket(signal?: AbortSignal): Promise<TerminalTicketResponse> {
  return apiFetch<TerminalTicketResponse>("/api/terminal/ticket", {
    method: "POST",
    body: {},
    signal,
  });
}

export function getEventsTicket(signal?: AbortSignal): Promise<TerminalTicketResponse> {
  return apiFetch<TerminalTicketResponse>("/api/events/ticket", {
    method: "POST",
    body: {},
    signal,
  });
}

export function getRevisionContent(
  path: string,
  revisionId: number,
  signal?: AbortSignal,
): Promise<{ id: number; path: string; content: string; contentHash: string }> {
  return apiFetch<{ id: number; path: string; content: string; contentHash: string }>(
    "/api/notes/revisions/content",
    { params: { path, id: revisionId }, auth: true, signal },
  );
}

export function buildTerminalWsUrl(sessionId: string, ticket: string): string {
  const base = getApiBase();
  let origin: string;
  if (base) {
    origin = base.replace(/^http/i, "ws");
  } else if (typeof window !== "undefined") {
    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    origin = `${protocol}//${window.location.host}`;
  } else {
    origin = "ws://127.0.0.1:8080";
  }
  const params = new URLSearchParams({ id: sessionId, ticket });
  return `${origin}/api/terminal/ws?${params.toString()}`;
}

// Health & Vault Transfer
export function getHealth(signal?: AbortSignal): Promise<HealthResponse> {
  return apiFetch<HealthResponse>("/api/health", { signal });
}

export function shutdownServer(signal?: AbortSignal): Promise<{ shuttingDown: boolean }> {
  return apiFetch<{ shuttingDown: boolean }>("/api/shutdown", {
    method: "POST",
    body: {},
    signal,
  });
}

export function exportVault(signal?: AbortSignal): Promise<Blob> {
  return apiFetch<Blob>("/api/export", {
    responseType: "blob",
    auth: true,
    signal,
  });
}

export function importVault(archive: File | Blob, signal?: AbortSignal): Promise<ImportReport> {
  return apiFetch<ImportReport>("/api/import", {
    method: "POST",
    body: archive,
    contentType: "application/zip",
    signal,
  });
}
