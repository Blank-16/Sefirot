"use client";

import * as React from "react";
import { Loader2, Play, Square, Terminal as TerminalIcon, X } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  buildTerminalWsUrl,
  getTerminalConfig,
  getTerminalSessions,
  getTerminalTicket,
  startTerminal,
  stopTerminal,
} from "@/lib/api";
import type { TerminalProfile, TerminalSession } from "@/lib/types";
import { cn } from "@/lib/utils";

export interface TerminalViewProps {
  theme: "dark" | "light";
  visible?: boolean;
  onFocusChange?: (focused: boolean) => void;
  onSessionsChange?: (count: number) => void;
  onEmptyExit?: () => void;
  className?: string;
}

interface XtermDisposable {
  dispose: () => void;
}

interface XtermTheme {
  background: string;
  foreground: string;
  cursor: string;
  cursorAccent: string;
  selectionBackground: string;
  black: string;
  red: string;
  green: string;
  yellow: string;
  blue: string;
  magenta: string;
  cyan: string;
  white: string;
}

interface XtermInstance {
  options: { theme?: XtermTheme; fontFamily?: string; fontSize?: number; cursorBlink?: boolean };
  rows: number;
  cols: number;
  textarea?: HTMLTextAreaElement;
  loadAddon: (addon: FitAddonInstance) => void;
  open: (container: HTMLElement) => void;
  write: (data: string | Uint8Array) => void;
  clear: () => void;
  focus: () => void;
  dispose: () => void;
  onData: (cb: (data: string) => void) => XtermDisposable;
}

interface FitAddonInstance {
  fit: () => void;
  dispose: () => void;
}

interface XtermWindow extends Window {
  Terminal?: new (options?: Record<string, unknown>) => XtermInstance;
  FitAddon?: { FitAddon: new () => FitAddonInstance };
}

const textEncoder = new TextEncoder();

let xtermLoadPromise: Promise<void> | null = null;

function loadStylesheet(href: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const existing = document.querySelector<HTMLLinkElement>(`link[data-xterm-href="${href}"]`);
    if (existing) {
      resolve();
      return;
    }
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = href;
    link.dataset.xtermHref = href;
    link.addEventListener("load", () => resolve(), { once: true });
    link.addEventListener(
      "error",
      () => {
        link.remove();
        reject(new Error(`Could not load stylesheet ${href}.`));
      },
      { once: true },
    );
    document.head.appendChild(link);
  });
}

function loadScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(`script[data-xterm-src="${src}"]`);
    if (existing) {
      if (existing.dataset.loaded === "true") {
        resolve();
        return;
      }
      existing.addEventListener("load", () => resolve(), { once: true });
      existing.addEventListener(
        "error",
        () => {
          existing.remove();
          reject(new Error(`Could not load script ${src}.`));
        },
        { once: true },
      );
      return;
    }
    const script = document.createElement("script");
    script.src = src;
    script.async = true;
    script.dataset.xtermSrc = src;
    script.addEventListener(
      "load",
      () => {
        script.dataset.loaded = "true";
        resolve();
      },
      { once: true },
    );
    script.addEventListener(
      "error",
      () => {
        script.remove();
        reject(new Error(`Could not load script ${src}.`));
      },
      { once: true },
    );
    document.head.appendChild(script);
  });
}

function ensureXtermLoaded(): Promise<void> {
  if (typeof window === "undefined") {
    return Promise.reject(new Error("Terminal runs only in the browser."));
  }
  const win = window as XtermWindow;
  if (win.Terminal && win.FitAddon?.FitAddon) {
    return Promise.resolve();
  }
  if (!xtermLoadPromise) {
    xtermLoadPromise = loadStylesheet("/vendor/xterm.css")
      .then(() => loadScript("/vendor/xterm.js"))
      .then(() => loadScript("/vendor/addon-fit.js"))
      .then(() => {
        if (!win.Terminal || !win.FitAddon?.FitAddon) {
          throw new Error("Local xterm vendor scripts did not initialize.");
        }
      })
      .catch((err: unknown) => {
        xtermLoadPromise = null;
        throw err;
      });
  }
  return xtermLoadPromise;
}

function isProfileAvailable(profile: TerminalProfile): boolean {
  return profile.available === true || profile.available === "true";
}

function getXtermPalette(theme: "dark" | "light"): XtermTheme {
  if (theme === "light") {
    return {
      background: "#fbfaf7",
      foreground: "#171717",
      cursor: "#7b6227",
      cursorAccent: "#fbfaf7",
      selectionBackground: "#e8e0ce",
      black: "#171717",
      red: "#943d34",
      green: "#3f5244",
      yellow: "#85682a",
      blue: "#345473",
      magenta: "#6d4567",
      cyan: "#326263",
      white: "#f3f2ed",
    };
  }
  return {
    background: "#000000",
    foreground: "#e9e8df",
    cursor: "#b69b5b",
    cursorAccent: "#000000",
    selectionBackground: "#2f2716",
    black: "#141414",
    red: "#d17a6f",
    green: "#9cab91",
    yellow: "#b69b5b",
    blue: "#7a99b8",
    magenta: "#b38cab",
    cyan: "#7ba6a8",
    white: "#e9e8df",
  };
}

type ConnectionState = "idle" | "connecting" | "connected" | "disconnected" | "exited";

export function TerminalView({
  theme,
  visible = true,
  onFocusChange,
  onSessionsChange,
  onEmptyExit,
  className,
}: TerminalViewProps) {
  const wrapperRef = React.useRef<HTMLDivElement | null>(null);
  const hostRef = React.useRef<HTMLDivElement | null>(null);
  const termRef = React.useRef<XtermInstance | null>(null);
  const fitAddonRef = React.useRef<FitAddonInstance | null>(null);
  const wsRef = React.useRef<WebSocket | null>(null);
  const resizeTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const activeSessionRef = React.useRef<string | null>(null);
  const sessionsRef = React.useRef<TerminalSession[]>([]);
  const visibleRef = React.useRef(visible);
  const onEmptyExitRef = React.useRef(onEmptyExit);
  const mountGenRef = React.useRef(0);
  const refreshSeqRef = React.useRef(0);
  const stoppingIdsRef = React.useRef<Set<string>>(new Set());
  const exitedDuringStopRef = React.useRef(false);
  const autoAttachedRef = React.useRef(false);

  const [profiles, setProfiles] = React.useState<TerminalProfile[]>([]);
  const [selectedProfile, setSelectedProfile] = React.useState<string>("shell");
  const [sessions, setSessions] = React.useState<TerminalSession[]>([]);
  const [activeSessionId, setActiveSessionId] = React.useState<string | null>(null);
  const [connState, setConnState] = React.useState<ConnectionState>("idle");
  const [xtermReady, setXtermReady] = React.useState(false);
  const [loading, setLoading] = React.useState(true);
  const [starting, setStarting] = React.useState(false);
  const [stoppingId, setStoppingId] = React.useState<string | null>(null);
  const [error, setError] = React.useState("");
  const [focused, setFocused] = React.useState(false);

  visibleRef.current = visible;
  onEmptyExitRef.current = onEmptyExit;

  const emitFocus = React.useCallback(
    (next: boolean) => {
      setFocused(next);
      onFocusChange?.(next);
    },
    [onFocusChange],
  );

  const sendResize = React.useCallback(() => {
    const term = termRef.current;
    const fit = fitAddonRef.current;
    if (!term || !fit) return;
    try {
      fit.fit();
    } catch {
      return;
    }
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: "resize", rows: term.rows, cols: term.cols }));
    }
  }, []);

  const applySessions = React.useCallback(
    (list: TerminalSession[]) => {
      sessionsRef.current = list;
      setSessions(list);
      onSessionsChange?.(list.length);
    },
    [onSessionsChange],
  );

  const refreshSessions = React.useCallback(async (): Promise<TerminalSession[] | null> => {
    const seq = ++refreshSeqRef.current;
    const resp = await getTerminalSessions();
    if (seq !== refreshSeqRef.current) return null;
    const list = resp.sessions ?? [];
    applySessions(list);
    return list;
  }, [applySessions]);

  const closeSocket = React.useCallback(() => {
    const existing = wsRef.current;
    wsRef.current = null;
    if (existing) {
      existing.onopen = null;
      existing.onmessage = null;
      existing.onerror = null;
      existing.onclose = null;
      if (existing.readyState === WebSocket.OPEN || existing.readyState === WebSocket.CONNECTING) {
        existing.close();
      }
    }
  }, []);

  const attachSession = React.useCallback(
    async (sessionId: string) => {
      const gen = mountGenRef.current;
      closeSocket();
      setError("");
      exitedDuringStopRef.current = false;
      activeSessionRef.current = sessionId;
      setActiveSessionId(sessionId);
      setConnState("connecting");
      termRef.current?.clear();

      try {
        const { ticket } = await getTerminalTicket();
        if (mountGenRef.current !== gen || activeSessionRef.current !== sessionId) return;
        const url = buildTerminalWsUrl(sessionId, ticket);
        const ws = new WebSocket(url);
        ws.binaryType = "arraybuffer";
        wsRef.current = ws;

        ws.onopen = () => {
          if (wsRef.current !== ws) return;
          setConnState("connected");
          if (visibleRef.current) {
            sendResize();
            termRef.current?.focus();
          }
        };

        ws.onmessage = (event) => {
          if (wsRef.current !== ws || !termRef.current) return;
          if (event.data instanceof ArrayBuffer) {
            termRef.current.write(new Uint8Array(event.data));
          } else if (typeof event.data === "string") {
            termRef.current.write(event.data);
          }
        };

        ws.onerror = () => {
          if (wsRef.current !== ws) return;
          setError("Terminal WebSocket connection error.");
        };

        ws.onclose = (event) => {
          if (wsRef.current !== ws) return;
          wsRef.current = null;
          if (event.reason === "process ended") {
            if (stoppingIdsRef.current.has(sessionId)) return;
            const wasActive = activeSessionRef.current === sessionId;
            if (wasActive) {
              activeSessionRef.current = null;
              exitedDuringStopRef.current = true;
              setActiveSessionId(null);
              setConnState("exited");
              termRef.current?.clear();
              emitFocus(false);
            }
            void (async () => {
              let list: TerminalSession[] | null;
              try {
                list = await refreshSessions();
              } catch {
                if (mountGenRef.current !== gen) return;
                applySessions(sessionsRef.current.filter((s) => s.id !== sessionId));
                return;
              }
              if (mountGenRef.current !== gen || list === null) return;
              const remaining = list.filter((s) => s.id !== sessionId);
              if (remaining.length !== list.length) {
                applySessions(remaining);
              }
              if (activeSessionRef.current !== null || !wasActive) return;
              exitedDuringStopRef.current = false;
              if (remaining.length > 0) {
                void attachSession(remaining[0]!.id);
                return;
              }
              setConnState("idle");
              if (visibleRef.current) {
                emitFocus(false);
                onEmptyExitRef.current?.();
              }
            })();
            return;
          }
          setConnState("disconnected");
          void refreshSessions().catch(() => {});
        };
      } catch (err) {
        if (mountGenRef.current !== gen || activeSessionRef.current !== sessionId) return;
        setConnState("disconnected");
        const msg = err instanceof Error ? err.message : "Failed to obtain terminal ticket.";
        setError(msg);
        toast.error(msg);
      }
    },
    [applySessions, closeSocket, emitFocus, refreshSessions, sendResize],
  );

  // Initialize local xterm assets once.
  React.useEffect(() => {
    const gen = ++mountGenRef.current;
    let disposed = false;
    let onDataSub: XtermDisposable | null = null;
    let textareaFocusHandler: (() => void) | null = null;
    let textareaBlurHandler: (() => void) | null = null;
    let boundTextarea: HTMLTextAreaElement | null = null;

    const init = async () => {
      try {
        await ensureXtermLoaded();
        if (disposed || !hostRef.current) return;
        const win = window as XtermWindow;
        const TerminalCtor = win.Terminal!;
        const FitAddonCtor = win.FitAddon!.FitAddon;

        const term = new TerminalCtor({
          cursorBlink: true,
          fontFamily: '"Cascadia Code", "SFMono-Regular", Consolas, "Liberation Mono", monospace',
          fontSize: 13,
          theme: getXtermPalette(theme),
        });
        const fitAddon = new FitAddonCtor();
        term.loadAddon(fitAddon);
        term.open(hostRef.current);
        termRef.current = term;
        fitAddonRef.current = fitAddon;

        onDataSub = term.onData((data) => {
          const ws = wsRef.current;
          if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(textEncoder.encode(data));
          }
        });

        boundTextarea = term.textarea ?? null;
        if (boundTextarea) {
          textareaFocusHandler = () => emitFocus(true);
          textareaBlurHandler = () => emitFocus(false);
          boundTextarea.addEventListener("focus", textareaFocusHandler);
          boundTextarea.addEventListener("blur", textareaBlurHandler);
        }

        setXtermReady(true);
        requestAnimationFrame(() => sendResize());
      } catch (err) {
        if (!disposed) {
          setError(err instanceof Error ? err.message : "Failed to load local xterm.");
        }
      }
    };

    void init();

    return () => {
      disposed = true;
      if (mountGenRef.current === gen) {
        mountGenRef.current += 1;
      }
      autoAttachedRef.current = false;
      activeSessionRef.current = null;
      closeSocket();
      if (boundTextarea && textareaFocusHandler) {
        boundTextarea.removeEventListener("focus", textareaFocusHandler);
      }
      if (boundTextarea && textareaBlurHandler) {
        boundTextarea.removeEventListener("blur", textareaBlurHandler);
      }
      onDataSub?.dispose();
      fitAddonRef.current?.dispose();
      termRef.current?.dispose();
      fitAddonRef.current = null;
      termRef.current = null;
      emitFocus(false);
    };
    // Initial theme is synced separately in the theme effect below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Load terminal profiles and active sessions once.
  React.useEffect(() => {
    let cancelled = false;
    setLoading(true);
    Promise.all([getTerminalConfig(), refreshSessions()])
      .then(([config, existing]) => {
        if (cancelled) return;
        const list = config.profiles ?? [];
        setProfiles(list);
        const preferred =
          list.find((p) => p.id === config.defaultProfile && isProfileAvailable(p)) ??
          list.find((p) => isProfileAvailable(p)) ??
          list[0];
        if (preferred) setSelectedProfile(preferred.id);

        if (existing && existing.length > 0 && !activeSessionRef.current && !autoAttachedRef.current) {
          if (termRef.current) {
            autoAttachedRef.current = true;
            void attachSession(existing[0]!.id);
          }
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed to load terminal config.");
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [attachSession, refreshSessions]);

  React.useEffect(() => {
    if (xtermReady && sessions.length > 0 && !activeSessionRef.current && !autoAttachedRef.current) {
      autoAttachedRef.current = true;
      void attachSession(sessions[0]!.id);
    }
  }, [xtermReady, sessions, attachSession]);

  // Sync palette to light/dark theme changes.
  React.useEffect(() => {
    if (termRef.current) {
      termRef.current.options.theme = getXtermPalette(theme);
    }
  }, [theme, xtermReady]);

  // Single debounced ResizeObserver.
  React.useEffect(() => {
    const el = hostRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => {
      if (resizeTimerRef.current) clearTimeout(resizeTimerRef.current);
      resizeTimerRef.current = setTimeout(() => {
        resizeTimerRef.current = null;
        sendResize();
      }, 100);
    });
    observer.observe(el);
    return () => {
      observer.disconnect();
      if (resizeTimerRef.current) clearTimeout(resizeTimerRef.current);
    };
  }, [sendResize]);

  React.useEffect(() => {
    if (!visible) {
      emitFocus(false);
      return;
    }
    if (xtermReady) {
      requestAnimationFrame(() => sendResize());
    }
  }, [visible, xtermReady, sendResize, emitFocus]);

  const handleStart = async () => {
    if (starting) return;
    setStarting(true);
    setError("");
    try {
      const started = await startTerminal(selectedProfile);
      await refreshSessions();
      await attachSession(started.id);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to start terminal session.";
      setError(msg);
      toast.error(msg);
    } finally {
      setStarting(false);
    }
  };

  const handleStop = async (sessionId: string) => {
    if (stoppingId) return;
    setStoppingId(sessionId);
    stoppingIdsRef.current.add(sessionId);
    setError("");
    try {
      await stopTerminal(sessionId);
      if (activeSessionRef.current === sessionId) {
        activeSessionRef.current = null;
        closeSocket();
        setActiveSessionId(null);
        setConnState("idle");
        termRef.current?.clear();
        emitFocus(false);
      }
      const next = await refreshSessions();
      if (!activeSessionRef.current && next) {
        if (next.length > 0) {
          exitedDuringStopRef.current = false;
          await attachSession(next[0]!.id);
        } else if (exitedDuringStopRef.current) {
          exitedDuringStopRef.current = false;
          setConnState("idle");
          if (visibleRef.current) {
            emitFocus(false);
            onEmptyExitRef.current?.();
          }
        }
      }
    } catch (err) {
      if (activeSessionRef.current === sessionId && !wsRef.current) {
        setConnState("disconnected");
      }
      const msg = err instanceof Error ? err.message : "Failed to stop terminal session.";
      setError(msg);
      toast.error(msg);
    } finally {
      stoppingIdsRef.current.delete(sessionId);
      setStoppingId(null);
    }
  };

  const statusBadgeVariant =
    connState === "connected"
      ? "moss"
      : connState === "connecting"
        ? "brass"
        : connState === "exited"
          ? "destructive"
          : "secondary";

  return (
    <div
      ref={wrapperRef}
      data-terminal-focused={focused ? "true" : "false"}
      onFocusCapture={() => emitFocus(true)}
      onBlurCapture={(event) => {
        if (!wrapperRef.current?.contains(event.relatedTarget as Node | null)) {
          emitFocus(false);
        }
      }}
      className={cn(
        "flex h-full min-h-0 flex-1 flex-col overflow-hidden bg-[var(--paper)]",
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] bg-[var(--paper-raised)] px-2.5 py-1.5 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          <TerminalIcon className="h-3.5 w-3.5 text-[var(--brass)]" />
          <Select value={selectedProfile} onValueChange={setSelectedProfile} disabled={loading || starting}>
            <SelectTrigger className="h-7 w-[170px] text-[11px]" aria-label="Terminal profile">
              <SelectValue placeholder="Profile" />
            </SelectTrigger>
            <SelectContent>
              {profiles.map((profile) => {
                const available = isProfileAvailable(profile);
                return (
                  <SelectItem
                    key={profile.id}
                    value={profile.id}
                    disabled={!available}
                    data-profile-id={profile.id}
                  >
                    {profile.label}
                    {!available ? " (unavailable)" : ""}
                  </SelectItem>
                );
              })}
            </SelectContent>
          </Select>
          <Button size="sm" onClick={() => void handleStart()} disabled={loading || starting || !xtermReady} className="h-7">
            {starting ? <Loader2 className="h-3 w-3 animate-spin" /> : <Play className="h-3 w-3" />}
            Start
          </Button>
          {activeSessionId && (
            <Button
              variant="outline"
              size="sm"
              disabled={stoppingId === activeSessionId}
              onClick={() => void handleStop(activeSessionId)}
              className="h-7"
            >
              <Square className="h-3 w-3" />
              Stop
            </Button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {sessions.map((session) => {
            const active = session.id === activeSessionId;
            return (
              <div
                key={session.id}
                className={cn(
                  "inline-flex h-6 items-center gap-1 rounded-sm border px-1.5 text-[11px]",
                  active
                    ? "border-[var(--brass)] bg-[var(--brass-soft)] text-[var(--ink)]"
                    : "border-[var(--line)] bg-[var(--paper)] text-[var(--muted-foreground)]",
                )}
              >
                <button
                  type="button"
                  onClick={() => void attachSession(session.id)}
                  className="rounded-sm hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
                >
                  {session.profile} #{session.id.slice(0, 6)}
                </button>
                <button
                  type="button"
                  aria-label={`Stop ${session.profile} session`}
                  disabled={stoppingId === session.id}
                  onClick={() => void handleStop(session.id)}
                  className="rounded-sm p-0.5 hover:bg-[var(--hover-bg)] hover:text-[var(--destructive)]"
                >
                  <X className="h-3 w-3" />
                </button>
              </div>
            );
          })}
          <Badge variant={statusBadgeVariant}>{connState}</Badge>
        </div>
      </div>

      {error && (
        <div
          role="alert"
          className="border-b border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-3 py-1.5 text-[11px] text-[var(--destructive)]"
        >
          {error}
        </div>
      )}

      <div className="relative min-h-0 flex-1 overflow-hidden">
        <div
          ref={hostRef}
          className="xterm-host"
          style={{ backgroundColor: theme === "light" ? "#fbfaf7" : "#000000" }}
        />
        {!activeSessionId && xtermReady && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center p-4">
            <div className="rounded-md border border-[var(--line)] bg-[var(--paper-raised)]/95 px-4 py-3 text-center text-xs text-[var(--muted-foreground)]">
              Select a profile and click Start to launch a vault terminal session.
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
