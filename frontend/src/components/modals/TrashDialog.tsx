"use client";

import * as React from "react";
import { Loader2, RefreshCw, RotateCcw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, getTrash, purgeTrash, restoreTrash } from "@/lib/api";
import type { TrashItem } from "@/lib/types";
import { formatRelativeDate } from "@/lib/utils";

export interface TrashDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onRestored?: (restoredPath: string) => void;
}

function formatBytes(size: number): string {
  if (!Number.isFinite(size) || size < 0) return "0 B";
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

function suggestAlternatePath(original: string): string {
  const match = original.match(/^(.*?)(\.[^./]+)$/);
  if (!match) return `${original}-restored`;
  return `${match[1]}-restored${match[2]}`;
}

export function TrashDialog({ open, onOpenChange, onRestored }: TrashDialogProps) {
  const [items, setItems] = React.useState<TrashItem[]>([]);
  const [retentionDays, setRetentionDays] = React.useState<number>(30);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");
  const [busyId, setBusyId] = React.useState<string | null>(null);
  const [confirmPurgeId, setConfirmPurgeId] = React.useState<string | null>(null);
  const [renameId, setRenameId] = React.useState<string | null>(null);
  const [renamePath, setRenamePath] = React.useState("");

  const loadTrash = React.useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const response = await getTrash();
      setItems(response.items ?? []);
      setRetentionDays(response.retentionDays ?? 30);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to load trash.";
      setError(msg);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    if (open) {
      setConfirmPurgeId(null);
      setRenameId(null);
      setRenamePath("");
      void loadTrash();
    }
  }, [open, loadTrash]);

  const handleRestore = async (item: TrashItem, overridePath?: string) => {
    if (busyId) return;
    setBusyId(item.id);
    setError("");
    try {
      const result = await restoreTrash(item.id, overridePath?.trim() || undefined);
      setRenameId(null);
      setRenamePath("");
      toast.success(`Restored ${result.path}`);
      onRestored?.(result.path);
      await loadTrash();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setRenameId(item.id);
        setRenamePath(overridePath?.trim() || suggestAlternatePath(item.path));
        setError(`"${overridePath?.trim() || item.path}" already exists. Choose a new path to restore.`);
      } else {
        const msg = err instanceof Error ? err.message : "Failed to restore item.";
        setError(msg);
        toast.error(msg);
      }
    } finally {
      setBusyId(null);
    }
  };

  const handlePurge = async (item: TrashItem) => {
    if (busyId) return;
    setBusyId(item.id);
    setError("");
    try {
      await purgeTrash(item.id);
      setConfirmPurgeId(null);
      toast.success(`Deleted ${item.path} permanently.`);
      await loadTrash();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to delete item.";
      setError(msg);
      toast.error(msg);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !busyId && onOpenChange(next)}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>Trash</DialogTitle>
          <DialogDescription>
            Deleted items are retained for {retentionDays} days before automatic cleanup.
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-2 overflow-hidden px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] text-[var(--muted-foreground)]">
              {items.length} item{items.length === 1 ? "" : "s"}
            </span>
            <Button variant="ghost" size="sm" onClick={() => void loadTrash()} disabled={loading || !!busyId}>
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
              Refresh
            </Button>
          </div>

          {error && (
            <p role="alert" className="rounded-sm border border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-2.5 py-1.5 text-[11px] text-[var(--destructive)]">
              {error}
            </p>
          )}

          <div className="max-h-[48dvh] overflow-y-auto rounded-sm border border-[var(--line)]">
            {loading && items.length === 0 ? (
              <div className="flex items-center justify-center gap-2 py-10 text-xs text-[var(--muted-foreground)]">
                <Loader2 className="h-4 w-4 animate-spin" />
                Loading trash...
              </div>
            ) : items.length === 0 ? (
              <div className="py-10 text-center text-xs text-[var(--muted-foreground)]">
                Trash is empty.
              </div>
            ) : (
              <ul className="divide-y divide-[var(--line)]">
                {items.map((item) => {
                  const busy = busyId === item.id;
                  const confirmingPurge = confirmPurgeId === item.id;
                  const renaming = renameId === item.id;

                  return (
                    <li
                      key={item.id}
                      className="flex flex-col gap-2 bg-[var(--paper-raised)] px-3 py-2.5"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="truncate font-mono text-xs text-[var(--ink)]">
                            {item.path}
                          </div>
                          <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                            Deleted {formatRelativeDate(item.deletedAt)} ({new Date(item.deletedAt).toLocaleString()}) · {formatBytes(item.size)}
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5">
                          {confirmingPurge ? (
                            <>
                              <Button
                                variant="destructive"
                                size="sm"
                                disabled={busy || !!busyId}
                                onClick={() => void handlePurge(item)}
                              >
                                {busy ? "Deleting..." : "Confirm delete"}
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={busy}
                                onClick={() => setConfirmPurgeId(null)}
                              >
                                Cancel
                              </Button>
                            </>
                          ) : (
                            <>
                              <Button
                                variant="outline"
                                size="sm"
                                disabled={busy || !!busyId}
                                onClick={() => {
                                  setConfirmPurgeId(null);
                                  void handleRestore(item);
                                }}
                              >
                                <RotateCcw className="h-3 w-3" />
                                Restore
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={busy || !!busyId}
                                onClick={() => {
                                  setRenameId(null);
                                  setConfirmPurgeId(item.id);
                                }}
                                className="text-[var(--destructive)] hover:text-[var(--destructive)]"
                              >
                                <Trash2 className="h-3 w-3" />
                                Delete forever
                              </Button>
                            </>
                          )}
                        </div>
                      </div>

                      {renaming && (
                        <form
                          className="flex flex-wrap items-center gap-2 rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2"
                          onSubmit={(event) => {
                            event.preventDefault();
                            void handleRestore(item, renamePath);
                          }}
                        >
                          <Input
                            value={renamePath}
                            onChange={(event) => setRenamePath(event.target.value)}
                            placeholder="New relative path (e.g. notes/restored.html)"
                            aria-label="New restore path"
                            disabled={busy}
                            autoFocus
                            className="h-7 min-w-[220px] flex-1 font-mono text-[11px]"
                          />
                          <Button
                            type="submit"
                            size="sm"
                            disabled={busy || !renamePath.trim()}
                          >
                            {busy ? "Restoring..." : "Restore to path"}
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={busy}
                            onClick={() => {
                              setRenameId(null);
                              setRenamePath("");
                              setError("");
                            }}
                          >
                            Cancel
                          </Button>
                        </form>
                      )}
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" disabled={!!busyId} onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
