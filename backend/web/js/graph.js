"use strict";

// Graph view: a force-directed map of notes and their links, drawn on a canvas.
// The layout runs a small physics simulation (Barnes-Hut repulsion, link springs, centring)
// and the picture follows Obsidian's conventions: small round nodes sized by connections,
// labels that fade in with zoom, hover that isolates a node's neighbourhood, pan and zoom.

// Tree helpers shared with the sidebar and note creation.
function findFirstNote(nodes) {
  for (const n of nodes) {
    if (n.type === "note") return n.path;
    const found = findFirstNote(n.children || []);
    if (found) return found;
  }
  return null;
}

function findPath(nodes, target) {
  for (const n of nodes) {
    if (n.path === target) return n;
    const found = findPath(n.children || [], target);
    if (found) return found;
  }
  return null;
}

const GRAPH_DEFAULTS = Object.freeze({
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
});
const GRAPH_SETTINGS_KEY = "sefirot-graph-settings";
const GRAPH_LIMITS = {
  depth: [1, 4],
  textFade: [0, 2],
  nodeSize: [0.4, 2.5],
  linkWidth: [0.3, 3],
  centerForce: [0, 1],
  repelForce: [0, 20],
  linkForce: [0, 1],
  linkDistance: [10, 250],
};

const graph = {
  data: { nodes: [], edges: [] },
  settings: { ...GRAPH_DEFAULTS },
  nodes: [],
  edges: [],
  byId: new Map(),
  adjacency: new Map(),
  fullAdjacency: new Map(),
  positions: new Map(),
  query: "",
  selected: "",
  hover: "",
  pinned: null,
  view: { x: 0, y: 0, k: 1 },
  width: 0,
  height: 0,
  dpr: 1,
  alpha: 0,
  running: false,
  needsDraw: true,
  drag: null,
  loaded: false,
  fitted: false,
  colors: null,
  colorsFor: "",
};

function clampSetting(key, value) {
  const range = GRAPH_LIMITS[key];
  const number = Number(value);
  if (!range || !Number.isFinite(number)) return GRAPH_DEFAULTS[key];
  const clamped = Math.min(range[1], Math.max(range[0], number));
  return key === "depth" ? Math.round(clamped) : clamped;
}

function normalizeGraphSettings(raw) {
  const out = { ...GRAPH_DEFAULTS };
  if (!raw || typeof raw !== "object") return out;
  for (const key of Object.keys(GRAPH_LIMITS))
    if (key in raw) out[key] = clampSetting(key, raw[key]);
  for (const key of ["showTags", "showOrphans", "arrows"])
    if (typeof raw[key] === "boolean") out[key] = raw[key];
  if (raw.scope === "local" || raw.scope === "global") out.scope = raw.scope;
  return out;
}

function graphSettingsForSync() {
  return { ...graph.settings };
}

function loadGraphSettings() {
  try {
    graph.settings = normalizeGraphSettings(
      JSON.parse(localStorage.getItem(GRAPH_SETTINGS_KEY) || "null"),
    );
  } catch {
    graph.settings = { ...GRAPH_DEFAULTS };
  }
}

function saveGraphSettings() {
  try {
    localStorage.setItem(GRAPH_SETTINGS_KEY, JSON.stringify(graph.settings));
  } catch {}
  if (typeof queueSettingsSync === "function") queueSettingsSync();
}

function applyRemoteGraphSettings(raw) {
  graph.settings = normalizeGraphSettings(raw);
  try {
    localStorage.setItem(GRAPH_SETTINGS_KEY, JSON.stringify(graph.settings));
  } catch {}
  syncGraphControls();
  if (graph.loaded) rebuildGraph({ keepView: true });
}

/* ---------- data ---------- */

async function openGraph() {
  if (state.dirty) {
    try {
      await saveNote();
    } catch {
      /* the conflict dialog explains it; the graph still opens */
    }
  }
  showView("graph");
  await loadGraph();
  $("#graphCanvas").focus({ preventScroll: true });
}

async function loadGraph() {
  const data = await api("/api/graph");
  graph.data = { nodes: data.nodes || [], edges: data.edges || [] };
  graph.loaded = true;
  graph.selected =
    state.currentPath &&
    graph.data.nodes.some((n) => n.id === state.currentPath)
      ? state.currentPath
      : "";
  graph.fullAdjacency = new Map();
  for (const n of graph.data.nodes) graph.fullAdjacency.set(n.id, new Set());
  for (const e of graph.data.edges) {
    graph.fullAdjacency.get(e.source)?.add(e.target);
    graph.fullAdjacency.get(e.target)?.add(e.source);
  }
  rebuildGraph({ keepView: false });
}

function matchesQuery(node, query) {
  return (
    node.title.toLowerCase().includes(query) ||
    (node.path || "").toLowerCase().includes(query) ||
    (node.tags || []).some((t) => t.toLowerCase().includes(query))
  );
}

// Turns the loaded notes into the nodes and links currently shown, applying scope and filters.
function rebuildGraph({ keepView }) {
  const s = graph.settings;
  let notes = graph.data.nodes.map((n) => ({
    id: n.id,
    title: n.title || n.id,
    path: n.path,
    tags: n.tags || [],
    summary: n.summaryShort || n.summary || "",
    type: n.type || "note",
    kind: "note",
  }));
  let links = graph.data.edges.map((e) => ({
    source: e.source,
    target: e.target,
  }));

  if (s.scope === "local" && graph.selected) {
    const keep = new Set([graph.selected]);
    let frontier = [graph.selected];
    for (let depth = 0; depth < s.depth; depth++) {
      const next = [];
      for (const id of frontier)
        for (const other of graph.fullAdjacency.get(id) || [])
          if (!keep.has(other)) {
            keep.add(other);
            next.push(other);
          }
      frontier = next;
    }
    notes = notes.filter((n) => keep.has(n.id));
  }
  if (graph.query) notes = notes.filter((n) => matchesQuery(n, graph.query));
  const ids = new Set(notes.map((n) => n.id));
  links = links.filter(
    (l) => ids.has(l.source) && ids.has(l.target) && l.source !== l.target,
  );

  if (s.showTags) {
    const tagNodes = new Map();
    for (const n of notes)
      for (const tag of n.tags) {
        const id = `tag:${tag}`;
        if (!tagNodes.has(id))
          tagNodes.set(id, {
            id,
            title: `#${tag}`,
            path: "",
            tags: [],
            summary: "",
            type: "tag",
            kind: "tag",
          });
        links.push({ source: n.id, target: id });
      }
    notes = notes.concat([...tagNodes.values()]);
  }

  const degree = new Map(notes.map((n) => [n.id, 0]));
  for (const l of links) {
    degree.set(l.source, degree.get(l.source) + 1);
    degree.set(l.target, degree.get(l.target) + 1);
  }
  if (!s.showOrphans) notes = notes.filter((n) => degree.get(n.id) > 0);
  const live = new Set(notes.map((n) => n.id));
  links = links.filter((l) => live.has(l.source) && live.has(l.target));

  graph.byId = new Map();
  graph.adjacency = new Map();
  notes.forEach((n, index) => {
    n.degree = degree.get(n.id) || 0;
    // A deterministic spiral gives new nodes a spread-out start, so the layout is stable between runs.
    const previous = graph.positions.get(n.id);
    const radius = 14 * Math.sqrt(index + 1),
      angle = index * 2.399963;
    n.x = previous ? previous.x : Math.cos(angle) * radius;
    n.y = previous ? previous.y : Math.sin(angle) * radius;
    n.vx = 0;
    n.vy = 0;
    n.fx = null;
    n.fy = null;
    graph.byId.set(n.id, n);
    graph.adjacency.set(n.id, new Set());
  });
  graph.nodes = notes;
  graph.edges = links.map((l) => ({
    a: graph.byId.get(l.source),
    b: graph.byId.get(l.target),
  }));
  for (const e of graph.edges) {
    graph.adjacency.get(e.a.id).add(e.b.id);
    graph.adjacency.get(e.b.id).add(e.a.id);
  }
  graph.positions = new Map(graph.nodes.map((n) => [n.id, n]));
  if (graph.selected && !graph.byId.has(graph.selected)) graph.selected = "";
  graph.hover = "";

  $("#graphEmpty").classList.toggle("hidden", graph.nodes.length > 0);
  updateGraphCard();
  const fresh = !keepView || !graph.fitted;
  settleGraph(fresh ? 160 : 40);
  if (fresh) fitGraph();
  startGraphLoop(fresh ? 0.5 : 0.35);
}

/* ---------- physics ---------- */

function quadtreeRepel(nodes, strength, alpha) {
  if (nodes.length < 2 || strength === 0) return;
  let minX = Infinity,
    minY = Infinity,
    maxX = -Infinity,
    maxY = -Infinity;
  for (const n of nodes) {
    minX = Math.min(minX, n.x);
    minY = Math.min(minY, n.y);
    maxX = Math.max(maxX, n.x);
    maxY = Math.max(maxY, n.y);
  }
  const size = Math.max(maxX - minX, maxY - minY, 1) + 1;
  const root = {
    x0: minX,
    y0: minY,
    size,
    cx: 0,
    cy: 0,
    mass: 0,
    point: null,
    kids: null,
  };
  const insert = (cell, node, depth) => {
    cell.cx = (cell.cx * cell.mass + node.x) / (cell.mass + 1);
    cell.cy = (cell.cy * cell.mass + node.y) / (cell.mass + 1);
    cell.mass += 1;
    if (cell.mass === 1) {
      cell.point = node;
      return;
    }
    if (!cell.kids) {
      cell.kids = [null, null, null, null];
      const old = cell.point;
      cell.point = null;
      if (old && depth < 40) place(cell, old, depth);
    }
    if (depth < 40) place(cell, node, depth);
  };
  const place = (cell, node, depth) => {
    const half = cell.size / 2;
    const qx = node.x >= cell.x0 + half ? 1 : 0,
      qy = node.y >= cell.y0 + half ? 1 : 0,
      index = qy * 2 + qx;
    if (!cell.kids[index])
      cell.kids[index] = {
        x0: cell.x0 + qx * half,
        y0: cell.y0 + qy * half,
        size: half,
        cx: 0,
        cy: 0,
        mass: 0,
        point: null,
        kids: null,
      };
    insert(cell.kids[index], node, depth + 1);
  };
  for (const n of nodes) insert(root, n, 0);
  const theta2 = 0.81;
  for (const n of nodes) {
    const stack = [root];
    while (stack.length) {
      const cell = stack.pop();
      if (cell.mass === 0) continue;
      let dx = cell.cx - n.x,
        dy = cell.cy - n.y,
        d2 = dx * dx + dy * dy;
      if (cell.point === n && !cell.kids) continue;
      if (!cell.kids || (cell.size * cell.size) / d2 < theta2) {
        if (d2 < 1) {
          dx = (Math.random() - 0.5) * 0.1;
          dy = (Math.random() - 0.5) * 0.1;
          d2 = dx * dx + dy * dy + 1;
        }
        const force = (strength * alpha * cell.mass) / d2;
        n.vx -= dx * force;
        n.vy -= dy * force;
      } else for (const kid of cell.kids) if (kid) stack.push(kid);
    }
  }
}

function stepGraph() {
  const s = graph.settings,
    nodes = graph.nodes,
    alpha = graph.alpha;
  const centre = 0.02 + s.centerForce * 0.12;
  for (const n of nodes) {
    n.vx -= n.x * centre * alpha;
    n.vy -= n.y * centre * alpha;
  }
  quadtreeRepel(nodes, s.repelForce * 30, alpha);
  for (const e of graph.edges) {
    const a = e.a,
      b = e.b;
    let dx = b.x + b.vx - a.x - a.vx,
      dy = b.y + b.vy - a.y - a.vy;
    let length = Math.hypot(dx, dy) || 1e-6;
    const strength =
      s.linkForce / Math.min(Math.max(a.degree, 1), Math.max(b.degree, 1));
    const pull = ((length - s.linkDistance) / length) * alpha * strength;
    dx *= pull;
    dy *= pull;
    const bias = a.degree / (a.degree + b.degree || 1);
    b.vx -= dx * bias;
    b.vy -= dy * bias;
    a.vx += dx * (1 - bias);
    a.vy += dy * (1 - bias);
  }
  for (const n of nodes) {
    if (n.fx !== null) {
      n.x = n.fx;
      n.vx = 0;
    } else {
      n.vx *= 0.6;
      n.x += n.vx;
    }
    if (n.fy !== null) {
      n.y = n.fy;
      n.vy = 0;
    } else {
      n.vy *= 0.6;
      n.y += n.vy;
    }
  }
}

function settleGraph(ticks) {
  graph.alpha = 1;
  for (let i = 0; i < ticks; i++) {
    stepGraph();
    graph.alpha *= 0.977;
  }
}

function fitGraph() {
  if (!graph.nodes.length || !graph.width) return;
  let minX = Infinity,
    minY = Infinity,
    maxX = -Infinity,
    maxY = -Infinity;
  for (const n of graph.nodes) {
    minX = Math.min(minX, n.x);
    minY = Math.min(minY, n.y);
    maxX = Math.max(maxX, n.x);
    maxY = Math.max(maxY, n.y);
  }
  const w = Math.max(maxX - minX, 60) + 140,
    h = Math.max(maxY - minY, 60) + 140;
  const k = Math.min(
    2,
    Math.max(0.1, Math.min(graph.width / w, graph.height / h)),
  );
  graph.view = {
    k,
    x: graph.width / 2 - ((minX + maxX) / 2) * k,
    y: graph.height / 2 - ((minY + maxY) / 2) * k,
  };
  graph.fitted = true;
  graph.needsDraw = true;
}

/* ---------- drawing ---------- */

function graphColors() {
  const theme = document.documentElement.dataset.theme;
  if (graph.colors && graph.colorsFor === theme) return graph.colors;
  const css = getComputedStyle(document.documentElement);
  const read = (name, fallback) =>
    css.getPropertyValue(name).trim() || fallback;
  graph.colors = {
    bg: read("--graph-bg", "#090B09"),
    node: read("--graph-node", "#E9E8DF"),
    edge: read("--graph-edge", "#A09F93"),
    text: read("--graph-text", "#C9C8BE"),
    accent: read("--graph-accent", "#B69B5B"),
    tag: read("--graph-tag", "#7D9474"),
  };
  graph.colorsFor = theme;
  return graph.colors;
}

function nodeRadius(n) {
  const base = n.kind === "tag" ? 3.2 : 3.4;
  return (base + Math.sqrt(n.degree) * 1.7) * graph.settings.nodeSize;
}

function drawGraph() {
  const canvas = $("#graphCanvas"),
    ctx = canvas.getContext("2d");
  if (!ctx || !graph.width) return;
  const c = graphColors(),
    v = graph.view,
    s = graph.settings;
  ctx.setTransform(graph.dpr, 0, 0, graph.dpr, 0, 0);
  ctx.fillStyle = c.bg;
  ctx.fillRect(0, 0, graph.width, graph.height);
  if (!graph.nodes.length) return;

  const focus = graph.hover || "";
  const near = focus ? graph.adjacency.get(focus) : null;
  const dim = focus ? 0.12 : 1;
  const widthPx = Math.max(
    0.5,
    s.linkWidth * Math.min(1.4, Math.max(0.6, v.k)),
  );

  ctx.lineCap = "round";
  for (const e of graph.edges) {
    const ax = e.a.x * v.k + v.x,
      ay = e.a.y * v.k + v.y,
      bx = e.b.x * v.k + v.x,
      by = e.b.y * v.k + v.y;
    if (
      (ax < -40 && bx < -40) ||
      (ax > graph.width + 40 && bx > graph.width + 40) ||
      (ay < -40 && by < -40) ||
      (ay > graph.height + 40 && by > graph.height + 40)
    )
      continue;
    const lit = focus && (e.a.id === focus || e.b.id === focus);
    ctx.globalAlpha = focus ? (lit ? 0.95 : 0.06) : 0.42;
    ctx.strokeStyle = lit ? c.accent : c.edge;
    ctx.lineWidth = lit ? widthPx * 1.5 : widthPx;
    ctx.beginPath();
    ctx.moveTo(ax, ay);
    ctx.lineTo(bx, by);
    ctx.stroke();
    if (s.arrows) {
      const angle = Math.atan2(by - ay, bx - ax),
        r = nodeRadius(e.b) * v.k + 2,
        tipX = bx - Math.cos(angle) * r,
        tipY = by - Math.sin(angle) * r,
        size = 4 + widthPx * 1.5;
      ctx.fillStyle = lit ? c.accent : c.edge;
      ctx.beginPath();
      ctx.moveTo(tipX, tipY);
      ctx.lineTo(
        tipX - Math.cos(angle - 0.45) * size,
        tipY - Math.sin(angle - 0.45) * size,
      );
      ctx.lineTo(
        tipX - Math.cos(angle + 0.45) * size,
        tipY - Math.sin(angle + 0.45) * size,
      );
      ctx.closePath();
      ctx.fill();
    }
  }

  const labelAlphaBase = Math.min(
    1,
    Math.max(0, (v.k - s.textFade) / 0.5 + 0.0),
  );
  const fontSize = Math.min(16, Math.max(9.5, 12.5 * Math.pow(v.k, 0.6)));
  ctx.font = `${fontSize}px Inter, system-ui, sans-serif`;
  ctx.textAlign = "center";
  ctx.textBaseline = "top";
  const labelled = [];
  for (const n of graph.nodes) {
    const x = n.x * v.k + v.x,
      y = n.y * v.k + v.y,
      r = Math.max(2, nodeRadius(n) * Math.min(1.5, Math.max(0.7, v.k)));
    if (
      x < -r - 60 ||
      x > graph.width + r + 60 ||
      y < -r - 20 ||
      y > graph.height + r + 40
    )
      continue;
    const isFocus = n.id === focus,
      isNear = near && near.has(n.id),
      isSelected = n.id === graph.selected;
    ctx.globalAlpha = focus && !isFocus && !isNear ? dim : 1;
    ctx.fillStyle =
      isSelected || isFocus ? c.accent : n.kind === "tag" ? c.tag : c.node;
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fill();
    if (isSelected) {
      ctx.globalAlpha = 0.5;
      ctx.strokeStyle = c.accent;
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.arc(x, y, r + 3.5, 0, Math.PI * 2);
      ctx.stroke();
    }
    const emphasised = isFocus || isNear || isSelected;
    const alpha = emphasised
      ? 1
      : (labelAlphaBase > 0 ? 0.55 + 0.45 * labelAlphaBase : 0) *
        (focus ? dim * 2 : 1);
    if (alpha > 0.02)
      labelled.push({
        n,
        x,
        y: y + r + 3,
        alpha: Math.min(1, alpha),
        strong: isFocus || isSelected,
      });
  }
  ctx.textBaseline = "top";
  for (const item of labelled) {
    const text =
      item.n.title.length > 34 ? `${item.n.title.slice(0, 32)}…` : item.n.title;
    ctx.globalAlpha = item.alpha;
    ctx.fillStyle = item.strong ? c.node : c.text;
    ctx.fillText(text, item.x, item.y);
  }
  ctx.globalAlpha = 1;
}

/* ---------- animation loop ---------- */

function startGraphLoop(alpha) {
  graph.alpha = Math.max(graph.alpha, alpha);
  graph.needsDraw = true;
  if (graph.running) return;
  graph.running = true;
  requestAnimationFrame(graphFrame);
}

function graphFrame() {
  if (state.page !== "graph") {
    graph.running = false;
    return;
  }
  if (graph.alpha > 0.002 || graph.drag?.kind === "node") {
    stepGraph();
    graph.alpha *= graph.drag?.kind === "node" ? 0.995 : 0.977;
    if (graph.drag?.kind !== "node" && graph.alpha <= 0.002) graph.alpha = 0;
    graph.needsDraw = true;
  }
  if (graph.needsDraw) {
    graph.needsDraw = false;
    drawGraph();
  }
  if (graph.alpha > 0 || graph.needsDraw || graph.drag)
    requestAnimationFrame(graphFrame);
  else graph.running = false;
}

function requestGraphDraw() {
  graph.needsDraw = true;
  if (!graph.running && state.page === "graph") startGraphLoop(0);
}

function resizeGraph() {
  const stage = $("#graphCanvasWrap"),
    canvas = $("#graphCanvas");
  const rect = stage.getBoundingClientRect();
  if (!rect.width || !rect.height) return;
  graph.dpr = Math.min(window.devicePixelRatio || 1, 2);
  const first = !graph.width;
  graph.width = rect.width;
  graph.height = rect.height;
  canvas.width = Math.round(rect.width * graph.dpr);
  canvas.height = Math.round(rect.height * graph.dpr);
  canvas.style.width = `${rect.width}px`;
  canvas.style.height = `${rect.height}px`;
  if (first && graph.loaded) fitGraph();
  requestGraphDraw();
}

/* ---------- interaction ---------- */

function toWorld(clientX, clientY) {
  const rect = $("#graphCanvas").getBoundingClientRect();
  const sx = clientX - rect.left,
    sy = clientY - rect.top;
  return {
    sx,
    sy,
    x: (sx - graph.view.x) / graph.view.k,
    y: (sy - graph.view.y) / graph.view.k,
  };
}

function nodeAt(clientX, clientY) {
  const p = toWorld(clientX, clientY);
  let best = null,
    bestDistance = Infinity;
  for (const n of graph.nodes) {
    const hit =
      Math.max(
        nodeRadius(n) * Math.min(1.5, Math.max(0.7, graph.view.k)) + 4,
        7,
      ) / graph.view.k;
    const d = Math.hypot(n.x - p.x, n.y - p.y);
    if (d <= hit && d < bestDistance) {
      best = n;
      bestDistance = d;
    }
  }
  return best;
}

function selectGraphNode(id) {
  graph.selected = id || "";
  updateGraphCard();
  const node = graph.byId.get(id);
  $("#graphStatus").textContent = node
    ? `${node.title}, ${node.degree} link${node.degree === 1 ? "" : "s"}`
    : "";
  requestGraphDraw();
}

function updateGraphCard() {
  const node = graph.byId.get(graph.selected);
  const card = $("#graphCard");
  card.classList.toggle("hidden", !node);
  if (!node) return;
  $("#graphNodeTitle").textContent = node.title;
  $("#graphNodePath").textContent = node.path;
  let summary = node.summary || "";
  while (node.title && summary.startsWith(node.title))
    summary = summary.slice(node.title.length).trim();
  $("#graphNodeSummary").textContent = summary;
  $("#graphNodeTags").innerHTML = node.tags
    .map((t) => `<span>${escapeHTML(t)}</span>`)
    .join("");
  $("#graphOpenNote").classList.toggle("hidden", node.kind !== "note");
  $("#graphFocusLocal").classList.toggle("hidden", node.kind !== "note");
  const linked = [...(graph.fullAdjacency.get(node.id) || [])]
    .map((id) => graph.data.nodes.find((n) => n.id === id))
    .filter(Boolean)
    .sort((a, b) => a.title.localeCompare(b.title));
  $("#graphNeighbors").innerHTML = linked.length
    ? linked
        .map(
          (n) =>
            `<button type="button" data-graph-neighbor="${escapeHTML(n.id)}">${escapeHTML(n.title)}</button>`,
        )
        .join("")
    : "<p>No links yet.</p>";
}

async function openGraphNode(id) {
  const node = graph.byId.get(id);
  if (!node) return;
  if (node.kind === "tag") {
    graph.query = node.title.slice(1).toLowerCase();
    $("#graphSearch").value = graph.query;
    rebuildGraph({ keepView: false });
    return;
  }
  try {
    await openNote(node.path);
  } catch (error) {
    showError(error);
  }
}

const graphCanvas = $("#graphCanvas");

graphCanvas.addEventListener("pointerdown", (event) => {
  if (event.button !== 0) return;
  graphCanvas.focus({ preventScroll: true });
  const node = nodeAt(event.clientX, event.clientY);
  graph.drag = {
    kind: node ? "node" : "pan",
    node,
    startX: event.clientX,
    startY: event.clientY,
    lastX: event.clientX,
    lastY: event.clientY,
    moved: false,
  };
  graphCanvas.setPointerCapture(event.pointerId);
  if (node) {
    node.fx = node.x;
    node.fy = node.y;
    startGraphLoop(0.3);
  }
  graphCanvas.classList.add("grabbing");
});

graphCanvas.addEventListener("pointermove", (event) => {
  const d = graph.drag;
  if (!d) {
    const node = nodeAt(event.clientX, event.clientY);
    const id = node ? node.id : "";
    if (id !== graph.hover) {
      graph.hover = id;
      graphCanvas.style.cursor = id ? "pointer" : "";
      requestGraphDraw();
    }
    return;
  }
  const dx = event.clientX - d.lastX,
    dy = event.clientY - d.lastY;
  if (
    Math.abs(event.clientX - d.startX) + Math.abs(event.clientY - d.startY) >
    3
  )
    d.moved = true;
  d.lastX = event.clientX;
  d.lastY = event.clientY;
  if (d.kind === "pan") {
    graph.view.x += dx;
    graph.view.y += dy;
    requestGraphDraw();
  } else if (d.moved) {
    const p = toWorld(event.clientX, event.clientY);
    d.node.fx = p.x;
    d.node.fy = p.y;
    graph.hover = d.node.id;
    startGraphLoop(0.3);
  }
});

function endGraphDrag(event) {
  const d = graph.drag;
  if (!d) return;
  graph.drag = null;
  graphCanvas.classList.remove("grabbing");
  if (d.node) {
    d.node.fx = null;
    d.node.fy = null;
  }
  if (!d.moved) selectGraphNode(d.node ? d.node.id : "");
  startGraphLoop(0);
  if (
    event?.pointerId !== undefined &&
    graphCanvas.hasPointerCapture(event.pointerId)
  )
    graphCanvas.releasePointerCapture(event.pointerId);
}
graphCanvas.addEventListener("pointerup", endGraphDrag);
graphCanvas.addEventListener("pointercancel", endGraphDrag);
graphCanvas.addEventListener("pointerleave", () => {
  if (!graph.drag && graph.hover) {
    graph.hover = "";
    requestGraphDraw();
  }
});
graphCanvas.addEventListener("dblclick", (event) => {
  const node = nodeAt(event.clientX, event.clientY);
  if (node) openGraphNode(node.id);
});

function zoomGraphAt(sx, sy, factor) {
  const k = Math.min(6, Math.max(0.05, graph.view.k * factor));
  const ratio = k / graph.view.k;
  graph.view.x = sx - (sx - graph.view.x) * ratio;
  graph.view.y = sy - (sy - graph.view.y) * ratio;
  graph.view.k = k;
  requestGraphDraw();
}
graphCanvas.addEventListener(
  "wheel",
  (event) => {
    event.preventDefault();
    const rect = graphCanvas.getBoundingClientRect();
    zoomGraphAt(
      event.clientX - rect.left,
      event.clientY - rect.top,
      Math.exp(-event.deltaY * (event.ctrlKey ? 0.01 : 0.0016)),
    );
  },
  { passive: false },
);

graphCanvas.addEventListener("keydown", (event) => {
  const ordered = [...graph.nodes].sort((a, b) =>
    a.title.localeCompare(b.title),
  );
  const index = ordered.findIndex((n) => n.id === graph.selected);
  if (
    ["ArrowRight", "ArrowDown", "ArrowLeft", "ArrowUp"].includes(event.key) &&
    ordered.length
  ) {
    event.preventDefault();
    const step =
      event.key === "ArrowRight" || event.key === "ArrowDown" ? 1 : -1;
    selectGraphNode(
      ordered[(index + step + ordered.length) % ordered.length].id,
    );
  } else if (event.key === "Enter" && graph.selected) {
    event.preventDefault();
    openGraphNode(graph.selected);
  } else if (event.key === "Escape") {
    if (!$("#graphCard").classList.contains("hidden")) selectGraphNode("");
    else leaveView();
  } else if (event.key === "+" || event.key === "=")
    zoomGraphAt(graph.width / 2, graph.height / 2, 1.2);
  else if (event.key === "-")
    zoomGraphAt(graph.width / 2, graph.height / 2, 1 / 1.2);
  else if (event.key === "0") fitGraph();
});

/* ---------- controls ---------- */

const GRAPH_RANGE_CONTROLS = {
  graphTextFade: "textFade",
  graphNodeSize: "nodeSize",
  graphLinkWidth: "linkWidth",
  graphCenter: "centerForce",
  graphRepel: "repelForce",
  graphLinkForce: "linkForce",
  graphLinkDistance: "linkDistance",
};

function syncGraphControls() {
  const s = graph.settings;
  for (const [id, key] of Object.entries(GRAPH_RANGE_CONTROLS))
    $(`#${id}`).value = s[key];
  $("#graphArrows").checked = s.arrows;
  $("#graphShowTags").checked = s.showTags;
  $("#graphShowOrphans").checked = s.showOrphans;
  $("#graphScope").value = s.scope;
  $("#graphDepth").value = s.depth;
  $("#graphDepthValue").textContent = s.depth;
  $("#graphDepthWrap").classList.toggle("hidden", s.scope !== "local");
}

for (const [id, key] of Object.entries(GRAPH_RANGE_CONTROLS)) {
  $(`#${id}`).addEventListener("input", (event) => {
    graph.settings[key] = clampSetting(key, event.target.value);
    saveGraphSettings();
    if (
      ["centerForce", "repelForce", "linkForce", "linkDistance"].includes(key)
    )
      startGraphLoop(0.6);
    else requestGraphDraw();
  });
}
$("#graphArrows").addEventListener("change", (event) => {
  graph.settings.arrows = event.target.checked;
  saveGraphSettings();
  requestGraphDraw();
});
$("#graphShowTags").addEventListener("change", (event) => {
  graph.settings.showTags = event.target.checked;
  saveGraphSettings();
  rebuildGraph({ keepView: true });
});
$("#graphShowOrphans").addEventListener("change", (event) => {
  graph.settings.showOrphans = event.target.checked;
  saveGraphSettings();
  rebuildGraph({ keepView: true });
});
$("#graphSearch").addEventListener("input", (event) => {
  graph.query = event.target.value.trim().toLowerCase();
  rebuildGraph({ keepView: false });
});
$("#graphScope").addEventListener("change", (event) => {
  graph.settings.scope = event.target.value;
  if (graph.settings.scope === "local" && !graph.selected && state.currentPath)
    graph.selected = state.currentPath;
  saveGraphSettings();
  syncGraphControls();
  rebuildGraph({ keepView: false });
});
$("#graphDepth").addEventListener("input", (event) => {
  graph.settings.depth = clampSetting("depth", event.target.value);
  $("#graphDepthValue").textContent = graph.settings.depth;
  saveGraphSettings();
  rebuildGraph({ keepView: false });
});
$("#graphReset").addEventListener("click", () => {
  fitGraph();
  startGraphLoop(0);
});
$("#graphAnimate").addEventListener("click", () => {
  graph.nodes.forEach((n, i) => {
    const r = 6 * Math.sqrt(i + 1),
      a = i * 2.399963;
    n.x = Math.cos(a) * r;
    n.y = Math.sin(a) * r;
    n.vx = n.vy = 0;
  });
  graph.view = { k: 1.2, x: graph.width / 2, y: graph.height / 2 };
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
    settleGraph(300);
    fitGraph();
    requestGraphDraw();
  } else startGraphLoop(1);
});
$("#graphDefaults").addEventListener("click", () => {
  graph.settings = { ...GRAPH_DEFAULTS, scope: graph.settings.scope };
  saveGraphSettings();
  syncGraphControls();
  rebuildGraph({ keepView: true });
});
$("#graphSettingsToggle").addEventListener("click", () => {
  const panel = $("#graphSettings");
  const open = panel.classList.toggle("hidden") === false;
  $("#graphSettingsToggle").setAttribute("aria-expanded", String(open));
});
$("#graphCardClose").addEventListener("click", () => selectGraphNode(""));
$("#graphOpenNote").addEventListener("click", () =>
  openGraphNode(graph.selected),
);
$("#graphFocusLocal").addEventListener("click", () => {
  graph.settings.scope = "local";
  saveGraphSettings();
  syncGraphControls();
  rebuildGraph({ keepView: false });
});
$("#graphNeighbors").addEventListener("click", (event) => {
  const button = event.target.closest("[data-graph-neighbor]");
  if (button) {
    graph.selected = button.dataset.graphNeighbor;
    if (!graph.byId.has(graph.selected)) {
      graph.settings.scope = "global";
      syncGraphControls();
      rebuildGraph({ keepView: true });
    }
    selectGraphNode(graph.selected);
  }
});
$("#graphOpen").addEventListener("click", () =>
  (state.page === "graph" ? leaveView() : openGraph()).catch(showError),
);

new ResizeObserver(resizeGraph).observe($("#graphCanvasWrap"));
document.addEventListener("sefirot:view", (event) => {
  if (event.detail.view === "graph") {
    graph.colors = null;
    resizeGraph();
    startGraphLoop(0);
  }
});
document.addEventListener("sefirot:theme", () => {
  graph.colors = null;
  requestGraphDraw();
});

loadGraphSettings();
syncGraphControls();

$("#aiContextCopy").addEventListener("click", async () => {
  if (!state.currentPath) {
    showError(new Error("Open a note first."));
    return;
  }
  try {
    const ctx = await api(
      "/api/ai/context?path=" + encodeURIComponent(state.currentPath),
    );
    const text =
      JSON.stringify(ctx, null, 2) +
      "\n\nTask: Use archive summaries and links to identify relevant notes. Read only necessary full documents. When creating a new HTML document, add meaningful [[wiki-links]] to related notes. Save it in the active vault; the watcher will index it automatically.";
    await navigator.clipboard.writeText(text);
    $("#globalStatus").textContent = "Archive context copied";
  } catch (e) {
    showError(e);
  }
});
