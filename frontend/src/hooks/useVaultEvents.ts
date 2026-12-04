"use client";

import { useEffect, useRef, useState } from "react";
import { buildApiUrl, getEventsTicket } from "@/lib/api";
import type { VaultEvent, VaultEventType } from "@/lib/types";

const EVENT_TYPES: readonly VaultEventType[] = [
  "note-updated",
  "note-deleted",
  "tree-changed",
  "research-updated",
  "sync-status",
];

const INITIAL_RECONNECT_MS = 1000;
const MAX_RECONNECT_MS = 30000;
const POLL_FALLBACK_INTERVAL_MS = 15000;

export type VaultEventConnectionMode = "idle" | "connecting" | "sse" | "polling";

export interface VaultEventHandlers {
  onEvent?: (event: VaultEvent) => void;
  onNoteUpdated?: (event: VaultEvent) => void;
  onNoteDeleted?: (event: VaultEvent) => void;
  onTreeChanged?: (event: VaultEvent) => void;
  onResearchUpdated?: (event: VaultEvent) => void;
  onSyncStatus?: (event: VaultEvent) => void;
  onPollFallback?: () => void;
  enabled?: boolean;
}

export interface UseVaultEventsResult {
  connected: boolean;
  mode: VaultEventConnectionMode;
}

function parseEventData(type: VaultEventType, raw: string): VaultEvent {
  if (!raw) return { type };
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      const record = parsed as Record<string, unknown>;
      return {
        type,
        path: typeof record.path === "string" ? record.path : undefined,
        timestamp: typeof record.timestamp === "string" ? record.timestamp : undefined,
        payload: parsed,
      };
    }
    return { type, payload: parsed };
  } catch {
    return { type, payload: raw };
  }
}

export function useVaultEvents(handlers: VaultEventHandlers = {}): UseVaultEventsResult {
  const { enabled = true } = handlers;
  const [connected, setConnected] = useState(false);
  const [mode, setMode] = useState<VaultEventConnectionMode>(enabled ? "connecting" : "idle");

  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;

  useEffect(() => {
    if (!enabled || typeof window === "undefined" || typeof EventSource === "undefined") {
      setConnected(false);
      setMode("idle");
      return;
    }

    let disposed = false;
    let source: EventSource | null = null;
    let reconnectTimer: number | null = null;
    let pollTimer: number | null = null;
    let reconnectDelay = INITIAL_RECONNECT_MS;

    const dispatch = (event: VaultEvent) => {
      const current = handlersRef.current;
      current.onEvent?.(event);
      switch (event.type) {
        case "note-updated":
          current.onNoteUpdated?.(event);
          break;
        case "note-deleted":
          current.onNoteDeleted?.(event);
          break;
        case "tree-changed":
          current.onTreeChanged?.(event);
          break;
        case "research-updated":
          current.onResearchUpdated?.(event);
          break;
        case "sync-status":
          current.onSyncStatus?.(event);
          break;
      }
    };

    const stopPolling = () => {
      if (pollTimer !== null) {
        window.clearInterval(pollTimer);
        pollTimer = null;
      }
    };

    const startPolling = () => {
      if (pollTimer !== null || disposed) return;
      setMode("polling");
      pollTimer = window.setInterval(() => {
        if (!disposed) {
          handlersRef.current.onPollFallback?.();
        }
      }, POLL_FALLBACK_INTERVAL_MS);
    };

    const closeSource = () => {
      if (source) {
        source.close();
        source = null;
      }
    };

    const scheduleReconnect = () => {
      if (disposed || reconnectTimer !== null) return;
      const delay = reconnectDelay;
      reconnectDelay = Math.min(delay * 2, MAX_RECONNECT_MS);
      reconnectTimer = window.setTimeout(() => {
        reconnectTimer = null;
        void connect();
      }, delay);
    };

    const connect = async () => {
      if (disposed) return;
      closeSource();
      if (pollTimer === null) {
        setMode("connecting");
      }

      let ticket = "";
      try {
        const issued = await getEventsTicket();
        ticket = issued.ticket;
      } catch {
        if (disposed) return;
        setConnected(false);
        startPolling();
        scheduleReconnect();
        return;
      }
      if (disposed) return;

      const url = buildApiUrl("/api/events", ticket ? { ticket } : undefined);
      let nextSource: EventSource;
      try {
        nextSource = new EventSource(url);
      } catch {
        setConnected(false);
        startPolling();
        scheduleReconnect();
        return;
      }

      source = nextSource;

      nextSource.onopen = () => {
        if (disposed || source !== nextSource) return;
        reconnectDelay = INITIAL_RECONNECT_MS;
        stopPolling();
        setConnected(true);
        setMode("sse");
      };

      for (const eventType of EVENT_TYPES) {
        nextSource.addEventListener(eventType, (event) => {
          if (disposed || source !== nextSource) return;
          const message = event as MessageEvent<string>;
          dispatch(parseEventData(eventType, message.data));
        });
      }

      nextSource.onmessage = (event) => {
        if (disposed || source !== nextSource) return;
        try {
          const parsed: unknown = JSON.parse(event.data);
          if (parsed && typeof parsed === "object" && "type" in parsed) {
            const candidate = (parsed as { type?: unknown }).type;
            if (
              typeof candidate === "string" &&
              (EVENT_TYPES as readonly string[]).includes(candidate)
            ) {
              dispatch(parseEventData(candidate as VaultEventType, event.data));
            }
          }
        } catch {
          // Ignore non-JSON keepalive or unrecognized messages.
        }
      };

      nextSource.onerror = () => {
        if (disposed || source !== nextSource) return;
        closeSource();
        setConnected(false);
        startPolling();
        scheduleReconnect();
      };
    };

    void connect();

    return () => {
      disposed = true;
      closeSource();
      stopPolling();
      if (reconnectTimer !== null) {
        window.clearTimeout(reconnectTimer);
      }
    };
  }, [enabled]);

  return { connected, mode };
}
