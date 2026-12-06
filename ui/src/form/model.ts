import type { PathError, SchemaTree } from "../api/types";

// FieldKind is how the form edits a schema.
export type FieldKind = "object" | "map" | "array" | "enum" | "boolean" | "integer" | "number" | "string" | "json";

export type Json = null | boolean | number | string | Json[] | { [k: string]: Json };

// resolve unwraps an allOf with a single entry, which is how a described
// $ref is written, so the field shows the referenced type.
export function resolve(t: SchemaTree): SchemaTree {
  if (t.allOf && t.allOf.length === 1 && !t.type && !t.properties && !t.items) {
    const inner = resolve(t.allOf[0]);
    return {
      ...inner,
      description: t.description ?? inner.description,
      ref: inner.ref ?? t.ref,
      nullable: t.nullable || inner.nullable,
    };
  }
  return t;
}

function nonNullTypes(t: SchemaTree): string[] {
  return (t.type ?? []).filter((x) => x !== "null");
}

export function isNullable(t: SchemaTree): boolean {
  return !!t.nullable || (t.type ?? []).includes("null");
}

export function kindOf(raw: SchemaTree): FieldKind {
  const t = resolve(raw);
  if (t.oneOf?.length || t.anyOf?.length || (t.allOf && t.allOf.length > 1)) return "json";
  if (t.enum?.length) return "enum";
  const types = nonNullTypes(t);
  if (types.length > 1) return "json";
  const ty = types[0];
  if (ty === "object" || (!ty && t.properties)) {
    if (t.properties?.length) return "object";
    if (t.additionalProperties) return "map";
    return "json";
  }
  if (ty === "array" || (!ty && t.items)) return t.items ? "array" : "json";
  if (ty === "boolean" || ty === "integer" || ty === "number" || ty === "string") return ty;
  return "json";
}

// refName is the last segment of a $ref, for example "Customer".
export function refName(t: SchemaTree): string | undefined {
  const r = resolve(t).ref;
  return r ? decodeURIComponent(r.slice(r.lastIndexOf("/") + 1)) : undefined;
}

export interface TypeChip {
  text: string;
  // named is true for named or composite types, shown in the accent color.
  named: boolean;
}

function scalarText(t: SchemaTree): string {
  const parts = [nonNullTypes(t)[0] ?? "any"];
  if (t.format) parts.push(t.format);
  const c = t.constraints ?? {};
  if (c.minimum !== undefined) parts.push(`≥ ${String(c.minimum)}`);
  if (c.exclusiveMinimum !== undefined) parts.push(`> ${String(c.exclusiveMinimum)}`);
  if (c.maximum !== undefined) parts.push(`≤ ${String(c.maximum)}`);
  if (c.exclusiveMaximum !== undefined) parts.push(`< ${String(c.exclusiveMaximum)}`);
  if (c.minLength !== undefined) parts.push(`min ${String(c.minLength)}`);
  if (c.maxLength !== undefined) parts.push(`max ${String(c.maxLength)}`);
  return parts.join(" · ");
}

export function typeChip(raw: SchemaTree): TypeChip {
  const t = resolve(raw);
  const name = refName(t);
  const nul = isNullable(t) ? " | null" : "";
  switch (kindOf(t)) {
    case "object":
      return { text: `${name ? name + " · " : ""}object${nul}`, named: true };
    case "map": {
      const v = t.additionalProperties ? typeName(t.additionalProperties) : "any";
      return { text: `map[string]${v}${nul}`, named: true };
    }
    case "array": {
      const min = t.constraints?.minItems;
      const item = t.items ? typeName(t.items) : "any";
      return { text: `${item}[]${min !== undefined ? ` · min ${String(min)}` : ""}${nul}`, named: true };
    }
    case "enum":
      return name ? { text: `${name} · enum${nul}`, named: true } : { text: `enum${nul}`, named: false };
    case "json": {
      const how = t.oneOf?.length ? "oneOf" : t.anyOf?.length ? "anyOf" : t.allOf?.length ? "allOf" : "any";
      return { text: `${how} · edit as JSON`, named: true };
    }
    default:
      return name ? { text: `${name} · ${scalarText(t)}${nul}`, named: true } : { text: scalarText(t) + nul, named: false };
  }
}

function typeName(raw: SchemaTree): string {
  const t = resolve(raw);
  return refName(t) ?? (kindOf(t) === "array" && t.items ? `${typeName(t.items)}[]` : (nonNullTypes(t)[0] ?? "any"));
}

export function pointer(path: (string | number)[]): string {
  return path.map((p) => "/" + String(p).replace(/~/g, "~0").replace(/\//g, "~1")).join("");
}

// setIn returns a copy of root with the value at path replaced. An undefined
// value removes an object key, so empty optional fields are left out.
export function setIn(root: Json | undefined, path: (string | number)[], value: Json | undefined): Json | undefined {
  if (path.length === 0) return value;
  const [head, ...rest] = path;
  if (typeof head === "number") {
    const arr = Array.isArray(root) ? [...root] : [];
    const next = setIn(arr[head], rest, value);
    if (next === undefined) arr.splice(head, 1);
    else arr[head] = next;
    return arr;
  }
  const obj: { [k: string]: Json } = root && typeof root === "object" && !Array.isArray(root) ? { ...root } : {};
  const next = setIn(obj[head], rest, value);
  if (next === undefined) delete obj[head];
  else obj[head] = next;
  return obj;
}

function typeOk(t: SchemaTree, v: Json): boolean {
  if (v === null) return isNullable(t);
  switch (kindOf(t)) {
    case "object":
    case "map":
      return typeof v === "object" && !Array.isArray(v);
    case "array":
      return Array.isArray(v);
    case "boolean":
      return typeof v === "boolean";
    case "integer":
    case "number":
      // A number field also holds the text of an unparseable number, so the
      // server can report it.
      return typeof v === "number" || typeof v === "string";
    case "string":
      return typeof v === "string";
    case "enum":
      return true;
    case "json":
      return true;
  }
}

// fits reports whether the form can show value without losing anything the
// user typed in the JSON editor.
export function fits(raw: SchemaTree, v: Json | undefined): boolean {
  if (v === undefined) return true;
  const t = resolve(raw);
  if (!typeOk(t, v)) return false;
  if (v === null) return true;
  const kind = kindOf(t);
  if (kind === "object" && typeof v === "object" && !Array.isArray(v)) {
    const props = new Map((t.properties ?? []).map((p) => [p.name, p.schema]));
    for (const [k, val] of Object.entries(v)) {
      const s = props.get(k) ?? t.additionalProperties;
      if (!s) return false;
      if (!fits(s, val)) return false;
    }
    return true;
  }
  if (kind === "map" && typeof v === "object" && !Array.isArray(v)) {
    return Object.values(v).every((val) => fits(t.additionalProperties!, val));
  }
  if (kind === "array" && Array.isArray(v)) {
    return v.every((item) => fits(t.items!, item));
  }
  return true;
}

const missingRe = /^missing propert(?:y|ies) (.+)$/;

// fieldErrors maps each instance path to its messages. A missing required
// property is reported by the validator on the parent object; here it is
// moved to the missing field itself.
export function fieldErrors(errors: PathError[]): Map<string, string[]> {
  const out = new Map<string, string[]>();
  const add = (p: string, m: string) => out.set(p, [...(out.get(p) ?? []), m]);
  for (const e of errors) {
    const m = missingRe.exec(e.message);
    if (m) {
      for (const name of m[1].split(",").map((s) => s.trim().replace(/^'|'$/g, ""))) {
        add(`${e.path}${pointer([name])}`, "Required field");
      }
      continue;
    }
    add(e.path, e.message);
  }
  return out;
}

// errorsUnder counts the errors at or below a pointer.
export function errorsUnder(errs: Map<string, string[]>, ptr: string): number {
  let n = 0;
  for (const [p, ms] of errs) {
    if (p === ptr || p.startsWith(ptr + "/")) n += ms.length;
  }
  return n;
}

// placeMissing rewrites "missing property" errors, which the validator
// reports on the parent object, into one error per missing field.
export function placeMissing<T extends PathError>(errors: T[]): T[] {
  const out: T[] = [];
  for (const e of errors) {
    const m = missingRe.exec(e.message);
    if (!m) {
      out.push(e);
      continue;
    }
    for (const name of m[1].split(",").map((s) => s.trim().replace(/^'|'$/g, ""))) {
      out.push({ ...e, path: `${e.path}${pointer([name])}`, message: "missing required property" });
    }
  }
  return out;
}
