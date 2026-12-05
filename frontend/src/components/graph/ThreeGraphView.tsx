"use client";

import * as React from "react";
import * as THREE from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import {
  Camera,
  ChevronRight,
  Download,
  ExternalLink,
  Focus,
  Maximize2,
  Pin,
  PinOff,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { getGraph } from "@/lib/api";
import type { GraphPayload, GraphSettings } from "@/lib/types";
import {
  buildFullAdjacency,
  DEFAULT_GRAPH_SETTINGS,
  filterGraphData,
  GRAPH_SETTING_LIMITS,
  GraphSimulation,
  normalizeGraphSettings,
  type FilteredGraph,
  type GraphBounds,
  type GraphMode,
  type GraphPhysicsParams,
  type SimNode,
} from "@/lib/graphPhysics";
import { cn } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";

export interface ThreeGraphViewProps {
  theme: "dark" | "light";
  currentPath?: string;
  settings?: GraphSettings;
  onSettingsChange?: (next: GraphSettings) => void;
  onOpenNote: (path: string) => void;
  refreshKey?: number | string;
  active?: boolean;
  className?: string;
}

interface ThemePalette {
  bgHex: string;
  bg: THREE.Color;
  noteNode: THREE.Color;
  tagNode: THREE.Color;
  selected: THREE.Color;
  hovered: THREE.Color;
  pinned: THREE.Color;
  edgeDefault: THREE.Color;
  edgeTag: THREE.Color;
  dependsOn: THREE.Color;
  contradicts: THREE.Color;
  implementsRel: THREE.Color;
  extendsRel: THREE.Color;
  labelColor: string;
  labelAccent: string;
  labelMuted: string;
  labelBg: string;
  labelBgSoft: string;
}

function createPalette(theme: "dark" | "light"): ThemePalette {
  if (theme === "dark") {
    return {
      bgHex: "#000000",
      bg: new THREE.Color("#000000"),
      noteNode: new THREE.Color("#e6e4d8"),
      tagNode: new THREE.Color("#9cab91"),
      selected: new THREE.Color("#d4b46c"),
      hovered: new THREE.Color("#f6e7be"),
      pinned: new THREE.Color("#b69b5b"),
      edgeDefault: new THREE.Color("#68675f"),
      edgeTag: new THREE.Color("#5f7058"),
      dependsOn: new THREE.Color("#818cf8"),
      contradicts: new THREE.Color("#f87171"),
      implementsRel: new THREE.Color("#34d399"),
      extendsRel: new THREE.Color("#fbbf24"),
      labelColor: "rgba(233, 232, 223, 0.94)",
      labelAccent: "#e4c986",
      labelMuted: "rgba(182, 180, 168, 0.78)",
      labelBg: "rgba(0, 0, 0, 0.78)",
      labelBgSoft: "rgba(0, 0, 0, 0.48)",
    };
  }
  return {
    bgHex: "#f7f6f2",
    bg: new THREE.Color("#f7f6f2"),
    noteNode: new THREE.Color("#2b2d27"),
    tagNode: new THREE.Color("#3f5244"),
    selected: new THREE.Color("#7b6227"),
    hovered: new THREE.Color("#9c7926"),
    pinned: new THREE.Color("#85682a"),
    edgeDefault: new THREE.Color("#85877b"),
    edgeTag: new THREE.Color("#5d7561"),
    dependsOn: new THREE.Color("#4f46e5"),
    contradicts: new THREE.Color("#dc2626"),
    implementsRel: new THREE.Color("#059669"),
    extendsRel: new THREE.Color("#d97706"),
    labelColor: "rgba(28, 29, 25, 0.94)",
    labelAccent: "#6b531c",
    labelMuted: "rgba(68, 70, 62, 0.8)",
    labelBg: "rgba(247, 246, 242, 0.88)",
    labelBgSoft: "rgba(247, 246, 242, 0.62)",
  };
}

const RELATION_LEGEND = [
  { key: "depends-on", label: "Depends on", dark: "#818cf8", light: "#4f46e5" },
  { key: "contradicts", label: "Contradicts", dark: "#f87171", light: "#dc2626" },
  { key: "implements", label: "Implements", dark: "#34d399", light: "#059669" },
  { key: "extends", label: "Extends", dark: "#fbbf24", light: "#d97706" },
  { key: "references", label: "Default link", dark: "#68675f", light: "#85877b" },
  { key: "tag", label: "Tag node", dark: "#9cab91", light: "#3f5244" },
] as const;

function resolveEdgeColor(edgeType: string, palette: ThemePalette): THREE.Color {
  switch (edgeType) {
    case "depends-on":
      return palette.dependsOn;
    case "contradicts":
      return palette.contradicts;
    case "implements":
      return palette.implementsRel;
    case "extends":
      return palette.extendsRel;
    case "tag":
      return palette.edgeTag;
    default:
      return palette.edgeDefault;
  }
}

function createGlowTexture(): THREE.CanvasTexture {
  const size = 128;
  const canvas = document.createElement("canvas");
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext("2d");
  if (ctx) {
    const center = size * 0.5;
    const grad = ctx.createRadialGradient(center, center, 0, center, center, center);
    grad.addColorStop(0.0, "rgba(255, 255, 255, 0.95)");
    grad.addColorStop(0.22, "rgba(255, 255, 255, 0.55)");
    grad.addColorStop(0.55, "rgba(255, 255, 255, 0.14)");
    grad.addColorStop(1.0, "rgba(255, 255, 255, 0.0)");
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, size, size);
  }
  const tex = new THREE.CanvasTexture(canvas);
  tex.needsUpdate = true;
  return tex;
}

const EDGE_VERTEX_SHADER = `
  attribute vec3 aColor;
  attribute float aAlpha;
  varying vec3 vColor;
  varying float vAlpha;
  void main() {
    vColor = aColor;
    vAlpha = aAlpha;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
  }
`;

const EDGE_FRAGMENT_SHADER = `
  varying vec3 vColor;
  varying float vAlpha;
  void main() {
    if (vAlpha <= 0.005) discard;
    gl_FragColor = vec4(vColor, vAlpha);
    #include <colorspace_fragment>
  }
`;

const GLOW_VERTEX_SHADER = `
  attribute float aSize;
  attribute vec3 aColor;
  attribute float aAlpha;
  uniform float uPixelRatio;
  uniform float uViewportHeight;
  varying vec3 vColor;
  varying float vAlpha;
  void main() {
    vColor = aColor;
    vAlpha = aAlpha;
    vec4 mvPosition = modelViewMatrix * vec4(position, 1.0);
    float dist = max(12.0, -mvPosition.z);
    float scale = max(240.0, uViewportHeight * 0.64);
    gl_PointSize = clamp(aSize * uPixelRatio * (scale / dist), 4.0, 160.0);
    gl_Position = projectionMatrix * mvPosition;
  }
`;

const GLOW_FRAGMENT_SHADER = `
  uniform sampler2D uTexture;
  varying vec3 vColor;
  varying float vAlpha;
  void main() {
    if (vAlpha <= 0.005) discard;
    vec4 tex = texture2D(uTexture, gl_PointCoord);
    float a = tex.a * vAlpha;
    if (a <= 0.005) discard;
    gl_FragColor = vec4(vColor * tex.rgb, a);
    #include <colorspace_fragment>
  }
`;

const UP_VEC = new THREE.Vector3(0, 1, 0);
const Z_AXIS = new THREE.Vector3(0, 0, 1);
const MAX_ACCEPTED_LABELS = 96;
const FALLBACK_NOTE_LIMIT = 120;
const EMPTY_GRAPH: FilteredGraph = {
  nodes: [],
  edges: [],
  idToIndex: new Map(),
  adjacency: new Map(),
  neighborsByIndex: [],
  incidentEdgesByIndex: [],
};

interface FlyState {
  active: boolean;
  elapsed: number;
  duration: number;
  startPos: THREE.Vector3;
  endPos: THREE.Vector3;
  startTarget: THREE.Vector3;
  endTarget: THREE.Vector3;
}

interface NeighborInfo {
  node: SimNode;
  relation: string;
}

export function ThreeGraphView({
  theme,
  currentPath,
  settings: incomingSettings,
  onSettingsChange,
  onOpenNote,
  refreshKey,
  active = true,
  className,
}: ThreeGraphViewProps) {
  const containerRef = React.useRef<HTMLDivElement | null>(null);
  const canvasHostRef = React.useRef<HTMLDivElement | null>(null);
  const labelLayerRef = React.useRef<HTMLDivElement | null>(null);

  const [graphSettings, setGraphSettings] = React.useState<Required<GraphSettings>>(() =>
    normalizeGraphSettings(incomingSettings),
  );
  const [mode, setMode] = React.useState<GraphMode>("2d");
  const [animate, setAnimate] = React.useState(true);
  const [reducedMotion, setReducedMotion] = React.useState(false);

  const [searchDraft, setSearchDraft] = React.useState("");
  const [debouncedQuery, setDebouncedQuery] = React.useState("");

  const [rawPayload, setRawPayload] = React.useState<GraphPayload>({ nodes: [], edges: [] });
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [webglFailed, setWebglFailed] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);

  const [selectedId, setSelectedId] = React.useState<string>("");
  const [localFocusId, setLocalFocusId] = React.useState<string>(currentPath ?? "");
  const [pinnedVersion, setPinnedVersion] = React.useState(0);
  const [manualRefreshSeq, setManualRefreshSeq] = React.useState(0);

  const simRef = React.useRef<GraphSimulation | null>(null);
  if (!simRef.current) {
    simRef.current = new GraphSimulation(256, 512);
  }

  const paletteRef = React.useRef<ThemePalette | null>(null);
  const themeRef = React.useRef<"dark" | "light">(theme);
  const getPalette = React.useCallback((): ThemePalette => {
    if (!paletteRef.current) {
      paletteRef.current = createPalette(themeRef.current);
    }
    return paletteRef.current;
  }, []);

  const labelElsRef = React.useRef<HTMLSpanElement[]>([]);
  const filteredRef = React.useRef<FilteredGraph>(EMPTY_GRAPH);
  const settingsRef = React.useRef<Required<GraphSettings>>(graphSettings);
  const modeRef = React.useRef<GraphMode>(mode);
  const appliedModeRef = React.useRef<GraphMode>(mode);
  const animateRef = React.useRef<boolean>(animate);
  const reducedMotionRef = React.useRef<boolean>(reducedMotion);
  const activeRef = React.useRef<boolean>(active);
  const selectedIdRef = React.useRef<string>(selectedId);
  const prevNavIdRef = React.useRef<string>("");
  const hoverIndexRef = React.useRef<number>(-1);
  const onOpenNoteRef = React.useRef(onOpenNote);
  const onSettingsChangeRef = React.useRef(onSettingsChange);

  const dirtyVisualsRef = React.useRef(true);
  const hasFittedRef = React.useRef(false);
  const scheduleFrameRef = React.useRef<(() => void) | null>(null);
  const cancelDragRef = React.useRef<(() => void) | null>(null);
  const rebuildGpuRef = React.useRef<((nodeCap: number, edgeCap: number) => void) | null>(null);
  const flyToBoundsRef = React.useRef<((targetMode?: GraphMode, instant?: boolean) => void) | null>(
    null,
  );
  const flyToNodeRef = React.useRef<((index: number) => void) | null>(null);
  const zoomByRef = React.useRef<((factor: number) => void) | null>(null);
  const exportPngRef = React.useRef<(() => void) | null>(null);
  const applyThemeRef = React.useRef<((nextTheme: "dark" | "light") => void) | null>(null);

  const markDirty = React.useCallback(() => {
    dirtyVisualsRef.current = true;
    scheduleFrameRef.current?.();
  }, []);

  const safeReheat = React.useCallback(
    (amount: number) => {
      if (!reducedMotionRef.current) {
        simRef.current?.reheat(amount);
      }
      markDirty();
    },
    [markDirty],
  );

  React.useEffect(() => {
    onOpenNoteRef.current = onOpenNote;
  }, [onOpenNote]);

  React.useEffect(() => {
    onSettingsChangeRef.current = onSettingsChange;
  }, [onSettingsChange]);

  React.useEffect(() => {
    if (!incomingSettings) return;
    const normalized = normalizeGraphSettings(incomingSettings);
    setGraphSettings((prev) => {
      const same = (Object.keys(DEFAULT_GRAPH_SETTINGS) as Array<keyof GraphSettings>).every(
        (key) => prev[key] === normalized[key],
      );
      return same ? prev : normalized;
    });
  }, [incomingSettings]);

  React.useEffect(() => {
    settingsRef.current = graphSettings;
    simRef.current?.updateRadii(graphSettings.nodeSize);
    markDirty();
  }, [graphSettings, markDirty]);

  React.useEffect(() => {
    modeRef.current = mode;
    if (appliedModeRef.current !== mode) {
      appliedModeRef.current = mode;
      simRef.current?.setMode(mode, reducedMotionRef.current);
      flyToBoundsRef.current?.(mode, reducedMotionRef.current);
    }
    markDirty();
  }, [mode, markDirty]);

  React.useEffect(() => {
    animateRef.current = animate;
    if (animate && !reducedMotionRef.current) {
      simRef.current?.reheat(0.18);
    }
    markDirty();
  }, [animate, markDirty]);

  React.useEffect(() => {
    reducedMotionRef.current = reducedMotion;
    if (reducedMotion && simRef.current) {
      const params: GraphPhysicsParams = {
        centerForce: settingsRef.current.centerForce,
        repelForce: settingsRef.current.repelForce,
        linkForce: settingsRef.current.linkForce,
        linkDistance: settingsRef.current.linkDistance,
        nodeSize: settingsRef.current.nodeSize,
        mode: modeRef.current,
        animate: false,
        reducedMotion: true,
      };
      simRef.current.settle(160, params);
      markDirty();
    } else if (!reducedMotion && animateRef.current) {
      markDirty();
    }
  }, [reducedMotion, markDirty]);

  React.useEffect(() => {
    activeRef.current = active;
    if (active) {
      markDirty();
    }
  }, [active, markDirty]);

  React.useEffect(() => {
    selectedIdRef.current = selectedId;
    markDirty();
  }, [selectedId, markDirty]);

  React.useEffect(() => {
    if (currentPath && !localFocusId) {
      setLocalFocusId(currentPath);
    }
  }, [currentPath, localFocusId]);

  React.useEffect(() => {
    themeRef.current = theme;
    paletteRef.current = createPalette(theme);
    applyThemeRef.current?.(theme);
    markDirty();
  }, [theme, markDirty]);

  React.useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const update = () => setReducedMotion(mq.matches);
    update();
    mq.addEventListener("change", update);
    return () => mq.removeEventListener("change", update);
  }, []);

  React.useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchDraft);
    }, 150);
    return () => window.clearTimeout(timer);
  }, [searchDraft]);

  React.useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;
    setLoading(true);
    setError(null);

    getGraph(undefined, controller.signal)
      .then((payload) => {
        if (cancelled) return;
        setRawPayload({
          nodes: payload?.nodes ?? [],
          edges: payload?.edges ?? [],
        });
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (cancelled || controller.signal.aborted) return;
        setError(err instanceof Error ? err.message : "Failed to load graph");
        setLoading(false);
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [refreshKey, manualRefreshSeq]);

  const fullAdjacency = React.useMemo(
    () => buildFullAdjacency(rawPayload.edges ?? []),
    [rawPayload.edges],
  );

  const effectiveFocusId = React.useMemo(() => {
    if (localFocusId && rawPayload.nodes.some((n) => n.id === localFocusId)) {
      return localFocusId;
    }
    if (selectedId && rawPayload.nodes.some((n) => n.id === selectedId)) {
      return selectedId;
    }
    if (currentPath && rawPayload.nodes.some((n) => n.id === currentPath)) {
      return currentPath;
    }
    return rawPayload.nodes[0]?.id ?? "";
  }, [localFocusId, selectedId, currentPath, rawPayload.nodes]);

  const filtered = React.useMemo(() => {
    return filterGraphData(
      rawPayload,
      {
        scope: graphSettings.scope,
        depth: graphSettings.depth,
        focusId: effectiveFocusId,
        query: debouncedQuery,
        showTags: graphSettings.showTags,
        showOrphans: graphSettings.showOrphans,
      },
      fullAdjacency,
    );
  }, [
    rawPayload,
    fullAdjacency,
    graphSettings.scope,
    graphSettings.depth,
    graphSettings.showTags,
    graphSettings.showOrphans,
    effectiveFocusId,
    debouncedQuery,
  ]);

  React.useEffect(() => {
    cancelDragRef.current?.();
    filteredRef.current = filtered;
    const sim = simRef.current;
    if (!sim) return;

    const isFirstPopulate = !hasFittedRef.current && filtered.nodes.length > 0;
    sim.setData(
      filtered.nodes,
      filtered.edges,
      settingsRef.current.nodeSize,
      modeRef.current,
      !isFirstPopulate,
    );

    const params: GraphPhysicsParams = {
      centerForce: settingsRef.current.centerForce,
      repelForce: settingsRef.current.repelForce,
      linkForce: settingsRef.current.linkForce,
      linkDistance: settingsRef.current.linkDistance,
      nodeSize: settingsRef.current.nodeSize,
      mode: modeRef.current,
      animate: animateRef.current,
      reducedMotion: reducedMotionRef.current,
    };

    if (reducedMotionRef.current) {
      sim.settle(160, params);
    } else if (isFirstPopulate) {
      sim.settle(42, params);
      sim.reheat(0.85);
    } else {
      sim.reheat(0.55);
    }

    rebuildGpuRef.current?.(filtered.nodes.length, filtered.edges.length);

    const layer = labelLayerRef.current;
    if (layer) {
      const palette = getPalette();
      const frag = document.createDocumentFragment();
      const nextEls: HTMLSpanElement[] = new Array(filtered.nodes.length);
      for (let i = 0; i < filtered.nodes.length; i++) {
        const node = filtered.nodes[i];
        const el = document.createElement("span");
        el.textContent = node.title;
        el.className =
          "pointer-events-none absolute left-0 top-0 max-w-[180px] select-none truncate whitespace-nowrap rounded px-1 py-0.5 text-[11px] font-medium leading-none will-change-transform";
        el.style.color = node.kind === "tag" ? palette.labelMuted : palette.labelColor;
        el.style.backgroundColor = palette.labelBgSoft;
        el.style.opacity = "0";
        el.style.visibility = "hidden";
        el.style.transform = "translate3d(-9999px,-9999px,0)";
        frag.appendChild(el);
        nextEls[i] = el;
      }
      layer.replaceChildren(frag);
      labelElsRef.current = nextEls;
    }

    if (selectedIdRef.current && !filtered.idToIndex.has(selectedIdRef.current)) {
      setSelectedId("");
      prevNavIdRef.current = "";
    }
    hoverIndexRef.current = -1;

    if (isFirstPopulate) {
      hasFittedRef.current = true;
      flyToBoundsRef.current?.(modeRef.current, true);
    }
    markDirty();
  }, [filtered, getPalette, markDirty]);

  const updateSettings = React.useCallback(
    (patch: Partial<GraphSettings>, reheatAmount = 0) => {
      setGraphSettings((prev) => {
        const next = normalizeGraphSettings({ ...prev, ...patch });
        onSettingsChangeRef.current?.(next);
        return next;
      });
      if (reheatAmount > 0) {
        safeReheat(reheatAmount);
      } else {
        markDirty();
      }
    },
    [safeReheat, markDirty],
  );

  const handleModeChange = React.useCallback(
    (nextMode: GraphMode) => {
      if (modeRef.current === nextMode) return;
      modeRef.current = nextMode;
      appliedModeRef.current = nextMode;
      simRef.current?.setMode(nextMode, reducedMotionRef.current);
      flyToBoundsRef.current?.(nextMode, reducedMotionRef.current);
      setMode(nextMode);
      markDirty();
    },
    [markDirty],
  );

  const handleRestoreDefaults = React.useCallback(() => {
    const next = { ...DEFAULT_GRAPH_SETTINGS };
    setGraphSettings(next);
    setAnimate(true);
    setSearchDraft("");
    setDebouncedQuery("");
    onSettingsChangeRef.current?.(next);
    safeReheat(0.65);
  }, [safeReheat]);

  const selectedIndex = React.useMemo(() => {
    if (!selectedId) return -1;
    return filtered.idToIndex.get(selectedId) ?? -1;
  }, [selectedId, filtered]);

  const selectedNode: SimNode | null =
    selectedIndex >= 0 ? (filtered.nodes[selectedIndex] ?? null) : null;

  const selectedNeighbors = React.useMemo<NeighborInfo[]>(() => {
    if (selectedIndex < 0) return [];
    const edgeIndices = filtered.incidentEdgesByIndex[selectedIndex] ?? [];
    const byNeighbor = new Map<number, string>();
    for (let i = 0; i < edgeIndices.length; i++) {
      const e = filtered.edges[edgeIndices[i]];
      if (!e) continue;
      const other = e.sourceIndex === selectedIndex ? e.targetIndex : e.sourceIndex;
      if (!byNeighbor.has(other)) {
        byNeighbor.set(other, e.type);
      }
    }
    const list: NeighborInfo[] = [];
    const neighborIndices = filtered.neighborsByIndex[selectedIndex] ?? [];
    for (let i = 0; i < neighborIndices.length; i++) {
      const idx = neighborIndices[i];
      const n = filtered.nodes[idx];
      if (!n) continue;
      list.push({ node: n, relation: byNeighbor.get(idx) ?? "references" });
    }
    list.sort((a, b) => a.node.title.localeCompare(b.node.title));
    return list;
  }, [selectedIndex, filtered]);

  const isSelectedPinned = React.useMemo(() => {
    void pinnedVersion;
    if (selectedIndex < 0 || !simRef.current) return false;
    return simRef.current.isPinned(selectedIndex);
  }, [selectedIndex, pinnedVersion]);

  const handleTogglePin = React.useCallback(() => {
    const sim = simRef.current;
    if (!sim || selectedIndex < 0) return;
    if (sim.isPinned(selectedIndex)) {
      sim.unpin(selectedIndex);
      if (reducedMotionRef.current) {
        const params: GraphPhysicsParams = {
          centerForce: settingsRef.current.centerForce,
          repelForce: settingsRef.current.repelForce,
          linkForce: settingsRef.current.linkForce,
          linkDistance: settingsRef.current.linkDistance,
          nodeSize: settingsRef.current.nodeSize,
          mode: modeRef.current,
          animate: false,
          reducedMotion: true,
        };
        sim.settle(80, params);
      }
    } else {
      sim.pin(selectedIndex);
    }
    setPinnedVersion((v) => v + 1);
    markDirty();
  }, [selectedIndex, markDirty]);

  const handleFocusLocal = React.useCallback(
    (nodeId: string) => {
      if (nodeId.startsWith("tag:")) {
        const tagValue = nodeId.slice(4);
        const query = tagValue.includes(" ") ? `tag:"${tagValue}"` : `tag:${tagValue}`;
        setSearchDraft(query);
        setDebouncedQuery(query);
        return;
      }
      setLocalFocusId(nodeId);
      updateSettings({ scope: "local" }, 0.6);
    },
    [updateSettings],
  );

  const handleTagChipClick = React.useCallback((tag: string) => {
    const query = tag.includes(" ") ? `tag:"${tag}"` : `tag:${tag}`;
    setSearchDraft(query);
    setDebouncedQuery(query);
  }, []);

  React.useEffect(() => {
    const host = canvasHostRef.current;
    if (!host) return;

    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({
        antialias: true,
        alpha: false,
        powerPreference: "high-performance",
        preserveDrawingBuffer: true,
      });
    } catch {
      setWebglFailed(true);
      return;
    }

    setWebglFailed(false);
    const palette0 = getPalette();
    renderer.setClearColor(palette0.bg, 1);
    renderer.toneMapping = THREE.NoToneMapping;

    const canvas = renderer.domElement;
    canvas.style.display = "block";
    canvas.style.width = "100%";
    canvas.style.height = "100%";
    canvas.style.touchAction = "none";
    canvas.style.outline = "none";
    host.appendChild(canvas);

    const scene = new THREE.Scene();
    scene.background = palette0.bg.clone();

    const initWidth = Math.max(1, host.clientWidth);
    const initHeight = Math.max(1, host.clientHeight);
    let lastW = initWidth;
    let lastH = initHeight;
    let lastDpr = Math.min(window.devicePixelRatio || 1, 2);

    renderer.setPixelRatio(lastDpr);
    renderer.setSize(initWidth, initHeight, false);

    const camera = new THREE.PerspectiveCamera(46, initWidth / initHeight, 1, 8000);
    camera.position.set(0, 0, 420);

    const controls = new OrbitControls(camera, canvas);
    controls.enableDamping = true;
    controls.dampingFactor = 0.085;
    controls.screenSpacePanning = true;
    controls.minDistance = 28;
    controls.maxDistance = 3200;
    controls.zoomSpeed = 1.05;

    const applyControlsMode = (m: GraphMode) => {
      if (m === "2d") {
        controls.enableRotate = false;
        controls.mouseButtons.LEFT = THREE.MOUSE.PAN;
        controls.mouseButtons.MIDDLE = THREE.MOUSE.DOLLY;
        controls.mouseButtons.RIGHT = THREE.MOUSE.PAN;
      } else {
        controls.enableRotate = true;
        controls.mouseButtons.LEFT = THREE.MOUSE.ROTATE;
        controls.mouseButtons.MIDDLE = THREE.MOUSE.DOLLY;
        controls.mouseButtons.RIGHT = THREE.MOUSE.PAN;
      }
    };
    applyControlsMode(modeRef.current);

    const fly: FlyState = {
      active: false,
      elapsed: 0,
      duration: 0.55,
      startPos: new THREE.Vector3(),
      endPos: new THREE.Vector3(),
      startTarget: new THREE.Vector3(),
      endTarget: new THREE.Vector3(),
    };

    const sphereGeo = new THREE.SphereGeometry(1, 18, 12);
    const nodeMat = new THREE.MeshBasicMaterial({ color: 0xffffff });

    const coneGeo = new THREE.ConeGeometry(0.78, 2.25, 8);
    const arrowMat = new THREE.MeshBasicMaterial({ color: 0xffffff });

    const ringGeo = new THREE.RingGeometry(1.38, 1.56, 40);
    const hoverRingMat = new THREE.MeshBasicMaterial({
      color: palette0.hovered.clone(),
      side: THREE.DoubleSide,
      transparent: true,
      opacity: 0.92,
      depthWrite: false,
    });
    const hoverRing = new THREE.Mesh(ringGeo, hoverRingMat);
    hoverRing.visible = false;
    hoverRing.renderOrder = 4;
    scene.add(hoverRing);

    const selectedRingMat = new THREE.MeshBasicMaterial({
      color: palette0.selected.clone(),
      side: THREE.DoubleSide,
      transparent: true,
      opacity: 0.95,
      depthWrite: false,
    });
    const selectedRing = new THREE.Mesh(ringGeo, selectedRingMat);
    selectedRing.visible = false;
    selectedRing.renderOrder = 5;
    scene.add(selectedRing);

    let edgeGeo = new THREE.BufferGeometry();
    const edgeMat = new THREE.ShaderMaterial({
      vertexShader: EDGE_VERTEX_SHADER,
      fragmentShader: EDGE_FRAGMENT_SHADER,
      transparent: true,
      depthWrite: false,
    });
    const edgeLines = new THREE.LineSegments(edgeGeo, edgeMat);
    edgeLines.frustumCulled = false;
    edgeLines.renderOrder = 1;
    scene.add(edgeLines);

    const glowTexture = createGlowTexture();
    let glowGeo = new THREE.BufferGeometry();
    const glowMat = new THREE.ShaderMaterial({
      uniforms: {
        uPixelRatio: { value: lastDpr },
        uViewportHeight: { value: lastH },
        uTexture: { value: glowTexture },
      },
      vertexShader: GLOW_VERTEX_SHADER,
      fragmentShader: GLOW_FRAGMENT_SHADER,
      transparent: true,
      depthWrite: false,
      blending: palette0.bgHex === "#000000" ? THREE.AdditiveBlending : THREE.NormalBlending,
    });
    const glowPoints = new THREE.Points(glowGeo, glowMat);
    glowPoints.frustumCulled = false;
    glowPoints.renderOrder = 2;
    scene.add(glowPoints);

    let nodeCapacity = 0;
    let edgeCapacity = 0;
    let nodeMesh: THREE.InstancedMesh | null = null;
    let arrowMesh: THREE.InstancedMesh | null = null;
    let nodeBoundsDirty = true;

    let edgePosBuf = new Float32Array(0);
    let edgeColBuf = new Float32Array(0);
    let edgeAlphaBuf = new Float32Array(0);
    let glowPosBuf = new Float32Array(0);
    let glowColBuf = new Float32Array(0);
    let glowAlphaBuf = new Float32Array(0);
    let glowSizeBuf = new Float32Array(0);

    let highlightFlags = new Uint8Array(0);
    let edgeHighlightFlags = new Uint8Array(0);
    let labelOrder = new Int32Array(0);
    let labelScores = new Float32Array(0);
    let labelProjX = new Float32Array(0);
    let labelProjY = new Float32Array(0);
    let labelOpacityBuf = new Float32Array(0);
    let labelKindBuf = new Uint8Array(0);
    let lastLabelVis = new Uint8Array(0);
    let lastLabelOp = new Float32Array(0);
    let lastLabelX = new Float32Array(0);
    let lastLabelY = new Float32Array(0);
    let lastLabelStyleKey = new Uint8Array(0);
    const labelRects = new Float32Array(MAX_ACCEPTED_LABELS * 4);

    const compareLabelOrder = (a: number, b: number): number => labelScores[b] - labelScores[a];

    const bounds: GraphBounds = {
      minX: -60,
      maxX: 60,
      minY: -60,
      maxY: 60,
      minZ: 0,
      maxZ: 0,
      cx: 0,
      cy: 0,
      cz: 0,
      radius: 60,
    };

    const simParams: GraphPhysicsParams = {
      centerForce: settingsRef.current.centerForce,
      repelForce: settingsRef.current.repelForce,
      linkForce: settingsRef.current.linkForce,
      linkDistance: settingsRef.current.linkDistance,
      nodeSize: settingsRef.current.nodeSize,
      mode: modeRef.current,
      animate: animateRef.current,
      reducedMotion: reducedMotionRef.current,
    };

    let rafId = 0;
    let lastTime = performance.now();
    let disposed = false;
    let contextLost = false;

    const scheduleFrame = () => {
      if (disposed || contextLost || !activeRef.current) return;
      if (rafId !== 0) return;
      lastTime = performance.now();
      rafId = window.requestAnimationFrame(frame);
    };
    scheduleFrameRef.current = scheduleFrame;

    const stopFrame = () => {
      if (rafId !== 0) {
        window.cancelAnimationFrame(rafId);
        rafId = 0;
      }
    };

    const ensureGpuBuffers = (reqNodes: number, reqEdges: number) => {
      if (reqNodes > nodeCapacity || !nodeMesh) {
        const nextCap = Math.max(64, reqNodes, nodeCapacity * 2);
        if (nodeMesh) {
          scene.remove(nodeMesh);
          nodeMesh.dispose();
        }
        nodeMesh = new THREE.InstancedMesh(sphereGeo, nodeMat, nextCap);
        nodeMesh.frustumCulled = false;
        nodeMesh.renderOrder = 3;
        nodeMesh.count = 0;
        nodeMesh.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
        scene.add(nodeMesh);

        const nextGlowGeo = new THREE.BufferGeometry();
        glowPosBuf = new Float32Array(nextCap * 3);
        glowColBuf = new Float32Array(nextCap * 3);
        glowAlphaBuf = new Float32Array(nextCap);
        glowSizeBuf = new Float32Array(nextCap);

        const posAttr = new THREE.BufferAttribute(glowPosBuf, 3);
        posAttr.setUsage(THREE.DynamicDrawUsage);
        const colAttr = new THREE.BufferAttribute(glowColBuf, 3);
        colAttr.setUsage(THREE.DynamicDrawUsage);
        const alphaAttr = new THREE.BufferAttribute(glowAlphaBuf, 1);
        alphaAttr.setUsage(THREE.DynamicDrawUsage);
        const sizeAttr = new THREE.BufferAttribute(glowSizeBuf, 1);
        sizeAttr.setUsage(THREE.DynamicDrawUsage);

        nextGlowGeo.setAttribute("position", posAttr);
        nextGlowGeo.setAttribute("aColor", colAttr);
        nextGlowGeo.setAttribute("aAlpha", alphaAttr);
        nextGlowGeo.setAttribute("aSize", sizeAttr);

        glowPoints.geometry = nextGlowGeo;
        glowGeo.dispose();
        glowGeo = nextGlowGeo;

        highlightFlags = new Uint8Array(nextCap);
        labelOrder = new Int32Array(nextCap);
        labelScores = new Float32Array(nextCap);
        labelProjX = new Float32Array(nextCap);
        labelProjY = new Float32Array(nextCap);
        labelOpacityBuf = new Float32Array(nextCap);
        labelKindBuf = new Uint8Array(nextCap);
        lastLabelVis = new Uint8Array(nextCap);
        lastLabelOp = new Float32Array(nextCap);
        lastLabelX = new Float32Array(nextCap);
        lastLabelY = new Float32Array(nextCap);
        lastLabelStyleKey = new Uint8Array(nextCap);
        nodeCapacity = nextCap;
      }

      if (reqEdges > edgeCapacity || !arrowMesh) {
        const nextCap = Math.max(64, reqEdges, edgeCapacity * 2);
        if (arrowMesh) {
          scene.remove(arrowMesh);
          arrowMesh.dispose();
        }
        arrowMesh = new THREE.InstancedMesh(coneGeo, arrowMat, nextCap);
        arrowMesh.frustumCulled = false;
        arrowMesh.renderOrder = 2;
        arrowMesh.count = 0;
        arrowMesh.visible = settingsRef.current.arrows;
        arrowMesh.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
        scene.add(arrowMesh);

        const nextEdgeGeo = new THREE.BufferGeometry();
        edgePosBuf = new Float32Array(nextCap * 2 * 3);
        edgeColBuf = new Float32Array(nextCap * 2 * 3);
        edgeAlphaBuf = new Float32Array(nextCap * 2);

        const posAttr = new THREE.BufferAttribute(edgePosBuf, 3);
        posAttr.setUsage(THREE.DynamicDrawUsage);
        const colAttr = new THREE.BufferAttribute(edgeColBuf, 3);
        colAttr.setUsage(THREE.DynamicDrawUsage);
        const alphaAttr = new THREE.BufferAttribute(edgeAlphaBuf, 1);
        alphaAttr.setUsage(THREE.DynamicDrawUsage);

        nextEdgeGeo.setAttribute("position", posAttr);
        nextEdgeGeo.setAttribute("aColor", colAttr);
        nextEdgeGeo.setAttribute("aAlpha", alphaAttr);

        edgeLines.geometry = nextEdgeGeo;
        edgeGeo.dispose();
        edgeGeo = nextEdgeGeo;

        edgeHighlightFlags = new Uint8Array(nextCap);
        edgeCapacity = nextCap;
      }

      const labelResetCount = Math.min(reqNodes, lastLabelVis.length);
      lastLabelVis.fill(0, 0, labelResetCount);
      lastLabelOp.fill(-1, 0, labelResetCount);
      lastLabelX.fill(-99999, 0, labelResetCount);
      lastLabelY.fill(-99999, 0, labelResetCount);
      lastLabelStyleKey.fill(255, 0, labelResetCount);

      if (nodeMesh) nodeMesh.count = reqNodes;
      if (arrowMesh) arrowMesh.count = settingsRef.current.arrows ? reqEdges : 0;
      edgeGeo.setDrawRange(0, reqEdges * 2);
      glowGeo.setDrawRange(0, reqNodes);
      nodeBoundsDirty = true;
      simRef.current?.computeBounds(bounds);
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };

    const currentFiltered = filteredRef.current;
    ensureGpuBuffers(currentFiltered.nodes.length, currentFiltered.edges.length);
    rebuildGpuRef.current = ensureGpuBuffers;

    const flyToBounds = (targetMode: GraphMode = modeRef.current, instant = false) => {
      applyControlsMode(targetMode);
      const sim = simRef.current;
      if (!sim) return;
      sim.computeBounds(bounds);
      const vFov = THREE.MathUtils.degToRad(camera.fov);
      const hFov = 2 * Math.atan(Math.tan(vFov * 0.5) * Math.max(0.25, camera.aspect));
      const minHalfFov = Math.min(vFov, hFov) * 0.5;
      const fitDist = Math.max(120, (bounds.radius / Math.sin(minHalfFov)) * 1.18);

      const endTarget = new THREE.Vector3(bounds.cx, bounds.cy, targetMode === "2d" ? 0 : bounds.cz);
      const endPos =
        targetMode === "2d"
          ? new THREE.Vector3(bounds.cx, bounds.cy, fitDist)
          : new THREE.Vector3(
              bounds.cx + fitDist * 0.48,
              bounds.cy + fitDist * 0.28,
              bounds.cz + fitDist * 0.82,
            );

      camera.up.set(0, 1, 0);
      if (instant || reducedMotionRef.current) {
        fly.active = false;
        camera.position.copy(endPos);
        controls.target.copy(endTarget);
        controls.update();
      } else {
        fly.startPos.copy(camera.position);
        fly.endPos.copy(endPos);
        fly.startTarget.copy(controls.target);
        fly.endTarget.copy(endTarget);
        fly.elapsed = 0;
        fly.duration = 0.58;
        fly.active = true;
      }
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };
    flyToBoundsRef.current = flyToBounds;

    const flyToNode = (index: number) => {
      const sim = simRef.current;
      if (!sim || index < 0 || index >= sim.nodeCount) return;
      const nx = sim.px[index];
      const ny = sim.py[index];
      const nz = modeRef.current === "2d" ? 0 : sim.pz[index];
      const offset = camera.position.clone().sub(controls.target);
      const endTarget = new THREE.Vector3(nx, ny, nz);
      const endPos =
        modeRef.current === "2d"
          ? new THREE.Vector3(nx, ny, Math.max(controls.minDistance, Math.abs(offset.z) || offset.length()))
          : endTarget.clone().add(offset);
      if (reducedMotionRef.current) {
        fly.active = false;
        camera.position.copy(endPos);
        controls.target.copy(endTarget);
        controls.update();
      } else {
        fly.startPos.copy(camera.position);
        fly.endPos.copy(endPos);
        fly.startTarget.copy(controls.target);
        fly.endTarget.copy(endTarget);
        fly.elapsed = 0;
        fly.duration = 0.42;
        fly.active = true;
      }
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };
    flyToNodeRef.current = flyToNode;

    const zoomBy = (factor: number) => {
      const dir = camera.position.clone().sub(controls.target);
      const len = THREE.MathUtils.clamp(dir.length() * factor, controls.minDistance, controls.maxDistance);
      dir.normalize().multiplyScalar(len);
      camera.position.copy(controls.target).add(dir);
      controls.update();
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };
    zoomByRef.current = zoomBy;

    const onControlsStart = () => {
      if (fly.active && modeRef.current === "2d") {
        const dist = Math.max(controls.minDistance, camera.position.distanceTo(controls.target));
        camera.up.set(0, 1, 0);
        camera.position.set(controls.target.x, controls.target.y, controls.target.z + dist);
        controls.update();
      }
      fly.active = false;
      scheduleFrame();
    };
    const onControlsChange = () => {
      scheduleFrame();
    };
    controls.addEventListener("start", onControlsStart);
    controls.addEventListener("change", onControlsChange);

    const applyTheme = (nextTheme: "dark" | "light") => {
      const pal = createPalette(nextTheme);
      paletteRef.current = pal;
      if (scene.background instanceof THREE.Color) {
        scene.background.copy(pal.bg);
      } else {
        scene.background = pal.bg.clone();
      }
      renderer.setClearColor(pal.bg, 1);
      hoverRingMat.color.copy(pal.hovered);
      selectedRingMat.color.copy(pal.selected);
      glowMat.blending = nextTheme === "dark" ? THREE.AdditiveBlending : THREE.NormalBlending;
      glowMat.needsUpdate = true;
      lastLabelStyleKey.fill(255);
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };
    applyThemeRef.current = applyTheme;

    const tmpMatrix = new THREE.Matrix4();
    const tmpPos = new THREE.Vector3();
    const tmpScale = new THREE.Vector3();
    const tmpQuat = new THREE.Quaternion();
    const tmpDir = new THREE.Vector3();
    const tmpColor = new THREE.Color();
    const tmpProj = new THREE.Vector3();
    const tmpCamDir = new THREE.Vector3();

    const updateLabels = (
      n: number,
      hasSpotlight: boolean,
      selectedIdx: number,
      hoverIdx: number,
    ) => {
      const sim = simRef.current;
      const els = labelElsRef.current;
      const graph = filteredRef.current;
      if (!sim || els.length === 0) return;

      const fade = settingsRef.current.textFade;
      const camDist = camera.position.distanceTo(controls.target);
      const baseZoom = Math.max(80, Math.min(900, bounds.radius * 2.4));
      const zoomRatio = baseZoom / Math.max(40, camDist);

      const palette = getPalette();
      const px = sim.px;
      const py = sim.py;
      const pz = sim.pz;

      const halfW = lastW * 0.5;
      const halfH = lastH * 0.5;
      const threshold = fade * 0.9;

      let count = 0;
      for (let i = 0; i < n && i < els.length; i++) {
        const node = graph.nodes[i];
        const isHot = i === hoverIdx || i === selectedIdx;
        const isNeighbor = hasSpotlight && highlightFlags[i] === 1;

        tmpPos.set(px[i], py[i], pz[i]);
        tmpProj.copy(tmpPos).project(camera);

        if (
          tmpProj.z < -1 ||
          tmpProj.z > 1 ||
          tmpProj.x < -1.12 ||
          tmpProj.x > 1.12 ||
          tmpProj.y < -1.12 ||
          tmpProj.y > 1.12
        ) {
          if (lastLabelVis[i] !== 0) {
            const el = els[i];
            el.style.visibility = "hidden";
            el.style.opacity = "0";
            lastLabelVis[i] = 0;
            lastLabelOp[i] = 0;
          }
          continue;
        }

        const degreeBoost = Math.min(1.6, Math.sqrt(node.degree) * 0.32);
        let opacity =
          fade <= 0.01
            ? 0.92
            : THREE.MathUtils.clamp((zoomRatio + degreeBoost - threshold) * 1.15, 0, 0.92);

        if (isHot) {
          opacity = 1;
        } else if (isNeighbor) {
          opacity = Math.max(opacity, 0.94);
        } else if (hasSpotlight) {
          opacity *= 0.14;
        }

        if (opacity < 0.05) {
          if (lastLabelVis[i] !== 0) {
            const el = els[i];
            el.style.visibility = "hidden";
            el.style.opacity = "0";
            lastLabelVis[i] = 0;
            lastLabelOp[i] = 0;
          }
          continue;
        }

        labelProjX[i] = (tmpProj.x + 1) * halfW;
        labelProjY[i] = (1 - tmpProj.y) * halfH + 10;
        labelOpacityBuf[i] = opacity;
        labelKindBuf[i] = isHot ? 2 : isNeighbor ? 1 : 0;

        labelOrder[count] = i;
        labelScores[i] = isHot ? 10000 : isNeighbor ? 5000 + node.degree : node.degree * 10 + opacity * 5;
        count++;
      }

      if (count > 1) {
        labelOrder.subarray(0, count).sort(compareLabelOrder);
      }

      let accepted = 0;
      for (let k = 0; k < count; k++) {
        const i = labelOrder[k];
        const node = graph.nodes[i];
        const el = els[i];
        const kind = labelKindBuf[i];
        const isHot = kind === 2;
        const isNeighbor = kind === 1;
        const sx = labelProjX[i];
        const sy = labelProjY[i];

        const estW = Math.min(180, Math.max(36, node.title.length * 6.2));
        const estH = 16;
        const rx0 = sx - estW * 0.5;
        const rx1 = sx + estW * 0.5;
        const ry0 = sy;
        const ry1 = sy + estH;

        let overlaps = false;
        if (!isHot) {
          if (accepted >= MAX_ACCEPTED_LABELS) {
            overlaps = true;
          } else {
            for (let r = 0; r < accepted; r++) {
              const ri = r * 4;
              if (
                rx0 < labelRects[ri + 2] &&
                rx1 > labelRects[ri] &&
                ry0 < labelRects[ri + 3] &&
                ry1 > labelRects[ri + 1]
              ) {
                overlaps = true;
                break;
              }
            }
          }
        }

        if (overlaps) {
          if (lastLabelVis[i] !== 0) {
            el.style.visibility = "hidden";
            el.style.opacity = "0";
            lastLabelVis[i] = 0;
            lastLabelOp[i] = 0;
          }
          continue;
        }

        if (accepted < MAX_ACCEPTED_LABELS) {
          const ri = accepted * 4;
          labelRects[ri] = rx0;
          labelRects[ri + 1] = ry0;
          labelRects[ri + 2] = rx1;
          labelRects[ri + 3] = ry1;
          accepted++;
        }

        const opacity = labelOpacityBuf[i];
        if (lastLabelVis[i] !== 1) {
          el.style.visibility = "visible";
          lastLabelVis[i] = 1;
        }
        if (Math.abs(lastLabelOp[i] - opacity) > 0.015) {
          el.style.opacity = opacity.toFixed(2);
          lastLabelOp[i] = opacity;
        }
        if (Math.abs(lastLabelX[i] - sx) > 0.25 || Math.abs(lastLabelY[i] - sy) > 0.25) {
          el.style.transform = `translate3d(${sx.toFixed(1)}px,${sy.toFixed(1)}px,0) translateX(-50%)`;
          lastLabelX[i] = sx;
          lastLabelY[i] = sy;
        }

        const styleKey = kind * 2 + (node.kind === "tag" ? 1 : 0);
        if (lastLabelStyleKey[i] !== styleKey) {
          el.style.color = isHot
            ? palette.labelAccent
            : node.kind === "tag"
              ? palette.labelMuted
              : palette.labelColor;
          el.style.fontWeight = isHot ? "600" : isNeighbor ? "500" : "400";
          el.style.backgroundColor = isHot || isNeighbor ? palette.labelBg : palette.labelBgSoft;
          el.style.zIndex = isHot ? "20" : isNeighbor ? "10" : "1";
          lastLabelStyleKey[i] = styleKey;
        }
      }
    };

    const syncSceneBuffers = () => {
      const sim = simRef.current;
      const graph = filteredRef.current;
      if (!sim || !nodeMesh || !arrowMesh) return;

      const n = graph.nodes.length;
      const m = graph.edges.length;
      const palette = getPalette();
      const s = settingsRef.current;
      const selectedIdx = selectedIdRef.current
        ? (graph.idToIndex.get(selectedIdRef.current) ?? -1)
        : -1;
      const hoverIdx = hoverIndexRef.current;
      const focusIdx = hoverIdx >= 0 ? hoverIdx : selectedIdx;
      const hasSpotlight = focusIdx >= 0;

      if (hasSpotlight) {
        highlightFlags.fill(0, 0, n);
        edgeHighlightFlags.fill(0, 0, m);
        highlightFlags[focusIdx] = 2;
        const nbs = graph.neighborsByIndex[focusIdx];
        if (nbs) {
          for (let i = 0; i < nbs.length; i++) {
            highlightFlags[nbs[i]] = 1;
          }
        }
        const inc = graph.incidentEdgesByIndex[focusIdx];
        if (inc) {
          for (let i = 0; i < inc.length; i++) {
            edgeHighlightFlags[inc[i]] = 1;
          }
        }
      }

      const px = sim.px;
      const py = sim.py;
      const pz = sim.pz;
      const rad = sim.radius;
      const isDark = palette.bgHex === "#000000";

      for (let i = 0; i < n; i++) {
        const node = graph.nodes[i];
        const isHovered = i === hoverIdx;
        const isSelected = i === selectedIdx;
        const isPinned = sim.isPinned(i);
        const hFlag = hasSpotlight ? highlightFlags[i] : 2;
        const dimmed = hasSpotlight && hFlag === 0;

        const scaleBoost = isHovered ? 1.24 : isSelected ? 1.16 : hFlag === 1 ? 1.07 : 1.0;
        const r = rad[i] * scaleBoost;

        tmpPos.set(px[i], py[i], pz[i]);
        tmpScale.set(r, r, r);
        tmpMatrix.compose(tmpPos, tmpQuat.identity(), tmpScale);
        nodeMesh.setMatrixAt(i, tmpMatrix);

        if (isHovered) {
          tmpColor.copy(palette.hovered);
        } else if (isSelected) {
          tmpColor.copy(palette.selected);
        } else if (isPinned) {
          tmpColor.copy(palette.pinned);
        } else if (node.kind === "tag") {
          tmpColor.copy(palette.tagNode);
        } else {
          tmpColor.copy(palette.noteNode);
        }

        if (dimmed) {
          tmpColor.lerp(palette.bg, isDark ? 0.8 : 0.72);
        }
        nodeMesh.setColorAt(i, tmpColor);

        const gi = i * 3;
        glowPosBuf[gi] = px[i];
        glowPosBuf[gi + 1] = py[i];
        glowPosBuf[gi + 2] = pz[i];

        if (isHovered || isSelected || isPinned) {
          tmpColor.copy(isHovered ? palette.hovered : isSelected ? palette.selected : palette.pinned);
        } else if (node.kind === "tag") {
          tmpColor.copy(palette.tagNode);
        } else {
          tmpColor.copy(palette.noteNode);
        }

        glowColBuf[gi] = tmpColor.r;
        glowColBuf[gi + 1] = tmpColor.g;
        glowColBuf[gi + 2] = tmpColor.b;

        const degreeBoost = Math.min(1, Math.sqrt(node.degree) * 0.25);
        let glowAlpha = isDark ? 0.24 + degreeBoost * 0.24 : 0.08 + degreeBoost * 0.07;
        if (isHovered) glowAlpha = isDark ? 0.88 : 0.34;
        else if (isSelected) glowAlpha = isDark ? 0.72 : 0.28;
        else if (isPinned) glowAlpha = isDark ? 0.56 : 0.22;
        else if (hFlag === 1 && hasSpotlight) glowAlpha = isDark ? 0.52 : 0.2;
        else if (dimmed) glowAlpha = isDark ? 0.03 : 0.015;

        glowAlphaBuf[i] = glowAlpha;
        glowSizeBuf[i] = r * (isHovered ? 4.4 : isSelected ? 3.8 : 2.9);
      }

      nodeMesh.count = n;
      nodeMesh.instanceMatrix.needsUpdate = true;
      if (nodeMesh.instanceColor) nodeMesh.instanceColor.needsUpdate = true;
      nodeBoundsDirty = true;

      glowGeo.setDrawRange(0, n);
      (glowGeo.getAttribute("position") as THREE.BufferAttribute).needsUpdate = true;
      (glowGeo.getAttribute("aColor") as THREE.BufferAttribute).needsUpdate = true;
      (glowGeo.getAttribute("aAlpha") as THREE.BufferAttribute).needsUpdate = true;
      (glowGeo.getAttribute("aSize") as THREE.BufferAttribute).needsUpdate = true;

      if (hoverIdx >= 0 && hoverIdx < n) {
        hoverRing.visible = true;
        hoverRing.position.set(px[hoverIdx], py[hoverIdx], pz[hoverIdx]);
        hoverRing.quaternion.copy(camera.quaternion);
        const rs = rad[hoverIdx] * 1.24;
        hoverRing.scale.set(rs, rs, rs);
      } else {
        hoverRing.visible = false;
      }

      if (selectedIdx >= 0 && selectedIdx < n) {
        selectedRing.visible = true;
        selectedRing.position.set(px[selectedIdx], py[selectedIdx], pz[selectedIdx]);
        selectedRing.quaternion.copy(camera.quaternion);
        const rs = rad[selectedIdx] * 1.18;
        selectedRing.scale.set(rs, rs, rs);
      } else {
        selectedRing.visible = false;
      }

      const showArrows = s.arrows;
      arrowMesh.visible = showArrows;
      arrowMesh.count = showArrows ? m : 0;

      const widthFactor = 0.65 + s.linkWidth * 0.22;
      const baseAlpha = Math.min(0.85, (isDark ? 0.36 : 0.42) * widthFactor);
      const activeAlpha = Math.min(1, (isDark ? 0.94 : 0.9) * Math.max(0.85, widthFactor));
      const dimAlpha = isDark ? 0.045 : 0.05;
      const arrowScale = 0.68 + s.linkWidth * 0.36;

      for (let i = 0; i < m; i++) {
        const edge = graph.edges[i];
        const a = edge.sourceIndex;
        const b = edge.targetIndex;
        const ax = px[a];
        const ay = py[a];
        const az = pz[a];
        const bx = px[b];
        const by = py[b];
        const bz = pz[b];

        const vi = i * 6;
        edgePosBuf[vi] = ax;
        edgePosBuf[vi + 1] = ay;
        edgePosBuf[vi + 2] = az;
        edgePosBuf[vi + 3] = bx;
        edgePosBuf[vi + 4] = by;
        edgePosBuf[vi + 5] = bz;

        const baseColor = resolveEdgeColor(edge.type, palette);
        const isLit = !hasSpotlight || edgeHighlightFlags[i] === 1;
        const alpha = hasSpotlight ? (isLit ? activeAlpha : dimAlpha) : baseAlpha;

        if (isLit && hasSpotlight && edge.type === "references") {
          tmpColor.copy(palette.selected);
        } else {
          tmpColor.copy(baseColor);
        }

        edgeColBuf[vi] = tmpColor.r;
        edgeColBuf[vi + 1] = tmpColor.g;
        edgeColBuf[vi + 2] = tmpColor.b;
        edgeColBuf[vi + 3] = tmpColor.r;
        edgeColBuf[vi + 4] = tmpColor.g;
        edgeColBuf[vi + 5] = tmpColor.b;

        const ai = i * 2;
        edgeAlphaBuf[ai] = alpha;
        edgeAlphaBuf[ai + 1] = alpha;

        if (showArrows) {
          tmpDir.set(bx - ax, by - ay, bz - az);
          const len = tmpDir.length();
          if (isLit && len > rad[b] + 2.5) {
            tmpDir.multiplyScalar(1 / len);
            const offset = rad[b] + 1.55 * arrowScale;
            tmpPos.set(bx - tmpDir.x * offset, by - tmpDir.y * offset, bz - tmpDir.z * offset);
            tmpQuat.setFromUnitVectors(UP_VEC, tmpDir);
            tmpScale.set(arrowScale, arrowScale, arrowScale);
            tmpMatrix.compose(tmpPos, tmpQuat, tmpScale);
          } else {
            tmpScale.set(0, 0, 0);
            tmpMatrix.compose(tmpPos.set(0, 0, 0), tmpQuat.identity(), tmpScale);
          }
          arrowMesh.setMatrixAt(i, tmpMatrix);
          arrowMesh.setColorAt(i, tmpColor);
        }
      }

      edgeGeo.setDrawRange(0, m * 2);
      (edgeGeo.getAttribute("position") as THREE.BufferAttribute).needsUpdate = true;
      (edgeGeo.getAttribute("aColor") as THREE.BufferAttribute).needsUpdate = true;
      (edgeGeo.getAttribute("aAlpha") as THREE.BufferAttribute).needsUpdate = true;

      if (showArrows) {
        arrowMesh.instanceMatrix.needsUpdate = true;
        if (arrowMesh.instanceColor) arrowMesh.instanceColor.needsUpdate = true;
      }

      updateLabels(n, hasSpotlight, selectedIdx, hoverIdx);
    };

    const raycaster = new THREE.Raycaster();
    const pointerNdc = new THREE.Vector2();
    const dragPlane = new THREE.Plane();
    const dragOffset = new THREE.Vector3();
    const dragAnchor = new THREE.Vector3();
    const dragHitPoint = new THREE.Vector3();

    const pickNode = (clientX: number, clientY: number): number => {
      const rect = canvas.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return -1;
      pointerNdc.x = ((clientX - rect.left) / rect.width) * 2 - 1;
      pointerNdc.y = -((clientY - rect.top) / rect.height) * 2 + 1;

      if (nodeMesh && nodeMesh.count > 0) {
        if (nodeBoundsDirty) {
          nodeMesh.computeBoundingSphere();
          nodeBoundsDirty = false;
        }
        raycaster.setFromCamera(pointerNdc, camera);
        const hits = raycaster.intersectObject(nodeMesh, false);
        if (hits.length > 0 && hits[0].instanceId !== undefined) {
          return hits[0].instanceId;
        }
      }

      const sim = simRef.current;
      if (!sim) return -1;
      const sx = clientX - rect.left;
      const sy = clientY - rect.top;
      const hw = rect.width * 0.5;
      const hh = rect.height * 0.5;
      let bestIdx = -1;
      let bestDistSq = 15 * 15;
      let bestDepth = Infinity;

      for (let i = 0; i < sim.nodeCount; i++) {
        tmpPos.set(sim.px[i], sim.py[i], sim.pz[i]);
        tmpProj.copy(tmpPos).project(camera);
        if (tmpProj.z < -1 || tmpProj.z > 1) continue;
        const pxScreen = (tmpProj.x + 1) * hw;
        const pyScreen = (1 - tmpProj.y) * hh;
        const dx = sx - pxScreen;
        const dy = sy - pyScreen;
        const dSq = dx * dx + dy * dy;
        if (dSq < bestDistSq || (Math.abs(dSq - bestDistSq) < 4 && tmpProj.z < bestDepth)) {
          bestDistSq = dSq;
          bestDepth = tmpProj.z;
          bestIdx = i;
        }
      }
      return bestIdx;
    };

    let dragNodeIdx = -1;
    let dragPointerId = -1;
    let dragStartX = 0;
    let dragStartY = 0;
    let dragMoved = false;

    const cancelActiveDrag = () => {
      if (dragNodeIdx >= 0) {
        const idx = dragNodeIdx;
        dragNodeIdx = -1;
        if (dragPointerId !== -1) {
          try {
            if (canvas.hasPointerCapture(dragPointerId)) {
              canvas.releasePointerCapture(dragPointerId);
            }
          } catch {
            /* ignore */
          }
        }
        dragPointerId = -1;
        simRef.current?.endDrag(idx);
      }
      controls.enabled = true;
      canvas.style.cursor = modeRef.current === "3d" ? "grab" : "move";
    };
    cancelDragRef.current = cancelActiveDrag;

    const onPointerDown = (e: PointerEvent) => {
      if (e.button !== 0 || contextLost) return;
      const hitIdx = pickNode(e.clientX, e.clientY);
      if (hitIdx < 0) {
        dragNodeIdx = -1;
        return;
      }

      const sim = simRef.current;
      if (!sim) return;

      e.stopPropagation();
      fly.active = false;
      controls.enabled = false;
      dragNodeIdx = hitIdx;
      dragPointerId = e.pointerId;
      dragStartX = e.clientX;
      dragStartY = e.clientY;
      dragMoved = false;
      canvas.style.cursor = "grabbing";

      const nodePos = dragAnchor.set(sim.px[hitIdx], sim.py[hitIdx], sim.pz[hitIdx]);
      if (modeRef.current === "2d") {
        dragPlane.setFromNormalAndCoplanarPoint(Z_AXIS, nodePos);
      } else {
        camera.getWorldDirection(tmpCamDir).negate();
        dragPlane.setFromNormalAndCoplanarPoint(tmpCamDir, nodePos);
      }

      const rect = canvas.getBoundingClientRect();
      pointerNdc.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
      pointerNdc.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;
      raycaster.setFromCamera(pointerNdc, camera);
      if (raycaster.ray.intersectPlane(dragPlane, dragHitPoint)) {
        dragOffset.copy(nodePos).sub(dragHitPoint);
      } else {
        dragOffset.set(0, 0, 0);
      }

      sim.beginDrag(hitIdx);
      try {
        canvas.setPointerCapture(e.pointerId);
      } catch {
        /* ignore synthetic pointer capture failure */
      }
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };

    const onPointerMove = (e: PointerEvent) => {
      const sim = simRef.current;
      if (!sim || contextLost) return;

      if (dragNodeIdx >= 0 && e.pointerId === dragPointerId) {
        if (dragNodeIdx >= sim.nodeCount) {
          cancelActiveDrag();
          return;
        }
        const movedDist = Math.hypot(e.clientX - dragStartX, e.clientY - dragStartY);
        if (movedDist > 4) dragMoved = true;

        const rect = canvas.getBoundingClientRect();
        pointerNdc.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
        pointerNdc.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;
        raycaster.setFromCamera(pointerNdc, camera);
        if (raycaster.ray.intersectPlane(dragPlane, dragHitPoint)) {
          let targetX = dragHitPoint.x + dragOffset.x;
          let targetY = dragHitPoint.y + dragOffset.y;
          let targetZ = modeRef.current === "2d" ? 0 : dragHitPoint.z + dragOffset.z;

          const maxDragRadius = Math.max(600, bounds.radius * 4);
          const dx = targetX - dragAnchor.x;
          const dy = targetY - dragAnchor.y;
          const dz = targetZ - dragAnchor.z;
          const dist = Math.hypot(dx, dy, dz);
          if (dist > maxDragRadius) {
            const scale = maxDragRadius / dist;
            targetX = dragAnchor.x + dx * scale;
            targetY = dragAnchor.y + dy * scale;
            targetZ = dragAnchor.z + dz * scale;
          }

          sim.dragTo(dragNodeIdx, targetX, targetY, targetZ);
        }
        dirtyVisualsRef.current = true;
        scheduleFrame();
        return;
      }

      const hitIdx = pickNode(e.clientX, e.clientY);
      if (hitIdx !== hoverIndexRef.current) {
        hoverIndexRef.current = hitIdx;
        canvas.style.cursor = hitIdx >= 0 ? "pointer" : modeRef.current === "3d" ? "grab" : "move";
        dirtyVisualsRef.current = true;
        scheduleFrame();
      }
    };

    const finishDrag = (e: PointerEvent) => {
      if (dragNodeIdx < 0 || (dragPointerId !== -1 && e.pointerId !== dragPointerId)) {
        return;
      }
      const releasedIdx = dragNodeIdx;
      const wasClick = e.type === "pointerup" && !dragMoved;
      dragNodeIdx = -1;
      dragPointerId = -1;
      controls.enabled = true;
      simRef.current?.endDrag(releasedIdx);

      try {
        if (canvas.hasPointerCapture(e.pointerId)) {
          canvas.releasePointerCapture(e.pointerId);
        }
      } catch {
        /* ignore */
      }

      const hitAfter = pickNode(e.clientX, e.clientY);
      canvas.style.cursor = hitAfter >= 0 ? "pointer" : modeRef.current === "3d" ? "grab" : "move";

      if (wasClick) {
        const node = filteredRef.current.nodes[releasedIdx];
        if (node) {
          setSelectedId(node.id);
        }
      }
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };

    const onPointerLeave = () => {
      if (dragNodeIdx < 0 && hoverIndexRef.current !== -1) {
        hoverIndexRef.current = -1;
        canvas.style.cursor = modeRef.current === "3d" ? "grab" : "move";
        dirtyVisualsRef.current = true;
        scheduleFrame();
      }
    };

    const onDoubleClick = (e: MouseEvent) => {
      if (contextLost) return;
      const hitIdx = pickNode(e.clientX, e.clientY);
      if (hitIdx < 0) return;
      const node = filteredRef.current.nodes[hitIdx];
      if (node && node.kind === "note" && node.path) {
        onOpenNoteRef.current(node.path);
      }
    };

    const onContextLost = (e: Event) => {
      e.preventDefault();
      contextLost = true;
      cancelActiveDrag();
      stopFrame();
      setWebglFailed(true);
    };
    const onContextRestored = () => {
      contextLost = false;
      setWebglFailed(false);
      dirtyVisualsRef.current = true;
      scheduleFrame();
    };

    canvas.addEventListener("pointerdown", onPointerDown, true);
    canvas.addEventListener("pointermove", onPointerMove);
    canvas.addEventListener("pointerup", finishDrag);
    canvas.addEventListener("pointercancel", finishDrag);
    canvas.addEventListener("pointerleave", onPointerLeave);
    canvas.addEventListener("dblclick", onDoubleClick);
    canvas.addEventListener("webglcontextlost", onContextLost);
    canvas.addEventListener("webglcontextrestored", onContextRestored);

    exportPngRef.current = () => {
      if (contextLost) return;
      syncSceneBuffers();
      renderer.render(scene, camera);
      const dataUrl = canvas.toDataURL("image/png");
      const link = document.createElement("a");
      link.download = "sefirot-graph.png";
      link.href = dataUrl;
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
    };

    const resizeObserver = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (!entry) return;
      const nextW = Math.max(1, Math.floor(entry.contentRect.width));
      const nextH = Math.max(1, Math.floor(entry.contentRect.height));
      const nextDpr = Math.min(window.devicePixelRatio || 1, 2);
      if (nextW === lastW && nextH === lastH && nextDpr === lastDpr) {
        return;
      }
      lastW = nextW;
      lastH = nextH;
      lastDpr = nextDpr;
      camera.aspect = nextW / nextH;
      camera.updateProjectionMatrix();
      renderer.setPixelRatio(nextDpr);
      renderer.setSize(nextW, nextH, false);
      glowMat.uniforms.uPixelRatio.value = nextDpr;
      glowMat.uniforms.uViewportHeight.value = nextH;
      dirtyVisualsRef.current = true;
      scheduleFrame();
    });
    resizeObserver.observe(host);

    const prevCamPos = new THREE.Vector3().copy(camera.position);
    const prevTarget = new THREE.Vector3().copy(controls.target);

    function frame(now: number) {
      rafId = 0;
      if (disposed || contextLost || !activeRef.current) return;

      const dt = Math.min(0.05, Math.max(0.004, (now - lastTime) / 1000));
      lastTime = now;

      const sim = simRef.current;
      let moved = false;
      const s = settingsRef.current;
      const ambientRunning = animateRef.current && !reducedMotionRef.current;
      if (sim) {
        simParams.centerForce = s.centerForce;
        simParams.repelForce = s.repelForce;
        simParams.linkForce = s.linkForce;
        simParams.linkDistance = s.linkDistance;
        simParams.nodeSize = s.nodeSize;
        simParams.mode = modeRef.current;
        simParams.animate = animateRef.current;
        simParams.reducedMotion = reducedMotionRef.current;
        moved = sim.step(dt, simParams);
      }

      if (fly.active) {
        fly.elapsed += dt;
        const t = Math.min(1, fly.elapsed / fly.duration);
        const eased = 1 - Math.pow(1 - t, 3);
        camera.position.lerpVectors(fly.startPos, fly.endPos, eased);
        controls.target.lerpVectors(fly.startTarget, fly.endTarget, eased);
        if (t >= 1) fly.active = false;
        moved = true;
      }

      controls.update();

      const camChanged =
        camera.position.distanceToSquared(prevCamPos) > 1e-4 ||
        controls.target.distanceToSquared(prevTarget) > 1e-4;

      if (moved || camChanged || dirtyVisualsRef.current) {
        prevCamPos.copy(camera.position);
        prevTarget.copy(controls.target);
        dirtyVisualsRef.current = false;
        syncSceneBuffers();
        renderer.render(scene, camera);
      }

      if (moved || camChanged || fly.active || ambientRunning || dirtyVisualsRef.current) {
        rafId = window.requestAnimationFrame(frame);
      }
    }

    if (filteredRef.current.nodes.length > 0 && !hasFittedRef.current) {
      hasFittedRef.current = true;
      flyToBounds(modeRef.current, true);
    }

    scheduleFrame();

    return () => {
      disposed = true;
      stopFrame();
      hasFittedRef.current = false;
      resizeObserver.disconnect();
      controls.removeEventListener("start", onControlsStart);
      controls.removeEventListener("change", onControlsChange);
      controls.dispose();

      canvas.removeEventListener("pointerdown", onPointerDown, true);
      canvas.removeEventListener("pointermove", onPointerMove);
      canvas.removeEventListener("pointerup", finishDrag);
      canvas.removeEventListener("pointercancel", finishDrag);
      canvas.removeEventListener("pointerleave", onPointerLeave);
      canvas.removeEventListener("dblclick", onDoubleClick);
      canvas.removeEventListener("webglcontextlost", onContextLost);
      canvas.removeEventListener("webglcontextrestored", onContextRestored);

      if (nodeMesh) {
        scene.remove(nodeMesh);
        nodeMesh.dispose();
      }
      if (arrowMesh) {
        scene.remove(arrowMesh);
        arrowMesh.dispose();
      }
      scene.remove(hoverRing, selectedRing, edgeLines, glowPoints);

      sphereGeo.dispose();
      nodeMat.dispose();
      coneGeo.dispose();
      arrowMat.dispose();
      ringGeo.dispose();
      hoverRingMat.dispose();
      selectedRingMat.dispose();
      edgeGeo.dispose();
      edgeMat.dispose();
      glowGeo.dispose();
      glowMat.dispose();
      glowTexture.dispose();

      renderer.dispose();
      if (canvas.parentNode === host) {
        host.removeChild(canvas);
      }

      scheduleFrameRef.current = null;
      cancelDragRef.current = null;
      rebuildGpuRef.current = null;
      flyToBoundsRef.current = null;
      flyToNodeRef.current = null;
      zoomByRef.current = null;
      exportPngRef.current = null;
      applyThemeRef.current = null;
    };
  }, [getPalette]);

  const handleKeyDown = React.useCallback(
    (e: React.KeyboardEvent<HTMLDivElement>) => {
      const target = e.target as HTMLElement | null;
      if (target && target !== containerRef.current) {
        const interactive = target.closest(
          'input, textarea, select, button, a, [role="slider"], [role="switch"], [role="combobox"], [contenteditable="true"], [contenteditable=""]',
        );
        if (interactive) {
          if (e.key === "Escape" && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) {
            target.blur();
          }
          return;
        }
      }

      const nodes = filteredRef.current.nodes;
      if (e.key === "Escape") {
        if (selectedId) {
          setSelectedId("");
        } else if (settingsOpen) {
          setSettingsOpen(false);
        }
        e.preventDefault();
        return;
      }

      if (e.key === "0") {
        flyToBoundsRef.current?.(modeRef.current, false);
        e.preventDefault();
        return;
      }

      if (e.key === "+" || e.key === "=") {
        zoomByRef.current?.(0.8);
        e.preventDefault();
        return;
      }

      if (e.key === "-" || e.key === "_") {
        zoomByRef.current?.(1.25);
        e.preventDefault();
        return;
      }

      if (e.key === "Enter" && selectedId) {
        const idx = filteredRef.current.idToIndex.get(selectedId);
        const node = idx !== undefined ? nodes[idx] : undefined;
        if (node && node.kind === "note" && node.path) {
          onOpenNote(node.path);
          e.preventDefault();
        }
        return;
      }

      if (
        e.key === "ArrowRight" ||
        e.key === "ArrowDown" ||
        e.key === "ArrowLeft" ||
        e.key === "ArrowUp"
      ) {
        if (nodes.length === 0) return;
        e.preventDefault();
        const step = e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : -1;
        const currIdx = selectedId ? (filteredRef.current.idToIndex.get(selectedId) ?? -1) : -1;

        let nextIdx = 0;
        if (currIdx >= 0) {
          const nbs = filteredRef.current.neighborsByIndex[currIdx];
          if (nbs && nbs.length > 0 && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
            const sorted = nbs.slice().sort((a, b) => a - b);
            const prevIdx = prevNavIdRef.current
              ? (filteredRef.current.idToIndex.get(prevNavIdRef.current) ?? -1)
              : -1;
            const prevPos = prevIdx >= 0 ? sorted.indexOf(prevIdx) : -1;
            if (prevPos >= 0) {
              nextIdx = sorted[(prevPos + step + sorted.length) % sorted.length];
            } else {
              nextIdx = step > 0 ? sorted[0] : sorted[sorted.length - 1];
            }
          } else {
            nextIdx = (currIdx + step + nodes.length) % nodes.length;
          }
        }
        const nextNode = nodes[nextIdx];
        if (nextNode) {
          prevNavIdRef.current = selectedId;
          setSelectedId(nextNode.id);
          flyToNodeRef.current?.(nextIdx);
        }
      }
    },
    [selectedId, settingsOpen, onOpenNote],
  );

  const fallbackNotes = React.useMemo(
    () => filtered.nodes.filter((n) => n.kind === "note"),
    [filtered.nodes],
  );

  return (
    <div
      ref={containerRef}
      tabIndex={0}
      role="application"
      aria-label="Knowledge graph view"
      onKeyDown={handleKeyDown}
      className={cn(
        "relative flex h-full w-full min-h-0 min-w-0 overflow-hidden outline-none",
        theme === "dark" ? "bg-black text-foreground" : "bg-[#f7f6f2] text-foreground",
        className,
      )}
    >
      <div ref={canvasHostRef} className="absolute inset-0 h-full w-full" />

      <div
        ref={labelLayerRef}
        className="pointer-events-none absolute inset-0 overflow-hidden"
        aria-hidden="true"
      />

      {webglFailed ? (
        <div className="relative z-30 m-auto flex max-w-md flex-col gap-3 rounded-lg border border-border bg-card/95 p-5 shadow-xl">
          <div className="text-sm font-semibold">WebGL renderer unavailable</div>
          <p className="text-xs text-muted-foreground">
            Your browser or environment could not initialize a WebGL context for the interactive
            graph. You can still browse nodes directly below.
          </p>
          <div className="max-h-56 overflow-y-auto rounded-md border border-border bg-surface p-2">
            {fallbackNotes.length === 0 ? (
              <div className="p-2 text-xs text-muted-foreground">No notes available.</div>
            ) : (
              <ul className="space-y-1">
                {fallbackNotes.slice(0, FALLBACK_NOTE_LIMIT).map((n) => (
                  <li key={n.id}>
                    <button
                      type="button"
                      onClick={() => onOpenNote(n.path)}
                      className="flex w-full items-center justify-between rounded px-2 py-1 text-left text-xs hover:bg-accent"
                    >
                      <span className="truncate">{n.title}</span>
                      <ChevronRight className="h-3 w-3 shrink-0 text-muted-foreground" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
          {fallbackNotes.length > FALLBACK_NOTE_LIMIT ? (
            <p className="text-[11px] text-muted-foreground">
              Showing first {FALLBACK_NOTE_LIMIT} of {fallbackNotes.length} notes. Use the filter
              bar to narrow results.
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="pointer-events-none absolute inset-x-3 top-3 z-20 flex flex-wrap items-center justify-between gap-2">
        <div className="pointer-events-auto flex flex-wrap items-center gap-1.5 rounded-md border border-border bg-card/90 p-1.5 shadow-md backdrop-blur">
          <Select
            value={graphSettings.scope}
            onValueChange={(val) => {
              if (val === "global" || val === "local") {
                updateSettings({ scope: val }, 0.55);
              }
            }}
          >
            <SelectTrigger className="h-7 w-[92px] text-[11px]" aria-label="Graph scope">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="global">Global</SelectItem>
              <SelectItem value="local">Local</SelectItem>
            </SelectContent>
          </Select>

          {graphSettings.scope === "local" ? (
            <div className="flex items-center gap-2 rounded-sm border border-border bg-surface/80 px-2 py-1">
              <span className="text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                Depth {graphSettings.depth}
              </span>
              <Slider
                className="w-16"
                min={GRAPH_SETTING_LIMITS.depth[0]}
                max={GRAPH_SETTING_LIMITS.depth[1]}
                step={1}
                value={[graphSettings.depth]}
                onValueChange={([v]) => updateSettings({ depth: v }, 0.5)}
                aria-label="Local graph depth"
              />
            </div>
          ) : null}

          <div
            className="inline-flex h-7 items-center rounded-sm border border-border bg-surface p-0.5"
            role="group"
            aria-label="Graph dimension mode"
          >
            <button
              type="button"
              onClick={() => handleModeChange("2d")}
              className={cn(
                "h-full rounded-sm px-2 text-[11px] font-medium transition-colors",
                mode === "2d"
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
              aria-pressed={mode === "2d"}
            >
              2D
            </button>
            <button
              type="button"
              onClick={() => handleModeChange("3d")}
              className={cn(
                "h-full rounded-sm px-2 text-[11px] font-medium transition-colors",
                mode === "3d"
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
              aria-pressed={mode === "3d"}
            >
              3D
            </button>
          </div>

          <div className="relative flex items-center">
            <Search className="pointer-events-none absolute left-2 h-3.5 w-3.5 text-muted-foreground" />
            <Input
              value={searchDraft}
              onChange={(e) => setSearchDraft(e.target.value)}
              placeholder="Filter or tag:topic"
              aria-label="Filter graph nodes"
              className="h-7 w-40 pl-7 pr-6 text-[11px] sm:w-48"
            />
            {searchDraft ? (
              <button
                type="button"
                onClick={() => {
                  setSearchDraft("");
                  setDebouncedQuery("");
                }}
                aria-label="Clear filter"
                className="absolute right-1.5 rounded p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="h-3 w-3" />
              </button>
            ) : null}
          </div>
        </div>

        <div className="pointer-events-auto flex items-center gap-1 rounded-md border border-border bg-card/90 p-1 shadow-md backdrop-blur">
          <span className="hidden px-2 text-[11px] text-muted-foreground sm:inline">
            {filtered.nodes.length} nodes / {filtered.edges.length} links
          </span>
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => setManualRefreshSeq((v) => v + 1)}
            title="Refresh graph"
            aria-label="Refresh graph"
          >
            <RefreshCw className={cn("h-3.5 w-3.5", loading && "animate-spin motion-reduce:animate-none")} />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => flyToBoundsRef.current?.(modeRef.current, false)}
            title="Reset view (0)"
            aria-label="Reset view"
          >
            <Maximize2 className="h-3.5 w-3.5" />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={webglFailed}
            onClick={() => exportPngRef.current?.()}
            title="Export PNG"
            aria-label="Export PNG"
          >
            <Camera className="h-3.5 w-3.5" />
          </Button>
          <Button
            variant={settingsOpen ? "secondary" : "ghost"}
            size="sm"
            onClick={() => setSettingsOpen((prev) => !prev)}
            aria-expanded={settingsOpen}
            className="h-7 gap-1.5 px-2 text-[11px]"
          >
            <SlidersHorizontal className="h-3.5 w-3.5" />
            <span>Settings</span>
          </Button>
        </div>
      </div>

      {error ? (
        <div className="pointer-events-auto absolute left-3 top-16 z-20 rounded-md border border-destructive/40 bg-card/95 px-3 py-2 text-xs text-destructive shadow-md">
          {error}
        </div>
      ) : null}

      {!loading && !error && !webglFailed && filtered.nodes.length === 0 ? (
        <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
          <div className="rounded-md border border-border bg-card/90 px-4 py-3 text-center text-xs text-muted-foreground shadow-sm">
            {debouncedQuery
              ? "No nodes match the current filter."
              : "No notes indexed in this graph view yet."}
          </div>
        </div>
      ) : null}

      {settingsOpen ? (
        <aside
          aria-label="Graph settings"
          className="absolute right-3 top-16 z-30 flex max-h-[calc(100%-5rem)] w-72 flex-col overflow-hidden rounded-lg border border-border-strong bg-card/95 shadow-xl backdrop-blur"
        >
          <div className="flex items-center justify-between border-b border-border px-3 py-2">
            <span className="text-xs font-semibold tracking-wide">Graph Settings</span>
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => setSettingsOpen(false)}
              aria-label="Close settings"
            >
              <X className="h-3.5 w-3.5" />
            </Button>
          </div>

          <div className="space-y-4 overflow-y-auto p-3 text-xs">
            <section className="space-y-2.5">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Display
              </div>
              <div className="flex items-center justify-between">
                <label htmlFor="graph-toggle-tags">Tags</label>
                <Switch
                  id="graph-toggle-tags"
                  checked={graphSettings.showTags}
                  onCheckedChange={(checked) => updateSettings({ showTags: checked }, 0.55)}
                />
              </div>
              <div className="flex items-center justify-between">
                <label htmlFor="graph-toggle-orphans">Orphans</label>
                <Switch
                  id="graph-toggle-orphans"
                  checked={graphSettings.showOrphans}
                  onCheckedChange={(checked) => updateSettings({ showOrphans: checked }, 0.45)}
                />
              </div>
              <div className="flex items-center justify-between">
                <label htmlFor="graph-toggle-arrows">Arrows</label>
                <Switch
                  id="graph-toggle-arrows"
                  checked={graphSettings.arrows}
                  onCheckedChange={(checked) => updateSettings({ arrows: checked })}
                />
              </div>
              <div className="flex items-center justify-between">
                <label htmlFor="graph-toggle-animate">Animate</label>
                <Switch
                  id="graph-toggle-animate"
                  checked={animate && !reducedMotion}
                  onCheckedChange={setAnimate}
                  disabled={reducedMotion}
                />
              </div>
              {reducedMotion ? (
                <p className="text-[10px] text-muted-foreground">
                  Ambient motion disabled due to reduced motion preference.
                </p>
              ) : null}
            </section>

            <section className="space-y-3 border-t border-border pt-3">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Appearance
              </div>
              <SettingSlider
                label="Text fade"
                value={graphSettings.textFade}
                min={GRAPH_SETTING_LIMITS.textFade[0]}
                max={GRAPH_SETTING_LIMITS.textFade[1]}
                step={0.05}
                onChange={(v) => updateSettings({ textFade: v })}
              />
              <SettingSlider
                label="Node size"
                value={graphSettings.nodeSize}
                min={GRAPH_SETTING_LIMITS.nodeSize[0]}
                max={GRAPH_SETTING_LIMITS.nodeSize[1]}
                step={0.05}
                onChange={(v) => updateSettings({ nodeSize: v })}
              />
              <SettingSlider
                label="Link width"
                value={graphSettings.linkWidth}
                min={GRAPH_SETTING_LIMITS.linkWidth[0]}
                max={GRAPH_SETTING_LIMITS.linkWidth[1]}
                step={0.1}
                onChange={(v) => updateSettings({ linkWidth: v })}
              />
            </section>

            <section className="space-y-3 border-t border-border pt-3">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Forces
              </div>
              <SettingSlider
                label="Center force"
                value={graphSettings.centerForce}
                min={GRAPH_SETTING_LIMITS.centerForce[0]}
                max={GRAPH_SETTING_LIMITS.centerForce[1]}
                step={0.05}
                onChange={(v) => updateSettings({ centerForce: v }, 0.55)}
              />
              <SettingSlider
                label="Repel force"
                value={graphSettings.repelForce}
                min={GRAPH_SETTING_LIMITS.repelForce[0]}
                max={GRAPH_SETTING_LIMITS.repelForce[1]}
                step={0.5}
                onChange={(v) => updateSettings({ repelForce: v }, 0.55)}
              />
              <SettingSlider
                label="Link force"
                value={graphSettings.linkForce}
                min={GRAPH_SETTING_LIMITS.linkForce[0]}
                max={GRAPH_SETTING_LIMITS.linkForce[1]}
                step={0.05}
                onChange={(v) => updateSettings({ linkForce: v }, 0.55)}
              />
              <SettingSlider
                label="Link distance"
                value={graphSettings.linkDistance}
                min={GRAPH_SETTING_LIMITS.linkDistance[0]}
                max={GRAPH_SETTING_LIMITS.linkDistance[1]}
                step={5}
                digits={0}
                onChange={(v) => updateSettings({ linkDistance: v }, 0.6)}
              />
            </section>

            <section className="space-y-2 border-t border-border pt-3">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Relations
              </div>
              <div className="grid grid-cols-2 gap-1.5">
                {RELATION_LEGEND.map((item) => (
                  <div key={item.key} className="flex items-center gap-1.5 text-[11px]">
                    <span
                      className="h-2 w-2 shrink-0 rounded-full"
                      style={{ backgroundColor: theme === "dark" ? item.dark : item.light }}
                    />
                    <span className="truncate text-muted-foreground">{item.label}</span>
                  </div>
                ))}
              </div>
            </section>

            <div className="flex flex-col gap-1.5 border-t border-border pt-3">
              <div className="grid grid-cols-2 gap-1.5">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => flyToBoundsRef.current?.(modeRef.current, false)}
                >
                  <Maximize2 className="h-3.5 w-3.5" />
                  <span>Reset view</span>
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={webglFailed}
                  onClick={() => exportPngRef.current?.()}
                >
                  <Download className="h-3.5 w-3.5" />
                  <span>Export PNG</span>
                </Button>
              </div>
              <Button variant="ghost" size="sm" onClick={handleRestoreDefaults}>
                <RotateCcw className="h-3.5 w-3.5" />
                <span>Restore defaults</span>
              </Button>
            </div>
          </div>
        </aside>
      ) : null}

      {selectedNode ? (
        <section
          aria-label="Selected node details"
          className={cn(
            "absolute bottom-3 left-3 z-20 flex max-h-[52%] w-80 max-w-[calc(100%-1.5rem)] flex-col overflow-hidden rounded-lg border border-border-strong bg-card/95 shadow-xl backdrop-blur",
          )}
        >
          <div className="flex items-start justify-between gap-2 border-b border-border px-3 py-2.5">
            <div className="min-w-0">
              <div className="flex items-center gap-1.5">
                <h3 className="truncate text-xs font-semibold text-foreground">
                  {selectedNode.title}
                </h3>
                <Badge variant={selectedNode.kind === "tag" ? "moss" : "brass"}>
                  {selectedNode.kind === "tag" ? "tag" : selectedNode.type}
                </Badge>
              </div>
              {selectedNode.path ? (
                <p className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">
                  {selectedNode.path}
                </p>
              ) : null}
            </div>
            <Button
              variant="ghost"
              size="icon-sm"
              className="h-6 w-6 shrink-0"
              onClick={() => setSelectedId("")}
              aria-label="Close detail card"
            >
              <X className="h-3.5 w-3.5" />
            </Button>
          </div>

          <div className="space-y-2.5 overflow-y-auto px-3 py-2.5 text-xs">
            {selectedNode.summary || selectedNode.description ? (
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                {selectedNode.summary || selectedNode.description}
              </p>
            ) : null}

            {selectedNode.tags.length > 0 ? (
              <div className="flex flex-wrap gap-1">
                {selectedNode.tags.map((tag) => (
                  <button
                    key={tag}
                    type="button"
                    onClick={() => handleTagChipClick(tag)}
                    className="rounded-sm border border-border bg-surface px-1.5 py-0.5 text-[10px] text-muted-foreground transition-colors hover:border-brass/50 hover:text-foreground"
                  >
                    #{tag}
                  </button>
                ))}
              </div>
            ) : null}

            <div className="flex flex-wrap gap-1.5 pt-0.5">
              {selectedNode.kind === "note" && selectedNode.path ? (
                <Button size="sm" onClick={() => onOpenNote(selectedNode.path)}>
                  <ExternalLink className="h-3 w-3" />
                  <span>Open note</span>
                </Button>
              ) : null}
              <Button
                variant="outline"
                size="sm"
                onClick={() => handleFocusLocal(selectedNode.id)}
              >
                <Focus className="h-3 w-3" />
                <span>{selectedNode.kind === "tag" ? "Filter tag" : "Local graph"}</span>
              </Button>
              <Button variant="outline" size="sm" onClick={handleTogglePin}>
                {isSelectedPinned ? (
                  <>
                    <PinOff className="h-3 w-3" />
                    <span>Unpin</span>
                  </>
                ) : (
                  <>
                    <Pin className="h-3 w-3" />
                    <span>Pin</span>
                  </>
                )}
              </Button>
            </div>

            {selectedNeighbors.length > 0 ? (
              <div className="space-y-1 border-t border-border pt-2">
                <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Linked ({selectedNeighbors.length})
                </div>
                <ul className="max-h-32 space-y-0.5 overflow-y-auto pr-1">
                  {selectedNeighbors.map(({ node: nb, relation }) => {
                    const legend = RELATION_LEGEND.find((r) => r.key === relation);
                    const dotColor = legend
                      ? theme === "dark"
                        ? legend.dark
                        : legend.light
                      : theme === "dark"
                        ? "#68675f"
                        : "#85877b";
                    return (
                      <li key={nb.id}>
                        <button
                          type="button"
                          onClick={() => {
                            prevNavIdRef.current = selectedId;
                            setSelectedId(nb.id);
                            const idx = filtered.idToIndex.get(nb.id);
                            if (idx !== undefined) {
                              flyToNodeRef.current?.(idx);
                            }
                          }}
                          className="flex w-full items-center gap-2 rounded px-1.5 py-1 text-left text-[11px] hover:bg-accent"
                        >
                          <span
                            className="h-1.5 w-1.5 shrink-0 rounded-full"
                            style={{ backgroundColor: dotColor }}
                          />
                          <span className="flex-1 truncate">{nb.title}</span>
                          {relation && relation !== "references" ? (
                            <span className="shrink-0 text-[9px] text-muted-foreground">
                              {relation}
                            </span>
                          ) : null}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </div>
            ) : null}
          </div>
        </section>
      ) : null}

      <div className="pointer-events-none absolute bottom-3 right-3 z-10 hidden rounded-md border border-border bg-card/75 px-2 py-1 text-[10px] text-muted-foreground backdrop-blur sm:block">
        Drag node to pull / {mode === "3d" ? "Drag to orbit" : "Drag to pan"} / Arrows cycle / Enter open / 0 reset
      </div>
    </div>
  );
}

interface SettingSliderProps {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  digits?: number;
  onChange: (value: number) => void;
}

function SettingSlider({
  label,
  value,
  min,
  max,
  step,
  digits = 2,
  onChange,
}: SettingSliderProps) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between text-[11px]">
        <span className="text-foreground">{label}</span>
        <span className="font-mono text-[10px] text-muted-foreground">{value.toFixed(digits)}</span>
      </div>
      <Slider
        min={min}
        max={max}
        step={step}
        value={[value]}
        onValueChange={([v]) => onChange(v)}
        aria-label={label}
      />
    </div>
  );
}
