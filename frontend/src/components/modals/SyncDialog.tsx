"use client";

import * as React from "react";
import {
  AlertTriangle,
  ArrowDownToLine,
  ArrowLeftRight,
  ArrowUpFromLine,
  Eye,
  GitBranch,
  Loader2,
  RefreshCw,
} from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import {
  getObsidianStatus,
  runObsidianGit,
  runObsidianSync,
  saveObsidianConfig,
} from "@/lib/api";
import type { GitRepoStatus, ObsidianStatus, ObsidianSyncReport } from "@/lib/types";
import { formatRelativeDate } from "@/lib/utils";

export interface SyncDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSynced?: () => void;
}

interface GitCardProps {
  title: string;
  target: "obsidian" | "vault";
  status?: GitRepoStatus;
  busy: boolean;
  disabled?: boolean;
  onAction: (target: "obsidian" | "vault", action: "init" | "pull" | "commit" | "push", message?: string) => Promise<boolean>;
}

function GitRepoCard({ title, target, status, busy, disabled = false, onAction }: GitCardProps) {
  const [commitMessage, setCommitMessage] = React.useState("");

  const available = status?.gitAvailable ?? false;
  const isRepo = status?.isRepo ?? false;
  const controlsDisabled = busy || disabled || !available;

  return (
    <div className="flex flex-col gap-2.5 rounded-md border border-[var(--line)] bg-[var(--paper)] p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--ink)]">
          <GitBranch className="h-3.5 w-3.5 text-[var(--brass)]" />
          {title}
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {!available ? (
            <Badge variant="destructive">git unavailable</Badge>
          ) : !isRepo ? (
            <Badge variant="secondary">not initialized</Badge>
          ) : (
            <>
              <Badge variant="outline">{status?.branch || "detached"}</Badge>
              <Badge variant={status?.dirty ? "brass" : "moss"}>
                {status?.dirty ? `${status.changes} dirty` : "clean"}
              </Badge>
              {(status?.ahead ?? 0) > 0 && <Badge variant="secondary">+{status?.ahead}</Badge>}
              {(status?.behind ?? 0) > 0 && <Badge variant="secondary">-{status?.behind}</Badge>}
            </>
          )}
        </div>
      </div>

      {status?.remote && (
        <div className="truncate font-mono text-[10px] text-[var(--muted-foreground)]">
          Remote: {status.remote}
        </div>
      )}

      {status?.error && (
        <p className="rounded-sm border border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-2 py-1 text-[11px] text-[var(--destructive)]">
          {status.error}
        </p>
      )}

      {isRepo && (
        <Input
          value={commitMessage}
          maxLength={200}
          disabled={controlsDisabled}
          onChange={(event) => setCommitMessage(event.target.value)}
          placeholder="Commit message (max 200 chars)"
          aria-label={`${title} commit message`}
          className="h-7 text-[11px]"
        />
      )}

      <div className="flex flex-wrap items-center gap-1.5">
        <Button
          variant="outline"
          size="sm"
          disabled={controlsDisabled || isRepo}
          onClick={() => onAction(target, "init")}
        >
          Init
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={controlsDisabled || !isRepo}
          onClick={() => onAction(target, "pull")}
        >
          Pull
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={controlsDisabled || !isRepo}
          onClick={() => {
            void onAction(target, "commit", commitMessage.trim() || undefined).then((ok) => {
              if (ok) setCommitMessage("");
            });
          }}
        >
          Commit
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={controlsDisabled || !isRepo}
          onClick={() => onAction(target, "push")}
        >
          Push
        </Button>
      </div>
    </div>
  );
}

export function SyncDialog({ open, onOpenChange, onSynced }: SyncDialogProps) {
  const [status, setStatus] = React.useState<ObsidianStatus | null>(null);
  const [obsidianPath, setObsidianPath] = React.useState("");
  const [syncAssets, setSyncAssets] = React.useState(true);
  const [report, setReport] = React.useState<ObsidianSyncReport | null>(null);
  const [gitOutput, setGitOutput] = React.useState<string>("");
  const [error, setError] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const refreshStatus = React.useCallback(async () => {
    const next = await getObsidianStatus();
    setStatus(next);
    setObsidianPath(next.obsidianVaultPath ?? "");
    setSyncAssets(Boolean(next.syncAssets));
    return next;
  }, []);

  React.useEffect(() => {
    if (!open) return;
    setError("");
    setGitOutput("");
    setBusy(true);
    void refreshStatus()
      .catch((err) => {
        setError(err instanceof Error ? err.message : "Failed to load sync status.");
      })
      .finally(() => {
        setBusy(false);
      });
  }, [open, refreshStatus]);

  const runWithRefresh = React.useCallback(
    async (task: () => Promise<void>): Promise<boolean> => {
      if (busy) return false;
      setBusy(true);
      setError("");
      let succeeded = false;
      try {
        await task();
        succeeded = true;
      } catch (err) {
        const msg = err instanceof Error ? err.message : "Operation failed.";
        setError(msg);
        toast.error(msg);
      } finally {
        try {
          await refreshStatus();
        } catch {
          // Keep original error visible if refresh also fails.
        } finally {
          setBusy(false);
        }
      }
      return succeeded;
    },
    [busy, refreshStatus],
  );

  const handleSaveConfig = () => {
    void runWithRefresh(async () => {
      await saveObsidianConfig({
        obsidianVaultPath: obsidianPath.trim(),
        syncAssets,
      });
      toast.success("Saved Obsidian sync configuration.");
    });
  };

  const handleSync = (mode: "import" | "export" | "sync", dryRun = false) => {
    void runWithRefresh(async () => {
      const nextReport = await runObsidianSync({ mode, dryRun });
      setReport(nextReport);
      if (dryRun) {
        toast.success("Dry-run preview completed.");
      } else {
        const hasIssues =
          (nextReport.conflicts?.length ?? 0) > 0 || (nextReport.errors?.length ?? 0) > 0;
        if (hasIssues) {
          toast.warning("Sync finished with conflicts or errors.");
        } else {
          toast.success(
            `Sync complete: ${nextReport.imported.length} imported, ${nextReport.exported.length} exported.`,
          );
        }
        onSynced?.();
      }
    });
  };

  const handleGitAction = (
    target: "obsidian" | "vault",
    action: "init" | "pull" | "commit" | "push",
    message?: string,
  ): Promise<boolean> => {
    return runWithRefresh(async () => {
      const result = (await runObsidianGit({ target, action, message })) as {
        output?: string;
        error?: string;
      };
      const out = result.output || result.error || `${target} git ${action} completed.`;
      setGitOutput(out);
      toast.success(`${target === "obsidian" ? "Obsidian" : "SEFIROT"} git ${action} done.`);
      if (action === "pull") onSynced?.();
    });
  };

  const pathInvalid = status !== null && (!status.pathValid || Boolean(status.pathError));

  return (
    <Dialog open={open} onOpenChange={(next) => !busy && onOpenChange(next)}>
      <DialogContent className="flex max-h-[88dvh] max-w-3xl flex-col">
        <DialogHeader>
          <DialogTitle>Obsidian Sync and Git</DialogTitle>
          <DialogDescription>
            Synchronize Markdown notes and assets with an Obsidian vault, and manage Git status
            for both repositories.
          </DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-4 py-3 text-xs">
          <section className="space-y-2.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="obsidian-vault-path">Obsidian vault path</Label>
              <Button
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={() => void runWithRefresh(async () => {})}
                className="h-6 px-2 text-[11px]"
              >
                <RefreshCw className={`h-3 w-3 ${busy ? "animate-spin" : ""}`} />
                Refresh status
              </Button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Input
                id="obsidian-vault-path"
                value={obsidianPath}
                disabled={busy}
                onChange={(event) => setObsidianPath(event.target.value)}
                placeholder="/path/to/obsidian-vault"
                className="min-w-[220px] flex-1 font-mono text-[11px]"
              />
              <Button variant="outline" size="sm" disabled={busy} onClick={handleSaveConfig}>
                Save config
              </Button>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="inline-flex cursor-pointer items-center gap-2 text-[11px] text-[var(--ink)]">
                <Checkbox
                  checked={syncAssets}
                  disabled={busy}
                  onCheckedChange={(checked) => setSyncAssets(checked === true)}
                />
                Sync image and PDF assets
              </label>
              <span className="text-[11px] text-[var(--muted-foreground)]">
                {status?.lastSyncAt
                  ? `Last sync: ${formatRelativeDate(status.lastSyncAt)} (${status.trackedFiles} tracked)`
                  : "Never synced"}
              </span>
            </div>

            {status?.pathError && (
              <p className="inline-flex items-center gap-1.5 text-[11px] text-[var(--destructive)]">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                {status.pathError}
              </p>
            )}
          </section>

          <Separator />

          <section className="space-y-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={busy || pathInvalid}
                onClick={() => handleSync("sync", true)}
              >
                <Eye className="h-3.5 w-3.5" />
                Preview
              </Button>
              <Button
                size="sm"
                disabled={busy || pathInvalid}
                onClick={() => handleSync("sync", false)}
              >
                {busy ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <ArrowLeftRight className="h-3.5 w-3.5" />
                )}
                Two-way sync
              </Button>
              <Button
                variant="secondary"
                size="sm"
                disabled={busy || pathInvalid}
                onClick={() => handleSync("import", false)}
              >
                <ArrowDownToLine className="h-3.5 w-3.5" />
                Import
              </Button>
              <Button
                variant="secondary"
                size="sm"
                disabled={busy || pathInvalid}
                onClick={() => handleSync("export", false)}
              >
                <ArrowUpFromLine className="h-3.5 w-3.5" />
                Export
              </Button>
            </div>

            {error && (
              <div
                role="alert"
                className="rounded-sm border border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-2.5 py-2 text-[11px] text-[var(--destructive)]"
              >
                {error}
              </div>
            )}

            {report && (
              <div className="space-y-2 rounded-md border border-[var(--line)] bg-[var(--paper)] p-3 text-[11px]">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={report.dryRun ? "brass" : "moss"}>
                    {report.dryRun ? `preview (${report.mode})` : report.mode}
                  </Badge>
                  <span className="text-[var(--ink)]">
                    {report.imported.length} imported · {report.exported.length} exported ·{" "}
                    {report.unchanged} unchanged
                  </span>
                </div>

                {report.imported.length > 0 && (
                  <div>
                    <div className="font-medium text-[var(--muted-foreground)]">Imported</div>
                    <ul className="mt-0.5 max-h-24 overflow-y-auto font-mono text-[10px] text-[var(--ink)]">
                      {report.imported.map((item) => (
                        <li key={item}>+ {item}</li>
                      ))}
                    </ul>
                  </div>
                )}

                {report.exported.length > 0 && (
                  <div>
                    <div className="font-medium text-[var(--muted-foreground)]">Exported</div>
                    <ul className="mt-0.5 max-h-24 overflow-y-auto font-mono text-[10px] text-[var(--ink)]">
                      {report.exported.map((item) => (
                        <li key={item}>^ {item}</li>
                      ))}
                    </ul>
                  </div>
                )}

                {report.skippedRawHtml.length > 0 && (
                  <div>
                    <div className="font-medium text-[var(--muted-foreground)]">
                      Skipped raw HTML ({report.skippedRawHtml.length})
                    </div>
                    <ul className="mt-0.5 max-h-20 overflow-y-auto font-mono text-[10px] text-[var(--muted-foreground)]">
                      {report.skippedRawHtml.map((item) => (
                        <li key={item}>{item}</li>
                      ))}
                    </ul>
                  </div>
                )}

                {report.conflicts.length > 0 && (
                  <div className="rounded-sm border border-[var(--brass)]/40 bg-[var(--brass-soft)] p-2">
                    <div className="font-medium text-[var(--ink)]">
                      Conflicts ({report.conflicts.length})
                    </div>
                    <ul className="mt-1 space-y-0.5 font-mono text-[10px] text-[var(--ink)]">
                      {report.conflicts.map((conflict, idx) => (
                        <li key={`${conflict.path}-${idx}`}>
                          {conflict.path}: {conflict.reason}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}

                {report.errors.length > 0 && (
                  <div className="rounded-sm border border-[var(--destructive)]/40 bg-[var(--destructive)]/10 p-2">
                    <div className="font-medium text-[var(--destructive)]">
                      Errors ({report.errors.length})
                    </div>
                    <ul className="mt-1 space-y-0.5 font-mono text-[10px] text-[var(--destructive)]">
                      {report.errors.map((errItem, idx) => (
                        <li key={idx}>{errItem}</li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            )}
          </section>

          <Separator />

          <section className="space-y-2.5">
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <GitRepoCard
                title="Obsidian Vault Git"
                target="obsidian"
                status={status?.obsidianGit}
                busy={busy}
                disabled={pathInvalid}
                onAction={handleGitAction}
              />
              <GitRepoCard
                title="SEFIROT Vault Git"
                target="vault"
                status={status?.vaultGit}
                busy={busy}
                onAction={handleGitAction}
              />
            </div>

            {gitOutput && (
              <pre className="max-h-32 overflow-auto rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 font-mono text-[10px] whitespace-pre-wrap text-[var(--ink)]">
                {gitOutput}
              </pre>
            )}
          </section>
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" disabled={busy} onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
