"use client";

import * as React from "react";
import { FileText, X } from "lucide-react";
import { cn, basename, withoutExt } from "@/lib/utils";

export interface TabBarProps {
  tabs: string[];
  activePath: string | null;
  titles?: Record<string, string>;
  dirtyPaths?: Set<string>;
  onSelectTab: (path: string) => void;
  onCloseTab: (path: string) => void;
  className?: string;
}

function getTabLabel(path: string, titles?: Record<string, string>): string {
  const custom = titles?.[path]?.trim();
  if (custom) return custom;
  return withoutExt(basename(path));
}

export function TabBar({
  tabs,
  activePath,
  titles,
  dirtyPaths,
  onSelectTab,
  onCloseTab,
  className,
}: TabBarProps) {
  const tabRefs = React.useRef<Map<string, HTMLButtonElement>>(new Map());

  const handleKeyDown = React.useCallback(
    (event: React.KeyboardEvent<HTMLButtonElement>, index: number) => {
      if (tabs.length === 0) return;
      if (event.key === "ArrowRight") {
        event.preventDefault();
        const nextPath = tabs[(index + 1) % tabs.length];
        if (nextPath) {
          onSelectTab(nextPath);
          tabRefs.current.get(nextPath)?.focus();
        }
      } else if (event.key === "ArrowLeft") {
        event.preventDefault();
        const prevPath = tabs[(index - 1 + tabs.length) % tabs.length];
        if (prevPath) {
          onSelectTab(prevPath);
          tabRefs.current.get(prevPath)?.focus();
        }
      } else if (event.key === "Home") {
        event.preventDefault();
        const firstPath = tabs[0];
        if (firstPath) {
          onSelectTab(firstPath);
          tabRefs.current.get(firstPath)?.focus();
        }
      } else if (event.key === "End") {
        event.preventDefault();
        const lastPath = tabs[tabs.length - 1];
        if (lastPath) {
          onSelectTab(lastPath);
          tabRefs.current.get(lastPath)?.focus();
        }
      }
    },
    [tabs, onSelectTab],
  );

  if (tabs.length === 0) {
    return null;
  }

  return (
    <div
      role="tablist"
      aria-label="Open documents"
      className={cn(
        "flex h-9 w-full shrink-0 items-stretch overflow-x-auto overflow-y-hidden border-b border-[var(--line)] bg-[var(--paper)]",
        className,
      )}
    >
      {tabs.map((path, index) => {
        const isActive = path === activePath;
        const isDirty = dirtyPaths?.has(path) ?? false;
        const label = getTabLabel(path, titles);

        return (
          <div
            key={path}
            role="presentation"
            onMouseDown={(event) => {
              if (event.button === 1) {
                event.preventDefault();
                onCloseTab(path);
              }
            }}
            className={cn(
              "group flex shrink-0 items-center border-r border-[var(--line)] transition-colors",
              isActive
                ? "border-b-2 border-b-[var(--brass)] bg-[var(--paper-raised)] text-[var(--ink)]"
                : "border-b-2 border-b-transparent text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)]",
            )}
          >
            <button
              ref={(el) => {
                if (el) {
                  tabRefs.current.set(path, el);
                } else {
                  tabRefs.current.delete(path);
                }
              }}
              type="button"
              role="tab"
              aria-selected={isActive}
              tabIndex={isActive ? 0 : -1}
              title={path}
              onClick={() => onSelectTab(path)}
              onKeyDown={(event) => handleKeyDown(event, index)}
              className="flex h-full max-w-[180px] items-center gap-1.5 pl-3 pr-1 text-xs outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-[var(--ring)]"
            >
              <FileText
                className={cn(
                  "h-3 w-3 shrink-0",
                  isActive ? "text-[var(--brass)]" : "text-[var(--muted-foreground)]",
                )}
              />
              <span className="truncate">{label}</span>
              {isDirty && (
                <span
                  aria-label="Unsaved changes"
                  className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--brass)]"
                />
              )}
            </button>
            <button
              type="button"
              aria-label={`Close ${label}`}
              title={`Close ${label}`}
              onClick={(event) => {
                event.stopPropagation();
                onCloseTab(path);
              }}
              className="mr-1.5 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-sm text-[var(--muted-foreground)] transition-colors hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ring)]"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
