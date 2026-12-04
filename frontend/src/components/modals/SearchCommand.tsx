"use client";

import * as React from "react";
import { FileText, Loader2, Search, Sparkles } from "lucide-react";
import {
  getSemanticStatus,
  hybridSearch,
  searchNotes,
  semanticSearch,
} from "@/lib/api";
import type { SemanticStatus } from "@/lib/types";
import { cn, formatRelativeDate, withoutExt } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

export type SearchMode = "lexical" | "semantic" | "hybrid";

export interface SearchCommandProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSelectNote: (path: string) => void;
  initialQuery?: string;
  initialMode?: SearchMode;
}

interface NormalizedSearchItem {
  path: string;
  title: string;
  snippet: string;
  updatedAt?: string;
  similarity?: number;
  score?: number;
}

const DEBOUNCE_MS = 180;

function renderSafeSnippet(raw: string): React.ReactNode {
  if (!raw) return null;
  const parts = raw.split(/(<\/?mark>)/gi);
  const nodes: React.ReactNode[] = [];
  let markDepth = 0;

  for (let i = 0; i < parts.length; i += 1) {
    const part = parts[i];
    if (!part) continue;
    const lower = part.toLowerCase();
    if (lower === "<mark>") {
      markDepth += 1;
      continue;
    }
    if (lower === "</mark>") {
      markDepth = Math.max(0, markDepth - 1);
      continue;
    }
    if (markDepth > 0) {
      nodes.push(
        <mark
          key={i}
          className="rounded-[2px] bg-[var(--brass-soft)] px-0.5 text-[var(--ink)]"
        >
          {part}
        </mark>,
      );
    } else {
      nodes.push(<React.Fragment key={i}>{part}</React.Fragment>);
    }
  }

  return nodes;
}

function formatSimilarity(value: number | undefined): string | null {
  if (typeof value !== "number" || !Number.isFinite(value)) return null;
  return `${Math.round(value * 100)}%`;
}

function formatSemanticStatusLine(status: SemanticStatus | null, error: string): string {
  if (error) return `Semantic status unavailable: ${error}`;
  if (!status) return "Checking semantic index...";
  if (!status.enabled) {
    return status.error
      ? `Semantic search disabled: ${status.error}`
      : "Semantic search is disabled";
  }
  const parts = [`${status.indexed} indexed`];
  if (status.pending > 0) parts.push(`${status.pending} pending`);
  const label = status.model || status.provider || "ready";
  return `Semantic (${label}): ${parts.join(", ")}`;
}

export function SearchCommand({
  open,
  onOpenChange,
  onSelectNote,
  initialQuery = "",
  initialMode = "lexical",
}: SearchCommandProps) {
  const [query, setQuery] = React.useState(initialQuery);
  const [mode, setMode] = React.useState<SearchMode>(initialMode);
  const [results, setResults] = React.useState<NormalizedSearchItem[]>([]);
  const [activeIndex, setActiveIndex] = React.useState(0);
  const [loading, setLoading] = React.useState(false);
  const [debouncing, setDebouncing] = React.useState(false);
  const [searchError, setSearchError] = React.useState("");
  const [hybridNote, setHybridNote] = React.useState("");
  const [semanticStatus, setSemanticStatus] = React.useState<SemanticStatus | null>(null);
  const [semanticStatusError, setSemanticStatusError] = React.useState("");

  const inputRef = React.useRef<HTMLInputElement | null>(null);
  const activeAbortRef = React.useRef<AbortController | null>(null);
  const optionRefs = React.useRef<Array<HTMLButtonElement | null>>([]);
  const requestSeqRef = React.useRef(0);

  React.useEffect(() => {
    if (!open) {
      activeAbortRef.current?.abort();
      activeAbortRef.current = null;
      return;
    }

    setQuery(initialQuery);
    setMode(initialMode);
    setActiveIndex(0);
    setSearchError("");
    setHybridNote("");

    const timer = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 0);

    const statusController = new AbortController();
    setSemanticStatusError("");
    getSemanticStatus(statusController.signal)
      .then((status) => {
        if (!statusController.signal.aborted) {
          setSemanticStatus(status);
        }
      })
      .catch((error: unknown) => {
        if (statusController.signal.aborted) return;
        const message =
          error instanceof Error ? error.message : "Could not load semantic status";
        setSemanticStatusError(message);
      });

    return () => {
      window.clearTimeout(timer);
      statusController.abort();
    };
  }, [open, initialQuery, initialMode]);

  React.useEffect(() => {
    if (!open) return;

    activeAbortRef.current?.abort();
    activeAbortRef.current = null;
    requestSeqRef.current += 1;
    const seq = requestSeqRef.current;

    const trimmed = query.trim();
    setResults([]);
    setActiveIndex(0);
    setSearchError("");
    setHybridNote("");

    if (!trimmed) {
      setDebouncing(false);
      setLoading(false);
      return;
    }

    setDebouncing(true);
    setLoading(true);

    const debounceTimer = window.setTimeout(() => {
      const controller = new AbortController();
      activeAbortRef.current = controller;
      setDebouncing(false);

      const run = async () => {
        try {
          if (mode === "lexical") {
            const items = await searchNotes(trimmed, controller.signal);
            if (controller.signal.aborted || seq !== requestSeqRef.current) return;
            setResults(
              items.map((item) => ({
                path: item.path,
                title: item.title || withoutExt(item.path),
                snippet: item.snippet || "",
                updatedAt: item.updatedAt,
              })),
            );
          } else if (mode === "semantic") {
            const response = await semanticSearch(trimmed, controller.signal);
            if (controller.signal.aborted || seq !== requestSeqRef.current) return;
            setResults(
              response.results.map((item) => ({
                path: item.path,
                title: item.title || withoutExt(item.path),
                snippet: item.summary || "",
                similarity: Number.isFinite(item.similarity) ? item.similarity : undefined,
              })),
            );
          } else {
            const response = await hybridSearch(trimmed, controller.signal);
            if (controller.signal.aborted || seq !== requestSeqRef.current) return;
            setHybridNote(response.semanticNote || "");
            setResults(
              response.results.map((item) => ({
                path: item.path,
                title: item.title || withoutExt(item.path),
                snippet: item.snippet || "",
                similarity: Number.isFinite(item.semanticSimilarity)
                  ? item.semanticSimilarity
                  : undefined,
                score: Number.isFinite(item.score) ? item.score : undefined,
              })),
            );
          }
        } catch (error: unknown) {
          if (controller.signal.aborted || seq !== requestSeqRef.current) return;
          const message = error instanceof Error ? error.message : "Search failed";
          setSearchError(message);
          setResults([]);
        } finally {
          if (!controller.signal.aborted && seq === requestSeqRef.current) {
            setLoading(false);
          }
        }
      };

      void run();
    }, DEBOUNCE_MS);

    return () => {
      window.clearTimeout(debounceTimer);
      activeAbortRef.current?.abort();
      activeAbortRef.current = null;
    };
  }, [open, query, mode]);

  React.useEffect(() => {
    const el = optionRefs.current[activeIndex];
    el?.scrollIntoView({ block: "nearest" });
  }, [activeIndex]);

  const handleSelect = React.useCallback(
    (path: string) => {
      onOpenChange(false);
      onSelectNote(path);
    },
    [onOpenChange, onSelectNote],
  );

  const handleKeyDown = React.useCallback(
    (event: React.KeyboardEvent<HTMLDivElement>) => {
      if (event.defaultPrevented) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        target !== inputRef.current &&
        target.closest('[role="combobox"], [role="option"][data-radix-collection-item], [data-radix-popper-content-wrapper]')
      ) {
        return;
      }
      if (event.key === "ArrowDown") {
        event.preventDefault();
        if (results.length > 0) {
          setActiveIndex((prev) => (prev + 1) % results.length);
        }
      } else if (event.key === "ArrowUp") {
        event.preventDefault();
        if (results.length > 0) {
          setActiveIndex((prev) => (prev - 1 + results.length) % results.length);
        }
      } else if (event.key === "Enter") {
        if (target && target !== inputRef.current && target.closest("button")) {
          return;
        }
        event.preventDefault();
        if (debouncing || loading || results.length === 0) {
          return;
        }
        const selected = results[activeIndex] ?? results[0];
        if (selected) {
          handleSelect(selected.path);
        }
      }
    },
    [results, activeIndex, debouncing, loading, handleSelect],
  );

  const hasQuery = query.trim().length > 0;
  const isBusy = loading || debouncing;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        hideClose
        onKeyDown={handleKeyDown}
        className="max-w-2xl p-0"
      >
        <DialogTitle className="sr-only">Search vault</DialogTitle>

        <div className="flex items-center gap-2 border-b border-[var(--line)] px-3 py-2">
          <Search className="h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search notes, tags, concepts..."
            aria-label="Search query"
            role="combobox"
            aria-expanded={open}
            aria-controls="search-command-results"
            aria-activedescendant={
              !isBusy && results[activeIndex]
                ? `search-result-${activeIndex}`
                : undefined
            }
            className="h-9 min-w-0 flex-1 bg-transparent text-sm text-[var(--ink)] outline-none placeholder:text-[var(--muted-foreground)]"
          />
          {isBusy && (
            <Loader2
              aria-label="Searching"
              className="h-4 w-4 shrink-0 animate-spin text-[var(--brass)]"
            />
          )}
          <div className="w-28 shrink-0">
            <Select
              value={mode}
              onValueChange={(value) => setMode(value as SearchMode)}
            >
              <SelectTrigger aria-label="Search mode" className="h-7 w-full text-[11px]">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="lexical">Full text</SelectItem>
                <SelectItem value="semantic">Semantic</SelectItem>
                <SelectItem value="hybrid">Hybrid</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] bg-[var(--paper)] px-3 py-1.5 text-[11px] text-[var(--muted-foreground)]">
          <span className="inline-flex items-center gap-1.5 truncate">
            <Sparkles className="h-3 w-3 shrink-0 text-[var(--brass)]" />
            <span className="truncate">
              {formatSemanticStatusLine(semanticStatus, semanticStatusError)}
            </span>
          </span>
          <span className="hidden font-mono text-[10px] sm:inline">
            tag:systems type:concept folder:Engineering
          </span>
        </div>

        {hybridNote && (
          <div className="border-b border-[var(--line)] bg-[var(--brass-soft)]/50 px-3 py-1.5 text-[11px] text-[var(--ink)]">
            {hybridNote}
          </div>
        )}

        <div
          id="search-command-results"
          role="listbox"
          aria-label="Search results"
          className="max-h-[54dvh] overflow-y-auto p-1.5"
        >
          {!hasQuery ? (
            <div className="px-3 py-8 text-center text-xs text-[var(--muted-foreground)]">
              Type to search your archive. Try{" "}
              <code className="rounded-sm bg-[var(--paper)] px-1 py-0.5 font-mono text-[10px]">
                tag:systems
              </code>{" "}
              <code className="rounded-sm bg-[var(--paper)] px-1 py-0.5 font-mono text-[10px]">
                type:concept
              </code>{" "}
              <code className="rounded-sm bg-[var(--paper)] px-1 py-0.5 font-mono text-[10px]">
                folder:Engineering
              </code>
              .
            </div>
          ) : searchError ? (
            <div className="px-3 py-6 text-center text-xs text-[var(--destructive)]">
              {searchError}
            </div>
          ) : isBusy ? (
            <div className="flex items-center justify-center gap-2 px-3 py-8 text-xs text-[var(--muted-foreground)]">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              <span>Searching...</span>
            </div>
          ) : results.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-[var(--muted-foreground)]">
              No matching notes found.
            </div>
          ) : (
            results.map((item, index) => {
              const isSelected = index === activeIndex;
              const similarityLabel = formatSimilarity(item.similarity);

              return (
                <button
                  key={item.path}
                  id={`search-result-${index}`}
                  ref={(el) => {
                    optionRefs.current[index] = el;
                  }}
                  type="button"
                  role="option"
                  aria-selected={isSelected}
                  onMouseEnter={() => setActiveIndex(index)}
                  onClick={() => handleSelect(item.path)}
                  className={cn(
                    "flex w-full flex-col gap-1 rounded-sm px-3 py-2 text-left transition-colors outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] focus-visible:ring-inset",
                    isSelected
                      ? "bg-[var(--hover-bg)] text-[var(--ink)]"
                      : "text-[var(--ink)]/90 hover:bg-[var(--hover-bg)]",
                  )}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex min-w-0 items-center gap-1.5 text-xs font-medium">
                      <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--brass)]" />
                      <span className="truncate">{item.title}</span>
                    </span>
                    <div className="flex shrink-0 items-center gap-1.5">
                      {similarityLabel && (
                        <Badge variant="brass">{similarityLabel}</Badge>
                      )}
                      {item.updatedAt && (
                        <span className="text-[10px] text-[var(--muted-foreground)]">
                          {formatRelativeDate(item.updatedAt)}
                        </span>
                      )}
                    </div>
                  </div>
                  <span className="truncate font-mono text-[10px] text-[var(--muted-foreground)]">
                    {item.path}
                  </span>
                  {item.snippet && (
                    <p className="line-clamp-2 text-[11px] leading-relaxed text-[var(--muted-foreground)]">
                      {renderSafeSnippet(item.snippet)}
                    </p>
                  )}
                </button>
              );
            })
          )}
        </div>

        <div className="flex items-center justify-between border-t border-[var(--line)] bg-[var(--paper)] px-3 py-1.5 text-[10px] text-[var(--muted-foreground)]">
          <span>Use arrow keys to navigate, Enter to open</span>
          <span>Esc to close</span>
        </div>
      </DialogContent>
    </Dialog>
  );
}
