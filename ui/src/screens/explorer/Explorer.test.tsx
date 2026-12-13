import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Catalog, Graph } from "../../api/types";
import { Explorer } from "./Explorer";

vi.mock("./layout", async (orig) => {
  const real = await orig<typeof import("./layout")>();
  return {
    ...real,
    layoutGraph: vi.fn(async (nodes: { id: string }[]) => Object.fromEntries(nodes.map((n, i) => [n.id, { x: i * 250, y: 0 }]))),
  };
});

const catalog: Catalog = {
  project: { configPath: "/p/asyncapi-gen.yaml", dir: "/p" },
  loadedAt: "2026-11-22T10:00:00Z",
  connection: {},
  services: [
    { name: "users", title: "Users Service", loaded: true, document: { path: "docs/users.yaml" }, servers: [], diagnostics: [] },
    { name: "billing", title: "Billing Service", loaded: true, document: { path: "docs/billing.yaml" }, servers: [], diagnostics: [] },
  ],
  targets: [],
  diagnostics: [],
};

const graph: Graph = {
  nodes: [
    { id: "service:users", kind: "service", label: "Users Service", service: { name: "users", title: "Users Service", version: "1.0.0" } },
    { id: "service:billing", kind: "service", label: "Billing Service", service: { name: "billing", title: "Billing Service", version: "1.0.0" } },
    {
      id: "subject:users.created", kind: "subject", label: "users.created",
      subject: {
        address: "users.created", wildcard: false, hosts: ["localhost:4222"],
        messages: [{ service: "users", operation: "publishUserCreated", name: "UserCreated" }],
        warnings: [{ kind: "schema-mismatch", message: "differ", mismatches: [{ a: "users.publishUserCreated", b: "billing.onUserCreated", messageA: "UserCreated", messageB: "UserCreated", properties: ["referrer"] }] }],
      },
    },
  ],
  edges: [
    { id: "op:users.publishUserCreated", source: "service:users", target: "subject:users.created", kind: "publishes", style: "solid", operation: "users.publishUserCreated", service: "users", action: "send", tags: ["accounts"] },
    { id: "op:billing.onUserCreated", source: "subject:users.created", target: "service:billing", kind: "subscribes", style: "solid", operation: "billing.onUserCreated", service: "billing", action: "receive", queue: "billing" },
  ],
};

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url === "/api/v1/graph") return new Response(JSON.stringify(graph));
    if (url.includes("/operations/publishUserCreated")) {
      return new Response(JSON.stringify({
        operationId: "publishUserCreated", messages: [{
          key: "UserCreated", name: "UserCreated", contentType: "application/json",
          payload: { type: ["object"], properties: [{ name: "referrer", schema: { type: ["string"] } }] },
          examples: [],
        }],
      }));
    }
    return new Response("[]", { status: 404 });
  }));
});

afterEach(() => vi.unstubAllGlobals());

describe("Explorer", () => {
  it("WEB-70 WEB-75 WEB-76 shows services, subjects, legend and filters", async () => {
    render(<Explorer catalog={catalog} />);
    const filters = await screen.findByRole("complementary", { name: "Filters" });
    expect(within(filters).getByRole("checkbox", { name: /Users Service/ })).toBeChecked();
    expect(within(filters).getByRole("button", { name: "request / reply" })).toHaveAttribute("aria-pressed", "true");
    const dot = within(filters).getByRole("img", { name: "warning" });
    expect(dot).toHaveAccessibleDescription(/Schema differs between services.*differ on 1 property: referrer/);
    await userEvent.hover(dot);
    expect(screen.getByRole("tooltip")).toHaveTextContent("Schema differs between services");
    expect(screen.getByRole("tooltip")).toHaveTextContent("users.publishUserCreated (UserCreated) and billing.onUserCreated (UserCreated) differ on 1 property: referrer.");
    await userEvent.unhover(dot);
    expect(screen.queryByRole("tooltip")).toBeNull();
    expect(within(filters).getByText(/2 services · 1 subject · 2 operations/)).toBeInTheDocument();
    expect(screen.getByText("Declared in the documents, not observed at run time")).toBeInTheDocument();
    expect(screen.getByLabelText("Legend")).toHaveTextContent("publishes");
    expect(screen.getByLabelText("Legend")).toHaveTextContent("pattern match");

    await userEvent.click(within(filters).getByRole("button", { name: "send" }));
    expect(within(filters).getByRole("button", { name: "send" })).toHaveAttribute("aria-pressed", "false");
  });

  it("WEB-76 filters by operation tag", async () => {
    render(<Explorer catalog={catalog} />);
    const filters = await screen.findByRole("complementary", { name: "Filters" });
    const tag = within(filters).getByRole("button", { name: /^accounts/ });
    expect(tag).toHaveAttribute("aria-pressed", "false");
    expect(within(filters).getByRole("button", { name: /^untagged/ })).toBeInTheDocument();
    expect(within(filters).queryByRole("button", { name: "Show all" })).toBeNull();
    await userEvent.click(tag);
    expect(tag).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(within(filters).getByRole("button", { name: "Show all" }));
    expect(tag).toHaveAttribute("aria-pressed", "false");
  });

  it("WEB-61 WEB-72 WEB-73 WEB-78 selects the subject named in the URL and explains it", async () => {
    render(<Explorer catalog={catalog} subject="users.created" />);
    const details = await screen.findByRole("complementary", { name: "Selection details" });
    expect(within(details).getByRole("heading", { name: "users.created" })).toBeInTheDocument();
    const toggle = within(details).getByText("Warnings");
    expect(toggle.closest("details")).not.toHaveAttribute("open");
    expect(toggle).toHaveTextContent("Warnings1");
    await userEvent.click(toggle);
    expect(toggle.closest("details")).toHaveAttribute("open");
    const warning = within(details).getByText("Schema differs between services").parentElement!;
    expect(within(warning).getByText("referrer")).toBeInTheDocument();
    const pubs = within(details).getByRole("heading", { name: "Publishers" }).parentElement!;
    expect(within(pubs).getByText("publishUserCreated")).toBeInTheDocument();
    expect(within(details).getByText(/onUserCreated · queue billing/)).toBeInTheDocument();
    expect(within(details).getByText("No wildcard subscriptions match this subject.")).toBeInTheDocument();
    expect(await within(details).findByText("UserCreated")).toBeInTheDocument();
    // Several operations: a short list to pick from.
    expect(within(details).getByRole("link", { name: "users.publishUserCreated" })).toHaveAttribute("href", "#/playground/users.publishUserCreated");
    expect(within(details).getByRole("link", { name: "billing.onUserCreated" })).toHaveAttribute("href", "#/playground/billing.onUserCreated");
  });

  it("WEB-77 picking an operation shows its summary", async () => {
    render(<Explorer catalog={catalog} subject="users.created" />);
    const details = await screen.findByRole("complementary", { name: "Selection details" });
    await userEvent.click(within(details).getByRole("button", { name: /Users Service publishUserCreated/ }));
    expect(await within(details).findByRole("heading", { name: "publishUserCreated" })).toBeInTheDocument();
    expect(within(details).getByRole("link", { name: "View in Reference" })).toHaveAttribute("href", "#/reference/users/operations/publishUserCreated");
  });

  it("WEB-80 downloads the graph as SVG", async () => {
    const blobs: Blob[] = [];
    const { createObjectURL, revokeObjectURL } = URL;
    URL.createObjectURL = (b: Blob) => (blobs.push(b), "blob:x");
    URL.revokeObjectURL = () => {};
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.download).toBe("p-explorer.svg");
    });
    render(<Explorer catalog={catalog} />);
    await userEvent.click(await screen.findByText("Download image"));
    await userEvent.click(await screen.findByRole("menuitem", { name: "SVG" }));
    expect(click).toHaveBeenCalledOnce();
    expect(await blobs[0].text()).toContain(">users.created<");
    click.mockRestore();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
  });

  it("WEB-61 puts a subject picked in the Explorer into the address", async () => {
    window.location.hash = "#/explorer";
    render(<Explorer catalog={catalog} />);
    const filters = await screen.findByRole("complementary", { name: "Filters" });
    await userEvent.click(within(filters).getByRole("button", { name: /^users\.created/ }));
    expect(window.location.hash).toBe("#/explorer?subject=users.created");
    await userEvent.click(within(filters).getByRole("button", { name: /^users\.created/ }));
    expect(within(screen.getByRole("complementary", { name: "Selection details" })).getByRole("heading", { name: "users.created" })).toBeInTheDocument();
    window.location.hash = "";
  });
});
