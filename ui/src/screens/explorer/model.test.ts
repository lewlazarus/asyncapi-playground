import type { Graph } from "../../api/types";
import { related, tagStats, untagged, visibleParts, type Filters } from "./model";

const g: Graph = {
  nodes: [
    { id: "service:users", kind: "service", label: "Users", service: { name: "users", title: "Users", version: "1" } },
    { id: "service:billing", kind: "service", label: "Billing", service: { name: "billing", title: "Billing", version: "1" } },
    { id: "service:audit", kind: "service", label: "Audit", service: { name: "audit", title: "Audit", version: "1" } },
    { id: "subject:users.created", kind: "subject", label: "users.created", subject: { address: "users.created", wildcard: false, hosts: [], messages: [], warnings: [] } },
    { id: "subject:users.get", kind: "subject", label: "users.get", subject: { address: "users.get", wildcard: false, hosts: [], messages: [], warnings: [] } },
    { id: "subject:users.>", kind: "subject", label: "users.>", subject: { address: "users.>", wildcard: true, hosts: [], messages: [], warnings: [] } },
  ],
  edges: [
    { id: "op:users.pub", source: "service:users", target: "subject:users.created", kind: "publishes", style: "solid", service: "users", action: "send", operation: "users.pub", tags: ["accounts", "events"] },
    { id: "op:billing.on", source: "subject:users.created", target: "service:billing", kind: "subscribes", style: "solid", service: "billing", action: "receive", operation: "billing.on", queue: "billing", tags: ["events"] },
    { id: "op:users.get", source: "subject:users.get", target: "service:users", kind: "subscribes", style: "dashed", service: "users", action: "receive", operation: "users.get" },
    { id: "op:audit.all", source: "subject:users.>", target: "service:audit", kind: "subscribes", style: "solid", service: "audit", action: "receive", operation: "audit.all" },
    { id: "pattern:users.created->users.>", source: "subject:users.created", target: "subject:users.>", kind: "pattern", style: "dotted" },
  ],
};

const none: Filters = { hiddenServices: new Set(), hiddenActions: new Set(), tags: new Set() };

describe("WEB-76 filters", () => {
  it("shows everything without filters", () => {
    const v = visibleParts(g, none);
    expect(v.nodes.size).toBe(6);
    expect(v.edges.size).toBe(5);
  });

  it("hides a service, its operations and subjects left without operations", () => {
    const v = visibleParts(g, { ...none, hiddenServices: new Set(["audit"]) });
    expect(v.nodes.has("service:audit")).toBe(false);
    expect(v.nodes.has("subject:users.>")).toBe(false);
    expect(v.edges.has("pattern:users.created->users.>")).toBe(false);
  });

  it("filters by action, with request/reply separate", () => {
    const v = visibleParts(g, { ...none, hiddenActions: new Set(["reply"]) });
    expect(v.edges.has("op:users.get")).toBe(false);
    expect(v.nodes.has("subject:users.get")).toBe(false);
    const r = visibleParts(g, { ...none, hiddenActions: new Set(["receive"]) });
    expect([...r.edges]).toEqual(["op:users.pub", "op:users.get"]);
  });
});

describe("WEB-76 tag filter", () => {
  it("keeps operations with any selected tag", () => {
    const v = visibleParts(g, { ...none, tags: new Set(["accounts"]) });
    expect([...v.edges]).toEqual(["op:users.pub"]);
    expect([...v.nodes].sort()).toEqual(["service:audit", "service:billing", "service:users", "subject:users.created"]);
    const both = visibleParts(g, { ...none, tags: new Set(["accounts", "events"]) });
    expect([...both.edges]).toEqual(["op:users.pub", "op:billing.on"]);
  });

  it("selects untagged operations, and pattern edges follow their subjects", () => {
    const v = visibleParts(g, { ...none, tags: new Set([untagged, "events"]) });
    expect(v.edges.size).toBe(5);
    const only = visibleParts(g, { ...none, tags: new Set([untagged]) });
    expect([...only.edges]).toEqual(["op:users.get", "op:audit.all"]);
  });

  it("combines with the other filters", () => {
    const v = visibleParts(g, { ...none, hiddenActions: new Set(["receive"]), tags: new Set(["events"]) });
    expect([...v.edges]).toEqual(["op:users.pub"]);
  });

  it("counts operations per tag, untagged last", () => {
    expect(tagStats(g)).toEqual([
      { tag: "accounts", operations: 1 },
      { tag: "events", operations: 2 },
      { tag: untagged, operations: 2 },
    ]);
    expect(tagStats({ ...g, edges: g.edges.map((e) => ({ ...e, tags: undefined })) })).toEqual([]);
  });
});

describe("WEB-77 selection", () => {
  it("highlights a subject's publishers, subscribers and pattern matches", () => {
    const r = related(g, { kind: "node", id: "subject:users.created" })!;
    expect([...r.nodes].sort()).toEqual(["service:audit", "service:billing", "service:users", "subject:users.>", "subject:users.created"]);
    expect(r.edges.has("op:audit.all")).toBe(true);
    expect(r.edges.has("op:users.get")).toBe(false);
  });

  it("highlights a service's operations", () => {
    const r = related(g, { kind: "node", id: "service:users" })!;
    expect([...r.edges].sort()).toEqual(["op:users.get", "op:users.pub"]);
  });

  it("selects an edge's operation and both ends", () => {
    const r = related(g, { kind: "edge", id: "op:billing.on" })!;
    expect([...r.nodes].sort()).toEqual(["service:billing", "subject:users.created"]);
  });
});
