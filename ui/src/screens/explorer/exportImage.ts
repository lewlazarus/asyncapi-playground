import { getBezierPath, Position } from "@xyflow/react";
import type { Graph } from "../../api/types";
import { edgeColor, edgeDash, legend } from "./edgeStyle";
import { nodeSize, type Positions } from "./layout";
import { serviceStats, type Visible } from "./model";
import { warningText } from "./nodes";

// The picture is described once as simple shapes, then written out as SVG or
// painted on a canvas for PNG. Painting directly keeps PNG export working
// under a Content-Security-Policy that does not allow blob: or data: images.

type Font = "sans" | "mono";

export type Shape =
  | { t: "rect"; x: number; y: number; w: number; h: number; r: number; fill: string; stroke?: string; dash?: string }
  | { t: "path"; d: string; stroke?: string; width?: number; dash?: string; fill?: string }
  | { t: "text"; x: number; y: number; text: string; size: number; weight: number; color: string; font: Font; anchor: "start" | "middle" };

export interface Scene {
  width: number;
  height: number;
  shapes: Shape[];
}

const fonts: Record<Font, string> = {
  sans: 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
  mono: 'ui-monospace, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace',
};

const ink = {
  bg: "#ffffff",
  border: "#d9e0ea",
  text: "#161c2b",
  muted: "#596377",
  warnText: "#5c3d00",
  warnBg: "#fce3b8",
  warnBorder: "#e8b867",
};

const pad = 40;
const legendHeight = 36;

// fit shortens text to roughly the given width, using an average glyph width.
function fit(text: string, width: number, size: number, font: Font): string {
  const per = size * (font === "mono" ? 0.62 : 0.56);
  const max = Math.max(1, Math.floor(width / per));
  return text.length <= max ? text : `${text.slice(0, max - 1)}…`;
}

type Box = { x: number; y: number; w: number; h: number };

// link is the curve from a node's right side to another node's left side,
// shifted by dx, dy.
function link(a: Box | undefined, b: Box | undefined, dx: number, dy: number) {
  if (!a || !b) return undefined;
  const tx = b.x + dx, ty = b.y + b.h / 2 + dy;
  const [d, labelX, labelY] = getBezierPath({
    sourceX: a.x + a.w + dx, sourceY: a.y + a.h / 2 + dy, sourcePosition: Position.Right,
    targetX: tx, targetY: ty, targetPosition: Position.Left,
  });
  return { d, tx, ty, labelX, labelY };
}

// buildScene draws the services, subjects and links that are currently shown,
// at their current positions, with a legend above them.
export function buildScene(graph: Graph, positions: Positions, visible: Visible): Scene {
  const stats = serviceStats(graph);
  const boxes = new Map<string, Box>();
  for (const n of graph.nodes) {
    if (!visible.nodes.has(n.id)) continue;
    const p = positions[n.id] ?? { x: 0, y: 0 };
    const s = nodeSize(n);
    boxes.set(n.id, { x: p.x, y: p.y, w: s.width, h: s.height });
  }

  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const b of boxes.values()) {
    minX = Math.min(minX, b.x);
    // Warning badges stick out above a subject.
    minY = Math.min(minY, b.y - 14);
    maxX = Math.max(maxX, b.x + b.w);
    maxY = Math.max(maxY, b.y + b.h);
  }
  // A link that turns back to the left bulges outside its nodes; its curve
  // lies within its control points, so they extend the picture too.
  for (const e of graph.edges) {
    if (!visible.edges.has(e.id)) continue;
    const ends = link(boxes.get(e.source), boxes.get(e.target), 0, 0);
    if (!ends) continue;
    const nums = ends.d.match(/-?\d+(\.\d+)?(e-?\d+)?/g)!.map(Number);
    for (let i = 0; i + 1 < nums.length; i += 2) {
      minX = Math.min(minX, nums[i]);
      maxX = Math.max(maxX, nums[i]);
      minY = Math.min(minY, nums[i + 1]);
      maxY = Math.max(maxY, nums[i + 1]);
    }
  }
  if (boxes.size === 0) minX = minY = maxX = maxY = 0;
  const legendWidth = 560;
  const width = Math.ceil(Math.max(maxX - minX, legendWidth) + pad * 2);
  const height = Math.ceil(maxY - minY + pad * 2 + legendHeight);
  const dx = pad - minX;
  const dy = pad + legendHeight - minY;

  const shapes: Shape[] = [{ t: "rect", x: 0, y: 0, w: width, h: height, r: 0, fill: ink.bg }];

  let lx = pad;
  for (const l of legend) {
    shapes.push({ t: "path", d: `M ${lx} ${pad - 8} L ${lx + 22} ${pad - 8}`, stroke: l.color, width: 2, dash: l.dash });
    shapes.push({ t: "text", x: lx + 30, y: pad - 8, text: l.label, size: 12, weight: 400, color: ink.muted, font: "sans", anchor: "start" });
    lx += 30 + l.label.length * 7 + 28;
  }

  const labels: Shape[] = [];
  for (const e of graph.edges) {
    if (!visible.edges.has(e.id)) continue;
    const ends = link(boxes.get(e.source), boxes.get(e.target), dx, dy);
    if (!ends) continue;
    const { d, tx, ty, labelX, labelY } = ends;
    const color = edgeColor(e);
    shapes.push({ t: "path", d, stroke: color, width: 2, dash: edgeDash(e) });
    shapes.push({ t: "path", d: `M ${tx - 10} ${ty - 5} L ${tx} ${ty} L ${tx - 10} ${ty + 5} Z`, fill: color });
    if (e.queue) {
      const text = `queue: ${e.queue}`;
      const w = text.length * 6.2 + 12;
      labels.push({ t: "rect", x: labelX - w / 2, y: labelY - 9, w, h: 18, r: 4, fill: ink.bg });
      labels.push({ t: "text", x: labelX, y: labelY, text, size: 11, weight: 400, color: e.kind === "subscribes" ? "#4a3a9e" : "#263a8c", font: "sans", anchor: "middle" });
    }
  }
  shapes.push(...labels);

  for (const n of graph.nodes) {
    const b = boxes.get(n.id);
    if (!b) continue;
    const x = b.x + dx, y = b.y + dy;
    if (n.kind === "service") {
      const ops = stats.get(n.service!.name)?.operations ?? 0;
      const version = n.service!.version ? `${n.service!.version} · ` : "";
      shapes.push({ t: "rect", x, y, w: b.w, h: b.h, r: 12, fill: ink.bg, stroke: ink.border });
      shapes.push({ t: "text", x: x + 14, y: y + 24, text: fit(n.label, b.w - 28, 14, "sans"), size: 14, weight: 600, color: ink.text, font: "sans", anchor: "start" });
      shapes.push({ t: "text", x: x + 14, y: y + 44, text: `${version}${ops} ${ops === 1 ? "operation" : "operations"}`, size: 12, weight: 400, color: ink.muted, font: "sans", anchor: "start" });
      continue;
    }
    const sub = n.subject!;
    shapes.push({ t: "rect", x, y, w: b.w, h: b.h, r: b.h / 2, fill: ink.bg, stroke: ink.border, dash: sub.wildcard ? "4 3" : undefined });
    shapes.push({ t: "text", x: x + b.w / 2, y: y + b.h / 2, text: fit(sub.address, b.w - 32, 13, "mono"), size: 13, weight: 400, color: ink.text, font: "mono", anchor: "middle" });
    if (sub.warnings.length > 0) {
      const text = sub.warnings.map((w) => warningText[w.kind]).join(" · ");
      const w = text.length * 6.4 + 16;
      const bx = x + b.w - 10 - w;
      shapes.push({ t: "rect", x: bx, y: y - 12, w, h: 18, r: 9, fill: ink.warnBg, stroke: ink.warnBorder });
      shapes.push({ t: "text", x: bx + w / 2, y: y - 3, text, size: 11, weight: 600, color: ink.warnText, font: "sans", anchor: "middle" });
    }
  }

  return { width, height, shapes };
}

function esc(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

const n2 = (v: number) => String(Math.round(v * 100) / 100);

export function toSvg(scene: Scene): string {
  const out: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${scene.width}" height="${scene.height}" viewBox="0 0 ${scene.width} ${scene.height}">`,
  ];
  for (const s of scene.shapes) {
    if (s.t === "rect") {
      out.push(
        `<rect x="${n2(s.x)}" y="${n2(s.y)}" width="${n2(s.w)}" height="${n2(s.h)}" rx="${n2(s.r)}" fill="${s.fill}"` +
          (s.stroke ? ` stroke="${s.stroke}"` : "") +
          (s.dash ? ` stroke-dasharray="${s.dash}"` : "") +
          "/>",
      );
    } else if (s.t === "path") {
      out.push(
        `<path d="${s.d}" fill="${s.fill ?? "none"}"` +
          (s.stroke ? ` stroke="${s.stroke}" stroke-width="${s.width ?? 1}"` : "") +
          (s.dash ? ` stroke-dasharray="${s.dash}"` : "") +
          "/>",
      );
    } else {
      out.push(
        `<text x="${n2(s.x)}" y="${n2(s.y)}" font-family="${esc(fonts[s.font])}" font-size="${s.size}" font-weight="${s.weight}" fill="${s.color}" text-anchor="${s.anchor}" dominant-baseline="central">${esc(s.text)}</text>`,
      );
    }
  }
  out.push("</svg>");
  return out.join("\n");
}

function dashOf(d?: string): number[] {
  return d ? d.split(" ").map(Number) : [];
}

export function paint(ctx: CanvasRenderingContext2D, scene: Scene): void {
  for (const s of scene.shapes) {
    if (s.t === "rect") {
      ctx.beginPath();
      ctx.roundRect(s.x, s.y, s.w, s.h, s.r);
      ctx.fillStyle = s.fill;
      ctx.fill();
      if (s.stroke) {
        ctx.setLineDash(dashOf(s.dash));
        ctx.lineWidth = 1;
        ctx.strokeStyle = s.stroke;
        ctx.stroke();
      }
    } else if (s.t === "path") {
      const p = new Path2D(s.d);
      if (s.fill) {
        ctx.fillStyle = s.fill;
        ctx.fill(p);
      }
      if (s.stroke) {
        ctx.setLineDash(dashOf(s.dash));
        ctx.lineWidth = s.width ?? 1;
        ctx.strokeStyle = s.stroke;
        ctx.stroke(p);
      }
    } else {
      ctx.font = `${s.weight} ${s.size}px ${fonts[s.font]}`;
      ctx.fillStyle = s.color;
      ctx.textAlign = s.anchor === "middle" ? "center" : "left";
      ctx.textBaseline = "middle";
      ctx.fillText(s.text, s.x, s.y);
    }
  }
  ctx.setLineDash([]);
}

function save(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function downloadSvg(scene: Scene, name: string): void {
  save(new Blob([toSvg(scene)], { type: "image/svg+xml" }), `${name}.svg`);
}

// Browsers cap a canvas at roughly 16k pixels a side, so large graphs are
// drawn at a lower scale.
export function downloadPng(scene: Scene, name: string): Promise<void> {
  const scale = Math.min(2, 16000 / Math.max(scene.width, scene.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.ceil(scene.width * scale);
  canvas.height = Math.ceil(scene.height * scale);
  const ctx = canvas.getContext("2d");
  if (!ctx) return Promise.reject(new Error("canvas is not available"));
  ctx.scale(scale, scale);
  paint(ctx, scene);
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (!blob) return reject(new Error("could not encode the image"));
      save(blob, `${name}.png`);
      resolve();
    }, "image/png");
  });
}
