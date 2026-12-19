"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import {
  ApiError,
  createFolder,
  deleteNote,
  exportVault,
  getAIContext,
  getAgentRuns,
  getIntegrity,
  getNote,
  getRecent,
  getRevisionContent,
  getTags,
  getTree,
  getVaultPath,
  importVault,
  listResearch,
  renameNote,
  resolveLink,
  saveNote,
} from "@/lib/api";
import { DOCUMENT_TEMPLATES, type DocumentTemplateKey, mergeMathMacros } from "@/lib/math";
import type {
  AgentRun,
  GraphSettings,
  IntegrityReport,
  MacroDefinition,
  NoteResponse,
  RecentNote,
  ResearchPaper,
  TagCount,
  TreeNode,
} from "@/lib/types";
import { useSettings } from "@/hooks/useSettings";
import { useTheme } from "@/hooks/useTheme";
import { useVaultEvents } from "@/hooks/useVaultEvents";
import { TopBar, type SSEConnectionStatus, type TopBarView } from "@/components/layout/TopBar";
import { MobileVaultDrawer, VaultSidebar } from "@/components/layout/VaultSidebar";
import { TabBar } from "@/components/layout/TabBar";
import { ContextSidebar } from "@/components/layout/ContextSidebar";
import { HomeDashboard } from "@/components/home/HomeDashboard";
import { AuthorToolbar, type EditorViewMode, type SaveStatus } from "@/components/editor/AuthorToolbar";
import { MathToolbar } from "@/components/editor/MathToolbar";
import { NoteEditor, type NoteEditorHandle } from "@/components/editor/NoteEditor";
import { PersistentPreview, type PersistentPreviewHandle } from "@/components/editor/PersistentPreview";
import { ConflictDialog } from "@/components/editor/ConflictDialog";
import { ThreeGraphView } from "@/components/graph/ThreeGraphView";
import { TerminalView } from "@/components/terminal/TerminalView";
import { ResearchDialog } from "@/components/research/ResearchDialog";
import { SearchCommand } from "@/components/modals/SearchCommand";
import { CommandPalette } from "@/components/modals/CommandPalette";
import { SyncDialog } from "@/components/modals/SyncDialog";
import { HistoryDialog } from "@/components/modals/HistoryDialog";
import { TrashDialog } from "@/components/modals/TrashDialog";
import { MacroManagerDialog } from "@/components/modals/MacroManagerDialog";
import { ConfirmDialog, useConfirmDialog } from "@/components/modals/ConfirmDialog";
import { PromptDialog, usePromptDialog } from "@/components/modals/PromptDialog";
import { basename } from "@/lib/utils";

const EXPANDED_STORAGE_KEY = "sefirot-expanded-folders";
const AUTOSAVE_MS = 800;

function readExpandedFolders(): Set<string> {
  if (typeof window === "undefined") return new Set([""]);
  try {
    const raw = window.localStorage.getItem(EXPANDED_STORAGE_KEY);
    if (!raw) return new Set([""]);
    const parsed: unknown = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      return new Set(["", ...parsed.filter((v): v is string => typeof v === "string")]);
    }
  } catch {
    // Ignore storage read failure.
  }
  return new Set([""]);
}

function writeExpandedFolders(expanded: Set<string>): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(EXPANDED_STORAGE_KEY, JSON.stringify([...expanded]));
  } catch {
    // Ignore storage write failure.
  }
}

function collectTitles(nodes: TreeNode[], map: Record<string, string> = {}): Record<string, string> {
  for (const node of nodes) {
    if (node.type === "note") {
      map[node.path] = node.title || basename(node.path).replace(/\.html$/i, "");
    } else if (node.children) {
      collectTitles(node.children, map);
    }
  }
  return map;
}

function ancestorFolders(notePath: string): string[] {
  const parts = notePath.split("/").slice(0, -1);
  const out: string[] = [];
  for (let i = 0; i < parts.length; i++) {
    out.push(parts.slice(0, i + 1).join("/"));
  }
  return out;
}

function ensureHtmlExt(raw: string): string {
  const clean = raw.trim().replace(/\\/g, "/").replace(/^\/+/, "");
  if (!clean) return "";
  return /\.html$/i.test(clean) ? clean : `${clean.replace(/\.md$/i, "")}.html`;
}

function isFullHtmlDocument(content: string): boolean {
  return /^\s*(<!doctype\s+html|<html\b)/i.test(content);
}

export default function ArchivePage() {
  const [activeView, setActiveView] = useState<TopBarView>("home");
  const [treeRoot, setTreeRoot] = useState<TreeNode>({ name: "Vault", path: "", type: "folder", children: [] });
  const [loadingTree, setLoadingTree] = useState(true);
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set([""]));
  const [vaultPath, setVaultPath] = useState("");
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [rightSidebarOpen, setRightSidebarOpen] = useState(true);

  const [currentNote, setCurrentNote] = useState<NoteResponse | null>(null);
  const [draftContent, setDraftContent] = useState("");
  const [draftIsMarkdown, setDraftIsMarkdown] = useState(true);
  const [dirty, setDirty] = useState(false);
  const [saveStatus, setSaveStatus] = useState<SaveStatus>("idle");
  const [saveStatusMessage, setSaveStatusMessage] = useState<string | undefined>();
  const [editorViewMode, setEditorViewMode] = useState<EditorViewMode>("split");
  const [formatting, setFormatting] = useState(false);
  const [spellCheck, setSpellCheck] = useState(true);

  const [recent, setRecent] = useState<RecentNote[]>([]);
  const [agentRuns, setAgentRuns] = useState<AgentRun[]>([]);
  const [integrity, setIntegrity] = useState<IntegrityReport | null>(null);
  const [loadingHome, setLoadingHome] = useState(true);
  const [tags, setTags] = useState<TagCount[]>([]);
  const [researchPapers, setResearchPapers] = useState<ResearchPaper[]>([]);
  const [graphRefreshKey, setGraphRefreshKey] = useState(0);

  const [searchOpen, setSearchOpen] = useState(false);
  const [searchInitialQuery, setSearchInitialQuery] = useState<string | undefined>();
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [researchOpen, setResearchOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [trashOpen, setTrashOpen] = useState(false);
  const [macrosOpen, setMacrosOpen] = useState(false);

  const [conflictOpen, setConflictOpen] = useState(false);
  const [conflictMessage, setConflictMessage] = useState<string | undefined>();
  const [conflictBusy, setConflictBusy] = useState(false);

  const [liveTerminalCount, setLiveTerminalCount] = useState(0);
  const [terminalFocused, setTerminalFocused] = useState(false);

  const editorRef = useRef<NoteEditorHandle | null>(null);
  const previewRef = useRef<PersistentPreviewHandle | null>(null);
  const autosaveTimerRef = useRef<number | null>(null);
  const savePromiseRef = useRef<Promise<boolean> | null>(null);
  const currentNoteRef = useRef<NoteResponse | null>(null);
  const draftContentRef = useRef("");
  const draftIsMarkdownRef = useRef(true);
  const dirtyRef = useRef(false);
  const activeViewRef = useRef<TopBarView>("home");
  const syncScrollLockRef = useRef<"editor" | "preview" | null>(null);
  const scrollLockTimerRef = useRef<number | null>(null);

  currentNoteRef.current = currentNote;
  draftContentRef.current = draftContent;
  draftIsMarkdownRef.current = draftIsMarkdown;
  dirtyRef.current = dirty;
  activeViewRef.current = activeView;

  const { confirm, dialogProps: confirmDialogProps } = useConfirmDialog();
  const { prompt, dialogProps: promptDialogProps } = usePromptDialog();

  const { settings, status: settingsStatus, error: settingsError, updateSettings } = useSettings((hydrated) => {
    setTheme(hydrated.theme);
  });

  const { theme, setTheme, toggleTheme } = useTheme((next) => {
    updateSettings({ theme: next });
  });

  useEffect(() => {
    if (settingsStatus === "error" && settingsError) {
      toast.error(`Settings sync failed: ${settingsError}`);
    }
  }, [settingsStatus, settingsError]);

  const wrap = !settings.editorNoWrap;
  const currentPath = currentNote?.path ?? "";
  const researchMode = useMemo(
    () => (currentPath ? settings.researchDocs.includes(currentPath) : false),
    [currentPath, settings.researchDocs],
  );
  const mergedMacros = useMemo(
    () => mergeMathMacros(settings.macros),
    [settings.macros],
  );
  const noteTitles = useMemo(() => collectTitles(treeRoot.children ?? []), [treeRoot]);
  const dirtyPaths = useMemo(
    () => (dirty && currentPath ? new Set([currentPath]) : new Set<string>()),
    [dirty, currentPath],
  );

  useEffect(() => {
    setExpanded(readExpandedFolders());
    setVaultPath(getVaultPath());
  }, []);

  useEffect(() => {
    setSpellCheck(draftIsMarkdown);
  }, [draftIsMarkdown]);

  const refreshTree = useCallback(async () => {
    try {
      const root = await getTree();
      setTreeRoot(root);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to load vault tree.");
    } finally {
      setLoadingTree(false);
    }
  }, []);

  const refreshHome = useCallback(async () => {
    setLoadingHome(true);
    const [recentRes, agentsRes, integrityRes] = await Promise.allSettled([
      getRecent(),
      getAgentRuns(20),
      getIntegrity(),
    ]);
    if (recentRes.status === "fulfilled") setRecent(recentRes.value);
    if (agentsRes.status === "fulfilled") setAgentRuns(agentsRes.value);
    if (integrityRes.status === "fulfilled") setIntegrity(integrityRes.value);
    setLoadingHome(false);
  }, []);

  const refreshMetadataFeeds = useCallback(async () => {
    const [tagsRes, papersRes] = await Promise.allSettled([getTags(), listResearch()]);
    if (tagsRes.status === "fulfilled") setTags(tagsRes.value);
    if (papersRes.status === "fulfilled") setResearchPapers(papersRes.value.items ?? []);
  }, []);

  useEffect(() => {
    void Promise.all([refreshTree(), refreshHome(), refreshMetadataFeeds()]);
  }, [refreshTree, refreshHome, refreshMetadataFeeds]);

  const clearAutosave = useCallback(() => {
    if (autosaveTimerRef.current !== null) {
      window.clearTimeout(autosaveTimerRef.current);
      autosaveTimerRef.current = null;
    }
  }, []);

  const applyLoadedNote = useCallback(
    (note: NoteResponse, switchToNote = true) => {
      clearAutosave();
      currentNoteRef.current = note;
      draftContentRef.current = note.content;
      draftIsMarkdownRef.current = note.isMarkdown;
      dirtyRef.current = false;
      setCurrentNote(note);
      setDraftContent(note.content);
      setDraftIsMarkdown(note.isMarkdown);
      setDirty(false);
      setSaveStatus("saved");
      setSaveStatusMessage(undefined);
      if (switchToNote) setActiveView("note");
      setExpanded((prev) => {
        const next = new Set(prev);
        let changed = false;
        for (const folder of ancestorFolders(note.path)) {
          if (!next.has(folder)) {
            next.add(folder);
            changed = true;
          }
        }
        if (changed) writeExpandedFolders(next);
        return changed ? next : prev;
      });
      updateSettings((prev) => {
        if (prev.tabs.includes(note.path)) return prev;
        return { ...prev, tabs: [...prev.tabs, note.path].slice(-50) };
      });
    },
    [clearAutosave, updateSettings],
  );

  const performSave = useCallback(
    async (options?: { force?: boolean; pathOverride?: string; contentOverride?: string; isMarkdownOverride?: boolean }): Promise<boolean> => {
      const target = currentNoteRef.current;
      const targetPath = options?.pathOverride ?? target?.path;
      if (!targetPath) return true;

      if (savePromiseRef.current && !options?.force && !options?.pathOverride) {
        return savePromiseRef.current;
      }

      const content = options?.contentOverride ?? draftContentRef.current;
      const isMarkdown = options?.isMarkdownOverride ?? draftIsMarkdownRef.current;
      const expectedHash =
        !options?.force && !options?.pathOverride && target?.contentHash
          ? target.contentHash
          : undefined;

      setSaveStatus("saving");
      setSaveStatusMessage(undefined);

      const task = (async () => {
        try {
          const saved = await saveNote({
            path: targetPath,
            content,
            isMarkdown,
            expectedHash,
            force: options?.force,
          });
          if (!options?.pathOverride && currentNoteRef.current?.path === targetPath) {
            currentNoteRef.current = saved;
            setCurrentNote(saved);
            if (draftContentRef.current === content && draftIsMarkdownRef.current === isMarkdown) {
              setDirty(false);
              setSaveStatus("saved");
            } else {
              setSaveStatus("dirty");
            }
          }
          void refreshTree();
          setGraphRefreshKey((k) => k + 1);
          return true;
        } catch (err) {
          if (err instanceof ApiError && err.status === 409 && !options?.pathOverride) {
            setSaveStatus("conflict");
            setConflictMessage(err.message);
            setConflictOpen(true);
            return false;
          }
          const msg = err instanceof Error ? err.message : "Save failed.";
          setSaveStatus("error");
          setSaveStatusMessage(msg);
          toast.error(msg);
          return false;
        } finally {
          if (!options?.pathOverride) {
            savePromiseRef.current = null;
          }
        }
      })();

      if (!options?.pathOverride) {
        savePromiseRef.current = task;
      }
      return task;
    },
    [refreshTree],
  );

  const openNote = useCallback(
    async (notePath: string) => {
      if (dirtyRef.current && currentNoteRef.current?.path && currentNoteRef.current.path !== notePath) {
        clearAutosave();
        const ok = await performSave();
        if (!ok) return;
      }
      try {
        const note = await getNote(notePath);
        applyLoadedNote(note, true);
        setMobileMenuOpen(false);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "Failed to open note.");
      }
    },
    [applyLoadedNote, clearAutosave, performSave],
  );

  const refreshActiveNoteFromDisk = useCallback(async () => {
    const active = currentNoteRef.current;
    if (!active || dirtyRef.current) return;
    try {
      const latest = await getNote(active.path);
      if (latest.contentHash !== active.contentHash && !dirtyRef.current) {
        setCurrentNote(latest);
        setDraftContent(latest.content);
        setDraftIsMarkdown(latest.isMarkdown);
        setSaveStatus("saved");
      }
    } catch {
      // Ignore background refresh errors if note was moved or deleted.
    }
  }, []);

  const events = useVaultEvents({
    onNoteUpdated: (ev) => {
      void refreshTree();
      setGraphRefreshKey((k) => k + 1);
      if (ev.path && currentNoteRef.current?.path === ev.path) {
        if (dirtyRef.current) {
          setSaveStatus("conflict");
          setConflictMessage("This note changed on disk while you had unsaved edits.");
        } else {
          void refreshActiveNoteFromDisk();
        }
      }
      if (activeViewRef.current === "home") {
        void refreshHome();
      }
    },
    onNoteDeleted: () => {
      void refreshTree();
      setGraphRefreshKey((k) => k + 1);
      if (activeViewRef.current === "home") void refreshHome();
    },
    onTreeChanged: () => {
      void refreshTree();
      setGraphRefreshKey((k) => k + 1);
    },
    onResearchUpdated: () => {
      void refreshMetadataFeeds();
    },
    onPollFallback: () => {
      if (document.hidden) return;
      void refreshTree();
      void refreshMetadataFeeds();
      setGraphRefreshKey((k) => k + 1);
      if (activeViewRef.current === "note") void refreshActiveNoteFromDisk();
      if (activeViewRef.current === "home") void refreshHome();
    },
  });

  const sseStatus: SSEConnectionStatus =
    events.mode === "sse"
      ? "connected"
      : events.mode === "connecting"
        ? "connecting"
        : "disconnected";

  const handleDraftChange = useCallback(
    (next: string) => {
      setDraftContent(next);
      setDirty(true);
      setSaveStatus("dirty");
      clearAutosave();
      autosaveTimerRef.current = window.setTimeout(() => {
        autosaveTimerRef.current = null;
        void performSave();
      }, AUTOSAVE_MS);
    },
    [clearAutosave, performSave],
  );

  useEffect(() => {
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      if (dirtyRef.current) {
        event.preventDefault();
        event.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, []);

  const handleToggleFolder = useCallback((folderPath: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(folderPath)) next.delete(folderPath);
      else next.add(folderPath);
      writeExpandedFolders(next);
      return next;
    });
  }, []);

  const handleCreateNote = useCallback(async () => {
    const raw = await prompt({
      title: "Create note",
      description: "Enter a note path relative to your vault (for example, Systems/Notes.html).",
      placeholder: "Folder/Note.html",
      confirmLabel: "Create",
      required: true,
    });
    if (!raw) return;
    const target = ensureHtmlExt(raw);
    if (!target) return;
    try {
      const created = await saveNote({
        path: target,
        content: "",
        isMarkdown: true,
        createOnly: true,
      });
      await refreshTree();
      applyLoadedNote(created, true);
      setGraphRefreshKey((k) => k + 1);
      toast.success(`Created ${target}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to create note.");
    }
  }, [applyLoadedNote, prompt, refreshTree]);

  const handleCreateFolder = useCallback(async () => {
    const raw = await prompt({
      title: "Create folder",
      description: "Enter a folder path relative to your vault.",
      placeholder: "Subject/Unit",
      confirmLabel: "Create",
      required: true,
    });
    if (!raw) return;
    try {
      const res = await createFolder(raw.trim());
      setExpanded((prev) => {
        const next = new Set(prev);
        next.add(res.path);
        writeExpandedFolders(next);
        return next;
      });
      await refreshTree();
      toast.success(`Created folder ${res.path}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to create folder.");
    }
  }, [prompt, refreshTree]);

  const handleRenameNote = useCallback(
    async (oldPath: string) => {
      if (dirtyRef.current && currentNoteRef.current?.path === oldPath) {
        clearAutosave();
        const saved = await performSave();
        if (!saved) return;
      }
      const raw = await prompt({
        title: "Rename note",
        description: "Choose a new path for this note.",
        defaultValue: oldPath,
        confirmLabel: "Rename",
        required: true,
      });
      if (!raw) return;
      const newPath = ensureHtmlExt(raw);
      if (!newPath || newPath === oldPath) return;
      try {
        await renameNote({ oldPath, newPath });
        await refreshTree();
        setGraphRefreshKey((k) => k + 1);
        updateSettings((prev) => ({
          ...prev,
          tabs: prev.tabs.map((t) => (t === oldPath ? newPath : t)),
          researchDocs: prev.researchDocs.map((p) => (p === oldPath ? newPath : p)),
        }));
        if (currentNoteRef.current?.path === oldPath) {
          const reloaded = await getNote(newPath);
          applyLoadedNote(reloaded, true);
        }
        toast.success(`Renamed to ${newPath}`);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "Failed to rename note.");
      }
    },
    [applyLoadedNote, clearAutosave, performSave, prompt, refreshTree, updateSettings],
  );

  const handleDeleteNote = useCallback(
    async (notePath: string) => {
      if (dirtyRef.current && currentNoteRef.current?.path === notePath) {
        clearAutosave();
        const saved = await performSave();
        if (!saved) return;
      }
      const ok = await confirm({
        title: "Move note to trash?",
        description: `${notePath} will be moved to Trash and kept for 30 days.`,
        confirmLabel: "Move to trash",
        variant: "destructive",
      });
      if (!ok) return;
      try {
        await deleteNote(notePath);
        await refreshTree();
        setGraphRefreshKey((k) => k + 1);
        updateSettings((prev) => ({
          ...prev,
          tabs: prev.tabs.filter((t) => t !== notePath),
          researchDocs: prev.researchDocs.filter((p) => p !== notePath),
        }));
        if (currentNoteRef.current?.path === notePath) {
          setCurrentNote(null);
          setDraftContent("");
          setDirty(false);
          setActiveView("home");
          void refreshHome();
        }
        toast.success("Moved to trash.");
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "Failed to delete note.");
      }
    },
    [clearAutosave, confirm, performSave, refreshHome, refreshTree, updateSettings],
  );

  const handleCloseTab = useCallback(
    async (tabPath: string) => {
      if (dirtyRef.current && currentNoteRef.current?.path === tabPath) {
        clearAutosave();
        const saved = await performSave();
        if (!saved) {
          const discard = await confirm({
            title: "Discard unsaved changes?",
            description: "The note could not be saved. Close the tab and discard unsaved edits?",
            confirmLabel: "Discard",
            variant: "destructive",
          });
          if (!discard) return;
        }
      }
      updateSettings((prev) => {
        const nextTabs = prev.tabs.filter((t) => t !== tabPath);
        return { ...prev, tabs: nextTabs };
      });
      if (currentNoteRef.current?.path === tabPath) {
        clearAutosave();
        setCurrentNote(null);
        setDraftContent("");
        setDirty(false);
        setActiveView("home");
        void refreshHome();
      }
    },
    [clearAutosave, confirm, performSave, refreshHome, updateSettings],
  );

  const handleFormatModeChange = useCallback(
    async (nextIsMarkdown: boolean) => {
      if (!currentNoteRef.current || nextIsMarkdown === draftIsMarkdownRef.current) return;
      if (dirtyRef.current) {
        clearAutosave();
        const saved = await performSave();
        if (!saved) return;
      }
      const active = currentNoteRef.current;
      if (!active) return;
      const prevContent = draftContentRef.current;
      const prevIsMarkdown = draftIsMarkdownRef.current;
      let nextContent = prevContent;
      const fullHtml = isFullHtmlDocument(nextContent);

      if (!nextIsMarkdown && nextContent.trim() && !fullHtml) {
        const ok = await confirm({
          title: "Convert Markdown to Raw HTML?",
          description: "The compiled HTML will replace the Markdown source in the editor.",
          confirmLabel: "Convert",
        });
        if (!ok) return;
        if (active.renderedHtml) nextContent = active.renderedHtml;
      } else if (nextIsMarkdown && fullHtml) {
        const ok = await confirm({
          title: "Switch HTML document to Markdown?",
          description: "Existing HTML tags will remain as raw markup in the editor.",
          confirmLabel: "Switch",
        });
        if (!ok) return;
      }

      const ok = await performSave({ contentOverride: nextContent, isMarkdownOverride: nextIsMarkdown });
      if (ok) {
        draftIsMarkdownRef.current = nextIsMarkdown;
        draftContentRef.current = nextContent;
        setDraftIsMarkdown(nextIsMarkdown);
        setDraftContent(nextContent);
      } else {
        setDraftIsMarkdown(prevIsMarkdown);
        setDraftContent(prevContent);
      }
    },
    [clearAutosave, confirm, performSave],
  );

  const handleToggleResearchMode = useCallback(
    (next: boolean) => {
      if (!currentPath) return;
      updateSettings((prev) => {
        const set = new Set(prev.researchDocs);
        if (next) set.add(currentPath);
        else set.delete(currentPath);
        return { ...prev, researchDocs: [...set] };
      });
    },
    [currentPath, updateSettings],
  );

  const handleInsertTemplate = useCallback(
    async (templateKey: DocumentTemplateKey) => {
      const template = DOCUMENT_TEMPLATES[templateKey];
      if (!template) return;
      if (draftContentRef.current.trim()) {
        const ok = await confirm({
          title: `Insert ${template.label} template?`,
          description: "The template will be inserted at the current cursor position.",
          confirmLabel: "Insert",
        });
        if (!ok) return;
      }
      editorRef.current?.insertText(template.content);
    },
    [confirm],
  );

  const handleFormatDocument = useCallback(async () => {
    if (!editorRef.current) return;
    setFormatting(true);
    try {
      await editorRef.current.formatDocument();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Format failed.");
    } finally {
      setFormatting(false);
    }
  }, []);

  const handleWikilinkClick = useCallback(
    async (target: string) => {
      try {
        const res = await resolveLink(target);
        if (res.path) {
          await openNote(res.path);
          return;
        }
        if (res.candidates.length > 0) {
          const picked = await prompt({
            title: `"${target}" matches multiple notes`,
            description: res.candidates.join("\n"),
            defaultValue: res.candidates[0],
            confirmLabel: "Open",
          });
          if (picked && res.candidates.includes(picked.trim())) {
            await openNote(picked.trim());
          }
          return;
        }
        const create = await confirm({
          title: "Create missing note?",
          description: `"${target}" does not exist yet. Create it now?`,
          confirmLabel: "Create",
        });
        if (!create) return;
        const clean = target.replace(/\\/g, "/").replace(/^\/+/, "").replace(/\.html$/i, "");
        const folder = currentPath.includes("/")
          ? currentPath.slice(0, currentPath.lastIndexOf("/") + 1)
          : "";
        const createdPath = `${folder}${clean}.html`;
        const created = await saveNote({
          path: createdPath,
          content: "",
          isMarkdown: true,
          createOnly: true,
        });
        await refreshTree();
        applyLoadedNote(created, true);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "Could not resolve link.");
      }
    },
    [applyLoadedNote, confirm, currentPath, openNote, prompt, refreshTree],
  );

  const handleCopyContext = useCallback(async () => {
    if (!currentPath) {
      toast.info("Open a note first to copy its Archive Context.");
      return;
    }
    try {
      const ctx = await getAIContext(currentPath);
      await navigator.clipboard.writeText(JSON.stringify(ctx, null, 2));
      toast.success("Archive context copied to clipboard.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to copy archive context.");
    }
  }, [currentPath]);

  const handleImportVault = useCallback(
    async (file: File) => {
      try {
        const report = await importVault(file);
        toast.success(`Imported ${report.count} items (${report.skipped.length} skipped).`);
        await refreshTree();
        await refreshHome();
        setGraphRefreshKey((k) => k + 1);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "Import failed.");
      }
    },
    [refreshHome, refreshTree],
  );

  const handleExportVault = useCallback(async () => {
    try {
      const blob = await exportVault();
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = "sefirot-archive.zip";
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast.success("Vault archive downloaded.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Export failed.");
    }
  }, []);

  const handleConflictKeepBoth = useCallback(async () => {
    const active = currentNoteRef.current;
    if (!active) return;
    clearAutosave();
    setConflictBusy(true);
    try {
      const copyPath = active.path.replace(/\.html$/i, ` (my edits ${Date.now()}).html`);
      const ok = await performSave({
        pathOverride: copyPath,
        contentOverride: draftContentRef.current,
        isMarkdownOverride: draftIsMarkdownRef.current,
      });
      if (!ok) return;
      const disk = await getNote(active.path);
      applyLoadedNote(disk, true);
      setConflictOpen(false);
      toast.success(`Saved your edits to ${copyPath} and reloaded disk version.`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to keep both versions.");
    } finally {
      setConflictBusy(false);
    }
  }, [applyLoadedNote, clearAutosave, performSave]);

  const handleConflictReload = useCallback(async () => {
    const active = currentNoteRef.current;
    if (!active) return;
    clearAutosave();
    setConflictBusy(true);
    try {
      const disk = await getNote(active.path);
      applyLoadedNote(disk, true);
      setConflictOpen(false);
      toast.success("Reloaded latest version from disk.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to reload note.");
    } finally {
      setConflictBusy(false);
    }
  }, [applyLoadedNote, clearAutosave]);

  const handleConflictOverwrite = useCallback(async () => {
    clearAutosave();
    setConflictBusy(true);
    try {
      const ok = await performSave({ force: true });
      if (ok) {
        setConflictOpen(false);
        toast.success("Overwrote external version.");
      }
    } finally {
      setConflictBusy(false);
    }
  }, [clearAutosave, performSave]);

  const syncScroll = useCallback((source: "editor" | "preview", ratio: number) => {
    if (syncScrollLockRef.current && syncScrollLockRef.current !== source) return;
    syncScrollLockRef.current = source;
    if (scrollLockTimerRef.current !== null) window.clearTimeout(scrollLockTimerRef.current);
    scrollLockTimerRef.current = window.setTimeout(() => {
      syncScrollLockRef.current = null;
    }, 120);
    if (source === "editor") previewRef.current?.setScrollRatio(ratio);
    else editorRef.current?.setScrollRatio(ratio);
  }, []);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (activeViewRef.current === "terminal" && terminalFocused) return;
      if (!(event.metaKey || event.ctrlKey)) return;
      const key = event.key.toLowerCase();
      if (key === "k") {
        event.preventDefault();
        setSearchInitialQuery(undefined);
        setSearchOpen(true);
      } else if (key === "p") {
        event.preventDefault();
        setPaletteOpen(true);
      } else if (key === "s") {
        event.preventDefault();
        if (activeViewRef.current === "note" && currentNoteRef.current) {
          clearAutosave();
          void performSave();
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [clearAutosave, performSave, terminalFocused]);

  const handleGraphSettingsChange = useCallback(
    (next: GraphSettings) => {
      updateSettings({ graph: next });
    },
    [updateSettings],
  );

  const handleSaveMacros = useCallback(
    (custom: Record<string, MacroDefinition>) => {
      updateSettings({ macros: custom });
    },
    [updateSettings],
  );

  const sidebarProps = {
    tree: treeRoot,
    activePath: currentPath,
    expanded,
    vaultPath,
    loading: loadingTree,
    onToggleFolder: handleToggleFolder,
    onSelectNote: (p: string) => void openNote(p),
    onNewNote: () => void handleCreateNote(),
    onNewFolder: () => void handleCreateFolder(),
    onRefresh: () => void refreshTree(),
    onRenameNote: (p: string) => void handleRenameNote(p),
    onDeleteNote: (p: string) => void handleDeleteNote(p),
  };

  return (
    <div className="flex h-[100dvh] flex-col overflow-hidden bg-[var(--paper)] text-[var(--ink)]">
      <TopBar
        activeView={activeView}
        theme={theme}
        liveTerminalCount={liveTerminalCount}
        hasActiveNote={Boolean(currentNote)}
        sseStatus={sseStatus}
        onOpenHome={() => {
          setActiveView("home");
          void refreshHome();
        }}
        onOpenMobileMenu={() => setMobileMenuOpen(true)}
        onOpenSearch={() => {
          setSearchInitialQuery(undefined);
          setSearchOpen(true);
        }}
        onOpenPapers={() => setResearchOpen(true)}
        onOpenGraph={() => setActiveView("graph")}
        onOpenTerminal={() => setActiveView("terminal")}
        onToggleTheme={toggleTheme}
        onCopyContext={() => void handleCopyContext()}
        onOpenTrash={() => setTrashOpen(true)}
        onOpenSync={() => setSyncOpen(true)}
        onOpenMacros={() => setMacrosOpen(true)}
        onImportVault={(file) => void handleImportVault(file)}
      />

      <TabBar
        tabs={settings.tabs}
        activePath={activeView === "note" ? currentPath : ""}
        titles={noteTitles}
        dirtyPaths={dirtyPaths}
        onSelectTab={(p) => void openNote(p)}
        onCloseTab={(p) => void handleCloseTab(p)}
      />

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <VaultSidebar {...sidebarProps} className="hidden w-64 shrink-0 border-r border-[var(--line)] md:flex" />
        <MobileVaultDrawer {...sidebarProps} open={mobileMenuOpen} onOpenChange={setMobileMenuOpen} />

        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-[var(--paper)]">
          {activeView === "home" && (
            <HomeDashboard
              recent={recent}
              agentRuns={agentRuns}
              integrity={integrity}
              loadingRecent={loadingHome}
              loadingAgents={loadingHome}
              loadingIntegrity={loadingHome}
              onNewNote={() => void handleCreateNote()}
              onOpenGraph={() => setActiveView("graph")}
              onOpenTerminal={() => setActiveView("terminal")}
              onOpenNote={(p) => void openNote(p)}
              onRefresh={() => void refreshHome()}
            />
          )}

          {activeView === "graph" && (
            <ThreeGraphView
              theme={theme}
              currentPath={currentPath}
              settings={settings.graph}
              onSettingsChange={handleGraphSettingsChange}
              onOpenNote={(p) => void openNote(p)}
              refreshKey={graphRefreshKey}
              active={activeView === "graph"}
              className="min-h-0 flex-1"
            />
          )}

          <div
            className={activeView === "terminal" ? "flex min-h-0 flex-1 flex-col" : "hidden"}
          >
            <TerminalView
              theme={theme}
              visible={activeView === "terminal"}
              onFocusChange={setTerminalFocused}
              onSessionsChange={setLiveTerminalCount}
              onEmptyExit={() => {
                if (activeViewRef.current !== "terminal") return;
                setTerminalFocused(false);
                setActiveView("home");
                void refreshHome();
              }}
              className="min-h-0 flex-1"
            />
          </div>

          {activeView === "note" && currentNote && (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              <AuthorToolbar
                viewMode={editorViewMode}
                onViewModeChange={setEditorViewMode}
                isMarkdown={draftIsMarkdown}
                onFormatModeChange={(next) => void handleFormatModeChange(next)}
                wrap={wrap}
                onWrapChange={(next) => updateSettings({ editorNoWrap: !next })}
                onFormatDocument={() => void handleFormatDocument()}
                formatting={formatting}
                researchMode={researchMode}
                onResearchModeChange={handleToggleResearchMode}
                onInsertTemplate={(key) => void handleInsertTemplate(key)}
                onOpenMacros={() => setMacrosOpen(true)}
                onOpenResearch={() => setResearchOpen(true)}
                onOpenHistory={() => setHistoryOpen(true)}
                content={draftContent}
                saveStatus={saveStatus}
                saveStatusMessage={saveStatusMessage}
                rightSidebarOpen={rightSidebarOpen}
                onToggleRightSidebar={() => setRightSidebarOpen((o) => !o)}
              />
              {researchMode && draftIsMarkdown && editorViewMode !== "read" && (
                <MathToolbar
                  onInsert={(snippet) => editorRef.current?.insertText(snippet)}
                  onOpenMacros={() => setMacrosOpen(true)}
                />
              )}
              <div
                className={
                  editorViewMode === "split"
                    ? "grid min-h-0 flex-1 grid-cols-1 md:grid-cols-2"
                    : "flex min-h-0 flex-1 flex-col"
                }
              >
                {editorViewMode !== "read" && (
                  <NoteEditor
                    ref={editorRef}
                    value={draftContent}
                    onChange={handleDraftChange}
                    isMarkdown={draftIsMarkdown}
                    wrap={wrap}
                    spellCheck={spellCheck}
                    onSpellCheckChange={setSpellCheck}
                    tree={treeRoot}
                    tags={tags}
                    researchPapers={researchPapers}
                    onScrollRatio={(ratio) => syncScroll("editor", ratio)}
                    onSave={() => {
                      clearAutosave();
                      void performSave();
                    }}
                    className="min-h-0 flex-1 border-b border-[var(--line)] md:border-b-0 md:border-r"
                  />
                )}
                {editorViewMode !== "edit" && (
                  <PersistentPreview
                    ref={previewRef}
                    notePath={currentPath}
                    html={currentNote.renderedHtml}
                    isMarkdown={draftIsMarkdown}
                    theme={theme}
                    researchMode={researchMode}
                    macros={mergedMacros}
                    onWikilinkClick={(target) => void handleWikilinkClick(target)}
                    onScrollRatio={(ratio) => syncScroll("preview", ratio)}
                    className="min-h-0 flex-1"
                  />
                )}
              </div>
            </div>
          )}

          {activeView === "note" && !currentNote && (
            <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
              <p className="text-sm text-[var(--muted-foreground)]">Select or create a note to begin.</p>
            </div>
          )}
        </main>

        {activeView === "note" && (
          <ContextSidebar
            open={rightSidebarOpen}
            note={currentNote}
            onClose={() => setRightSidebarOpen(false)}
            onOpenNote={(p) => void openNote(p)}
            onSelectHeading={(heading) => previewRef.current?.scrollToHeadingText(heading.text)}
            onOpenHistory={() => setHistoryOpen(true)}
            onSelectTag={(tag) => {
              setSearchInitialQuery(`tag:${tag}`);
              setSearchOpen(true);
            }}
            className="hidden lg:flex"
          />
        )}
      </div>

      <SearchCommand
        open={searchOpen}
        onOpenChange={setSearchOpen}
        initialQuery={searchInitialQuery}
        onSelectNote={(p) => void openNote(p)}
      />

      <CommandPalette
        open={paletteOpen}
        onOpenChange={setPaletteOpen}
        recent={recent}
        hasActiveNote={Boolean(currentNote)}
        actions={{
          onNewNote: () => void handleCreateNote(),
          onNewFolder: () => void handleCreateFolder(),
          onSearchNotes: () => {
            setSearchInitialQuery(undefined);
            setSearchOpen(true);
          },
          onOpenGraph: () => setActiveView("graph"),
          onOpenTerminal: () => setActiveView("terminal"),
          onOpenHome: () => {
            setActiveView("home");
            void refreshHome();
          },
          onSaveNote: () => {
            clearAutosave();
            void performSave();
          },
          onToggleTheme: toggleTheme,
          onToggleWrap: () => updateSettings({ editorNoWrap: wrap }),
          onToggleResearchMode: () => handleToggleResearchMode(!researchMode),
          onFormatDocument: () => void handleFormatDocument(),
          onOpenSync: () => setSyncOpen(true),
          onOpenTrash: () => setTrashOpen(true),
          onOpenPapers: () => setResearchOpen(true),
          onOpenMacros: () => setMacrosOpen(true),
          onExportVault: () => void handleExportVault(),
          onToggleDetails: () => setRightSidebarOpen((o) => !o),
        }}
        onOpenNote={(p) => void openNote(p)}
      />

      <ConflictDialog
        open={conflictOpen}
        onOpenChange={setConflictOpen}
        notePath={currentPath}
        message={conflictMessage}
        busy={conflictBusy}
        onKeepBoth={() => void handleConflictKeepBoth()}
        onReloadFromDisk={() => void handleConflictReload()}
        onOverwrite={() => void handleConflictOverwrite()}
      />

      <ResearchDialog
        open={researchOpen}
        onOpenChange={setResearchOpen}
        doiLookupEnabled={settings.doiLookup}
        onInsertCitation={(text) => {
          if (activeView !== "note" || !currentNote) {
            toast.info("Open a note to insert a citation.");
            return;
          }
          editorRef.current?.insertText(text);
          setResearchOpen(false);
        }}
        onPapersChange={(papers) => setResearchPapers(papers)}
      />

      <SyncDialog
        open={syncOpen}
        onOpenChange={setSyncOpen}
        onSynced={() => {
          void refreshTree();
          void refreshHome();
          setGraphRefreshKey((k) => k + 1);
        }}
      />

      <HistoryDialog
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        notePath={currentPath}
        currentContent={draftContent}
        currentHash={currentNote?.contentHash}
        hasUnsavedChanges={dirty}
        onFetchRevisionContent={async (rev) => {
          const data = await getRevisionContent(currentPath, rev.id);
          return data.content;
        }}
        onRestored={(restored) => {
          applyLoadedNote(restored, true);
        }}
      />

      <TrashDialog
        open={trashOpen}
        onOpenChange={setTrashOpen}
        onRestored={() => {
          void refreshTree();
          void refreshHome();
          setGraphRefreshKey((k) => k + 1);
        }}
      />

      <MacroManagerDialog
        open={macrosOpen}
        onOpenChange={setMacrosOpen}
        customMacros={settings.macros}
        onSave={handleSaveMacros}
      />

      <ConfirmDialog {...confirmDialogProps} />
      <PromptDialog {...promptDialogProps} />
    </div>
  );
}
