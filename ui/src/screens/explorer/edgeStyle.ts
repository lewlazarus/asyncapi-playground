import type { GraphEdge } from "../../api/types";

const colors = {
  publishes: "#2098e0",
  subscribes: "#6a55c8",
  reply: "#c27a12",
  pattern: "#7d8799",
};

export function edgeColor(e: GraphEdge): string {
  if (e.kind === "pattern") return colors.pattern;
  if (e.style === "dashed") return colors.reply;
  return e.kind === "publishes" ? colors.publishes : colors.subscribes;
}

export function edgeDash(e: GraphEdge): string | undefined {
  if (e.style === "dashed") return "6 5";
  if (e.style === "dotted") return "2 4";
  return undefined;
}

export const legend: { label: string; color: string; dash?: string }[] = [
  { label: "publishes", color: colors.publishes },
  { label: "subscribes", color: colors.subscribes },
  { label: "request / reply", color: colors.reply, dash: "6 5" },
  { label: "pattern match", color: colors.pattern, dash: "2 4" },
];
