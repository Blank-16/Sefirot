"use client";

import * as React from "react";
import Image from "next/image";
import {
  AlertTriangle,
  ArrowUpRight,
  Bot,
  Clock,
  FilePlus2,
  Link2Off,
  Network,
  RefreshCw,
  Terminal,
  Unlink2,
} from "lucide-react";
import type { AgentRun, IntegrityReport, RecentNote } from "@/lib/types";
import { cn, formatRelativeDate, withoutExt } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";

export interface HomeDashboardProps {
  recent: RecentNote[];
  agentRuns: AgentRun[];
  integrity: IntegrityReport | null;
  loadingRecent?: boolean;
  loadingAgents?: boolean;
  loadingIntegrity?: boolean;
  onNewNote: () => void;
  onOpenGraph: () => void;
  onOpenTerminal: () => void;
  onOpenNote: (path: string) => void;
  onRefresh?: () => void;
  className?: string;
}

function formatFullTimestamp(value: string | undefined): string {
  if (!value) return "";
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return value;
  return date.toLocaleString();
}

function getAgentStatusVariant(
  status: string,
): "moss" | "brass" | "destructive" | "secondary" {
  const normalized = status.toLowerCase();
  if (normalized === "running" || normalized === "active") return "moss";
  if (normalized === "failed" || normalized === "error") return "destructive";
  if (normalized === "completed" || normalized === "exited" || normalized === "done") {
    return "brass";
  }
  return "secondary";
}

export function HomeDashboard({
  recent,
  agentRuns,
  integrity,
  loadingRecent = false,
  loadingAgents = false,
  loadingIntegrity = false,
  onNewNote,
  onOpenGraph,
  onOpenTerminal,
  onOpenNote,
  onRefresh,
  className,
}: HomeDashboardProps) {
  const brokenLinks = integrity?.brokenLinks ?? [];
  const ambiguousLinks = integrity?.ambiguousLinks ?? [];
  const showOrphans = Boolean(integrity && integrity.notes >= 5);
  const orphans = showOrphans ? integrity?.orphans ?? [] : [];
  const issueCount = brokenLinks.length + ambiguousLinks.length + orphans.length;
  const isRefreshing = loadingRecent || loadingAgents || loadingIntegrity;

  return (
    <ScrollArea className={cn("h-full w-full bg-[var(--paper)]", className)}>
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-8 px-4 py-8 sm:px-6 sm:py-12">
        <section className="flex flex-col items-center rounded-md border border-[var(--line)] bg-[var(--paper-raised)] px-6 py-8 text-center sm:py-10">
          <Image
            src="/brand.svg"
            alt="SEFIROT emblem"
            width={52}
            height={52}
            unoptimized
            className="mb-4 h-12 w-12"
          />
          <p className="text-[11px] font-semibold uppercase tracking-[0.22em] text-[var(--brass)]">
            SEFIROT
          </p>
          <h1 className="mt-1.5 font-reading text-3xl font-normal tracking-tight text-[var(--ink)] sm:text-4xl">
            The Archive
          </h1>
          <p className="mt-2.5 max-w-md text-xs leading-relaxed text-[var(--muted-foreground)] sm:text-sm">
            A calm workspace for linked notes, mathematical thought, research papers, and
            terminal-native agents.
          </p>
          <div className="mt-6 flex flex-wrap items-center justify-center gap-2">
            <Button variant="default" size="lg" onClick={onNewNote}>
              <FilePlus2 className="h-4 w-4" />
              <span>New note</span>
            </Button>
            <Button
              variant="outline"
              size="lg"
              onClick={onOpenGraph}
              className="border-[var(--line-strong)] bg-[var(--paper)]"
            >
              <Network className="h-4 w-4" />
              <span>Explore connections</span>
            </Button>
            <Button
              variant="outline"
              size="lg"
              onClick={onOpenTerminal}
              className="border-[var(--line-strong)] bg-[var(--paper)]"
            >
              <Terminal className="h-4 w-4" />
              <span>Open terminal</span>
            </Button>
          </div>
          {onRefresh && (
            <Button
              variant="ghost"
              size="sm"
              onClick={onRefresh}
              disabled={isRefreshing}
              className="mt-4 text-[var(--muted-foreground)]"
            >
              <RefreshCw className={cn("h-3 w-3", isRefreshing && "animate-spin")} />
              <span>Refresh dashboard</span>
            </Button>
          )}
        </section>

        <div className="grid gap-6 md:grid-cols-2">
          <section
            aria-labelledby="home-recent-heading"
            className="flex flex-col rounded-md border border-[var(--line)] bg-[var(--paper-raised)]"
          >
            <header className="flex items-center justify-between border-b border-[var(--line)] px-4 py-3">
              <h2
                id="home-recent-heading"
                className="inline-flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                <Clock className="h-3.5 w-3.5 text-[var(--brass)]" />
                <span>Recently updated</span>
              </h2>
              <span className="text-[11px] text-[var(--muted-foreground)]">
                {recent.length}
              </span>
            </header>

            <div className="flex flex-col divide-y divide-[var(--line)]">
              {loadingRecent && recent.length === 0 ? (
                <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
                  Loading recent notes...
                </div>
              ) : recent.length === 0 ? (
                <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
                  No notes updated yet. Create your first note to start building the archive.
                </div>
              ) : (
                recent.map((note) => (
                  <button
                    key={note.path}
                    type="button"
                    onClick={() => onOpenNote(note.path)}
                    className="group flex flex-col gap-1 px-4 py-3 text-left transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-[var(--ring)]"
                  >
                    <div className="flex items-start justify-between gap-2">
                      <span className="min-w-0 truncate text-sm font-medium text-[var(--ink)]">
                        {note.title?.trim() || withoutExt(note.path)}
                      </span>
                      <span
                        title={formatFullTimestamp(note.updatedAt)}
                        className="shrink-0 text-[11px] text-[var(--muted-foreground)]"
                      >
                        {formatRelativeDate(note.updatedAt)}
                      </span>
                    </div>
                    {note.summary?.trim() && (
                      <p className="line-clamp-2 text-xs leading-relaxed text-[var(--muted-foreground)]">
                        {note.summary.trim()}
                      </p>
                    )}
                    <span className="inline-flex items-center gap-1 truncate font-mono text-[10px] text-[var(--muted-foreground)]">
                      <span className="truncate">{note.path}</span>
                      <ArrowUpRight className="h-3 w-3 shrink-0 opacity-0 transition-opacity group-hover:opacity-100" />
                    </span>
                  </button>
                ))
              )}
            </div>
          </section>

          <section
            aria-labelledby="home-agents-heading"
            className="flex flex-col rounded-md border border-[var(--line)] bg-[var(--paper-raised)]"
          >
            <header className="flex items-center justify-between border-b border-[var(--line)] px-4 py-3">
              <h2
                id="home-agents-heading"
                className="inline-flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
              >
                <Bot className="h-3.5 w-3.5 text-[var(--brass)]" />
                <span>Agent activity</span>
              </h2>
              <span className="text-[11px] text-[var(--muted-foreground)]">
                {agentRuns.length}
              </span>
            </header>

            <div className="flex flex-col divide-y divide-[var(--line)]">
              {loadingAgents && agentRuns.length === 0 ? (
                <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
                  Loading agent activity...
                </div>
              ) : agentRuns.length === 0 ? (
                <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
                  No agent sessions recorded yet. Open the terminal to launch a profile.
                </div>
              ) : (
                agentRuns.map((run) => (
                  <div
                    key={run.id}
                    className="flex flex-col gap-1 px-4 py-3 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-[var(--ink)]">
                        {run.profile}
                      </span>
                      <Badge variant={getAgentStatusVariant(run.status)}>
                        {run.status}
                        {run.endedAt && Number.isFinite(run.exitCode)
                          ? ` (${run.exitCode})`
                          : ""}
                      </Badge>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--muted-foreground)]">
                      <span
                        className="truncate font-mono text-[10px]"
                        title={run.workingDirectory}
                      >
                        {run.workingDirectory || "."}
                      </span>
                      <span
                        className="shrink-0"
                        title={formatFullTimestamp(run.startedAt)}
                      >
                        {formatRelativeDate(run.startedAt)}
                      </span>
                    </div>
                  </div>
                ))
              )}
            </div>
          </section>
        </div>

        <section
          aria-labelledby="home-attention-heading"
          className="flex flex-col rounded-md border border-[var(--line)] bg-[var(--paper-raised)]"
        >
          <header className="flex items-center justify-between border-b border-[var(--line)] px-4 py-3">
            <h2
              id="home-attention-heading"
              className="inline-flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--muted-foreground)]"
            >
              <AlertTriangle className="h-3.5 w-3.5 text-[var(--brass)]" />
              <span>Needs attention</span>
            </h2>
            {integrity && (
              <span className="text-[11px] text-[var(--muted-foreground)]">
                {issueCount === 0
                  ? `${integrity.notes} notes checked`
                  : `${issueCount} ${issueCount === 1 ? "issue" : "issues"}`}
              </span>
            )}
          </header>

          {loadingIntegrity && !integrity ? (
            <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
              Checking archive integrity...
            </div>
          ) : !integrity ? (
            <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
              Integrity report unavailable.
            </div>
          ) : issueCount === 0 ? (
            <div className="px-4 py-6 text-xs text-[var(--muted-foreground)]">
              All clear. No broken or ambiguous links
              {showOrphans ? " or unlinked notes" : ""} found across {integrity.notes} notes.
            </div>
          ) : (
            <div className="grid gap-4 p-4 sm:grid-cols-2 lg:grid-cols-3">
              {brokenLinks.length > 0 && (
                <div className="flex flex-col gap-2">
                  <h3 className="inline-flex items-center gap-1.5 text-[11px] font-semibold text-[var(--ink)]">
                    <Link2Off className="h-3.5 w-3.5 text-[var(--destructive)]" />
                    <span>Broken links ({brokenLinks.length})</span>
                  </h3>
                  <ul className="flex flex-col gap-1">
                    {brokenLinks.slice(0, 8).map((item, idx) => (
                      <li key={`${item.source}-${item.target}-${idx}`}>
                        <button
                          type="button"
                          onClick={() => onOpenNote(item.source)}
                          className="w-full truncate rounded-sm border border-[var(--line)] bg-[var(--paper)] px-2.5 py-1.5 text-left text-[11px] transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                          title={`${item.source} -> ${item.target}`}
                        >
                          <span className="font-medium text-[var(--ink)]">
                            {withoutExt(item.source)}
                          </span>
                          <span className="mx-1 text-[var(--muted-foreground)]">{"->"}</span>
                          <span className="text-[var(--destructive)]">{item.target}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {ambiguousLinks.length > 0 && (
                <div className="flex flex-col gap-2">
                  <h3 className="inline-flex items-center gap-1.5 text-[11px] font-semibold text-[var(--ink)]">
                    <AlertTriangle className="h-3.5 w-3.5 text-[var(--brass)]" />
                    <span>Ambiguous links ({ambiguousLinks.length})</span>
                  </h3>
                  <ul className="flex flex-col gap-1">
                    {ambiguousLinks.slice(0, 8).map((item, idx) => (
                      <li key={`${item.source}-${item.target}-${idx}`}>
                        <button
                          type="button"
                          onClick={() => onOpenNote(item.source)}
                          className="w-full truncate rounded-sm border border-[var(--line)] bg-[var(--paper)] px-2.5 py-1.5 text-left text-[11px] transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                          title={`${item.source} -> ${item.target} (${item.candidates.join(", ")})`}
                        >
                          <span className="font-medium text-[var(--ink)]">
                            {withoutExt(item.source)}
                          </span>
                          <span className="mx-1 text-[var(--muted-foreground)]">{"->"}</span>
                          <span className="text-[var(--brass)]">{item.target}</span>
                          <span className="ml-1 text-[var(--muted-foreground)]">
                            ({item.candidates.length})
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {showOrphans && orphans.length > 0 && (
                <div className="flex flex-col gap-2">
                  <h3 className="inline-flex items-center gap-1.5 text-[11px] font-semibold text-[var(--ink)]">
                    <Unlink2 className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    <span>Unlinked notes ({orphans.length})</span>
                  </h3>
                  <ul className="flex flex-col gap-1">
                    {orphans.slice(0, 8).map((path) => (
                      <li key={path}>
                        <button
                          type="button"
                          onClick={() => onOpenNote(path)}
                          className="w-full truncate rounded-sm border border-[var(--line)] bg-[var(--paper)] px-2.5 py-1.5 text-left text-[11px] text-[var(--ink)] transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
                          title={path}
                        >
                          {withoutExt(path)}
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          )}
        </section>
      </div>
    </ScrollArea>
  );
}
