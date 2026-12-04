"use client";

import * as React from "react";
import Image from "next/image";
import {
  BookOpen,
  ClipboardCopy,
  Download,
  GitBranch,
  Menu,
  Moon,
  Network,
  Search,
  Sigma,
  Sun,
  Terminal,
  Trash2,
  Upload,
  Wrench,
} from "lucide-react";
import { toast } from "sonner";
import { exportVault } from "@/lib/api";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";

export type TopBarView = "home" | "note" | "graph" | "terminal";
export type SSEConnectionStatus = "connected" | "connecting" | "disconnected";

export interface TopBarProps {
  activeView: TopBarView;
  theme: "dark" | "light";
  liveTerminalCount?: number;
  hasActiveNote?: boolean;
  sseStatus?: SSEConnectionStatus;
  onOpenHome: () => void;
  onOpenMobileMenu: () => void;
  onOpenSearch: () => void;
  onOpenPapers: () => void;
  onOpenGraph: () => void;
  onOpenTerminal: () => void;
  onToggleTheme: () => void;
  onCopyContext: () => void | Promise<void>;
  onOpenTrash: () => void;
  onOpenSync: () => void;
  onOpenMacros: () => void;
  onImportVault: (file: File) => void | Promise<void>;
  onExportVaultComplete?: () => void;
  onExportVaultError?: (error: unknown) => void;
  className?: string;
}

const SSE_LABELS: Record<SSEConnectionStatus, string> = {
  connected: "Live updates connected",
  connecting: "Connecting live updates...",
  disconnected: "Live updates disconnected",
};

const SSE_DOT_CLASSES: Record<SSEConnectionStatus, string> = {
  connected: "bg-emerald-500",
  connecting: "bg-[var(--brass)] animate-pulse",
  disconnected: "bg-[var(--muted-foreground)] opacity-60",
};

export function TopBar({
  activeView,
  theme,
  liveTerminalCount = 0,
  hasActiveNote = false,
  sseStatus,
  onOpenHome,
  onOpenMobileMenu,
  onOpenSearch,
  onOpenPapers,
  onOpenGraph,
  onOpenTerminal,
  onToggleTheme,
  onCopyContext,
  onOpenTrash,
  onOpenSync,
  onOpenMacros,
  onImportVault,
  onExportVaultComplete,
  onExportVaultError,
  className,
}: TopBarProps) {
  const fileInputRef = React.useRef<HTMLInputElement | null>(null);
  const [exporting, setExporting] = React.useState(false);

  const handleExport = React.useCallback(async () => {
    if (exporting) return;
    setExporting(true);
    try {
      const blob = await exportVault();
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      const stamp = new Date().toISOString().slice(0, 10);
      anchor.href = url;
      anchor.download = `sefirot-vault-${stamp}.zip`;
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast.success("Vault export ready");
      onExportVaultComplete?.();
    } catch (error) {
      const message = error instanceof Error ? error.message : "Failed to export vault";
      toast.error(message);
      onExportVaultError?.(error);
    } finally {
      setExporting(false);
    }
  }, [exporting, onExportVaultComplete, onExportVaultError]);

  const handleImportChange = React.useCallback(
    (event: React.ChangeEvent<HTMLInputElement>) => {
      const file = event.target.files?.[0];
      event.target.value = "";
      if (!file) return;
      void onImportVault(file);
    },
    [onImportVault],
  );

  const triggerImportPicker = React.useCallback(() => {
    fileInputRef.current?.click();
  }, []);

  const isDark = theme === "dark";

  return (
    <TooltipProvider delayDuration={250}>
      <header
        className={cn(
          "flex h-12 w-full shrink-0 items-center justify-between gap-1 border-b border-[var(--line)] bg-[var(--paper-raised)] px-2 text-[var(--ink)] sm:gap-2 sm:px-3",
          className,
        )}
      >
        <div className="flex min-w-0 shrink items-center gap-1 sm:gap-2">
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={onOpenMobileMenu}
            aria-label="Open vault sidebar"
            className="shrink-0 md:hidden"
          >
            <Menu className="h-4 w-4" />
          </Button>

          <button
            type="button"
            onClick={onOpenHome}
            aria-label="SEFIROT The Archive Home"
            className={cn(
              "inline-flex min-w-0 shrink items-center gap-1.5 rounded-sm px-1 py-1 text-left transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] sm:gap-2 sm:px-1.5",
              activeView === "home" && "text-[var(--brass)]",
            )}
          >
            <Image
              src="/brand.svg"
              alt=""
              width={20}
              height={20}
              unoptimized
              className="h-5 w-5 shrink-0"
            />
            <span className="truncate text-[11px] font-semibold tracking-[0.16em] text-[var(--ink)] sm:text-xs">
              SEFIROT
            </span>
            <span
              aria-hidden="true"
              className="hidden h-3.5 w-px shrink-0 bg-[var(--line-strong)] sm:inline-block"
            />
            <span className="hidden truncate font-reading text-xs text-[var(--muted-foreground)] sm:inline">
              The Archive
            </span>
          </button>

          {sseStatus && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  role="status"
                  aria-label={SSE_LABELS[sseStatus]}
                  className="ml-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center"
                >
                  <span
                    className={cn("h-1.5 w-1.5 rounded-full", SSE_DOT_CLASSES[sseStatus])}
                  />
                </span>
              </TooltipTrigger>
              <TooltipContent>{SSE_LABELS[sseStatus]}</TooltipContent>
            </Tooltip>
          )}
        </div>

        <nav
          aria-label="Primary actions"
          className="flex shrink-0 items-center gap-0.5 sm:gap-1"
        >
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="outline"
                size="sm"
                onClick={onOpenSearch}
                aria-label="Search notes (Ctrl K)"
                className="h-7 shrink-0 gap-1.5 border-[var(--line)] bg-[var(--paper)] px-2 text-[var(--muted-foreground)] hover:border-[var(--line-strong)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] sm:px-2.5 lg:min-w-[168px] lg:justify-between"
              >
                <span className="inline-flex items-center gap-1.5">
                  <Search className="h-3.5 w-3.5 shrink-0" />
                  <span className="hidden sm:inline">Search</span>
                </span>
                <kbd className="hidden rounded-[3px] border border-[var(--line)] bg-[var(--paper-raised)] px-1 py-0.5 font-mono text-[10px] leading-none text-[var(--muted-foreground)] md:inline">
                  Ctrl K
                </kbd>
              </Button>
            </TooltipTrigger>
            <TooltipContent>Search notes (Ctrl K)</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                onClick={onOpenPapers}
                aria-label="Papers"
                className="h-7 shrink-0 px-1.5 text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] sm:px-2"
              >
                <BookOpen className="h-3.5 w-3.5 shrink-0" />
                <span className="hidden lg:inline">Papers</span>
              </Button>
            </TooltipTrigger>
            <TooltipContent className="lg:hidden">Papers</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant={activeView === "graph" ? "secondary" : "ghost"}
                size="sm"
                onClick={onOpenGraph}
                aria-label="Graph"
                aria-pressed={activeView === "graph"}
                className={cn(
                  "h-7 shrink-0 px-1.5 hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] sm:px-2",
                  activeView === "graph"
                    ? "border border-[var(--line-strong)] bg-[var(--hover-bg)] text-[var(--ink)]"
                    : "text-[var(--muted-foreground)]",
                )}
              >
                <Network className="h-3.5 w-3.5 shrink-0" />
                <span className="hidden lg:inline">Graph</span>
              </Button>
            </TooltipTrigger>
            <TooltipContent className="lg:hidden">Graph</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant={activeView === "terminal" ? "secondary" : "ghost"}
                size="sm"
                onClick={onOpenTerminal}
                aria-label={
                  liveTerminalCount > 0
                    ? `Terminal (${liveTerminalCount} live)`
                    : "Terminal"
                }
                aria-pressed={activeView === "terminal"}
                className={cn(
                  "relative h-7 shrink-0 px-1.5 hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] sm:px-2",
                  activeView === "terminal"
                    ? "border border-[var(--line-strong)] bg-[var(--hover-bg)] text-[var(--ink)]"
                    : "text-[var(--muted-foreground)]",
                )}
              >
                <Terminal className="h-3.5 w-3.5 shrink-0" />
                <span className="hidden lg:inline">Terminal</span>
                {liveTerminalCount > 0 && (
                  <span
                    aria-hidden="true"
                    className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"
                  />
                )}
              </Button>
            </TooltipTrigger>
            <TooltipContent className="lg:hidden">
              {liveTerminalCount > 0
                ? `Terminal (${liveTerminalCount} live)`
                : "Terminal"}
            </TooltipContent>
          </Tooltip>

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                aria-label="Tools menu"
                className="h-7 shrink-0 px-1.5 text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)] sm:px-2"
              >
                <Wrench className="h-3.5 w-3.5 shrink-0" />
                <span className="hidden sm:inline">Tools</span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-52">
              <DropdownMenuItem
                disabled={!hasActiveNote}
                onSelect={() => {
                  void onCopyContext();
                }}
              >
                <ClipboardCopy className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>Copy archive context</span>
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onOpenTrash}>
                <Trash2 className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>Trash</span>
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onOpenSync}>
                <GitBranch className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>Obsidian sync...</span>
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onOpenMacros}>
                <Sigma className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>Math macros</span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                disabled={exporting}
                onSelect={() => {
                  void handleExport();
                }}
              >
                <Download className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>{exporting ? "Exporting vault..." : "Export vault..."}</span>
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={triggerImportPicker}>
                <Upload className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <span>Import vault...</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={onToggleTheme}
                aria-label={isDark ? "Switch to light theme" : "Switch to dark theme"}
                className="shrink-0 text-[var(--muted-foreground)] hover:bg-[var(--hover-bg)] hover:text-[var(--ink)]"
              >
                {isDark ? <Sun className="h-3.5 w-3.5" /> : <Moon className="h-3.5 w-3.5" />}
              </Button>
            </TooltipTrigger>
            <TooltipContent>
              {isDark ? "Switch to light theme" : "Switch to dark theme"}
            </TooltipContent>
          </Tooltip>
        </nav>

        <input
          ref={fileInputRef}
          type="file"
          accept=".zip,application/zip"
          onChange={handleImportChange}
          aria-hidden="true"
          tabIndex={-1}
          className="sr-only"
        />
      </header>
    </TooltipProvider>
  );
}
