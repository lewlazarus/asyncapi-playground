import type { Graph, GraphEdge } from "../../api/types";

export type ActionFilter = "send" | "receive" | "reply";

export interface Filters {
  hiddenServices: Set<string>;
  hiddenActions: Set<ActionFilter>;
}

export type Selection = { kind: "node"; id: string } | { kind: "edge"; id: string } | undefined;

// actionOf says which action filter an operation edge belongs to.
function actionOf(e: GraphEdge): ActionFilter | undefined {
  if (e.kind === "pattern") return undefined;
  if (e.style === "dashed") return "reply";
  return e.action === "send" ? "send" : "receive";
}

export interface Visible {
  nodes: Set<string>;
  edges: Set<string>;
}

// visibleParts applies the filters. A subject stays only while one of its
// operations is shown; pattern edges stay while both their subjects do.
export function visibleParts(g: Graph, f: Filters): Visible {
  const edges = new Set<string>();
  const nodes = new Set<string>();
  for (const n of g.nodes) {
    if (n.kind === "service" && !f.hiddenServices.has(n.service!.name)) nodes.add(n.id);
  }
  for (const e of g.edges) {
    if (e.kind === "pattern") continue;
    const a = actionOf(e);
    if (e.service && f.hiddenServices.has(e.service)) continue;
    if (a && f.hiddenActions.has(a)) continue;
    edges.add(e.id);
    nodes.add(e.source);
    nodes.add(e.target);
  }
  for (const e of g.edges) {
    if (e.kind === "pattern" && nodes.has(e.source) && nodes.has(e.target)) edges.add(e.id);
  }
  return { nodes, edges };
}

// related lists the nodes and edges a selection highlights: for a subject,
// its publishers, subscribers and pattern matches; for a service, its
// operations and their subjects; for an edge, the edge and its two ends.
export function related(g: Graph, sel: Selection): Visible | undefined {
  if (!sel) return undefined;
  const nodes = new Set<string>();
  const edges = new Set<string>();
  if (sel.kind === "edge") {
    const e = g.edges.find((x) => x.id === sel.id);
    if (!e) return undefined;
    edges.add(e.id);
    nodes.add(e.source);
    nodes.add(e.target);
    return { nodes, edges };
  }
  nodes.add(sel.id);
  const node = g.nodes.find((n) => n.id === sel.id);
  for (const e of g.edges) {
    if (e.source !== sel.id && e.target !== sel.id) continue;
    edges.add(e.id);
    nodes.add(e.source);
    nodes.add(e.target);
  }
  // A subject's pattern match brings in the pattern's own subscribers.
  if (node?.kind === "subject") {
    for (const e of g.edges) {
      if (e.kind !== "pattern" || e.source !== sel.id) continue;
      for (const s of g.edges) {
        if (s.kind === "subscribes" && s.source === e.target) {
          edges.add(s.id);
          nodes.add(s.target);
        }
      }
    }
  }
  return { nodes, edges };
}

export interface ServiceStats {
  operations: number;
}

export function serviceStats(g: Graph): Map<string, ServiceStats> {
  const out = new Map<string, ServiceStats>();
  for (const e of g.edges) {
    if (!e.service) continue;
    const s = out.get(e.service) ?? { operations: 0 };
    s.operations++;
    out.set(e.service, s);
  }
  return out;
}

export function operationCount(g: Graph): number {
  return g.edges.filter((e) => e.kind !== "pattern").length;
}
