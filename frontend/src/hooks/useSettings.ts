"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { getSettings, saveSettings } from "@/lib/api";
import type { Settings } from "@/lib/types";

export const DEFAULT_SETTINGS: Settings = {
  theme: "dark",
  tabs: [],
  researchDocs: [],
  macros: {},
  doiLookup: false,
  editorNoWrap: false,
  graph: {},
};

const SYNC_DEBOUNCE_MS = 600;
const INITIAL_RETRY_MS = 2000;
const MAX_RETRY_MS = 30000;

export type SettingsSyncStatus = "loading" | "ready" | "error";

function normalizeSettings(input: Partial<Settings> | null | undefined): Settings {
  const theme = input?.theme === "light" ? "light" : "dark";
  return {
    theme,
    tabs: Array.isArray(input?.tabs) ? input.tabs.slice(0, 50) : [],
    researchDocs: Array.isArray(input?.researchDocs) ? input.researchDocs.slice(0, 5000) : [],
    macros: input?.macros && typeof input.macros === "object" ? input.macros : {},
    doiLookup: Boolean(input?.doiLookup),
    editorNoWrap: Boolean(input?.editorNoWrap),
    graph: input?.graph && typeof input.graph === "object" ? input.graph : {},
  };
}

function serializeSettings(settings: Settings): string {
  return JSON.stringify(normalizeSettings(settings));
}

function isSettingsEmpty(settings: Settings): boolean {
  return (
    settings.tabs.length === 0 &&
    settings.researchDocs.length === 0 &&
    Object.keys(settings.macros).length === 0 &&
    Object.keys(settings.graph).length === 0 &&
    !settings.editorNoWrap &&
    !settings.doiLookup
  );
}

function readLocalBootstrap(): { settings: Settings; hasData: boolean } {
  if (typeof window === "undefined") {
    return { settings: DEFAULT_SETTINGS, hasData: false };
  }
  try {
    const theme = window.localStorage.getItem("sefirot-theme") === "light" ? "light" : "dark";
    const tabsRaw = window.localStorage.getItem("sefirot-tabs");
    const tabs: unknown = tabsRaw ? JSON.parse(tabsRaw) : [];
    const modesRaw = window.localStorage.getItem("sefirot-research-mode-documents");
    const modes: unknown = modesRaw ? JSON.parse(modesRaw) : {};
    const macrosRaw = window.localStorage.getItem("sefirot-math-macros");
    const macros: unknown = macrosRaw ? JSON.parse(macrosRaw) : {};
    const wrapRaw = window.localStorage.getItem("sefirot-editor-wrap");
    const graphRaw = window.localStorage.getItem("sefirot-graph-settings");
    const graph: unknown = graphRaw ? JSON.parse(graphRaw) : {};

    const normalized = normalizeSettings({
      theme,
      tabs: Array.isArray(tabs) ? tabs.filter((v): v is string => typeof v === "string") : [],
      researchDocs:
        modes && typeof modes === "object" && !Array.isArray(modes)
          ? Object.keys(modes as Record<string, unknown>).filter(
              (k) => (modes as Record<string, unknown>)[k] === true,
            )
          : [],
      macros:
        macros && typeof macros === "object" && !Array.isArray(macros)
          ? (macros as Settings["macros"])
          : {},
      editorNoWrap: wrapRaw === "off",
      graph:
        graph && typeof graph === "object" && !Array.isArray(graph)
          ? (graph as Settings["graph"])
          : {},
    });

    const hasData =
      normalized.tabs.length > 0 ||
      normalized.researchDocs.length > 0 ||
      Object.keys(normalized.macros).length > 0 ||
      wrapRaw !== null ||
      graphRaw !== null;

    return { settings: normalized, hasData };
  } catch {
    return { settings: DEFAULT_SETTINGS, hasData: false };
  }
}

export interface UseSettingsResult {
  settings: Settings;
  status: SettingsSyncStatus;
  error: string | null;
  updateSettings: (
    updater: Partial<Settings> | ((prev: Settings) => Settings),
  ) => void;
  setSettings: (next: Settings) => void;
  retry: () => void;
  flush: () => Promise<void>;
}

export function useSettings(
  onHydrated?: (settings: Settings) => void,
): UseSettingsResult {
  const [settings, setSettingsState] = useState<Settings>(DEFAULT_SETTINGS);
  const [status, setStatus] = useState<SettingsSyncStatus>("loading");
  const [error, setError] = useState<string | null>(null);

  const readyRef = useRef(false);
  const lastSyncedRef = useRef<string | null>(null);
  const latestSettingsRef = useRef<Settings>(DEFAULT_SETTINGS);
  const saveTimerRef = useRef<number | null>(null);
  const retryTimerRef = useRef<number | null>(null);
  const retryDelayRef = useRef(INITIAL_RETRY_MS);
  const onHydratedRef = useRef(onHydrated);
  onHydratedRef.current = onHydrated;

  const pushToServer = useCallback(async (next: Settings) => {
    const normalized = normalizeSettings(next);
    const serialized = serializeSettings(normalized);
    if (lastSyncedRef.current === serialized) return;

    try {
      const saved = normalizeSettings(await saveSettings(normalized));
      lastSyncedRef.current = serializeSettings(saved);
      setError(null);
    } catch (err) {
      const message = err instanceof Error ? err.message : "Failed to save settings.";
      setError(message);
    }
  }, []);

  const schedulePush = useCallback(
    (next: Settings) => {
      if (!readyRef.current) return;
      const serialized = serializeSettings(next);
      if (lastSyncedRef.current === serialized) return;
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
      }
      saveTimerRef.current = window.setTimeout(() => {
        saveTimerRef.current = null;
        void pushToServer(latestSettingsRef.current);
      }, SYNC_DEBOUNCE_MS);
    },
    [pushToServer],
  );

  const pullFromServer = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const remote = normalizeSettings(await getSettings(signal));
        if (signal?.aborted) return;

        const bootstrap = readLocalBootstrap();
        const shouldPushBootstrap = isSettingsEmpty(remote) && bootstrap.hasData;
        const effective = shouldPushBootstrap ? bootstrap.settings : remote;

        latestSettingsRef.current = effective;
        lastSyncedRef.current = serializeSettings(remote);
        readyRef.current = true;
        retryDelayRef.current = INITIAL_RETRY_MS;
        setSettingsState(effective);
        setStatus("ready");
        setError(null);
        onHydratedRef.current?.(effective);

        if (shouldPushBootstrap) {
          void pushToServer(effective);
        }
      } catch (err) {
        if (signal?.aborted) return;
        const message = err instanceof Error ? err.message : "Settings unavailable.";
        setError(message);
        setStatus("error");
        readyRef.current = false;

        if (retryTimerRef.current !== null) {
          window.clearTimeout(retryTimerRef.current);
        }
        const delay = retryDelayRef.current;
        retryDelayRef.current = Math.min(delay * 2, MAX_RETRY_MS);
        retryTimerRef.current = window.setTimeout(() => {
          retryTimerRef.current = null;
          void pullFromServer();
        }, delay);
      }
    },
    [pushToServer],
  );

  useEffect(() => {
    const controller = new AbortController();
    void pullFromServer(controller.signal);
    return () => {
      controller.abort();
      if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current);
      if (retryTimerRef.current !== null) window.clearTimeout(retryTimerRef.current);
    };
  }, [pullFromServer]);

  const setSettings = useCallback(
    (next: Settings) => {
      const normalized = normalizeSettings(next);
      latestSettingsRef.current = normalized;
      setSettingsState(normalized);
      schedulePush(normalized);
    },
    [schedulePush],
  );

  const updateSettings = useCallback(
    (updater: Partial<Settings> | ((prev: Settings) => Settings)) => {
      setSettingsState((prev) => {
        const next = normalizeSettings(
          typeof updater === "function" ? updater(prev) : { ...prev, ...updater },
        );
        latestSettingsRef.current = next;
        schedulePush(next);
        return next;
      });
    },
    [schedulePush],
  );

  const retry = useCallback(() => {
    if (retryTimerRef.current !== null) {
      window.clearTimeout(retryTimerRef.current);
      retryTimerRef.current = null;
    }
    retryDelayRef.current = INITIAL_RETRY_MS;
    setStatus("loading");
    void pullFromServer();
  }, [pullFromServer]);

  const flush = useCallback(async () => {
    if (saveTimerRef.current !== null) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    if (readyRef.current) {
      await pushToServer(latestSettingsRef.current);
    }
  }, [pushToServer]);

  return { settings, status, error, updateSettings, setSettings, retry, flush };
}
