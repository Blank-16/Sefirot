"use client";

import * as React from "react";
import { Columns2, History, Loader2, RefreshCw, Rows3 } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { getRevisions, restoreRevision } from "@/lib/api";
import type { NoteResponse, RevisionItem } from "@/lib/types";
import { cn, formatRelativeDate } from "@/lib/utils";

export interface HistoryDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  notePath: string;
  currentContent: string;
  currentHash?: string;
  hasUnsavedChanges?: boolean;
  onRestored: (note: NoteResponse) => void;
  onFetchRevisionContent?: (revision: RevisionItem) => Promise<string>;
}

type DiffOp =
  | { kind: "equal"; text: string; oldLine: number; newLine: number }
  | { kind: "add"; text: string; newLine: number }
  | { kind: "remove"; text: string; oldLine: number };

const MAX_LCS_CELLS = 400_000;

function computeLineDiff(before: string, after: string): { ops: DiffOp[]; truncated: boolean } {
  const a = before.split(/\r?\n/);
  const b = after.split(/\r?\n/);
  if (a.length * b.length > MAX_LCS_CELLS) {
    const ops: DiffOp[] = [];
    const maxLen = Math.max(a.length, b.length);
    for (let i = 0; i < maxLen; i++) {
      const lineA = a[i];
      const lineB = b[i];
      if (lineA === lineB && lineA !== undefined) {
        ops.push({ kind: "equal", text: lineA, oldLine: i + 1, newLine: i + 1 });
      } else {
        if (lineA !== undefined) ops.push({ kind: "remove", text: lineA, oldLine: i + 1 });
        if (lineB !== undefined) ops.push({ kind: "add", text: lineB, newLine: i + 1 });
      }
    }
    return { ops, truncated: true };
  }

  const m = a.length;
  const n = b.length;
  const dp: Int32Array[] = Array.from({ length: m + 1 }, () => new Int32Array(n + 1));

  for (let i = m - 1; i >= 0; i--) {
    const row = dp[i]!;
    const nextRow = dp[i + 1]!;
    for (let j = n - 1; j >= 0; j--) {
      row[j] = a[i] === b[j] ? (nextRow[j + 1] ?? 0) + 1 : Math.max(nextRow[j] ?? 0, row[j + 1] ?? 0);
    }
  }

  const ops: DiffOp[] = [];
  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (a[i] === b[j]) {
      ops.push({ kind: "equal", text: a[i]!, oldLine: i + 1, newLine: j + 1 });
      i++;
      j++;
    } else if ((dp[i + 1]?.[j] ?? 0) >= (dp[i]?.[j + 1] ?? 0)) {
      ops.push({ kind: "remove", text: a[i]!, oldLine: i + 1 });
      i++;
    } else {
      ops.push({ kind: "add", text: b[j]!, newLine: j + 1 });
      j++;
    }
  }
  while (i < m) {
    ops.push({ kind: "remove", text: a[i]!, oldLine: i + 1 });
    i++;
  }
  while (j < n) {
    ops.push({ kind: "add", text: b[j]!, newLine: j + 1 });
    j++;
  }
  return { ops, truncated: false };
}

interface SideBySideRow {
  left?: { line: number; text: string; kind: "equal" | "remove" };
  right?: { line: number; text: string; kind: "equal" | "add" };
}

function toSideBySide(ops: DiffOp[]): SideBySideRow[] {
  const rows: SideBySideRow[] = [];
  let i = 0;
  while (i < ops.length) {
    const op = ops[i]!;
    if (op.kind === "equal") {
      rows.push({
        left: { line: op.oldLine, text: op.text, kind: "equal" },
        right: { line: op.newLine, text: op.text, kind: "equal" },
      });
      i++;
      continue;
    }
    const removes: Extract<DiffOp, { kind: "remove" }>[] = [];
    const adds: Extract<DiffOp, { kind: "add" }>[] = [];
    while (i < ops.length && ops[i]!.kind !== "equal") {
      const cur = ops[i]!;
      if (cur.kind === "remove") removes.push(cur);
      else if (cur.kind === "add") adds.push(cur);
      i++;
    }
    const pairs = Math.max(removes.length, adds.length);
    for (let k = 0; k < pairs; k++) {
      const r = removes[k];
      const a = adds[k];
      rows.push({
        left: r ? { line: r.oldLine, text: r.text, kind: "remove" } : undefined,
        right: a ? { line: a.newLine, text: a.text, kind: "add" } : undefined,
      });
    }
  }
  return rows;
}

type RevisionWithBody = RevisionItem & { content?: string };

export function HistoryDialog({
  open,
  onOpenChange,
  notePath,
  currentContent,
  currentHash,
  hasUnsavedChanges = false,
  onRestored,
  onFetchRevisionContent,
}: HistoryDialogProps) {
  const [revisions, setRevisions] = React.useState<RevisionWithBody[]>([]);
  const [selectedId, setSelectedId] = React.useState<number | null>(null);
  const [selectedContent, setSelectedContent] = React.useState<string | null>(null);
  const [loadingList, setLoadingList] = React.useState(false);
  const [loadingBody, setLoadingBody] = React.useState(false);
  const [restoring, setRestoring] = React.useState(false);
  const [confirmingRestore, setConfirmingRestore] = React.useState(false);
  const [diffMode, setDiffMode] = React.useState<"unified" | "side">("unified");
  const [error, setError] = React.useState("");

  const loadRevisions = React.useCallback(async () => {
    if (!notePath) return;
    setLoadingList(true);
    setError("");
    try {
      const items = (await getRevisions(notePath)) as RevisionWithBody[];
      setRevisions(items);
      setSelectedId((prev) => {
        if (prev && items.some((item) => item.id === prev)) return prev;
        return items[0]?.id ?? null;
      });
    } catch (err) {
      setRevisions([]);
      setSelectedId(null);
      setError(err instanceof Error ? err.message : "Could not load revision history.");
    } finally {
      setLoadingList(false);
    }
  }, [notePath]);

  React.useEffect(() => {
    if (open) {
      setConfirmingRestore(false);
      setSelectedContent(null);
      void loadRevisions();
    }
  }, [open, loadRevisions]);

  const selectedRevision = React.useMemo(
    () => revisions.find((item) => item.id === selectedId) ?? null,
    [revisions, selectedId],
  );

  React.useEffect(() => {
    if (!open || !selectedRevision) {
      setSelectedContent(null);
      return;
    }
    setConfirmingRestore(false);
    if (typeof selectedRevision.content === "string") {
      setSelectedContent(selectedRevision.content);
      return;
    }
    if (!onFetchRevisionContent) {
      setSelectedContent(null);
      return;
    }
    let cancelled = false;
    setLoadingBody(true);
    onFetchRevisionContent(selectedRevision)
      .then((text) => {
        if (!cancelled) setSelectedContent(text);
      })
      .catch((err) => {
        if (!cancelled) {
          setSelectedContent(null);
          setError(err instanceof Error ? err.message : "Failed to load revision body.");
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingBody(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, selectedRevision, onFetchRevisionContent]);

  const diff = React.useMemo(() => {
    if (selectedContent === null) return null;
    return computeLineDiff(selectedContent, currentContent);
  }, [selectedContent, currentContent]);

  const sideRows = React.useMemo(() => (diff ? toSideBySide(diff.ops) : []), [diff]);

  const handleRestore = async () => {
    if (!selectedRevision || restoring) return;
    setRestoring(true);
    setError("");
    try {
      const updated = await restoreRevision(notePath, selectedRevision.id);
      toast.success(`Restored revision #${selectedRevision.id}.`);
      setConfirmingRestore(false);
      onRestored(updated);
      onOpenChange(false);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to restore revision.";
      setError(msg);
      toast.error(msg);
    } finally {
      setRestoring(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !restoring && onOpenChange(next)}>
      <DialogContent className="flex h-[82dvh] max-w-5xl flex-col">
        <DialogHeader>
          <DialogTitle className="inline-flex items-center gap-2">
            <History className="h-4 w-4 text-[var(--brass)]" />
            Revision History
          </DialogTitle>
          <DialogDescription className="truncate font-mono text-[11px]">
            {notePath || "No active note"}
          </DialogDescription>
        </DialogHeader>

        <div className="grid min-h-0 flex-1 grid-cols-1 divide-y divide-[var(--line)] md:grid-cols-[260px_1fr] md:divide-x md:divide-y-0">
          <div className="flex min-h-0 flex-col bg-[var(--paper)]">
            <div className="flex items-center justify-between border-b border-[var(--line)] px-3 py-2 text-[11px]">
              <span className="text-[var(--muted-foreground)]">
                {revisions.length} revision{revisions.length === 1 ? "" : "s"}
              </span>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => void loadRevisions()}
                disabled={loadingList || restoring}
                className="h-6 px-2 text-[11px]"
              >
                <RefreshCw className={cn("h-3 w-3", loadingList && "animate-spin")} />
                Refresh
              </Button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">
              {loadingList && revisions.length === 0 ? (
                <div className="flex items-center justify-center gap-2 py-8 text-xs text-[var(--muted-foreground)]">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  Loading...
                </div>
              ) : revisions.length === 0 ? (
                <div className="px-3 py-8 text-center text-xs text-[var(--muted-foreground)]">
                  No revisions recorded for this note.
                </div>
              ) : (
                <ul className="divide-y divide-[var(--line)]">
                  {revisions.map((rev) => {
                    const isSelected = rev.id === selectedId;
                    const matchesCurrent = Boolean(currentHash && rev.contentHash === currentHash);
                    return (
                      <li key={rev.id}>
                        <button
                          type="button"
                          onClick={() => setSelectedId(rev.id)}
                          className={cn(
                            "flex w-full flex-col gap-1 px-3 py-2.5 text-left transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--ring)]",
                            isSelected && "bg-[var(--brass-soft)]",
                          )}
                        >
                          <div className="flex items-center justify-between gap-1.5">
                            <span className="text-xs font-medium text-[var(--ink)]">
                              {formatRelativeDate(rev.createdAt)}
                            </span>
                            {matchesCurrent ? (
                              <Badge variant="moss">current</Badge>
                            ) : (
                              <span className="font-mono text-[10px] text-[var(--muted-foreground)]">
                                #{rev.id}
                              </span>
                            )}
                          </div>
                          <span className="text-[11px] text-[var(--muted-foreground)]">
                            {new Date(rev.createdAt).toLocaleString()}
                          </span>
                          <span className="truncate font-mono text-[10px] text-[var(--muted-foreground)]">
                            {rev.contentHash.slice(0, 14)}
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          </div>

          <div className="flex min-h-0 flex-col bg-[var(--paper-raised)]">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] px-3 py-2">
              <div className="text-[11px] text-[var(--muted-foreground)]">
                {selectedRevision ? (
                  <>
                    Revision <span className="font-mono text-[var(--ink)]">#{selectedRevision.id}</span> vs current editor content
                  </>
                ) : (
                  "Select a revision to inspect"
                )}
              </div>
              {selectedContent !== null && (
                <Tabs
                  value={diffMode}
                  onValueChange={(value) => {
                    if (value === "unified" || value === "side") setDiffMode(value);
                  }}
                >
                  <TabsList className="h-7">
                    <TabsTrigger value="unified" className="h-6 gap-1 px-2 text-[11px]">
                      <Rows3 className="h-3 w-3" />
                      Unified
                    </TabsTrigger>
                    <TabsTrigger value="side" className="h-6 gap-1 px-2 text-[11px]">
                      <Columns2 className="h-3 w-3" />
                      Side-by-side
                    </TabsTrigger>
                  </TabsList>
                </Tabs>
              )}
            </div>

            {error && (
              <div
                role="alert"
                className="border-b border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-3 py-2 text-[11px] text-[var(--destructive)]"
              >
                {error}
              </div>
            )}

            <div className="min-h-0 flex-1 overflow-auto p-3 font-mono text-[11px] leading-relaxed">
              {!selectedRevision ? (
                <div className="py-12 text-center font-sans text-xs text-[var(--muted-foreground)]">
                  Select a revision from the left panel to compare and restore.
                </div>
              ) : loadingBody ? (
                <div className="flex items-center justify-center gap-2 py-12 font-sans text-xs text-[var(--muted-foreground)]">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Loading revision snapshot...
                </div>
              ) : selectedContent === null ? (
                <div className="space-y-3 font-sans text-xs">
                  <div className="rounded-sm border border-[var(--line)] bg-[var(--paper)] p-3">
                    <div className="font-medium text-[var(--ink)]">Revision metadata</div>
                    <dl className="mt-2 grid grid-cols-[120px_1fr] gap-y-1.5 text-[11px]">
                      <dt className="text-[var(--muted-foreground)]">Revision ID</dt>
                      <dd className="font-mono text-[var(--ink)]">#{selectedRevision.id}</dd>
                      <dt className="text-[var(--muted-foreground)]">Recorded</dt>
                      <dd className="text-[var(--ink)]">
                        {new Date(selectedRevision.createdAt).toLocaleString()}
                      </dd>
                      <dt className="text-[var(--muted-foreground)]">Snapshot hash</dt>
                      <dd className="break-all font-mono text-[var(--ink)]">
                        {selectedRevision.contentHash}
                      </dd>
                      {currentHash && (
                        <>
                          <dt className="text-[var(--muted-foreground)]">Current hash</dt>
                          <dd className="break-all font-mono text-[var(--ink)]">{currentHash}</dd>
                        </>
                      )}
                    </dl>
                  </div>
                  <p className="text-[11px] leading-relaxed text-[var(--muted-foreground)]">
                    The server revision list endpoint returns timestamps and content hashes without
                    inline snapshot text. Restoring creates a safety snapshot of the current note
                    before replacing it with revision #{selectedRevision.id}.
                  </p>
                  <div className="rounded-sm border border-[var(--line)] bg-[var(--paper)] p-3">
                    <div className="mb-1.5 text-[11px] font-medium text-[var(--muted-foreground)]">
                      Current editor content (preview)
                    </div>
                    <pre className="max-h-64 overflow-auto whitespace-pre-wrap font-mono text-[11px] text-[var(--ink)]">
                      {currentContent}
                    </pre>
                  </div>
                </div>
              ) : diff && diffMode === "unified" ? (
                <div className="overflow-hidden rounded-sm border border-[var(--line)]">
                  {diff.truncated && (
                    <div className="border-b border-[var(--line)] bg-[var(--brass-soft)] px-2.5 py-1 font-sans text-[10px] text-[var(--ink)]">
                      Large file fallback: showing positional line comparison.
                    </div>
                  )}
                  <table className="w-full border-collapse">
                    <tbody>
                      {diff.ops.map((op, index) => (
                        <tr
                          key={index}
                          className={cn(
                            op.kind === "add" && "bg-[var(--moss-soft)]",
                            op.kind === "remove" && "bg-[var(--destructive)]/12",
                          )}
                        >
                          <td className="w-10 select-none px-2 text-right text-[10px] text-[var(--muted-foreground)]">
                            {op.kind !== "add" ? op.oldLine : ""}
                          </td>
                          <td className="w-10 select-none px-2 text-right text-[10px] text-[var(--muted-foreground)]">
                            {op.kind !== "remove" ? op.newLine : ""}
                          </td>
                          <td className="w-5 select-none text-center">
                            {op.kind === "add" ? "+" : op.kind === "remove" ? "-" : " "}
                          </td>
                          <td className="whitespace-pre-wrap break-words pr-2">{op.text || " "}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <div className="overflow-hidden rounded-sm border border-[var(--line)]">
                  {diff?.truncated && (
                    <div className="border-b border-[var(--line)] bg-[var(--brass-soft)] px-2.5 py-1 font-sans text-[10px] text-[var(--ink)]">
                      Large file fallback: showing positional line comparison.
                    </div>
                  )}
                  <table className="w-full table-fixed border-collapse">
                    <thead className="border-b border-[var(--line)] bg-[var(--paper)] font-sans text-[10px] text-[var(--muted-foreground)]">
                      <tr>
                        <th className="w-10 px-1.5 py-1 text-right">#</th>
                        <th className="px-2 py-1 text-left">Revision #{selectedRevision.id}</th>
                        <th className="w-10 border-l border-[var(--line)] px-1.5 py-1 text-right">#</th>
                        <th className="px-2 py-1 text-left">Current editor</th>
                      </tr>
                    </thead>
                    <tbody>
                      {sideRows.map((row, index) => (
                        <tr key={index} className="align-top">
                          <td
                            className={cn(
                              "select-none px-1.5 text-right text-[10px] text-[var(--muted-foreground)]",
                              row.left?.kind === "remove" && "bg-[var(--destructive)]/12",
                            )}
                          >
                            {row.left?.line ?? ""}
                          </td>
                          <td
                            className={cn(
                              "whitespace-pre-wrap break-words px-2",
                              row.left?.kind === "remove" && "bg-[var(--destructive)]/12",
                            )}
                          >
                            {row.left?.text ?? ""}
                          </td>
                          <td
                            className={cn(
                              "select-none border-l border-[var(--line)] px-1.5 text-right text-[10px] text-[var(--muted-foreground)]",
                              row.right?.kind === "add" && "bg-[var(--moss-soft)]",
                            )}
                          >
                            {row.right?.line ?? ""}
                          </td>
                          <td
                            className={cn(
                              "whitespace-pre-wrap break-words px-2",
                              row.right?.kind === "add" && "bg-[var(--moss-soft)]",
                            )}
                          >
                            {row.right?.text ?? ""}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        </div>

        <DialogFooter className="justify-between">
          <Button variant="outline" size="sm" disabled={restoring} onClick={() => onOpenChange(false)}>
            Close
          </Button>
          <div className="flex flex-wrap items-center gap-2">
            {selectedRevision && confirmingRestore ? (
              <>
                <span className="text-[11px] text-[var(--muted-foreground)]">
                  {hasUnsavedChanges
                    ? `Unsaved changes will be lost. Replace note with revision #${selectedRevision.id}?`
                    : `Replace current note with revision #${selectedRevision.id}?`}
                </span>
                <Button variant="ghost" size="sm" disabled={restoring} onClick={() => setConfirmingRestore(false)}>
                  Cancel
                </Button>
                <Button variant="destructive" size="sm" disabled={restoring} onClick={() => void handleRestore()}>
                  {restoring ? "Restoring..." : "Confirm restore"}
                </Button>
              </>
            ) : (
              <Button
                size="sm"
                disabled={!selectedRevision || restoring}
                onClick={() => setConfirmingRestore(true)}
              >
                Restore this revision
              </Button>
            )}
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
