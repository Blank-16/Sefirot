"use client";

import * as React from "react";
import {
  ChevronDown,
  ChevronRight,
  FilePlus2,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  Pencil,
  RefreshCw,
  Trash2,
} from "lucide-react";
import type { TreeNode } from "@/lib/types";
import { cn, withoutExt } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { DialogTitle } from "@/components/ui/dialog";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Sheet, SheetContent } from "@/components/ui/sheet";

export interface VaultSidebarProps {
  tree: TreeNode | null;
  activePath: string | null;
  expanded: Set<string>;
  vaultPath?: string;
  loading?: boolean;
  onToggleFolder: (path: string) => void;
  onSelectNote: (path: string) => void;
  onNewNote: () => void;
  onNewFolder: () => void;
  onRefresh: () => void;
  onRenameNote: (path: string) => void;
  onDeleteNote: (path: string) => void;
  onRenameFolder?: (path: string) => void;
  onDeleteFolder?: (path: string) => void;
  className?: string;
}

export interface MobileVaultDrawerProps extends VaultSidebarProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

interface FlattenedTreeItem {
  node: TreeNode;
  level: number;
  parentPath: string | null;
  isExpanded: boolean;
  label: string;
}

function countNotes(node: TreeNode | null): number {
  if (!node) return 0;
  if (node.type === "note") return 1;
  if (!node.children) return 0;
  let total = 0;
  for (const child of node.children) {
    total += countNotes(child);
  }
  return total;
}

function getDisplayLabel(node: TreeNode): string {
  if (node.type === "note") {
    return node.title?.trim() || withoutExt(node.name);
  }
  return node.name;
}

function sortNodes(nodes: TreeNode[]): TreeNode[] {
  return [...nodes].sort((a, b) => {
    if (a.type !== b.type) {
      return a.type === "folder" ? -1 : 1;
    }
    return getDisplayLabel(a).localeCompare(getDisplayLabel(b), undefined, {
      numeric: true,
      sensitivity: "base",
    });
  });
}

function flattenTree(
  root: TreeNode | null,
  expanded: Set<string>,
): FlattenedTreeItem[] {
  if (!root) return [];
  const items: FlattenedTreeItem[] = [];

  const visit = (nodes: TreeNode[], level: number, parentPath: string | null) => {
    for (const node of sortNodes(nodes)) {
      const isExpanded = node.type === "folder" && expanded.has(node.path);
      items.push({
        node,
        level,
        parentPath,
        isExpanded,
        label: getDisplayLabel(node),
      });
      if (node.type === "folder" && isExpanded && node.children?.length) {
        visit(node.children, level + 1, node.path);
      }
    }
  };

  if (root.type === "folder" && root.children) {
    visit(root.children, 1, null);
  } else {
    visit([root], 1, null);
  }

  return items;
}

function VaultTreeBody({
  tree,
  activePath,
  expanded,
  vaultPath,
  loading = false,
  onToggleFolder,
  onSelectNote,
  onNewNote,
  onNewFolder,
  onRefresh,
  onRenameNote,
  onDeleteNote,
  onRenameFolder,
  onDeleteFolder,
  onAfterSelectNote,
}: VaultSidebarProps & { onAfterSelectNote?: () => void }) {
  const flatItems = React.useMemo(
    () => flattenTree(tree, expanded),
    [tree, expanded],
  );
  const noteCount = React.useMemo(() => countNotes(tree), [tree]);
  const [focusedPath, setFocusedPath] = React.useState<string | null>(activePath);
  const itemRefs = React.useRef<Map<string, HTMLDivElement>>(new Map());

  React.useEffect(() => {
    if (activePath) {
      setFocusedPath(activePath);
    }
  }, [activePath]);

  const effectiveFocusedPath = React.useMemo(() => {
    if (focusedPath && flatItems.some((item) => item.node.path === focusedPath)) {
      return focusedPath;
    }
    if (activePath && flatItems.some((item) => item.node.path === activePath)) {
      return activePath;
    }
    return flatItems[0]?.node.path ?? null;
  }, [focusedPath, activePath, flatItems]);

  const moveFocus = React.useCallback((path: string) => {
    setFocusedPath(path);
    const el = itemRefs.current.get(path);
    el?.focus();
  }, []);

  const handleTreeKeyDown = React.useCallback(
    (event: React.KeyboardEvent<HTMLDivElement>, index: number) => {
      const item = flatItems[index];
      if (!item) return;

      switch (event.key) {
        case "ArrowDown": {
          event.preventDefault();
          const next = flatItems[Math.min(index + 1, flatItems.length - 1)];
          if (next) moveFocus(next.node.path);
          break;
        }
        case "ArrowUp": {
          event.preventDefault();
          const prev = flatItems[Math.max(index - 1, 0)];
          if (prev) moveFocus(prev.node.path);
          break;
        }
        case "ArrowRight": {
          event.preventDefault();
          if (item.node.type === "folder") {
            if (!item.isExpanded) {
              onToggleFolder(item.node.path);
            } else {
              const firstChild = flatItems[index + 1];
              if (firstChild && firstChild.parentPath === item.node.path) {
                moveFocus(firstChild.node.path);
              }
            }
          }
          break;
        }
        case "ArrowLeft": {
          event.preventDefault();
          if (item.node.type === "folder" && item.isExpanded) {
            onToggleFolder(item.node.path);
          } else if (item.parentPath) {
            moveFocus(item.parentPath);
          }
          break;
        }
        case "Home": {
          event.preventDefault();
          if (flatItems[0]) moveFocus(flatItems[0].node.path);
          break;
        }
        case "End": {
          event.preventDefault();
          const last = flatItems[flatItems.length - 1];
          if (last) moveFocus(last.node.path);
          break;
        }
        case "Enter":
        case " ": {
          event.preventDefault();
          if (item.node.type === "folder") {
            onToggleFolder(item.node.path);
          } else {
            onSelectNote(item.node.path);
            onAfterSelectNote?.();
          }
          break;
        }
        default:
          break;
      }
    },
    [flatItems, moveFocus, onToggleFolder, onSelectNote, onAfterSelectNote],
  );

  return (
    <div className="flex h-full min-h-0 flex-col bg-[var(--paper)] text-[var(--ink)]">
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-[var(--line)] px-3">
        <span className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]">
          Your vault
        </span>
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={onRefresh}
          aria-label="Refresh vault"
          disabled={loading}
          className="h-7 w-7 text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)]"
        >
          <RefreshCw className={cn("h-3.5 w-3.5", loading && "animate-spin")} />
        </Button>
      </div>

      <div className="grid shrink-0 grid-cols-2 gap-1.5 border-b border-[var(--line)] p-2.5">
        <Button
          variant="default"
          size="sm"
          onClick={onNewNote}
          className="justify-center gap-1.5"
        >
          <FilePlus2 className="h-3.5 w-3.5" />
          <span>New note</span>
        </Button>
        <Button
          variant="outline"
          size="sm"
          onClick={onNewFolder}
          className="justify-center gap-1.5 border-[var(--line-strong)] bg-[var(--paper-raised)]"
        >
          <FolderPlus className="h-3.5 w-3.5" />
          <span>Folder</span>
        </Button>
      </div>

      <div className="flex shrink-0 items-center justify-between px-3 py-1.5 text-[11px] text-[var(--muted-foreground)]">
        <span>
          {noteCount} {noteCount === 1 ? "note" : "notes"}
        </span>
      </div>

      <ScrollArea className="min-h-0 flex-1">
        <div
          role="tree"
          aria-label="Vault files"
          className="flex flex-col gap-0.5 px-1.5 pb-3"
        >
          {loading && flatItems.length === 0 ? (
            <div className="px-3 py-6 text-center text-xs text-[var(--muted-foreground)]">
              Loading vault...
            </div>
          ) : flatItems.length === 0 ? (
            <div className="px-3 py-6 text-center text-xs text-[var(--muted-foreground)]">
              No notes yet. Create one to begin.
            </div>
          ) : (
            flatItems.map((item, index) => {
              const { node, level, isExpanded, label } = item;
              const isFolder = node.type === "folder";
              const isActive = !isFolder && activePath === node.path;
              const isTabTarget = effectiveFocusedPath === node.path;
              const canRename = isFolder ? Boolean(onRenameFolder) : true;
              const canDelete = isFolder ? Boolean(onDeleteFolder) : true;

              return (
                <div
                  key={node.path}
                  ref={(el) => {
                    if (el) {
                      itemRefs.current.set(node.path, el);
                    } else {
                      itemRefs.current.delete(node.path);
                    }
                  }}
                  role="treeitem"
                  aria-level={level}
                  aria-selected={isActive}
                  aria-expanded={isFolder ? isExpanded : undefined}
                  tabIndex={isTabTarget ? 0 : -1}
                  title={node.path}
                  onFocus={() => setFocusedPath(node.path)}
                  onKeyDown={(event) => handleTreeKeyDown(event, index)}
                  onClick={() => {
                    setFocusedPath(node.path);
                    if (isFolder) {
                      onToggleFolder(node.path);
                    } else {
                      onSelectNote(node.path);
                      onAfterSelectNote?.();
                    }
                  }}
                  style={{ paddingLeft: `${8 + (level - 1) * 14}px` }}
                  className={cn(
                    "group relative flex min-h-[28px] cursor-pointer select-none items-center gap-1.5 rounded-sm pr-1.5 text-xs outline-none transition-colors hover:bg-[var(--hover-bg)] focus-visible:ring-1 focus-visible:ring-[var(--ring)]",
                    isActive
                      ? "bg-[var(--hover-bg)] font-medium text-[var(--ink)] before:absolute before:inset-y-1 before:left-0 before:w-0.5 before:rounded-full before:bg-[var(--brass)]"
                      : "text-[var(--ink)]/90",
                  )}
                >
                  {isFolder ? (
                    <>
                      {isExpanded ? (
                        <ChevronDown className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
                      ) : (
                        <ChevronRight className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
                      )}
                      {isExpanded ? (
                        <FolderOpen className="h-3.5 w-3.5 shrink-0 text-[var(--brass)]" />
                      ) : (
                        <Folder className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
                      )}
                    </>
                  ) : (
                    <>
                      <span className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                      <FileText
                        className={cn(
                          "h-3.5 w-3.5 shrink-0",
                          isActive ? "text-[var(--brass)]" : "text-[var(--muted-foreground)]",
                        )}
                      />
                    </>
                  )}

                  <span className="min-w-0 flex-1 truncate">{label}</span>

                  {(canRename || canDelete) && (
                    <div className="flex shrink-0 items-center gap-0.5 opacity-100 transition-opacity sm:opacity-0 sm:group-hover:opacity-100 sm:group-focus-within:opacity-100">
                      {canRename && (
                        <button
                          type="button"
                          aria-label={`Rename ${label}`}
                          title={`Rename ${label}`}
                          onClick={(event) => {
                            event.stopPropagation();
                            if (isFolder) {
                              onRenameFolder?.(node.path);
                            } else {
                              onRenameNote(node.path);
                            }
                          }}
                          className="inline-flex h-5 w-5 items-center justify-center rounded-sm text-[var(--muted-foreground)] hover:bg-[var(--paper-raised)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                        >
                          <Pencil className="h-3 w-3" />
                        </button>
                      )}
                      {canDelete && (
                        <button
                          type="button"
                          aria-label={`Delete ${label}`}
                          title={`Delete ${label}`}
                          onClick={(event) => {
                            event.stopPropagation();
                            if (isFolder) {
                              onDeleteFolder?.(node.path);
                            } else {
                              onDeleteNote(node.path);
                            }
                          }}
                          className="inline-flex h-5 w-5 items-center justify-center rounded-sm text-[var(--muted-foreground)] hover:bg-[var(--paper-raised)] hover:text-[var(--destructive)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      )}
                    </div>
                  )}
                </div>
              );
            })
          )}
        </div>
      </ScrollArea>

      <div
        title={vaultPath || "Active vault"}
        className="shrink-0 truncate border-t border-[var(--line)] bg-[var(--paper-raised)] px-3 py-2 font-mono text-[10px] text-[var(--muted-foreground)]"
      >
        {vaultPath || "Local vault"}
      </div>
    </div>
  );
}

export function VaultSidebar({ className, ...props }: VaultSidebarProps) {
  return (
    <aside
      aria-label="Vault sidebar"
      className={cn(
        "hidden h-full w-64 shrink-0 flex-col border-r border-[var(--line)] bg-[var(--paper)] md:flex",
        className,
      )}
    >
      <VaultTreeBody {...props} />
    </aside>
  );
}

export function MobileVaultDrawer({
  open,
  onOpenChange,
  ...props
}: MobileVaultDrawerProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="left" className="p-0">
        <DialogTitle className="sr-only">Vault navigation</DialogTitle>
        <div className="h-full pt-8">
          <VaultTreeBody
            {...props}
            onAfterSelectNote={() => onOpenChange(false)}
          />
        </div>
      </SheetContent>
    </Sheet>
  );
}
