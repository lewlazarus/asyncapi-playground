// Shapes of the server's JSON API.

export type Severity = "error" | "warning" | "info";

export interface PathError {
  path: string;
  message: string;
  replyMessage?: string;
}

export interface Diagnostic {
  code: string;
  severity: Severity;
  message: string;
  file?: string;
  line?: number;
  column?: number;
  pointer?: string;
  service?: string;
  target?: string;
  hint?: string;
  errors?: PathError[];
}

export interface DocumentInfo {
  path: string;
  format?: string;
  modTime?: string;
}

export interface ServerInfo {
  name: string;
  host: string;
  protocol: string;
  protocolVersion?: string;
  description?: string;
  usable: boolean;
}

export interface ServiceInfo {
  name: string;
  id?: string;
  title?: string;
  version?: string;
  loaded: boolean;
  document: DocumentInfo;
  servers: ServerInfo[];
  diagnostics: Diagnostic[];
}

export type Mode = "publish" | "request";
export type Badge = "publish" | "jetstream" | "request" | "disabled";

export interface TargetSummary {
  ref: string;
  service: string;
  operationId: string;
  action: "send" | "receive";
  address: string;
  wildcard: boolean;
  parameters: string[];
  defaultMode: Mode;
  badge: Badge;
  modes: Mode[];
  stream?: string;
  queue?: string;
  hasReply: boolean;
  disabled: boolean;
  disabledReason?: string;
  summary?: string;
}

export interface Catalog {
  project: { configPath: string; dir: string };
  loadedAt: string;
  connection: { server?: string; url?: string };
  services: ServiceInfo[];
  targets: TargetSummary[];
  diagnostics: Diagnostic[];
}

export interface SchemaTree {
  ref?: string;
  type?: string[];
  nullable?: boolean;
  format?: string;
  title?: string;
  description?: string;
  enum?: unknown[];
  const?: unknown;
  default?: unknown;
  examples?: unknown[];
  constraints?: Record<string, unknown>;
  properties?: { name: string; required?: boolean; schema: SchemaTree }[];
  additionalProperties?: SchemaTree;
  closed?: boolean;
  items?: SchemaTree;
  oneOf?: SchemaTree[];
  anyOf?: SchemaTree[];
  allOf?: SchemaTree[];
  deprecated?: boolean;
  goType?: string;
  recursive?: boolean;
}

export interface Example {
  name?: string;
  summary?: string;
  payload: unknown;
  text: string;
  headers?: Record<string, unknown>;
}

export interface MessageInfo {
  key: string;
  name: string;
  title?: string;
  summary?: string;
  description?: string;
  contentType: string;
  pointer: string;
  payload: SchemaTree | null;
  headers: SchemaTree | null;
  examples: Example[];
  skeleton: string | null;
  schemaRefs: string[];
  operations: string[];
}

export interface ChannelRef {
  id: string;
  address: string | null;
}

export interface Operation extends TargetSummary {
  title?: string;
  description?: string;
  tags: { name: string; description?: string }[];
  goSymbol?: string;
  goAddressConst?: string;
  target: boolean;
  pointer: string;
  channel: ChannelRef;
  messages: MessageInfo[];
  reply: { channel: ChannelRef | null; messages: MessageInfo[] } | null;
  parameterDetails: { name: string; description?: string }[];
}

export interface SendInput {
  target: string;
  params?: Record<string, string>;
  subject?: string | null;
  headers?: Record<string, string[]>;
  message?: string | null;
  example?: number | null;
  mode?: Mode;
  payload?: string | null;
  force?: boolean;
  timeoutMs?: number;
  core?: boolean;
  msgId?: string | null;
}

export interface Validation {
  target: string;
  mode: Mode;
  subject?: string;
  message?: string;
  payload: string | null;
  valid: boolean;
  diagnostics: Diagnostic[];
}

export interface Ack {
  stream: string;
  sequence: number;
  duplicate: boolean;
}

export interface ReplyResult {
  headers: Record<string, string[]> | null;
  body: unknown;
  size: number;
  message: string | null;
  valid: boolean | null;
  errors: PathError[] | null;
}

export interface SendResult {
  target: string;
  mode: Mode;
  server: string;
  subject: string;
  message: string;
  validated: boolean;
  forced?: boolean;
  headers: Record<string, string[]> | null;
  payload: unknown;
  size: number;
  latencyMs: number;
  note?: string;
  ack: Ack | null;
  reply: ReplyResult | null;
  diagnostics: Diagnostic[];
}

export interface ReloadResult {
  reloaded: boolean;
  catalog: Catalog;
  diagnostics: Diagnostic[];
}

export interface Info {
  title: string;
  version: string;
  description?: string;
  termsOfService?: string;
  contact?: { name?: string; url?: string; email?: string };
  license?: { name: string; url?: string };
  tags?: { name: string; description?: string }[];
}

export interface OperationLite {
  id: string;
  ref: string;
  action: "send" | "receive";
  address: string | null;
  summary?: string;
  target: boolean;
  disabled: boolean;
}

export interface MessageLite {
  key: string;
  name: string;
  title?: string;
  contentType: string;
}

export interface ReferenceIndex {
  service: {
    name: string;
    id?: string;
    info: Info;
    document: DocumentInfo;
    generatedBy: string;
    counts: { operations: number; channels: number; messages: number };
  };
  servers: ServerInfo[];
  operations: OperationLite[];
  channels: { id: string; address: string | null; title?: string; summary?: string }[];
  messages: MessageLite[];
  schemas: { name: string; goType?: string }[];
}

export interface RelatedOperation {
  ref: string;
  service: string;
  serviceTitle?: string;
  operationId: string;
  action: "send" | "receive";
  address: string;
  queue?: string;
}

export interface SameSubject {
  note: string;
  operations: RelatedOperation[];
  patternMatches: RelatedOperation[];
}

export interface OperationEntry extends Operation {
  sameSubject?: SameSubject;
}

export interface ChannelEntry {
  id: string;
  address: string | null;
  dynamic: boolean;
  title?: string;
  summary?: string;
  description?: string;
  parameters: { name: string; description?: string }[];
  messages: MessageLite[];
  operations: OperationLite[];
  sameSubject?: SameSubject;
  pointer: string;
}

export interface SchemaEntry {
  name: string;
  goType?: string;
  pointer: string;
  schema: SchemaTree | null;
  referencedBy: { messages: string[]; schemas: string[] };
}

export type EntryKind = "operations" | "channels" | "messages" | "schemas";

export interface SearchResult {
  kind: "operation" | "subject" | "message" | "schema";
  service?: string;
  id: string;
  label: string;
  ref?: string;
  address?: string;
}

export interface GraphWarning {
  kind: "different-brokers" | "schema-mismatch";
  message: string;
  hosts?: { service: string; hosts: string[] }[];
  mismatches?: { a: string; b: string; messageA: string; messageB: string; properties: string[] }[];
}

export interface GraphNode {
  id: string;
  kind: "service" | "subject";
  label: string;
  service?: { name: string; title: string; version: string };
  subject?: {
    address: string;
    wildcard: boolean;
    hosts: string[];
    messages: { service: string; operation: string; name: string }[];
    warnings: GraphWarning[];
  };
}

export interface GraphEdge {
  id: string;
  source: string;
  target: string;
  kind: "publishes" | "subscribes" | "pattern";
  style: "solid" | "dashed" | "dotted";
  operation?: string;
  service?: string;
  action?: "send" | "receive";
  queue?: string;
  label?: string;
  messages?: string[];
  replyMessages?: string[];
  tags?: string[];
}

export interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
}
