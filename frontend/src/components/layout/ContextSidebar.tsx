"use client";

import * as React from "react";
import {
  ArrowUpRight,
  Clock,
  History,
  List,
  PanelRightClose,
  Tag,
} from "lucide-react";
import type { DocumentHeading, NoteResponse } from "@/lib/types";
import { cn, formatRelativeDate } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";

export interface ContextSidebarProps {
  open: boolean;
  note: NoteResponse | null;
  onClose?: () => void;
  onOpenNote: (path: string) => void;
  onSelectHeading?: (heading: DocumentHeading, index: number) => void;
  onOpenHistory: () => void;
  onSelectTag?: (tag: string) => void;
  className?: string;
}

function formatFullDate(value: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return value;
  return date.toLocaleString();
}

export function ContextSidebar({
  open,
  note,
  onClose,
  onOpenNote,
  onSelectHeading,
  onOpenHistory,
  onSelectTag,
  className,
}: ContextSidebarProps) {
  if (!open) {
    return null;
  }

  const summary = note
    ? note.summaryShort?.trim() || note.summary?.trim() || note.description?.trim() || ""
    : "";
  const detailSummary =
    note?.summaryDetail?.trim() && note.summaryDetail.trim() !== summary
      ? note.summaryDetail.trim()
      : "";
  const headings = note?.headings ?? [];
  const backlinks = note?.backlinks ?? [];
  const tags = note?.tags ?? [];

  return (
    <aside
      aria-label="Document details"
      className={cn(
        "hidden h-full w-72 shrink-0 flex-col overflow-hidden border-l border-[var(--line)] bg-[var(--paper)] lg:flex",
        className,
      )}
    >
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-[var(--line)] px-3">
        <span className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]">
          Details
        </span>
        {onClose && (
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={onClose}
            aria-label="Close details pane"
            className="h-7 w-7 text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)]"
          >
            <PanelRightClose className="h-3.5 w-3.5" />
          </Button>
        )}
      </div>

      {!note ? (
        <div className="flex flex-1 items-center justify-center p-6 text-center text-xs text-[var(--muted-foreground)]">
          Open a note to inspect its summary, outline, backlinks, and properties.
        </div>
      ) : (
        <ScrollArea className="min-h-0 min-w-0 flex-1">
          <div className="flex w-full min-w-0 flex-col gap-4 overflow-hidden p-3.5 text-xs">
            <section aria-labelledby="ctx-summary-heading" className="flex min-w-0 flex-col gap-1.5">
              <h2
                id="ctx-summary-heading"
                className="text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                Summary
              </h2>
              {summary ? (
                <p className="font-reading min-w-0 break-words text-[13px] leading-relaxed text-[var(--ink)]/90 [overflow-wrap:anywhere]">
                  {summary}
                </p>
              ) : (
                <p className="text-[var(--muted-foreground)]">No summary available yet.</p>
              )}
            </section>

            {detailSummary && (
              <>
                <Separator />
                <section aria-labelledby="ctx-detail-heading" className="flex min-w-0 flex-col gap-1.5">
                  <h2
                    id="ctx-detail-heading"
                    className="text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
                  >
                    Detail summary
                  </h2>
                  <p className="min-w-0 break-words text-[12px] leading-relaxed text-[var(--muted-foreground)] [overflow-wrap:anywhere]">
                    {detailSummary}
                  </p>
                </section>
              </>
            )}

            <Separator />

            <section aria-labelledby="ctx-outline-heading" className="flex flex-col gap-1.5">
              <h2
                id="ctx-outline-heading"
                className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                <List className="h-3 w-3" />
                <span>Outline</span>
              </h2>
              {headings.length === 0 ? (
                <p className="text-[var(--muted-foreground)]">No headings found.</p>
              ) : (
                <ul className="flex flex-col gap-0.5">
                  {headings.map((heading, index) => {
                    const indent = Math.max(0, Math.min(heading.level - 1, 4)) * 10;
                    return (
                      <li key={`${heading.level}-${heading.text}-${index}`}>
                        <button
                          type="button"
                          onClick={() => onSelectHeading?.(heading, index)}
                          style={{ paddingLeft: `${8 + indent}px` }}
                          className="w-full truncate rounded-sm py-1 pr-2 text-left text-[12px] text-[var(--ink)]/85 transition-colors hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                          title={heading.text}
                        >
                          {heading.text}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>

            <Separator />

            <section aria-labelledby="ctx-backlinks-heading" className="flex flex-col gap-1.5">
              <h2
                id="ctx-backlinks-heading"
                className="text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                Backlinks ({backlinks.length})
              </h2>
              {backlinks.length === 0 ? (
                <p className="text-[var(--muted-foreground)]">No notes link here yet.</p>
              ) : (
                <ul className="flex flex-col gap-0.5">
                  {backlinks.map((link) => (
                    <li key={link.path}>
                      <button
                        type="button"
                        onClick={() => onOpenNote(link.path)}
                        title={link.path}
                        className="group flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1 text-left text-[12px] text-[var(--ink)]/90 transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                      >
                        <span className="truncate">{link.title || link.path}</span>
                        <ArrowUpRight className="h-3 w-3 shrink-0 text-[var(--muted-foreground)] opacity-0 transition-opacity group-hover:opacity-100" />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <Separator />

            <section aria-labelledby="ctx-props-heading" className="flex flex-col gap-2">
              <h2
                id="ctx-props-heading"
                className="text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                Properties
              </h2>
              <dl className="grid grid-cols-[64px_minmax(0,1fr)] gap-x-2 gap-y-1.5 text-[11px]">
                <dt className="text-[var(--muted-foreground)]">Format</dt>
                <dd className="text-[var(--ink)]">
                  {note.isMarkdown ? "Markdown" : "HTML"}
                </dd>

                <dt className="text-[var(--muted-foreground)]">Type</dt>
                <dd className="text-[var(--ink)]">{note.type || "note"}</dd>

                <dt className="inline-flex items-center gap-1 text-[var(--muted-foreground)]">
                  <Clock className="h-3 w-3" />
                  <span>Updated</span>
                </dt>
                <dd
                  className="text-[var(--ink)]"
                  title={formatFullDate(note.updatedAt)}
                >
                  {formatRelativeDate(note.updatedAt) || "Unknown"}
                </dd>

                <dt className="text-[var(--muted-foreground)]">Path</dt>
                <dd
                  className="truncate font-mono text-[10px] text-[var(--muted-foreground)]"
                  title={note.path}
                >
                  {note.path}
                </dd>
              </dl>
            </section>

            <Separator />

            <section aria-labelledby="ctx-tags-heading" className="flex flex-col gap-1.5">
              <h2
                id="ctx-tags-heading"
                className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                <Tag className="h-3 w-3" />
                <span>Tags</span>
              </h2>
              {tags.length === 0 ? (
                <p className="text-[var(--muted-foreground)]">No tags</p>
              ) : (
                <div className="flex flex-wrap gap-1">
                  {tags.map((tag) =>
                    onSelectTag ? (
                      <button
                        key={tag}
                        type="button"
                        onClick={() => onSelectTag(tag)}
                        className="rounded-sm focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                      >
                        <Badge
                          variant="brass"
                          className="cursor-pointer hover:opacity-85"
                        >
                          #{tag}
                        </Badge>
                      </button>
                    ) : (
                      <Badge key={tag} variant="brass">
                        #{tag}
                      </Badge>
                    ),
                  )}
                </div>
              )}
            </section>

            <Separator />

            <Button
              variant="outline"
              size="sm"
              onClick={onOpenHistory}
              className="w-full justify-center gap-1.5 border-[var(--line-strong)] bg-[var(--paper-raised)]"
            >
              <History className="h-3.5 w-3.5" />
              <span>Version history</span>
            </Button>
          </div>
        </ScrollArea>
      )}
    </aside>
  );
}
