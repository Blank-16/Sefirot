"use client";

import * as React from "react";
import { AlertTriangle } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

export interface ConflictDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  notePath: string;
  message?: string;
  busy?: boolean;
  onKeepBoth: () => void | Promise<void>;
  onReloadFromDisk: () => void | Promise<void>;
  onOverwrite: () => void | Promise<void>;
}

export function ConflictDialog({
  open,
  onOpenChange,
  notePath,
  message,
  busy = false,
  onKeepBoth,
  onReloadFromDisk,
  onOverwrite,
}: ConflictDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!busy) onOpenChange(next);
      }}
    >
      <DialogContent
        hideClose={busy}
        onEscapeKeyDown={(event) => {
          if (busy) event.preventDefault();
        }}
        onPointerDownOutside={(event) => {
          if (busy) event.preventDefault();
        }}
        className="max-w-md"
      >
        <DialogHeader>
          <DialogTitle className="inline-flex items-center gap-2 text-[var(--ink)]">
            <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--brass)]" />
            External edit detected
          </DialogTitle>
          <DialogDescription>
            This note changed on disk after you opened it. Choose how to reconcile your local
            edits with the version on disk.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-2 px-4 py-3 text-xs">
          <div className="rounded-sm border border-[var(--line)] bg-[var(--paper)] px-2.5 py-2 font-mono text-[11px] break-all text-[var(--ink)]">
            {notePath}
          </div>
          {message && (
            <p className="text-[11px] leading-relaxed text-[var(--muted-foreground)]">{message}</p>
          )}
        </div>

        <DialogFooter className="justify-between gap-2">
          <Button variant="outline" size="sm" disabled={busy} onClick={onReloadFromDisk}>
            Reload from disk
          </Button>
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="secondary" size="sm" disabled={busy} onClick={onKeepBoth}>
              Keep both
            </Button>
            <Button variant="destructive" size="sm" disabled={busy} onClick={onOverwrite}>
              Overwrite external version
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
