import type {
  Catalog,
  ChannelEntry,
  Diagnostic,
  EntryKind,
  Graph,
  MessageInfo,
  Operation,
  OperationEntry,
  ReferenceIndex,
  ReloadResult,
  SchemaEntry,
  SearchResult,
  SendInput,
  SendResult,
  Validation,
} from "./types";

const base = "/api/v1";

// ApiError carries the diagnostics the server returned with a non-2xx status.
export class ApiError extends Error {
  readonly status: number;
  readonly diagnostics: Diagnostic[];

  constructor(status: number, diagnostics: Diagnostic[]) {
    super(diagnostics.map((d) => d.message).join("; ") || `HTTP ${status}`);
    this.status = status;
    this.diagnostics = diagnostics;
  }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(base + path, init);
  const body: unknown = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(res.status, Array.isArray(body) ? (body as Diagnostic[]) : []);
  }
  return body as T;
}

function post<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
  return call<T>(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
}

export const api = {
  catalog: () => call<Catalog>("/catalog"),
  target: (ref: string) => call<Operation>(`/targets/${encodeURIComponent(ref)}`),
  validate: (input: SendInput, signal?: AbortSignal) => post<Validation>("/validate", input, signal),
  send: (input: SendInput) => post<SendResult>("/send", input),
  reload: () => post<ReloadResult>("/reload", {}),
  reference: (service: string) => call<ReferenceIndex>(`/reference/${enc(service)}`),
  operation: (service: string, id: string) => call<OperationEntry>(entryPath(service, "operations", id)),
  channel: (service: string, id: string) => call<ChannelEntry>(entryPath(service, "channels", id)),
  message: (service: string, id: string) => call<MessageInfo>(entryPath(service, "messages", id)),
  schema: (service: string, id: string) => call<SchemaEntry>(entryPath(service, "schemas", id)),
  // source returns part of a document as text, in its own format or converted.
  source: async (service: string, format: "json" | "yaml", pointer: string): Promise<string> => {
    const res = await fetch(documentHref(service, format, pointer));
    const text = await res.text();
    if (!res.ok) {
      let ds: Diagnostic[] = [];
      try {
        ds = JSON.parse(text) as Diagnostic[];
      } catch {
        // not a diagnostic body
      }
      throw new ApiError(res.status, ds);
    }
    return text;
  },
  graph: () => call<Graph>("/graph"),
  search: (q: string, signal?: AbortSignal) => call<SearchResult[]>(`/search?q=${enc(q)}`, { signal }),
};

function enc(s: string): string {
  return encodeURIComponent(s);
}

function entryPath(service: string, kind: EntryKind, id: string): string {
  return `/reference/${enc(service)}/${kind}/${enc(id)}`;
}

// documentHref links to a service's document, or to one part of it.
export function documentHref(service: string, format: "json" | "yaml", pointer = ""): string {
  const q = new URLSearchParams({ format });
  if (pointer) q.set("pointer", pointer);
  return `${base}/documents/${enc(service)}?${q.toString()}`;
}
