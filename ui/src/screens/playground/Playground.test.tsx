import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Catalog, Operation, SchemaTree, TargetSummary } from "../../api/types";
import { Playground } from "./Playground";

const statusTarget: TargetSummary = {
  ref: "orders.publishStatus", service: "orders", operationId: "publishStatus", action: "send",
  address: "orders.{orderId}.status", wildcard: false, parameters: ["orderId"], defaultMode: "publish",
  badge: "publish", modes: ["publish", "request"], hasReply: false, disabled: false,
};
const placedTarget: TargetSummary = {
  ref: "orders.publishPlaced", service: "orders", operationId: "publishPlaced", action: "send",
  address: "orders.placed", wildcard: false, parameters: [], defaultMode: "publish",
  badge: "jetstream", modes: ["publish"], stream: "ORDERS", hasReply: false, disabled: false,
};
const getUserTarget: TargetSummary = {
  ref: "users.handleGetUser", service: "users", operationId: "handleGetUser", action: "receive",
  address: "users.get", wildcard: false, parameters: [], defaultMode: "request",
  badge: "request", modes: ["publish", "request"], queue: "users", hasReply: true, disabled: false,
};

const catalog: Catalog = {
  project: { configPath: "/p/asyncapi-gen.yaml", dir: "/p" },
  loadedAt: "2026-11-22T10:00:00Z",
  connection: {},
  services: [
    { name: "orders", title: "Orders Service", version: "1.0.0", loaded: true, document: { path: "orders.yaml" }, servers: [], diagnostics: [] },
    { name: "users", title: "Users Service", loaded: true, document: { path: "users.yaml" }, servers: [], diagnostics: [] },
    { name: "broken", loaded: false, document: { path: "broken.yaml" }, servers: [], diagnostics: [{ code: "PG1003", severity: "error", message: "cannot read broken.yaml" }] },
  ],
  targets: [statusTarget, placedTarget, getUserTarget],
  diagnostics: [],
};

const str: SchemaTree = { type: ["string"] };
const placedSchema: SchemaTree = {
  type: ["object"],
  properties: [
    { name: "order_id", required: true, schema: str },
    {
      name: "customer", required: true,
      schema: { ref: "#/components/schemas/Customer", type: ["object"], properties: [{ name: "email", required: true, schema: { type: ["string"], format: "email" } }] },
    },
    { name: "note", schema: str },
  ],
};

function op(t: TargetSummary, extra: Partial<Operation>): Operation {
  return {
    ...t, tags: [], target: true, pointer: "", channel: { id: "c", address: t.address },
    parameterDetails: t.parameters.map((name) => ({ name, description: "Order identifier" })),
    reply: null, messages: [], ...extra,
  };
}

const operations: Record<string, Operation> = {
  [statusTarget.ref]: op(statusTarget, {
    messages: [{
      key: "OrderStatus", name: "OrderStatus", contentType: "application/json", pointer: "", payload: null, headers: null,
      skeleton: '{"order_id":""}', schemaRefs: [], operations: [],
      examples: [{ name: "paid", payload: { order_id: "o_42", status: "paid" }, text: "" }],
    }],
  }),
  [placedTarget.ref]: op(placedTarget, {
    messages: [{
      key: "OrderPlaced", name: "OrderPlaced", contentType: "application/json", pointer: "", payload: placedSchema,
      headers: { ref: "OrderHeaders", type: ["object"], properties: [{ name: "X-Trace", required: true, schema: str }] },
      skeleton: '{"order_id":"","customer":{"email":""}}', schemaRefs: [], operations: [], examples: [],
    }],
  }),
  [getUserTarget.ref]: op(getUserTarget, {
    messages: [{
      key: "GetUserRequest", name: "GetUserRequest", contentType: "application/json", pointer: "", payload: null, headers: null,
      skeleton: '{"user_id":""}', schemaRefs: [], operations: [], examples: [],
    }],
    reply: { channel: null, messages: [] },
  }),
};

type Responder = (url: string, body: Record<string, unknown> | undefined) => { status?: number; body: unknown };

function stubApi(respond: Responder) {
  const calls: { url: string; body?: Record<string, unknown> }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const body = init?.body ? (JSON.parse(init.body as string) as Record<string, unknown>) : undefined;
    calls.push({ url, body });
    if (url.startsWith("/api/v1/targets/")) {
      return new Response(JSON.stringify(operations[decodeURIComponent(url.slice("/api/v1/targets/".length))]), { status: 200 });
    }
    const r = respond(url, body);
    return new Response(JSON.stringify(r.body), { status: r.status ?? 200 });
  }));
  return calls;
}

const valid = (message: string, subject: string) => ({ target: "", mode: "publish", subject, message, payload: null, valid: true, diagnostics: [] });

afterEach(() => vi.unstubAllGlobals());

describe("Playground", () => {
  it("WEB-40 lists services in config order with targets, subjects and mode badges", async () => {
    stubApi(() => ({ body: {} }));
    render(<Playground catalog={catalog} />);
    const nav = screen.getByRole("navigation", { name: "Operations" });
    expect(within(nav).getAllByRole("heading").map((h) => h.textContent)).toEqual(["Orders Service1.0.0", "Users Service", "broken"]);
    expect(within(nav).getByText(/Failed to load: cannot read broken.yaml/)).toBeInTheDocument();
    const link = within(nav).getByRole("link", { name: /publishPlaced/ });
    expect(link).toHaveTextContent("JS");
    expect(link).toHaveTextContent("orders.placed");
    expect(link).toHaveAttribute("href", "#/playground/orders.publishPlaced");

    await userEvent.type(within(nav).getByPlaceholderText("Filter"), "users.get");
    expect(within(nav).queryByRole("link", { name: /publishPlaced/ })).toBeNull();
    expect(within(nav).getByRole("link", { name: /handleGetUser/ })).toBeInTheDocument();
  });

  it("WEB-41 WEB-03 shows parameters, starts from the example and shows server validation errors", async () => {
    const calls = stubApi((url) =>
      url === "/api/v1/validate"
        ? { body: { target: "", mode: "publish", payload: null, valid: false, diagnostics: [{ code: "PG3011", severity: "error", message: "payload is invalid", errors: [{ path: "/status", message: "value must be one of paid, shipped" }] }] } }
        : { body: {} },
    );
    render(<Playground catalog={catalog} selected="orders.publishStatus" />);

    expect(await screen.findByRole("heading", { name: "publishStatus" })).toBeInTheDocument();
    expect(screen.getByText("Order identifier")).toBeInTheDocument();
    expect(await screen.findByText("value must be one of paid, shipped")).toBeInTheDocument();
    const v = calls.find((c) => c.url === "/api/v1/validate")!;
    expect(v.body!.target).toBe("orders.publishStatus");
    expect(JSON.parse(v.body!.payload as string)).toEqual({ order_id: "o_42", status: "paid" });
    // WEB-44: invalid payload disables sending until "Send anyway" is on.
    expect(screen.getByRole("button", { name: "Publish" })).toBeDisabled();
    await userEvent.click(screen.getByLabelText("Send anyway if invalid"));
    expect(screen.getByRole("button", { name: "Publish anyway" })).toBeEnabled();
  });

  it("WEB-44 WEB-45 publishes and shows the result with the delivery note", async () => {
    const calls = stubApi((url) =>
      url === "/api/v1/validate"
        ? { body: valid("OrderStatus", "orders.o_42.status") }
        : { body: { target: statusTarget.ref, mode: "publish", server: "nats://localhost:4222", subject: "orders.o_42.status", message: "OrderStatus", validated: true, headers: null, payload: {}, size: 35, latencyMs: 2.9, note: "Core NATS publish: the server accepted the message. Delivery to subscribers is not confirmed.", ack: null, reply: null, diagnostics: [] } },
    );
    render(<Playground catalog={catalog} selected="orders.publishStatus" />);
    await userEvent.type(await screen.findByRole("textbox", { name: /orderId/ }), "o_42");
    await userEvent.click(screen.getByRole("button", { name: "+ Add header" }));
    await userEvent.type(screen.getByLabelText("Header name"), "X-Trace");
    await userEvent.type(screen.getByLabelText("Header value"), "abc");
    await screen.findByText(/Valid against/);
    await userEvent.click(screen.getByRole("button", { name: "Publish" }));

    expect(await screen.findByText("Published")).toBeInTheDocument();
    expect(screen.getByText("2.9 ms")).toBeInTheDocument();
    expect(screen.getByText("35 B")).toBeInTheDocument();
    expect(screen.getByText(/Delivery to subscribers is not confirmed/)).toBeInTheDocument();
    const sent = calls.find((c) => c.url === "/api/v1/send")!.body!;
    expect(sent).toMatchObject({ target: statusTarget.ref, mode: "publish", params: { orderId: "o_42" }, headers: { "X-Trace": ["abc"] } });
  });

  it("WEB-44 disables Request for JetStream operations and offers Core NATS", async () => {
    stubApi(() => ({ body: valid("OrderPlaced", "orders.placed") }));
    render(<Playground catalog={catalog} selected="orders.publishPlaced" />);
    expect(await screen.findByRole("radio", { name: "Request" })).toBeDisabled();
    expect(screen.getByText("JetStream operations are publish only.")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Publish to JetStream" })).toBeInTheDocument();
    await userEvent.click(screen.getByLabelText("Core NATS instead of JetStream"));
    expect(screen.getByRole("button", { name: "Publish" })).toBeInTheDocument();
  });

  it("WEB-44 WEB-45 sends a request and shows a reply that does not match", async () => {
    const calls = stubApi((url) =>
      url === "/api/v1/validate"
        ? { body: valid("GetUserRequest", "users.get") }
        : { body: { target: getUserTarget.ref, mode: "request", server: "", subject: "users.get", message: "GetUserRequest", validated: true, headers: null, payload: {}, size: 19, latencyMs: 9, ack: null, diagnostics: [], reply: { headers: null, body: { user_id: "u_1", email: 42 }, size: 41, message: "GetUserResponse", valid: false, errors: [{ path: "/email", message: "got number, want string" }] } } },
    );
    render(<Playground catalog={catalog} selected="users.handleGetUser" />);
    expect(await screen.findByRole("radio", { name: "Request (default)" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText("Reply timeout")).toBeInTheDocument();
    await screen.findByText(/Valid against/);
    await userEvent.click(screen.getByRole("button", { name: "Send request" }));

    expect(await screen.findByText(/Reply does not match/)).toBeInTheDocument();
    expect(screen.getByText("got number, want string")).toBeInTheDocument();
    expect(screen.getByText(/timeout 5000 ms/)).toBeInTheDocument();
    expect(calls.find((c) => c.url === "/api/v1/send")!.body).toMatchObject({ mode: "request", timeoutMs: 5000 });

    // Switching to the non-default mode explains what happens to the reply.
    await userEvent.click(screen.getByRole("radio", { name: "Publish" }));
    expect(screen.getByText(/the reply goes nowhere/)).toBeInTheDocument();
  });

  it("WEB-45 shows a NATS error with its code", async () => {
    stubApi((url) =>
      url === "/api/v1/validate"
        ? { body: valid("GetUserRequest", "users.get") }
        : { status: 502, body: [{ code: "PG4002", severity: "error", message: "no responders for subject users.get", hint: "Start the service that handles it." }] },
    );
    render(<Playground catalog={catalog} selected="users.handleGetUser" />);
    await screen.findByText(/Valid against/);
    await userEvent.click(screen.getByRole("button", { name: "Send request" }));
    expect(await screen.findByText("No responders")).toBeInTheDocument();
    expect(screen.getByText(/users.get · PG4002/)).toBeInTheDocument();
  });

  it("WEB-42 WEB-42a edits the payload in the Form tab and shows errors on fields", async () => {
    stubApi((_, body) => {
      const p = JSON.parse((body?.payload as string) ?? "{}") as Record<string, unknown>;
      const missing = p.order_id === undefined;
      return {
        body: missing
          ? { target: "", mode: "publish", payload: null, valid: false, diagnostics: [{ code: "PG3011", severity: "error", message: "payload is invalid", errors: [{ path: "", message: "missing property 'order_id'" }] }] }
          : valid("OrderPlaced", "orders.placed"),
      };
    });
    render(<Playground catalog={catalog} selected="orders.publishPlaced" />);
    await userEvent.click(await screen.findByRole("tab", { name: "Form" }));

    expect(screen.getByText("Customer · object")).toBeInTheDocument();
    const orderId = screen.getByLabelText(/order_id/);
    await userEvent.type(orderId, "ord_1");
    const preview = screen.getByRole("region", { name: "JSON preview" });
    await waitFor(() => expect(preview).toHaveTextContent('"order_id": "ord_1"'));

    await userEvent.clear(orderId);
    await waitFor(() => expect(preview).not.toHaveTextContent("order_id"));
    expect(await screen.findByText("Required field")).toBeInTheDocument();
    const validation = within(screen.getByRole("region", { name: "Validation" }));
    expect(validation.getByText("/order_id")).toBeInTheDocument();
    expect(validation.getByText("missing required property")).toBeInTheDocument();

    // A hand edit the form cannot show makes the form read-only.
    await userEvent.click(screen.getByRole("tab", { name: "JSON" }));
    await userEvent.click(screen.getByRole("tab", { name: "Form" }));
    expect(screen.queryByText(/read-only/)).toBeNull();
  });

  it("WEB-41 pre-fills required headers and shows header errors in the Headers section", async () => {
    const calls = stubApi(() => ({
      body: { target: "", mode: "publish", payload: null, valid: false, diagnostics: [{ code: "PG3013", severity: "error", message: "headers do not match", errors: [{ path: "/X-Trace", message: "got null, want string" }] }] },
    }));
    render(<Playground catalog={catalog} selected="orders.publishPlaced" />);
    expect(await screen.findByDisplayValue("X-Trace")).toBeInTheDocument();
    expect(screen.getByText("OrderHeaders")).toBeInTheDocument();
    expect(await screen.findByText("got null, want string")).toBeInTheDocument();
    expect(screen.getByDisplayValue("X-Trace")).toHaveAttribute("aria-invalid", "true");
    await waitFor(() => expect(calls.find((c) => c.url === "/api/v1/validate")?.body?.headers).toEqual({ "X-Trace": [""] }));
  });
});
