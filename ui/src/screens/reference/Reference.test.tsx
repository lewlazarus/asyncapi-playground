import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Catalog, ChannelEntry, OperationEntry, ReferenceIndex, SchemaEntry } from "../../api/types";
import { Search } from "../../components/Search";
import { CatalogVersion } from "../../useLoad";
import { Reference } from "./Reference";

const catalog: Catalog = {
  project: { configPath: "/p/asyncapi-gen.yaml", dir: "/p" },
  loadedAt: "2026-11-22T10:00:00Z",
  connection: {},
  services: [
    { name: "users", title: "Users Service", version: "1.0.0", loaded: true, document: { path: "docs/users.yaml", format: "yaml" }, servers: [], diagnostics: [] },
    { name: "broken", loaded: false, document: { path: "broken.yaml" }, servers: [], diagnostics: [{ code: "PG1003", severity: "error", message: "cannot read broken.yaml" }] },
  ],
  targets: [],
  diagnostics: [],
};

const index: ReferenceIndex = {
  service: {
    name: "users", id: "urn:users", generatedBy: "asyncapi-gen",
    info: { title: "Users Service", version: "1.0.0", description: "Manages users.", license: { name: "MIT" }, tags: [{ name: "accounts" }] },
    document: { path: "docs/users.yaml", format: "yaml", modTime: "2026-11-22T09:00:00Z" },
    counts: { operations: 2, channels: 2, messages: 1 },
  },
  servers: [
    { name: "local", host: "localhost:4222", protocol: "nats", usable: true },
    { name: "legacy", host: "mq:5672", protocol: "amqp", usable: false },
  ],
  operations: [
    { id: "publishUserCreated", ref: "users.publishUserCreated", action: "send", address: "users.created", target: true, disabled: false },
    { id: "handleGetUser", ref: "users.handleGetUser", action: "receive", address: "users.get", target: true, disabled: false },
  ],
  channels: [{ id: "users.created", address: "users.created" }, { id: "users.get.reply", address: null }],
  messages: [{ key: "UserCreated", name: "UserCreated", contentType: "application/json" }],
  schemas: [{ name: "Plan" }, { name: "UserCreated" }],
};

const operation: OperationEntry = {
  ref: "users.publishUserCreated", service: "users", operationId: "publishUserCreated", action: "send",
  address: "users.created", wildcard: false, parameters: [], defaultMode: "publish", badge: "publish", modes: ["publish"],
  hasReply: false, disabled: false, summary: "Announces a new user.", tags: [], target: true,
  pointer: "/operations/publishUserCreated", channel: { id: "users.created", address: "users.created" },
  goSymbol: "example.com/users.(*Publisher).PublishUserCreated", parameterDetails: [], reply: null,
  messages: [{
    key: "UserCreated", name: "UserCreated", contentType: "application/json", pointer: "/components/messages/UserCreated",
    payload: {
      ref: "UserCreated", type: ["object"], goType: "example.com/events.UserCreated",
      properties: [
        { name: "user_id", required: true, schema: { type: ["string"], description: "The user." } },
        { name: "email", required: true, schema: { type: ["string"], format: "email" } },
        { name: "plan", required: true, schema: { ref: "Plan", type: ["string"], enum: ["free", "pro"] } },
        { name: "referrer", schema: { type: ["string"] } },
      ],
    },
    headers: null, skeleton: null, schemaRefs: ["UserCreated"], operations: ["users.publishUserCreated"],
    examples: [{ payload: { user_id: "u_1", email: "a@b.c", plan: "free" }, text: "" }],
  }],
  sameSubject: {
    note: "Declared in the loaded documents, not observed at run time.",
    operations: [{ ref: "billing.onUserCreated", service: "billing", serviceTitle: "Billing Service", operationId: "onUserCreated", action: "receive", address: "users.created", queue: "billing" }],
    patternMatches: [],
  },
};

const replyChannel: ChannelEntry = {
  id: "users.get.reply", address: null, dynamic: true, parameters: [], messages: [], operations: [], pointer: "/channels/users.get.reply",
};

const plan: SchemaEntry = {
  name: "Plan", goType: "example.com/users.Plan", pointer: "/components/schemas/Plan",
  schema: { ref: "Plan", type: ["string"], enum: ["free", "pro"] },
  referencedBy: { messages: [], schemas: ["UserCreated"] },
};

function stub() {
  const urls: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    urls.push(url);
    const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url === "/api/v1/reference/users") return json(index);
    if (url === "/api/v1/reference/users/operations/publishUserCreated") return json(operation);
    if (url === "/api/v1/reference/users/channels/users.get.reply") return json(replyChannel);
    if (url === "/api/v1/reference/users/schemas/Plan") return json(plan);
    if (url.startsWith("/api/v1/documents/users?format=json")) return new Response('{\n  "action": "send"\n}', { status: 200 });
    if (url.startsWith("/api/v1/documents/users?format=yaml")) return new Response("action: send\n", { status: 200 });
    if (url.startsWith("/api/v1/search?q=")) {
      return json([
        { kind: "operation", service: "users", id: "publishUserCreated", label: "users.publishUserCreated", ref: "users.publishUserCreated", address: "users.created" },
        { kind: "subject", id: "users.created", label: "users.created", address: "users.created" },
      ]);
    }
    return new Response("[]", { status: 404 });
  }));
  return urls;
}

afterEach(() => {
  vi.unstubAllGlobals();
  window.location.hash = "";
});

describe("Reference", () => {
  it("WEB-50 WEB-51 shows the service navigation and overview", async () => {
    stub();
    render(<Reference catalog={catalog} />);
    const nav = screen.getByRole("navigation", { name: "Reference" });
    expect(await within(nav).findByRole("link", { name: /SEND publishUserCreated/ })).toHaveAttribute("href", "#/reference/users/operations/publishUserCreated");
    expect(within(nav).getByRole("link", { name: /RECV handleGetUser/ })).toBeInTheDocument();
    expect(within(nav).getByRole("link", { name: "users.get.reply" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "Users Service" })).toBeInTheDocument();
    expect(screen.getByText("Manages users.")).toBeInTheDocument();
    expect(screen.getByText("urn:users")).toBeInTheDocument();
    expect(screen.getByText("MIT")).toBeInTheDocument();
    // WEB-59: says where it came from, not that it is valid.
    expect(screen.getByText(/Generated by asyncapi-gen/)).toBeInTheDocument();
    expect(screen.queryByText(/valid/i)).toBeNull();
  });

  it("WEB-52 marks servers with an unsupported protocol", async () => {
    stub();
    render(<Reference catalog={catalog} service="users" kind="servers" />);
    expect(await screen.findByText("not NATS · PG2004")).toBeInTheDocument();
    expect(screen.getByText("localhost:4222")).toBeInTheDocument();
  });

  it("WEB-53 WEB-55 WEB-63 shows an operation with its schema, example, Go symbol and the same subject elsewhere", async () => {
    stub();
    render(<Reference catalog={catalog} service="users" kind="operations" id="publishUserCreated" />);
    expect(await screen.findByRole("heading", { level: 1, name: "publishUserCreated" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Try it/ })).toHaveAttribute("href", "#/playground/users.publishUserCreated");
    expect(screen.getByText("example.com/users.(*Publisher).PublishUserCreated")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy Go symbol" })).toBeInTheDocument();
    expect(screen.getByText("object · 4 properties")).toBeInTheDocument();
    expect(screen.getAllByText("required")).toHaveLength(3);
    expect(screen.getByText("optional")).toBeInTheDocument();
    expect(screen.getByText(/format: email/)).toBeInTheDocument();
    expect(within(screen.getByRole("main")).getByRole("link", { name: "Plan" })).toHaveAttribute("href", "#/reference/users/schemas/Plan");
    expect(screen.getByText('"pro"')).toBeInTheDocument();
    expect(screen.getByText("example.com/events.UserCreated")).toBeInTheDocument();
    expect(screen.getByText(/"u_1"/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Same subject in other services" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /receive Billing Service onUserCreated/ })).toHaveAttribute("href", "#/reference/billing/operations/onUserCreated");
    expect(screen.getByText("queue billing")).toBeInTheDocument();
    expect(screen.getByText(/not observed at run time/)).toBeInTheDocument();
  });

  it("WEB-58 shows the entry's part of the document as JSON and YAML", async () => {
    const urls = stub();
    render(<Reference catalog={catalog} service="users" kind="operations" id="publishUserCreated" />);
    await userEvent.click(await screen.findByRole("tab", { name: "JSON" }));
    expect(await screen.findByText('"action"')).toBeInTheDocument();
    expect(screen.getByText("converted from YAML")).toBeInTheDocument();
    expect(urls).toContain("/api/v1/documents/users?format=json&pointer=%2Foperations%2FpublishUserCreated");
    expect(screen.getByRole("link", { name: "Whole document" })).toHaveAttribute("href", "/api/v1/documents/users?format=json");
    await userEvent.click(screen.getByRole("tab", { name: "YAML" }));
    expect(await screen.findByText("as on disk")).toBeInTheDocument();
    expect(await screen.findByText("action")).toBeInTheDocument();
  });

  it("WEB-54 shows a reply channel as a dynamic inbox", async () => {
    stub();
    render(<Reference catalog={catalog} service="users" kind="channels" id="users.get.reply" />);
    expect(await screen.findByText("Dynamic reply subject (inbox)")).toBeInTheDocument();
  });

  it("WEB-57 shows a schema with its Go type and what references it", async () => {
    stub();
    render(<Reference catalog={catalog} service="users" kind="schemas" id="Plan" />);
    expect(await screen.findByText("example.com/users.Plan")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /schema UserCreated/ })).toHaveAttribute("href", "#/reference/users/schemas/UserCreated");
  });

  it("WEB-65 shows a service that failed to load with its errors", async () => {
    stub();
    render(<Reference catalog={catalog} service="broken" />);
    expect(screen.getByText(/cannot read broken.yaml/)).toBeInTheDocument();
  });
});

describe("Search", () => {
  it("WEB-62 searches on Ctrl+K, opens the Reference entry and offers the Playground", async () => {
    stub();
    render(<Search />);
    // jsdom is not macOS, so ⌘K does nothing and Ctrl+K opens the search.
    await userEvent.keyboard("{Meta>}k{/Meta}");
    expect(screen.getByRole("combobox")).not.toHaveFocus();
    await userEvent.keyboard("{Control>}k{/Control}");
    const box = screen.getByRole("combobox");
    expect(box).toHaveFocus();
    await userEvent.keyboard("user");
    const op = await screen.findByRole("option", { name: /users.publishUserCreated/ });
    expect(within(op).getByRole("link", { name: /users.publishUserCreated/ })).toHaveAttribute("href", "#/reference/users/operations/publishUserCreated");
    expect(within(op).getByRole("link", { name: "Open in Playground" })).toHaveAttribute("href", "#/playground/users.publishUserCreated");
    const subj = screen.getByRole("option", { name: /SUBJ/ });
    expect(within(subj).getByRole("link", { name: /users.created/ })).toHaveAttribute("href", "#/explorer?subject=users.created");

    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(window.location.hash).toBe("#/reference/users/operations/publishUserCreated"));
  });

  it("WEB-62 ignores Enter until the results belong to what was typed", async () => {
    stub();
    render(<Search />);
    await userEvent.click(screen.getByRole("combobox"));
    await userEvent.keyboard("user{Enter}");
    expect(window.location.hash).toBe("");
    await screen.findByRole("option", { name: /users.publishUserCreated/ });
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(window.location.hash).toBe("#/reference/users/operations/publishUserCreated"));
  });
});

describe("Reference loading", () => {
  it("WEB-64 loads the entry again after a reload", async () => {
    const urls = stub();
    const { rerender } = render(
      <CatalogVersion.Provider value="v1">
        <Reference catalog={catalog} service="users" kind="operations" id="publishUserCreated" />
      </CatalogVersion.Provider>,
    );
    await screen.findByRole("heading", { level: 1, name: "publishUserCreated" });
    rerender(
      <CatalogVersion.Provider value="v2">
        <Reference catalog={catalog} service="users" kind="operations" id="publishUserCreated" />
      </CatalogVersion.Provider>,
    );
    await waitFor(() => expect(urls.filter((u) => u.endsWith("/operations/publishUserCreated"))).toHaveLength(2));
  });

  it("WEB-65 does not request the index of a service that failed to load", () => {
    const urls = stub();
    render(<Reference catalog={catalog} service="broken" />);
    expect(urls.some((u) => u.includes("/reference/broken"))).toBe(false);
  });

  it("WEB-58 labels the source of a document whose format is not reported", async () => {
    stub();
    const noFormat: Catalog = catalog;
    const ix = { ...index, service: { ...index.service, document: { path: "docs/users.yaml" } } };
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      if (url === "/api/v1/reference/users") return new Response(JSON.stringify(ix));
      if (url.includes("/operations/")) return new Response(JSON.stringify(operation));
      return new Response("action: send\n");
    }));
    render(<Reference catalog={noFormat} service="users" kind="operations" id="publishUserCreated" />);
    await userEvent.click(await screen.findByRole("tab", { name: "YAML" }));
    expect(await screen.findByText("as on disk")).toBeInTheDocument();
  });
});
