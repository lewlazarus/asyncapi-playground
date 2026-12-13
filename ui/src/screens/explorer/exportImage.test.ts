import type { Graph } from "../../api/types";
import { buildScene, toSvg } from "./exportImage";
import { visibleParts } from "./model";

const graph: Graph = {
  nodes: [
    { id: "service:users", kind: "service", label: "Users <Service>", service: { name: "users", title: "Users <Service>", version: "1.0.0" } },
    { id: "service:billing", kind: "service", label: "Billing Service", service: { name: "billing", title: "Billing Service", version: "" } },
    {
      id: "subject:users.*", kind: "subject", label: "users.*",
      subject: { address: "users.*", wildcard: true, hosts: [], messages: [], warnings: [{ kind: "schema-mismatch", message: "differ" }] },
    },
  ],
  edges: [
    { id: "a", source: "service:users", target: "subject:users.*", kind: "publishes", style: "solid", operation: "users.pub", service: "users", action: "send" },
    { id: "b", source: "subject:users.*", target: "service:billing", kind: "subscribes", style: "solid", operation: "billing.sub", service: "billing", action: "receive", queue: "workers" },
  ],
};

const positions = { "service:users": { x: 0, y: 0 }, "subject:users.*": { x: 300, y: 10 }, "service:billing": { x: 600, y: 0 } };

describe("export image", () => {
  it("WEB-80 draws the shown services, subjects, links and legend", () => {
    const svg = toSvg(buildScene(graph, positions, visibleParts(graph, { hiddenServices: new Set(), hiddenActions: new Set(), tags: new Set() })));
    expect(svg).toMatch(/^<svg xmlns="http:\/\/www.w3.org\/2000\/svg"/);
    expect(svg).toContain("Users &lt;Service&gt;");
    expect(svg).toContain("1.0.0 · 1 operation");
    expect(svg).toContain(">1 operation<");
    expect(svg).toContain(">users.*<");
    expect(svg).toContain("schema differs");
    expect(svg).toContain("queue: workers");
    expect(svg).toContain("pattern match");
    expect(svg).toContain('stroke="#2098e0"');
    expect(svg).toContain('stroke="#6a55c8"');
  });

  it("WEB-80 leaves out what the filters hide", () => {
    const visible = visibleParts(graph, { hiddenServices: new Set(["billing"]), hiddenActions: new Set(), tags: new Set() });
    const scene = buildScene(graph, positions, visible);
    const svg = toSvg(scene);
    expect(svg).not.toContain("Billing Service");
    expect(svg).not.toContain("queue: workers");
    expect(svg).toContain(">users.*<");
    // The picture is cropped to what is shown.
    const all = buildScene(graph, positions, visibleParts(graph, { hiddenServices: new Set(), hiddenActions: new Set(), tags: new Set() }));
    expect(scene.width).toBeLessThan(all.width);
  });

  it("WEB-80 keeps links that turn back to the left inside the picture", () => {
    const back: Graph = { nodes: graph.nodes, edges: [{ ...graph.edges[1], source: "subject:users.*", target: "service:users", service: "users" }] };
    const scene = buildScene(back, positions, visibleParts(back, { hiddenServices: new Set(), hiddenActions: new Set(), tags: new Set() }));
    const path = scene.shapes.find((s) => s.t === "path" && s.d.includes("C"));
    const xs = (path as { d: string }).d.match(/-?\d+(\.\d+)?/g)!.map(Number).filter((_, i) => i % 2 === 0);
    expect(Math.max(...xs)).toBeLessThanOrEqual(scene.width);
    expect(Math.min(...xs)).toBeGreaterThanOrEqual(0);
  });
});
