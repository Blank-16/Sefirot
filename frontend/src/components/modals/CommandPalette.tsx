"use client";

import * as React from "react";
import {
  BookOpen,
  Download,
  FilePlus2,
  FileText,
  FolderPlus,
  GitBranch,
  Home,
  Network,
  PanelRight,
  Save,
  Search,
  Sigma,
  Sparkles,
  SunMoon,
  Terminal,
  Trash2,
  WrapText,
} from "lucide-react";
import type { RecentNote } from "@/lib/types";
import { formatRelativeDate, withoutExt } from "@/lib/utils";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";

export interface CommandPaletteActions {
  onNewNote: () => void;
  onNewFolder: () => void;
  onSearchNotes: () => void;
  onOpenGraph: () => void;
  onOpenTerminal: () => void;
  onOpenHome: () => void;
  onSaveNote: () => void;
  onToggleTheme: () => void;
  onToggleWrap: () => void;
  onToggleResearchMode: () => void;
  onFormatDocument: () => void;
  onOpenSync: () => void;
  onOpenTrash: () => void;
  onOpenPapers: () => void;
  onOpenMacros: () => void;
  onExportVault: () => void;
  onToggleDetails: () => void;
}

export interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  recent: RecentNote[];
  hasActiveNote?: boolean;
  actions: CommandPaletteActions;
  onOpenNote: (path: string) => void;
}

interface PaletteActionItem {
  id: string;
  label: string;
  keywords?: string;
  shortcut?: string;
  icon: React.ComponentType<{ className?: string }>;
  disabled?: boolean;
  onSelect: () => void;
}

export function CommandPalette({
  open,
  onOpenChange,
  recent,
  hasActiveNote = false,
  actions,
  onOpenNote,
}: CommandPaletteProps) {
  const runAndClose = React.useCallback(
    (callback: () => void) => {
      onOpenChange(false);
      callback();
    },
    [onOpenChange],
  );

  const items = React.useMemo<PaletteActionItem[]>(
    () => [
      {
        id: "new-note",
        label: "New note",
        keywords: "create file markdown",
        icon: FilePlus2,
        onSelect: () => runAndClose(actions.onNewNote),
      },
      {
        id: "new-folder",
        label: "New folder",
        keywords: "create directory",
        icon: FolderPlus,
        onSelect: () => runAndClose(actions.onNewFolder),
      },
      {
        id: "search-notes",
        label: "Search notes",
        keywords: "find semantic hybrid",
        shortcut: "Ctrl K",
        icon: Search,
        onSelect: () => runAndClose(actions.onSearchNotes),
      },
      {
        id: "knowledge-graph",
        label: "Knowledge graph",
        keywords: "links connections map",
        icon: Network,
        onSelect: () => runAndClose(actions.onOpenGraph),
      },
      {
        id: "terminal",
        label: "Terminal",
        keywords: "shell agent cli",
        icon: Terminal,
        onSelect: () => runAndClose(actions.onOpenTerminal),
      },
      {
        id: "home",
        label: "Home",
        keywords: "dashboard archive start",
        icon: Home,
        onSelect: () => runAndClose(actions.onOpenHome),
      },
      {
        id: "save-note",
        label: "Save note",
        keywords: "write persist",
        shortcut: "Ctrl S",
        icon: Save,
        disabled: !hasActiveNote,
        onSelect: () => runAndClose(actions.onSaveNote),
      },
      {
        id: "toggle-theme",
        label: "Toggle theme",
        keywords: "dark light appearance",
        icon: SunMoon,
        onSelect: () => runAndClose(actions.onToggleTheme),
      },
      {
        id: "toggle-wrap",
        label: "Toggle wrap",
        keywords: "line word wrap editor",
        icon: WrapText,
        onSelect: () => runAndClose(actions.onToggleWrap),
      },
      {
        id: "toggle-research-mode",
        label: "Toggle research mode",
        keywords: "reading citation annotate",
        icon: Sparkles,
        disabled: !hasActiveNote,
        onSelect: () => runAndClose(actions.onToggleResearchMode),
      },
      {
        id: "format-document",
        label: "Format document",
        keywords: "prettier tidy align",
        icon: FileText,
        disabled: !hasActiveNote,
        onSelect: () => runAndClose(actions.onFormatDocument),
      },
      {
        id: "obsidian-sync",
        label: "Obsidian sync",
        keywords: "git vault mirror import export",
        icon: GitBranch,
        onSelect: () => runAndClose(actions.onOpenSync),
      },
      {
        id: "trash",
        label: "Trash",
        keywords: "deleted restore purge",
        icon: Trash2,
        onSelect: () => runAndClose(actions.onOpenTrash),
      },
      {
        id: "research-library",
        label: "Research library",
        keywords: "papers pdf bibtex ris doi",
        icon: BookOpen,
        onSelect: () => runAndClose(actions.onOpenPapers),
      },
      {
        id: "math-macros",
        label: "Math macros",
        keywords: "latex mathjax equations",
        icon: Sigma,
        onSelect: () => runAndClose(actions.onOpenMacros),
      },
      {
        id: "export-vault",
        label: "Export vault",
        keywords: "zip backup download",
        icon: Download,
        onSelect: () => runAndClose(actions.onExportVault),
      },
      {
        id: "toggle-details",
        label: "Toggle details pane",
        keywords: "sidebar context outline backlinks",
        icon: PanelRight,
        onSelect: () => runAndClose(actions.onToggleDetails),
      },
    ],
    [actions, hasActiveNote, runAndClose],
  );

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Command palette"
    >
      <CommandInput placeholder="Type a command or search recent notes..." />
      <CommandList>
        <CommandEmpty>No matching commands or notes.</CommandEmpty>
        <CommandGroup heading="Actions">
          {items.map((item) => {
            const Icon = item.icon;
            return (
              <CommandItem
                key={item.id}
                value={`${item.label} ${item.keywords ?? ""}`}
                disabled={item.disabled}
                onSelect={item.onSelect}
                className="justify-between"
              >
                <span className="inline-flex min-w-0 items-center gap-2">
                  <Icon className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
                  <span className="truncate">{item.label}</span>
                </span>
                {item.shortcut && (
                  <kbd className="rounded-[3px] border border-[var(--line)] bg-[var(--paper)] px-1.5 py-0.5 font-mono text-[10px] leading-none text-[var(--muted-foreground)]">
                    {item.shortcut}
                  </kbd>
                )}
              </CommandItem>
            );
          })}
        </CommandGroup>

        {recent.length > 0 && (
          <CommandGroup heading="Recent notes">
            {recent.slice(0, 10).map((note) => {
              const title = note.title?.trim() || withoutExt(note.path);
              return (
                <CommandItem
                  key={note.path}
                  value={`note ${title} ${note.path}`}
                  onSelect={() => runAndClose(() => onOpenNote(note.path))}
                  className="justify-between"
                >
                  <span className="inline-flex min-w-0 items-center gap-2">
                    <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--brass)]" />
                    <span className="truncate">{title}</span>
                  </span>
                  <span className="shrink-0 text-[10px] text-[var(--muted-foreground)]">
                    {formatRelativeDate(note.updatedAt)}
                  </span>
                </CommandItem>
              );
            })}
          </CommandGroup>
        )}
      </CommandList>
    </CommandDialog>
  );
}
