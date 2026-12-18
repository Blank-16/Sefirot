import type { GraphEdge, GraphNode, GraphPayload, GraphSettings } from "./types";

export type GraphMode = "2d" | "3d";
export type GraphNodeKind = "note" | "tag";

export interface SimNode {
  id: string;
  path: string;
  title: string;
  summary: string;
  description: string;
  type: string;
  tags: string[];
  degree: number;
  kind: GraphNodeKind;
}

export interface SimEdge {
  source: string;
  target: string;
  sourceIndex: number;
  targetIndex: number;
  type: string;
  types: string[];
}

export interface FilteredGraph {
  nodes: SimNode[];
  edges: SimEdge[];
  idToIndex: Map<string, number>;
  adjacency: Map<string, Set<string>>;
  neighborsByIndex: number[][];
  incidentEdgesByIndex: number[][];
}

export interface GraphFilterOptions {
  scope: "global" | "local";
  depth: number;
  focusId: string;
  query: string;
  showTags: boolean;
  showOrphans: boolean;
}

export interface GraphPhysicsParams {
  centerForce: number;
  repelForce: number;
  linkForce: number;
  linkDistance: number;
  nodeSize: number;
  mode: GraphMode;
  animate: boolean;
  reducedMotion: boolean;
}

export interface GraphBounds {
  minX: number;
  maxX: number;
  minY: number;
  maxY: number;
  minZ: number;
  maxZ: number;
  cx: number;
  cy: number;
  cz: number;
  radius: number;
}

export const DEFAULT_GRAPH_SETTINGS: Required<GraphSettings> = {
  scope: "global",
  depth: 1,
  showTags: false,
  showOrphans: true,
  arrows: false,
  textFade: 0.5,
  nodeSize: 1,
  linkWidth: 1,
  centerForce: 0.3,
  repelForce: 8,
  linkForce: 0.6,
  linkDistance: 60,
};

export const GRAPH_SETTING_LIMITS: Record<
  "depth" | "textFade" | "nodeSize" | "linkWidth" | "centerForce" | "repelForce" | "linkForce" | "linkDistance",
  readonly [number, number]
> = {
  depth: [1, 4],
  textFade: [0, 2],
  nodeSize: [0.4, 2.5],
  linkWidth: [0.3, 3],
  centerForce: [0, 1],
  repelForce: [0, 20],
  linkForce: [0, 1],
  linkDistance: [10, 250],
};

function clampSetting(
  key: keyof typeof GRAPH_SETTING_LIMITS,
  value: unknown,
): number {
  const [min, max] = GRAPH_SETTING_LIMITS[key];
  const n = Number(value);
  if (!Number.isFinite(n)) return DEFAULT_GRAPH_SETTINGS[key];
  const clamped = Math.min(max, Math.max(min, n));
  return key === "depth" ? Math.round(clamped) : clamped;
}

export function normalizeGraphSettings(
  raw?: GraphSettings | null,
): Required<GraphSettings> {
  const out: Required<GraphSettings> = { ...DEFAULT_GRAPH_SETTINGS };
  if (!raw || typeof raw !== "object") return out;

  const numericKeys = Object.keys(GRAPH_SETTING_LIMITS) as Array<
    keyof typeof GRAPH_SETTING_LIMITS
  >;
  for (const key of numericKeys) {
    if (key in raw) {
      out[key] = clampSetting(key, raw[key]);
    }
  }
  if (typeof raw.showTags === "boolean") out.showTags = raw.showTags;
  if (typeof raw.showOrphans === "boolean") out.showOrphans = raw.showOrphans;
  if (typeof raw.arrows === "boolean") out.arrows = raw.arrows;
  if (raw.scope === "local" || raw.scope === "global") out.scope = raw.scope;
  return out;
}

export function buildFullAdjacency(edges: GraphEdge[]): Map<string, Set<string>> {
  const adj = new Map<string, Set<string>>();
  for (let i = 0; i < edges.length; i++) {
    const e = edges[i];
    if (!e || !e.source || !e.target || e.source === e.target) continue;
    let srcSet = adj.get(e.source);
    if (!srcSet) {
      srcSet = new Set<string>();
      adj.set(e.source, srcSet);
    }
    srcSet.add(e.target);

    let dstSet = adj.get(e.target);
    if (!dstSet) {
      dstSet = new Set<string>();
      adj.set(e.target, dstSet);
    }
    dstSet.add(e.source);
  }
  return adj;
}

interface ParsedQuery {
  tagTerms: string[];
  textTerms: string[];
  requireAnyTag: boolean;
}

function parseQuery(raw: string): ParsedQuery | null {
  const trimmed = raw.trim().toLowerCase();
  if (!trimmed) return null;

  const tagTerms: string[] = [];
  const textTerms: string[] = [];
  let requireAnyTag = false;

  const tokenRegex = /(?:tag:"([^"]*)"|tag:'([^']*)'|tag:(\S+)|#(\S+)|"([^"]+)"|'([^']+)'|(\S+))/g;
  let match: RegExpExecArray | null;
  while ((match = tokenRegex.exec(trimmed)) !== null) {
    if (match[1] !== undefined || match[2] !== undefined || match[3] !== undefined) {
      const value = (match[1] ?? match[2] ?? match[3] ?? "").trim().replace(/^#/, "");
      if (value) {
        tagTerms.push(value);
      } else {
        requireAnyTag = true;
      }
    } else if (match[4] !== undefined) {
      const value = match[4].trim();
      if (value) {
        tagTerms.push(value);
      }
    } else {
      const text = (match[5] ?? match[6] ?? match[7] ?? "").trim();
      if (text) {
        textTerms.push(text);
      }
    }
  }

  if (tagTerms.length === 0 && textTerms.length === 0 && !requireAnyTag) {
    return null;
  }
  return { tagTerms, textTerms, requireAnyTag };
}

function normalizeTags(rawTags: string[] | undefined | null): string[] {
  if (!Array.isArray(rawTags) || rawTags.length === 0) return [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (let i = 0; i < rawTags.length; i++) {
    const cleaned = String(rawTags[i] ?? "").trim();
    if (!cleaned) continue;
    const key = cleaned.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(cleaned);
  }
  return out;
}

function matchesParsedQuery(node: GraphNode, parsed: ParsedQuery): boolean {
  const tags = normalizeTags(node.tags).map((t) => t.toLowerCase());
  if (parsed.requireAnyTag && tags.length === 0) return false;

  for (let i = 0; i < parsed.tagTerms.length; i++) {
    const term = parsed.tagTerms[i];
    if (!tags.some((t) => t === term)) {
      return false;
    }
  }

  if (parsed.textTerms.length > 0) {
    const title = (node.title ?? "").toLowerCase();
    const path = (node.path ?? "").toLowerCase();
    const summary = (node.summaryShort || node.summary || "").toLowerCase();
    for (let i = 0; i < parsed.textTerms.length; i++) {
      const term = parsed.textTerms[i];
      const hit =
        title.includes(term) ||
        path.includes(term) ||
        summary.includes(term) ||
        tags.some((t) => t.includes(term));
      if (!hit) return false;
    }
  }

  return true;
}

export function filterGraphData(
  payload: GraphPayload,
  options: GraphFilterOptions,
  precomputedAdjacency?: Map<string, Set<string>>,
): FilteredGraph {
  const rawNodes = payload.nodes ?? [];
  const rawEdges = payload.edges ?? [];
  const fullAdj = precomputedAdjacency ?? buildFullAdjacency(rawEdges);

  let selectedRawNodes = rawNodes;

  if (options.scope === "local" && options.focusId) {
    const hasFocus = rawNodes.some((n) => n.id === options.focusId);
    if (hasFocus) {
      const keep = new Set<string>([options.focusId]);
      let frontier: string[] = [options.focusId];
      const maxDepth = Math.min(4, Math.max(1, Math.round(options.depth)));
      for (let d = 0; d < maxDepth; d++) {
        const next: string[] = [];
        for (let i = 0; i < frontier.length; i++) {
          const neighbors = fullAdj.get(frontier[i]);
          if (!neighbors) continue;
          neighbors.forEach((other) => {
            if (!keep.has(other)) {
              keep.add(other);
              next.push(other);
            }
          });
        }
        frontier = next;
        if (frontier.length === 0) break;
      }
      selectedRawNodes = rawNodes.filter((n) => keep.has(n.id));
    }
  }

  const parsedQuery = parseQuery(options.query);
  if (parsedQuery) {
    selectedRawNodes = selectedRawNodes.filter((n) =>
      matchesParsedQuery(n, parsedQuery),
    );
  }

  let nodes: SimNode[] = selectedRawNodes.map((n) => ({
    id: n.id,
    path: n.path,
    title: n.title || n.path || n.id,
    summary: n.summaryShort || n.summary || "",
    description: n.description || "",
    type: n.type || "note",
    tags: normalizeTags(n.tags),
    degree: 0,
    kind: "note",
  }));

  const noteIds = new Set<string>();
  for (let i = 0; i < nodes.length; i++) {
    noteIds.add(nodes[i].id);
  }

  interface RawSimEdge {
    source: string;
    target: string;
    type: string;
    types: string[];
  }

  let edgeList: RawSimEdge[] = [];
  const edgeDedup = new Map<string, number>();
  for (let i = 0; i < rawEdges.length; i++) {
    const e = rawEdges[i];
    if (
      !e ||
      e.source === e.target ||
      !noteIds.has(e.source) ||
      !noteIds.has(e.target)
    ) {
      continue;
    }
    const edgeTypes = Array.isArray(e.types) && e.types.length > 0 ? e.types : [e.type || "references"];
    const pairKey = `${e.source}\0${e.target}`;
    const existingIdx = edgeDedup.get(pairKey);
    if (existingIdx !== undefined) {
      const existing = edgeList[existingIdx];
      for (let t = 0; t < edgeTypes.length; t++) {
        if (!existing.types.includes(edgeTypes[t])) {
          existing.types.push(edgeTypes[t]);
        }
      }
      continue;
    }
    edgeDedup.set(pairKey, edgeList.length);
    edgeList.push({
      source: e.source,
      target: e.target,
      type: e.type || edgeTypes[0] || "references",
      types: edgeTypes.slice(),
    });
  }

  if (options.showTags) {
    const tagNodes = new Map<string, SimNode>();
    for (let i = 0; i < nodes.length; i++) {
      const n = nodes[i];
      for (let t = 0; t < n.tags.length; t++) {
        const tag = n.tags[t];
        const tagKey = tag.toLowerCase();
        const id = `tag:${tagKey}`;
        if (!tagNodes.has(id)) {
          tagNodes.set(id, {
            id,
            path: "",
            title: `#${tag}`,
            summary: `Tag grouping notes labeled #${tag}.`,
            description: "",
            type: "tag",
            tags: [],
            degree: 0,
            kind: "tag",
          });
        }
        const pairKey = `${n.id}\0${id}`;
        if (!edgeDedup.has(pairKey)) {
          edgeDedup.set(pairKey, edgeList.length);
          edgeList.push({
            source: n.id,
            target: id,
            type: "tag",
            types: ["tag"],
          });
        }
      }
    }
    if (tagNodes.size > 0) {
      nodes = nodes.concat(Array.from(tagNodes.values()));
    }
  }

  const degreeMap = new Map<string, number>();
  for (let i = 0; i < nodes.length; i++) {
    degreeMap.set(nodes[i].id, 0);
  }
  for (let i = 0; i < edgeList.length; i++) {
    const e = edgeList[i];
    degreeMap.set(e.source, (degreeMap.get(e.source) ?? 0) + 1);
    degreeMap.set(e.target, (degreeMap.get(e.target) ?? 0) + 1);
  }

  if (!options.showOrphans) {
    nodes = nodes.filter((n) => (degreeMap.get(n.id) ?? 0) > 0);
    const liveIds = new Set<string>();
    for (let i = 0; i < nodes.length; i++) {
      liveIds.add(nodes[i].id);
    }
    edgeList = edgeList.filter((e) => liveIds.has(e.source) && liveIds.has(e.target));
  }

  const idToIndex = new Map<string, number>();
  const adjacency = new Map<string, Set<string>>();
  const neighborsByIndex: number[][] = new Array(nodes.length);
  const incidentEdgesByIndex: number[][] = new Array(nodes.length);

  for (let i = 0; i < nodes.length; i++) {
    const n = nodes[i];
    n.degree = degreeMap.get(n.id) ?? 0;
    idToIndex.set(n.id, i);
    adjacency.set(n.id, new Set<string>());
    neighborsByIndex[i] = [];
    incidentEdgesByIndex[i] = [];
  }

  const edges: SimEdge[] = [];
  const neighborSeen: Set<number>[] = new Array(nodes.length);
  for (let i = 0; i < nodes.length; i++) {
    neighborSeen[i] = new Set<number>();
  }

  for (let i = 0; i < edgeList.length; i++) {
    const raw = edgeList[i];
    const sIdx = idToIndex.get(raw.source);
    const tIdx = idToIndex.get(raw.target);
    if (sIdx === undefined || tIdx === undefined || sIdx === tIdx) continue;
    const edgeIdx = edges.length;
    edges.push({
      source: raw.source,
      target: raw.target,
      sourceIndex: sIdx,
      targetIndex: tIdx,
      type: raw.type,
      types: raw.types,
    });
    adjacency.get(raw.source)?.add(raw.target);
    adjacency.get(raw.target)?.add(raw.source);
    incidentEdgesByIndex[sIdx].push(edgeIdx);
    incidentEdgesByIndex[tIdx].push(edgeIdx);

    if (!neighborSeen[sIdx].has(tIdx)) {
      neighborSeen[sIdx].add(tIdx);
      neighborsByIndex[sIdx].push(tIdx);
    }
    if (!neighborSeen[tIdx].has(sIdx)) {
      neighborSeen[tIdx].add(sIdx);
      neighborsByIndex[tIdx].push(sIdx);
    }
  }

  return {
    nodes,
    edges,
    idToIndex,
    adjacency,
    neighborsByIndex,
    incidentEdgesByIndex,
  };
}

const GOLDEN_ANGLE = 2.399963229728653;
const GRID_HASH_SIZE = 4096;
const GRID_HASH_MASK = GRID_HASH_SIZE - 1;
const DIRECT_PAIRWISE_THRESHOLD = 220;

function hashCell(cx: number, cy: number, cz: number): number {
  const h = (cx * 73856093) ^ (cy * 19349663) ^ (cz * 83492791);
  return h & GRID_HASH_MASK;
}

export class GraphSimulation {
  px: Float32Array;
  py: Float32Array;
  pz: Float32Array;
  vx: Float32Array;
  vy: Float32Array;
  vz: Float32Array;
  fx: Float32Array;
  fy: Float32Array;
  fz: Float32Array;
  radius: Float32Array;
  pinned: Float32Array;

  private targetZ: Float32Array;
  private phase: Float32Array;
  private baseDegree: Float32Array;
  private isTag: Uint8Array;
  private edgeSource: Int32Array;
  private edgeTarget: Int32Array;
  private edgeIsTag: Uint8Array;

  private cellHead: Int32Array;
  private cellNext: Int32Array;
  private cellX: Int32Array;
  private cellY: Int32Array;
  private cellZ: Int32Array;

  private nodeCapacity = 0;
  private edgeCapacity = 0;
  nodeCount = 0;
  edgeCount = 0;

  alpha = 1;
  simTime = 0;
  private mode: GraphMode = "2d";
  private modeTransition = 1;

  private ids: string[] = [];
  private explicitPinned = new Set<string>();
  private dragIndex = -1;

  private savedPos = new Map<string, { x: number; y: number; z: number; tz: number }>();

  constructor(initialNodeCap = 256, initialEdgeCap = 512) {
    this.nodeCapacity = Math.max(16, initialNodeCap);
    this.edgeCapacity = Math.max(16, initialEdgeCap);

    this.px = new Float32Array(this.nodeCapacity);
    this.py = new Float32Array(this.nodeCapacity);
    this.pz = new Float32Array(this.nodeCapacity);
    this.vx = new Float32Array(this.nodeCapacity);
    this.vy = new Float32Array(this.nodeCapacity);
    this.vz = new Float32Array(this.nodeCapacity);
    this.fx = new Float32Array(this.nodeCapacity);
    this.fy = new Float32Array(this.nodeCapacity);
    this.fz = new Float32Array(this.nodeCapacity);
    this.radius = new Float32Array(this.nodeCapacity);
    this.pinned = new Float32Array(this.nodeCapacity);
    this.targetZ = new Float32Array(this.nodeCapacity);
    this.phase = new Float32Array(this.nodeCapacity);
    this.baseDegree = new Float32Array(this.nodeCapacity);
    this.isTag = new Uint8Array(this.nodeCapacity);

    this.edgeSource = new Int32Array(this.edgeCapacity);
    this.edgeTarget = new Int32Array(this.edgeCapacity);
    this.edgeIsTag = new Uint8Array(this.edgeCapacity);

    this.cellHead = new Int32Array(GRID_HASH_SIZE);
    this.cellNext = new Int32Array(this.nodeCapacity);
    this.cellX = new Int32Array(this.nodeCapacity);
    this.cellY = new Int32Array(this.nodeCapacity);
    this.cellZ = new Int32Array(this.nodeCapacity);
  }

  private ensureNodeCapacity(count: number): void {
    if (count <= this.nodeCapacity) return;
    let nextCap = this.nodeCapacity;
    while (nextCap < count) nextCap *= 2;
    this.nodeCapacity = nextCap;

    this.px = new Float32Array(nextCap);
    this.py = new Float32Array(nextCap);
    this.pz = new Float32Array(nextCap);
    this.vx = new Float32Array(nextCap);
    this.vy = new Float32Array(nextCap);
    this.vz = new Float32Array(nextCap);
    this.fx = new Float32Array(nextCap);
    this.fy = new Float32Array(nextCap);
    this.fz = new Float32Array(nextCap);
    this.radius = new Float32Array(nextCap);
    this.pinned = new Float32Array(nextCap);
    this.targetZ = new Float32Array(nextCap);
    this.phase = new Float32Array(nextCap);
    this.baseDegree = new Float32Array(nextCap);
    this.isTag = new Uint8Array(nextCap);

    this.cellNext = new Int32Array(nextCap);
    this.cellX = new Int32Array(nextCap);
    this.cellY = new Int32Array(nextCap);
    this.cellZ = new Int32Array(nextCap);
  }

  private ensureEdgeCapacity(count: number): void {
    if (count <= this.edgeCapacity) return;
    let nextCap = this.edgeCapacity;
    while (nextCap < count) nextCap *= 2;
    this.edgeCapacity = nextCap;

    this.edgeSource = new Int32Array(nextCap);
    this.edgeTarget = new Int32Array(nextCap);
    this.edgeIsTag = new Uint8Array(nextCap);
  }

  private snapshotPositions(): void {
    for (let i = 0; i < this.nodeCount; i++) {
      const id = this.ids[i];
      if (!id) continue;
      const tz = this.mode === "3d" ? this.pz[i] : this.targetZ[i];
      this.savedPos.set(id, {
        x: this.px[i],
        y: this.py[i],
        z: this.pz[i],
        tz,
      });
    }
  }

  private seedZ(index: number, total: number, spread: number): number {
    if (total <= 1) return 0;
    const t = 1 - (2 * (index + 0.5)) / total;
    return t * spread;
  }

  setData(
    nodes: SimNode[],
    edges: SimEdge[],
    nodeSize: number,
    mode: GraphMode,
    preservePositions = true,
  ): void {
    if (preservePositions && this.nodeCount > 0) {
      this.snapshotPositions();
    } else if (!preservePositions) {
      this.savedPos.clear();
    }

    const n = nodes.length;
    const m = edges.length;
    this.ensureNodeCapacity(n);
    this.ensureEdgeCapacity(m);

    this.nodeCount = n;
    this.edgeCount = m;
    this.mode = mode;
    this.modeTransition = 1;
    this.dragIndex = -1;
    this.ids = new Array(n);

    const sphereSpread = Math.max(60, 18 * Math.sqrt(Math.max(1, n)));

    for (let i = 0; i < n; i++) {
      const node = nodes[i];
      this.ids[i] = node.id;
      this.baseDegree[i] = node.degree;
      this.isTag[i] = node.kind === "tag" ? 1 : 0;
      this.radius[i] = this.computeNodeRadius(node.degree, node.kind === "tag", nodeSize);
      this.phase[i] = ((i * 1.6180339887) % 1) * Math.PI * 2;
      this.pinned[i] = this.explicitPinned.has(node.id) ? 1 : 0;

      const prev = preservePositions ? this.savedPos.get(node.id) : undefined;
      if (prev) {
        this.px[i] = prev.x;
        this.py[i] = prev.y;
        this.targetZ[i] =
          Math.abs(prev.tz) > 0.01 ? prev.tz : this.seedZ(i, n, sphereSpread);
        this.pz[i] = mode === "2d" ? 0 : Math.abs(prev.z) > 0.01 ? prev.z : this.targetZ[i];
      } else {
        const r = 20 * Math.sqrt(i + 1);
        const angle = i * GOLDEN_ANGLE;
        const tz = this.seedZ(i, n, sphereSpread);
        this.px[i] = Math.cos(angle) * r;
        this.py[i] = Math.sin(angle) * r;
        this.targetZ[i] = tz;
        this.pz[i] = mode === "2d" ? 0 : tz;
      }

      this.vx[i] = 0;
      this.vy[i] = 0;
      this.vz[i] = 0;
      this.fx[i] = 0;
      this.fy[i] = 0;
      this.fz[i] = 0;
    }

    for (let i = 0; i < m; i++) {
      const e = edges[i];
      this.edgeSource[i] = e.sourceIndex;
      this.edgeTarget[i] = e.targetIndex;
      this.edgeIsTag[i] = e.type === "tag" ? 1 : 0;
    }

    this.alpha = 1;
  }

  private computeNodeRadius(degree: number, isTag: boolean, nodeSize: number): number {
    const d = Math.max(0, degree);
    const base = isTag
      ? 1.7 + Math.min(2.6, Math.sqrt(d) * 0.65)
      : 2.3 + Math.min(5.2, Math.sqrt(d) * 1.15);
    return base * nodeSize;
  }

  updateRadii(nodeSize: number): void {
    for (let i = 0; i < this.nodeCount; i++) {
      this.radius[i] = this.computeNodeRadius(
        this.baseDegree[i],
        this.isTag[i] === 1,
        nodeSize,
      );
    }
  }

  setMode(nextMode: GraphMode, reducedMotion: boolean): void {
    if (this.mode === nextMode) return;
    if (this.mode === "3d" && nextMode === "2d") {
      for (let i = 0; i < this.nodeCount; i++) {
        if (Math.abs(this.pz[i]) > 0.05) {
          this.targetZ[i] = this.pz[i];
        }
      }
    } else if (this.mode === "2d" && nextMode === "3d") {
      const spread = Math.max(60, 18 * Math.sqrt(Math.max(1, this.nodeCount)));
      for (let i = 0; i < this.nodeCount; i++) {
        if (Math.abs(this.targetZ[i]) <= 0.05) {
          this.targetZ[i] = this.seedZ(i, this.nodeCount, spread);
        }
      }
    }

    this.mode = nextMode;
    this.modeTransition = reducedMotion ? 1 : 0;

    if (reducedMotion) {
      for (let i = 0; i < this.nodeCount; i++) {
        this.pz[i] = nextMode === "2d" ? 0 : this.targetZ[i];
        this.vz[i] = 0;
      }
      this.alpha = 0;
    } else {
      this.reheat(0.65);
    }
  }

  reheat(amount = 0.6): void {
    const clamped = Math.min(1, Math.max(0.05, amount));
    if (clamped > this.alpha) {
      this.alpha = clamped;
    }
  }

  pin(index: number, x?: number, y?: number, z?: number): void {
    if (index < 0 || index >= this.nodeCount) return;
    const id = this.ids[index];
    if (id) this.explicitPinned.add(id);
    this.pinned[index] = 1;
    if (x !== undefined && Number.isFinite(x)) this.px[index] = x;
    if (y !== undefined && Number.isFinite(y)) this.py[index] = y;
    if (z !== undefined && Number.isFinite(z)) {
      this.pz[index] = this.mode === "2d" ? 0 : z;
      if (this.mode === "3d") this.targetZ[index] = z;
    }
    this.vx[index] = 0;
    this.vy[index] = 0;
    this.vz[index] = 0;
  }

  unpin(index: number): void {
    if (index < 0 || index >= this.nodeCount) return;
    const id = this.ids[index];
    if (id) this.explicitPinned.delete(id);
    if (this.dragIndex !== index) {
      this.pinned[index] = 0;
    }
    this.reheat(0.35);
  }

  isPinned(index: number): boolean {
    if (index < 0 || index >= this.nodeCount) return false;
    const id = this.ids[index];
    return id ? this.explicitPinned.has(id) : this.pinned[index] > 0.5;
  }

  beginDrag(index: number): void {
    if (index < 0 || index >= this.nodeCount) return;
    this.dragIndex = index;
    this.pinned[index] = 1;
    this.vx[index] = 0;
    this.vy[index] = 0;
    this.vz[index] = 0;
    this.reheat(0.75);
  }

  dragTo(index: number, x: number, y: number, z: number): void {
    if (index < 0 || index >= this.nodeCount) return;
    if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) return;
    this.px[index] = x;
    this.py[index] = y;
    if (this.mode === "3d") {
      this.pz[index] = z;
      this.targetZ[index] = z;
    } else {
      this.pz[index] = 0;
    }
    this.vx[index] = 0;
    this.vy[index] = 0;
    this.vz[index] = 0;
    this.reheat(0.8);
  }

  endDrag(index: number): void {
    if (this.dragIndex === index) {
      this.dragIndex = -1;
    }
    if (index < 0 || index >= this.nodeCount) return;
    const id = this.ids[index];
    if (!id || !this.explicitPinned.has(id)) {
      this.pinned[index] = 0;
    }
    this.reheat(0.55);
  }

  settle(ticks = 180, params: GraphPhysicsParams): void {
    const stepParams: GraphPhysicsParams = {
      ...params,
      animate: false,
    };
    this.alpha = 1;
    for (let i = 0; i < ticks; i++) {
      this.step(1 / 60, stepParams);
      if (this.alpha < 0.004) break;
    }
    if (params.reducedMotion) {
      this.alpha = 0;
      this.modeTransition = 1;
      for (let i = 0; i < this.nodeCount; i++) {
        this.vx[i] = 0;
        this.vy[i] = 0;
        this.vz[i] = 0;
      }
    }
  }

  step(dtSeconds: number, params: GraphPhysicsParams): boolean {
    const n = this.nodeCount;
    if (n === 0) return false;

    const dtClamped = Math.min(0.05, Math.max(0.004, dtSeconds));
    const dtNorm = dtClamped * 60;
    const is3D = this.mode === "3d";
    const ambientOn = params.animate && !params.reducedMotion;

    if (this.modeTransition < 1) {
      this.modeTransition = Math.min(1, this.modeTransition + dtClamped * 2.4);
    }

    const activePhysics = this.alpha > 0.003 || this.dragIndex >= 0 || ambientOn;
    if (!activePhysics && this.modeTransition >= 1) {
      return false;
    }

    this.simTime += dtClamped;

    const px = this.px;
    const py = this.py;
    const pz = this.pz;
    const vx = this.vx;
    const vy = this.vy;
    const vz = this.vz;
    const fx = this.fx;
    const fy = this.fy;
    const fz = this.fz;
    const pinned = this.pinned;
    const radius = this.radius;

    for (let i = 0; i < n; i++) {
      fx[i] = 0;
      fy[i] = 0;
      fz[i] = 0;
    }

    const energy =
      this.alpha > 0.003 || this.dragIndex >= 0
        ? Math.max(0.05, this.alpha)
        : ambientOn
          ? 0.06
          : 0;

    if (activePhysics) {
      const centerK = params.centerForce * 0.025 * energy;
      if (centerK > 0) {
        for (let i = 0; i < n; i++) {
          fx[i] -= px[i] * centerK;
          fy[i] -= py[i] * centerK;
          if (is3D) {
            fz[i] -= pz[i] * centerK;
          }
        }
      }

      const repelK = params.repelForce * 1400 * energy;
      if (repelK > 0) {
        if (n <= DIRECT_PAIRWISE_THRESHOLD) {
          for (let i = 0; i < n; i++) {
            const xi = px[i];
            const yi = py[i];
            const zi = is3D ? pz[i] : 0;
            const ri = radius[i];
            for (let j = i + 1; j < n; j++) {
              const dx = px[j] - xi;
              const dy = py[j] - yi;
              const dz = is3D ? pz[j] - zi : 0;
              const minSep = ri + radius[j] + 4;
              const distSq = dx * dx + dy * dy + dz * dz + 36;
              const dist = Math.sqrt(distSq);
              let mag = repelK / distSq;
              const overlap = Math.max(0, minSep - dist);
              if (overlap > 0) {
                mag += overlap * 0.25;
              }
              const invDist = 1 / dist;
              const rfx = dx * invDist * mag;
              const rfy = dy * invDist * mag;
              const rfz = dz * invDist * mag;
              fx[i] -= rfx;
              fy[i] -= rfy;
              fx[j] += rfx;
              fy[j] += rfy;
              if (is3D) {
                fz[i] -= rfz;
                fz[j] += rfz;
              }
            }
          }
        } else {
          const cutoff = Math.max(280, params.linkDistance * 4.5);
          const cutoffSq = cutoff * cutoff;
          const invCell = 1 / cutoff;
          const head = this.cellHead;
          const next = this.cellNext;
          const cxa = this.cellX;
          const cya = this.cellY;
          const cza = this.cellZ;
          head.fill(-1);

          for (let i = 0; i < n; i++) {
            const cx = Math.floor(px[i] * invCell);
            const cy = Math.floor(py[i] * invCell);
            const cz = is3D ? Math.floor(pz[i] * invCell) : 0;
            const bucket = hashCell(cx, cy, cz);
            cxa[i] = cx;
            cya[i] = cy;
            cza[i] = cz;
            next[i] = head[bucket];
            head[bucket] = i;
          }

          const zRange = is3D ? 1 : 0;
          for (let i = 0; i < n; i++) {
            const xi = px[i];
            const yi = py[i];
            const zi = is3D ? pz[i] : 0;
            const cx = cxa[i];
            const cy = cya[i];
            const cz = cza[i];
            const ri = radius[i];

            for (let oz = -zRange; oz <= zRange; oz++) {
              const nz = cz + oz;
              for (let oy = -1; oy <= 1; oy++) {
                const ny = cy + oy;
                for (let ox = -1; ox <= 1; ox++) {
                  const nx = cx + ox;
                  let j = head[hashCell(nx, ny, nz)];
                  while (j !== -1) {
                    if (j > i && cxa[j] === nx && cya[j] === ny && cza[j] === nz) {
                      const dx = px[j] - xi;
                      const dy = py[j] - yi;
                      const dz = is3D ? pz[j] - zi : 0;
                      const d2 = dx * dx + dy * dy + dz * dz;
                      if (d2 < cutoffSq) {
                        const distSq = d2 + 36;
                        const dist = Math.sqrt(distSq);
                        const minSep = ri + radius[j] + 4;
                        const fade = 1 - d2 / cutoffSq;
                        let mag = (repelK / distSq) * fade * fade;
                        const overlap = Math.max(0, minSep - dist);
                        if (overlap > 0) {
                          mag += overlap * 0.25;
                        }
                        const invDist = 1 / dist;
                        const rfx = dx * invDist * mag;
                        const rfy = dy * invDist * mag;
                        const rfz = dz * invDist * mag;
                        fx[i] -= rfx;
                        fy[i] -= rfy;
                        fx[j] += rfx;
                        fy[j] += rfy;
                        if (is3D) {
                          fz[i] -= rfz;
                          fz[j] += rfz;
                        }
                      }
                    }
                    j = next[j];
                  }
                }
              }
            }
          }
        }
      }

      const linkK = params.linkForce * 0.18 * energy;
      const baseDist = Math.max(10, params.linkDistance);
      const tagDist = Math.max(10, baseDist * 0.72);
      if (linkK > 0) {
        const es = this.edgeSource;
        const et = this.edgeTarget;
        const eTag = this.edgeIsTag;
        for (let i = 0; i < this.edgeCount; i++) {
          const a = es[i];
          const b = et[i];
          const dx = px[b] - px[a];
          const dy = py[b] - py[a];
          const dz = is3D ? pz[b] - pz[a] : 0;
          const dist = Math.sqrt(dx * dx + dy * dy + dz * dz) + 0.001;
          const rest = eTag[i] === 1 ? tagDist : baseDist;
          const stiffness = eTag[i] === 1 ? linkK * 0.85 : linkK;
          const force = (dist - rest) * stiffness;
          const invDist = 1 / dist;
          const lfx = dx * invDist * force;
          const lfy = dy * invDist * force;
          const lfz = dz * invDist * force;
          fx[a] += lfx;
          fy[a] += lfy;
          fx[b] -= lfx;
          fy[b] -= lfy;
          if (is3D) {
            fz[a] += lfz;
            fz[b] -= lfz;
          }
        }
      }
    }

    if (ambientOn) {
      const t = this.simTime;
      const driftAmp = 0.05;
      const phase = this.phase;
      for (let i = 0; i < n; i++) {
        if (pinned[i] > 0.5) continue;
        const p = phase[i];
        fx[i] += Math.sin(t * 0.58 + p + py[i] * 0.011) * driftAmp;
        fy[i] += Math.cos(t * 0.51 + p * 1.3 + px[i] * 0.011) * driftAmp;
        if (is3D) {
          fz[i] += Math.sin(t * 0.43 + p * 0.7 + px[i] * 0.009) * driftAmp;
        }
      }
    }

    const damping = Math.pow(0.905, dtNorm);
    const maxSpeed = 28;
    const maxSpeedSq = maxSpeed * maxSpeed;
    const zBlend = Math.min(1, dtClamped * 5.2);
    const targetZ = this.targetZ;
    let maxMoveSq = 0;

    for (let i = 0; i < n; i++) {
      if (pinned[i] > 0.5) {
        vx[i] = 0;
        vy[i] = 0;
        vz[i] = 0;
        if (!is3D && this.dragIndex !== i) {
          const prevZ = pz[i];
          pz[i] = prevZ * (1 - zBlend);
          if (Math.abs(pz[i]) < 0.01) pz[i] = 0;
          const dzPin = pz[i] - prevZ;
          if (dzPin * dzPin > maxMoveSq) maxMoveSq = dzPin * dzPin;
        } else if (is3D && this.modeTransition < 1 && this.dragIndex !== i) {
          const prevZ = pz[i];
          const blendStep = (targetZ[i] - prevZ) * Math.min(1, dtClamped * 4.5);
          pz[i] = prevZ + blendStep;
          if (blendStep * blendStep > maxMoveSq) maxMoveSq = blendStep * blendStep;
        }
        continue;
      }

      let nvx = (vx[i] + fx[i] * dtNorm) * damping;
      let nvy = (vy[i] + fy[i] * dtNorm) * damping;
      let nvz = is3D ? (vz[i] + fz[i] * dtNorm) * damping : 0;

      const spSq = nvx * nvx + nvy * nvy + nvz * nvz;
      if (spSq > maxSpeedSq) {
        const s = maxSpeed / Math.sqrt(spSq);
        nvx *= s;
        nvy *= s;
        nvz *= s;
      }

      vx[i] = nvx;
      vy[i] = nvy;
      vz[i] = nvz;

      const dx = nvx * dtNorm;
      const dy = nvy * dtNorm;
      let dz = nvz * dtNorm;

      px[i] += dx;
      py[i] += dy;

      if (is3D) {
        if (this.modeTransition < 1) {
          const blendStep = (targetZ[i] - pz[i]) * Math.min(1, dtClamped * 4.5);
          pz[i] += blendStep + dz * 0.45;
          dz += blendStep;
        } else {
          pz[i] += dz;
        }
      } else {
        const prevZ = pz[i];
        pz[i] = prevZ * (1 - zBlend);
        if (Math.abs(pz[i]) < 0.01) pz[i] = 0;
        dz = pz[i] - prevZ;
      }

      const mSq = dx * dx + dy * dy + dz * dz;
      if (mSq > maxMoveSq) maxMoveSq = mSq;
    }

    if (this.dragIndex >= 0) {
      this.alpha = Math.max(this.alpha, 0.38);
    } else if (this.alpha > 0) {
      this.alpha *= Math.pow(0.989, dtNorm);
      if (this.alpha < 0.003) {
        this.alpha = 0;
      }
    }

    return maxMoveSq > 0.0001 || ambientOn || this.modeTransition < 1 || this.dragIndex >= 0;
  }

  computeBounds(out: GraphBounds): GraphBounds {
    const n = this.nodeCount;
    if (n === 0) {
      out.minX = -60;
      out.maxX = 60;
      out.minY = -60;
      out.maxY = 60;
      out.minZ = 0;
      out.maxZ = 0;
      out.cx = 0;
      out.cy = 0;
      out.cz = 0;
      out.radius = 60;
      return out;
    }

    let minX = Infinity;
    let maxX = -Infinity;
    let minY = Infinity;
    let maxY = -Infinity;
    let minZ = Infinity;
    let maxZ = -Infinity;

    for (let i = 0; i < n; i++) {
      const x = this.px[i];
      const y = this.py[i];
      const z = this.pz[i];
      if (x < minX) minX = x;
      if (x > maxX) maxX = x;
      if (y < minY) minY = y;
      if (y > maxY) maxY = y;
      if (z < minZ) minZ = z;
      if (z > maxZ) maxZ = z;
    }

    const cx = (minX + maxX) * 0.5;
    const cy = (minY + maxY) * 0.5;
    const cz = (minZ + maxZ) * 0.5;

    let maxR = 25;
    for (let i = 0; i < n; i++) {
      const dx = this.px[i] - cx;
      const dy = this.py[i] - cy;
      const dz = this.pz[i] - cz;
      const d = Math.sqrt(dx * dx + dy * dy + dz * dz) + this.radius[i];
      if (d > maxR) maxR = d;
    }

    out.minX = minX;
    out.maxX = maxX;
    out.minY = minY;
    out.maxY = maxY;
    out.minZ = minZ;
    out.maxZ = maxZ;
    out.cx = cx;
    out.cy = cy;
    out.cz = cz;
    out.radius = maxR;
    return out;
  }
}
