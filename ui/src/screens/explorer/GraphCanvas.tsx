import { useEffect, useMemo } from "react";
import {
  Background,
  BackgroundVariant,
  Controls,
  MarkerType,
  MiniMap,
  ReactFlow,
  useNodesState,
  useReactFlow,
  type Edge,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { Graph, GraphEdge } from "../../api/types";
import { nodeSize, type Positions } from "./layout";
import { serviceStats, type Selection, type Visible } from "./model";
import { nodeTypes, type FlowNode } from "./nodes";
import styles from "./Explorer.module.css";

// The legend sits over the top-left corner, so fitting leaves room for it.
const fitPadding = { top: "64px", bottom: "40px", left: "40px", right: "40px" } as const;

const colors = {
  publishes: "#2098e0",
  subscribes: "#6a55c8",
  reply: "#c27a12",
  pattern: "#7d8799",
};

function edgeColor(e: GraphEdge): string {
  if (e.kind === "pattern") return colors.pattern;
  if (e.style === "dashed") return colors.reply;
  return e.kind === "publishes" ? colors.publishes : colors.subscribes;
}

interface Props {
  graph: Graph;
  positions: Positions;
  visible: Visible;
  highlight?: Visible;
  selection: Selection;
  focus?: { ids: string[]; n: number };
  onSelect: (s: Selection) => void;
  onMoved: (id: string, x: number, y: number) => void;
}

export function GraphCanvas({ graph, positions, visible, highlight, selection, focus, onSelect, onMoved }: Props) {
  const stats = useMemo(() => serviceStats(graph), [graph]);
  const [nodes, setNodes, onNodesChange] = useNodesState<FlowNode>([]);
  const flow = useReactFlow<FlowNode>();

  useEffect(() => {
    setNodes(
      graph.nodes.map((n): FlowNode => {
        const faded = !!highlight && !highlight.nodes.has(n.id);
        const selected = selection?.kind === "node" && selection.id === n.id;
        const position = positions[n.id] ?? { x: 0, y: 0 };
        const hidden = !visible.nodes.has(n.id);
        const size = nodeSize(n);
        if (n.kind === "service") {
          return {
            id: n.id, type: "service", position, hidden, width: size.width, height: size.height,
            data: { title: n.label, version: n.service!.version, operations: stats.get(n.service!.name)?.operations ?? 0, faded, selected },
          };
        }
        return {
          id: n.id, type: "subject", position, hidden, width: size.width, height: size.height,
          data: { address: n.subject!.address, wildcard: n.subject!.wildcard, warnings: n.subject!.warnings, faded, selected },
        };
      }),
    );
  }, [graph, positions, visible, highlight, selection, stats, setNodes]);

  const edges = useMemo<Edge[]>(
    () =>
      graph.edges.map((e) => {
        const color = edgeColor(e);
        const lit = !highlight || highlight.edges.has(e.id);
        const chosen = selection?.kind === "edge" && selection.id === e.id;
        return {
          id: e.id,
          source: e.source,
          target: e.target,
          hidden: !visible.edges.has(e.id),
          label: e.queue ? `queue: ${e.queue}` : undefined,
          labelStyle: { fill: e.kind === "subscribes" ? "var(--purple)" : "var(--selected-text)", fontSize: 11 },
          labelBgStyle: { fill: "var(--surface)" },
          labelBgPadding: [6, 2] as [number, number],
          labelBgBorderRadius: 4,
          markerEnd: { type: MarkerType.ArrowClosed, color, width: 16, height: 16 },
          style: {
            stroke: color,
            strokeWidth: chosen ? 3.5 : highlight && lit ? 2.5 : 2,
            strokeDasharray: e.style === "dashed" ? "6 5" : e.style === "dotted" ? "2 4" : undefined,
            opacity: lit ? 1 : 0.3,
          },
          interactionWidth: 16,
          ariaLabel: e.operation ? `${e.kind} ${e.operation}` : "pattern match",
        };
      }),
    [graph, visible, highlight, selection],
  );

  // Bring a node into view when it is chosen from outside the canvas.
  useEffect(() => {
    if (!focus) return;
    const t = setTimeout(() => {
      void flow.fitView({ nodes: focus.ids.map((id) => ({ id })), maxZoom: 1.1, duration: 300, padding: fitPadding });
    }, 50);
    return () => clearTimeout(t);
  }, [focus, flow]);

  return (
    <ReactFlow<FlowNode>
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      onNodesChange={onNodesChange}
      onNodeClick={(_, n) => onSelect({ kind: "node", id: n.id })}
      onEdgeClick={(_, e) => onSelect({ kind: "edge", id: e.id })}
      onPaneClick={() => onSelect(undefined)}
      onNodeDragStop={(_, n) => onMoved(n.id, n.position.x, n.position.y)}
      nodesConnectable={false}
      edgesFocusable
      fitView
      fitViewOptions={{ padding: fitPadding }}
      minZoom={0.1}
      proOptions={{ hideAttribution: true }}
      className={styles.flow}
    >
      <Background variant={BackgroundVariant.Dots} gap={20} size={1.2} className={styles.dots} />
      <Controls showInteractive={false} position="bottom-left" className={styles.controls} />
      <MiniMap position="bottom-right" pannable zoomable className={styles.minimap} nodeBorderRadius={6} />
    </ReactFlow>
  );
}
