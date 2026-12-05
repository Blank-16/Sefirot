"use client";

import * as React from "react";
import {
  Braces,
  BookOpen,
  Code2,
  Columns2,
  Eye,
  FileText,
  History,
  Loader2,
  PanelRight,
  PenLine,
  Sigma,
  Sparkles,
  WrapText,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { DOCUMENT_TEMPLATES, type DocumentTemplateKey } from "@/lib/math";
import { cn } from "@/lib/utils";

export type EditorViewMode = "edit" | "split" | "read";
export type SaveStatus = "idle" | "saving" | "saved" | "dirty" | "error" | "conflict";

export interface AuthorToolbarProps {
  viewMode: EditorViewMode;
  onViewModeChange: (mode: EditorViewMode) => void;
  isMarkdown: boolean;
  onFormatModeChange: (isMarkdown: boolean) => void;
  wrap: boolean;
  onWrapChange: (wrap: boolean) => void;
  onFormatDocument: () => void;
  formatting?: boolean;
  researchMode: boolean;
  onResearchModeChange: (enabled: boolean) => void;
  onInsertTemplate: (key: DocumentTemplateKey) => void;
  onOpenMacros: () => void;
  onOpenResearch?: () => void;
  onOpenHistory?: () => void;
  content: string;
  saveStatus: SaveStatus;
  saveStatusMessage?: string;
  rightSidebarOpen: boolean;
  onToggleRightSidebar: () => void;
  disabled?: boolean;
  className?: string;
}

function countMetrics(content: string): { words: number; chars: number; minutes: number } {
  const trimmed = content.trim();
  const words = trimmed ? trimmed.split(/\s+/).length : 0;
  const chars = content.length;
  const minutes = words === 0 ? 0 : Math.max(1, Math.ceil(words / 200));
  return { words, chars, minutes };
}

function statusMeta(status: SaveStatus, custom?: string): { label: string; className: string } {
  switch (status) {
    case "saving":
      return {
        label: custom || "Saving...",
        className: "text-[var(--brass)]",
      };
    case "saved":
      return {
        label: custom || "Saved",
        className: "text-[var(--moss)]",
      };
    case "dirty":
      return {
        label: custom || "Unsaved",
        className: "text-[var(--brass)]",
      };
    case "error":
      return {
        label: custom || "Save failed",
        className: "text-[var(--destructive)]",
      };
    case "conflict":
      return {
        label: custom || "Conflict",
        className: "text-[var(--destructive)]",
      };
    default:
      return {
        label: custom || "Ready",
        className: "text-[var(--muted-foreground)]",
      };
  }
}

export function AuthorToolbar({
  viewMode,
  onViewModeChange,
  isMarkdown,
  onFormatModeChange,
  wrap,
  onWrapChange,
  onFormatDocument,
  formatting = false,
  researchMode,
  onResearchModeChange,
  onInsertTemplate,
  onOpenMacros,
  onOpenResearch,
  onOpenHistory,
  content,
  saveStatus,
  saveStatusMessage,
  rightSidebarOpen,
  onToggleRightSidebar,
  disabled = false,
  className,
}: AuthorToolbarProps) {
  const [templateValue, setTemplateValue] = React.useState<string>("");
  const metrics = React.useMemo(() => countMetrics(content), [content]);
  const status = statusMeta(saveStatus, saveStatusMessage);

  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] bg-[var(--paper-raised)] px-2.5 py-1.5 text-xs",
        className,
      )}
    >
      <div className="flex flex-wrap items-center gap-1.5">
        <Tabs
          value={viewMode}
          onValueChange={(value) => {
            if (value === "edit" || value === "split" || value === "read") {
              onViewModeChange(value);
            }
          }}
        >
          <TabsList className="h-7">
            <TabsTrigger value="edit" className="h-6 gap-1 px-2 text-[11px]">
              <PenLine className="h-3 w-3" />
              Edit
            </TabsTrigger>
            <TabsTrigger value="split" className="h-6 gap-1 px-2 text-[11px]">
              <Columns2 className="h-3 w-3" />
              Split
            </TabsTrigger>
            <TabsTrigger value="read" className="h-6 gap-1 px-2 text-[11px]">
              <Eye className="h-3 w-3" />
              Read
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <Select
          value={isMarkdown ? "markdown" : "html"}
          onValueChange={(value) => onFormatModeChange(value === "markdown")}
          disabled={disabled}
        >
          <SelectTrigger className="h-7 w-[112px] text-[11px]" aria-label="Authoring format">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="markdown">
              <span className="inline-flex items-center gap-1.5">
                <FileText className="h-3 w-3" />
                Markdown
              </span>
            </SelectItem>
            <SelectItem value="html">
              <span className="inline-flex items-center gap-1.5">
                <Code2 className="h-3 w-3" />
                Raw HTML
              </span>
            </SelectItem>
          </SelectContent>
        </Select>

        <Button
          variant={wrap ? "secondary" : "ghost"}
          size="sm"
          onClick={() => onWrapChange(!wrap)}
          aria-pressed={wrap}
          disabled={disabled}
          className={cn(
            "h-7 gap-1 px-2 text-[11px]",
            wrap && "border border-[var(--line-strong)] text-[var(--ink)]",
          )}
          title="Toggle line wrapping"
        >
          <WrapText className="h-3 w-3" />
          Wrap
        </Button>

        <Button
          variant="ghost"
          size="sm"
          onClick={onFormatDocument}
          disabled={disabled || formatting}
          className="h-7 gap-1 px-2 text-[11px]"
          title="Format document (Prettier, preserves math)"
        >
          {formatting ? (
            <Loader2 className="h-3 w-3 animate-spin" />
          ) : (
            <Sparkles className="h-3 w-3" />
          )}
          Format
        </Button>

        <Button
          variant={researchMode ? "secondary" : "ghost"}
          size="sm"
          onClick={() => onResearchModeChange(!researchMode)}
          aria-pressed={researchMode}
          disabled={disabled}
          className={cn(
            "h-7 gap-1 px-2 text-[11px]",
            researchMode && "border border-[var(--brass)]/50 bg-[var(--brass-soft)] text-[var(--ink)]",
          )}
          title="Toggle MathJax and research toolbar"
        >
          <Sigma className="h-3 w-3" />
          Research
        </Button>

        <Select
          value={templateValue}
          onValueChange={(value) => {
            setTemplateValue("");
            if (value in DOCUMENT_TEMPLATES) {
              onInsertTemplate(value as DocumentTemplateKey);
            }
          }}
          disabled={disabled}
        >
          <SelectTrigger className="h-7 w-[114px] text-[11px]" aria-label="Insert template">
            <SelectValue placeholder="Template" />
          </SelectTrigger>
          <SelectContent>
            {Object.values(DOCUMENT_TEMPLATES).map((tpl) => (
              <SelectItem key={tpl.key} value={tpl.key}>
                {tpl.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Button
          variant="ghost"
          size="sm"
          onClick={onOpenMacros}
          className="h-7 gap-1 px-2 text-[11px]"
          title="Manage LaTeX macros"
        >
          <Braces className="h-3 w-3" />
          Macros
        </Button>

        {onOpenResearch && (
          <Button
            variant="ghost"
            size="sm"
            onClick={onOpenResearch}
            className="h-7 gap-1 px-2 text-[11px]"
            title="Open research library"
          >
            <BookOpen className="h-3 w-3" />
            Papers
          </Button>
        )}

        {onOpenHistory && (
          <Button
            variant="ghost"
            size="sm"
            onClick={onOpenHistory}
            disabled={disabled}
            className="h-7 gap-1 px-2 text-[11px]"
            title="Revision history"
          >
            <History className="h-3 w-3" />
            History
          </Button>
        )}
      </div>

      <div className="flex items-center gap-2.5 text-[11px]">
        <span className="hidden tabular-nums text-[var(--muted-foreground)] md:inline">
          {metrics.words}w · {metrics.chars}c · {metrics.minutes}m
        </span>
        <span
          role="status"
          aria-live="polite"
          className={cn("inline-flex items-center gap-1 font-medium", status.className)}
        >
          {saveStatus === "saving" && <Loader2 className="h-3 w-3 animate-spin" />}
          {status.label}
        </span>
        <Button
          variant={rightSidebarOpen ? "secondary" : "ghost"}
          size="icon-sm"
          onClick={onToggleRightSidebar}
          aria-expanded={rightSidebarOpen}
          aria-label="Toggle context sidebar"
          title="Toggle context sidebar"
          className={cn(
            "hidden h-7 w-7 lg:inline-flex",
            rightSidebarOpen && "border border-[var(--line-strong)]",
          )}
        >
          <PanelRight className="h-3.5 w-3.5" />
        </Button>
      </div>
    </div>
  );
}
