import ELK from "elkjs/lib/elk-api.js";
import workerUrl from "elkjs/lib/elk-worker.min.js?url";
import type { GraphEdge, GraphNode } from "../../api/types";

export interface Size {
  width: number;
  height: number;
}

export type Positions = Record<string, { x: number; y: number }>;

// nodeSize estimates a node's box so the layout leaves room for its label.
export function nodeSize(n: GraphNode): Size {
  if (n.kind === "service") return { width: 200, height: 64 };
  const chars = n.label.length;
  return { width: Math.max(150, Math.min(320, chars * 8 + 48)), height: 44 };
}

let elk: InstanceType<typeof ELK> | undefined;

// The layout runs in a Web Worker, so large graphs do not block the page.
function engine(): InstanceType<typeof ELK> {
  elk ??= new ELK({ workerFactory: () => new Worker(workerUrl) });
  return elk;
}

// layoutGraph places nodes left to right in layers: publishers, subjects,
// subscribers.
export async function layoutGraph(nodes: GraphNode[], edges: GraphEdge[]): Promise<Positions> {
  const ids = new Set(nodes.map((n) => n.id));
  const res = await engine().layout({
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "RIGHT",
      "elk.layered.spacing.nodeNodeBetweenLayers": "110",
      "elk.spacing.nodeNode": "36",
      "elk.layered.nodePlacement.strategy": "BRANDES_KOEPF",
      "elk.layered.crossingMinimization.strategy": "LAYER_SWEEP",
    },
    children: nodes.map((n) => ({ id: n.id, ...nodeSize(n) })),
    edges: edges
      .filter((e) => ids.has(e.source) && ids.has(e.target))
      .map((e) => ({ id: e.id, sources: [e.source], targets: [e.target] })),
  });
  const out: Positions = {};
  for (const c of res.children ?? []) out[c.id] = { x: c.x ?? 0, y: c.y ?? 0 };
  return out;
}

// Dragged positions are kept per project in this browser only.
function storageKey(project: string): string {
  return `explorer-positions:${project}`;
}

export function loadPositions(project: string): Positions {
  try {
    const raw = localStorage.getItem(storageKey(project));
    return raw ? (JSON.parse(raw) as Positions) : {};
  } catch {
    return {};
  }
}

export function savePositions(project: string, p: Positions): void {
  try {
    if (Object.keys(p).length === 0) localStorage.removeItem(storageKey(project));
    else localStorage.setItem(storageKey(project), JSON.stringify(p));
  } catch {
    // Storage may be unavailable; positions then last for this page only.
  }
}
