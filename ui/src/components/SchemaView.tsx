import { useState } from "react";
import type { SchemaTree } from "../api/types";
import { isNullable, kindOf, refName, resolve } from "../form/model";
import { routeHref } from "../router";
import { ChevronIcon } from "./icons";
import styles from "./SchemaView.module.css";

interface Props {
  tree: SchemaTree;
  // service names the service whose schemas $ref names link to.
  service: string;
  // compact hides descriptions, for narrow panels.
  compact?: boolean;
}

// SchemaView shows a payload or headers schema as rows of properties with
// types, formats, required markers, enums, descriptions and links to the
// referenced schemas. Nested objects expand in place.
export function SchemaView({ tree, service, compact }: Props) {
  const t = resolve(tree);
  if (kindOf(t) === "object") {
    return <Properties tree={t} service={service} compact={compact} depth={0} />;
  }
  return (
    <div className={styles.rows}>
      <Row name="(value)" required tree={t} service={service} compact={compact} depth={0} last />
    </div>
  );
}

function Properties({ tree, service, compact, depth }: { tree: SchemaTree; service: string; compact?: boolean; depth: number }) {
  const props = tree.properties ?? [];
  return (
    <div className={depth > 0 ? `${styles.rows} ${styles.nested}` : styles.rows}>
      {props.map((p, i) => (
        <Row key={p.name} name={p.name} required={!!p.required} tree={p.schema} service={service} compact={compact} depth={depth} last={i === props.length - 1} />
      ))}
      {tree.additionalProperties && props.length > 0 && (
        <Row name="(other keys)" required={false} tree={tree.additionalProperties} service={service} compact={compact} depth={depth} last />
      )}
      {tree.closed && <div className={styles.closed}>No other properties are allowed.</div>}
    </div>
  );
}

function SchemaLink({ name, service }: { name: string; service: string }) {
  return (
    <a className="mono" href={routeHref({ screen: "reference", service, kind: "schemas", id: name })}>
      {name}
    </a>
  );
}

// TypeLine describes a schema's type, e.g. "Plan string enum".
function TypeLine({ tree, service }: { tree: SchemaTree; service: string }) {
  const t = resolve(tree);
  const name = refName(t);
  const kind = kindOf(t);
  const types = (t.type ?? []).filter((x) => x !== "null");
  let rest: React.ReactNode;
  switch (kind) {
    case "array": {
      const item = resolve(t.items!);
      const itemName = refName(item);
      rest = (
        <>
          array of {itemName ? <SchemaLink name={itemName} service={service} /> : (item.type ?? ["any"]).filter((x) => x !== "null").join(" | ") || "any"}
        </>
      );
      break;
    }
    case "map": {
      const v = resolve(t.additionalProperties!);
      const vName = refName(v);
      rest = <>map of {vName ? <SchemaLink name={vName} service={service} /> : (v.type ?? ["any"]).join(" | ")}</>;
      break;
    }
    case "enum":
      rest = `${types[0] ?? ""} enum`.trim();
      break;
    case "json":
      rest = t.oneOf?.length ? "one of" : t.anyOf?.length ? "any of" : t.allOf?.length ? "all of" : types.join(" | ") || "any";
      break;
    default:
      rest = types.join(" | ") || "any";
  }
  return (
    <span className={`mono ${styles.type}`}>
      {name && <SchemaLink name={name} service={service} />} <span className={name ? styles.typeMuted : undefined}>{rest}</span>
      {t.format && <span className={styles.typeMuted}> format: {t.format}</span>}
      {isNullable(t) && <span className={styles.typeMuted}> · nullable</span>}
      {t.recursive && <span className={styles.typeMuted}> · recursive</span>}
    </span>
  );
}

function hasChildren(t: SchemaTree): boolean {
  const k = kindOf(t);
  if (k === "object") return true;
  if (k === "array") return hasChildren(resolve(t.items!));
  if (k === "map") return hasChildren(resolve(t.additionalProperties!));
  return !!(t.oneOf?.length || t.anyOf?.length || (t.allOf && t.allOf.length > 1));
}

function Children({ tree, service, compact, depth }: { tree: SchemaTree; service: string; compact?: boolean; depth: number }) {
  const t = resolve(tree);
  const k = kindOf(t);
  if (k === "object") return <Properties tree={t} service={service} compact={compact} depth={depth + 1} />;
  if (k === "array") return <Children tree={t.items!} service={service} compact={compact} depth={depth} />;
  if (k === "map") return <Children tree={t.additionalProperties!} service={service} compact={compact} depth={depth} />;
  const variants = t.oneOf ?? t.anyOf ?? t.allOf ?? [];
  return (
    <div className={`${styles.rows} ${styles.nested}`}>
      {variants.map((v, i) => (
        <Row key={i} name={`option ${i + 1}`} required={false} hideRequired tree={v} service={service} compact={compact} depth={depth + 1} last={i === variants.length - 1} />
      ))}
    </div>
  );
}

function constraintText(t: SchemaTree): string[] {
  const out: string[] = [];
  const c = t.constraints ?? {};
  const label: Record<string, string> = {
    minimum: "≥", exclusiveMinimum: ">", maximum: "≤", exclusiveMaximum: "<", multipleOf: "multiple of",
    minLength: "min length", maxLength: "max length", pattern: "pattern", minItems: "min items",
    maxItems: "max items", minProperties: "min properties", maxProperties: "max properties",
    contentEncoding: "encoding", contentMediaType: "media type",
  };
  for (const [k, v] of Object.entries(c)) {
    if (k === "uniqueItems") {
      if (v) out.push("unique items");
      continue;
    }
    out.push(`${label[k] ?? k} ${typeof v === "string" ? v : JSON.stringify(v)}`);
  }
  return out;
}

function Row({ name, required, hideRequired, tree, service, compact, depth, last }: { name: string; required: boolean; hideRequired?: boolean; tree: SchemaTree; service: string; compact?: boolean; depth: number; last: boolean }) {
  const t = resolve(tree);
  const expandable = hasChildren(t) && !t.recursive;
  const [open, setOpen] = useState(false);
  const enumValues = t.enum ?? [];
  const constraints = constraintText(t);
  return (
    <div className={last ? `${styles.row} ${styles.last}` : styles.row}>
      <div className={styles.k}>
        <span className={`mono ${styles.name}`}>{name}</span>
        {!hideRequired && (required ? <span className={styles.req}>required</span> : <span className={styles.opt}>optional</span>)}
        {t.deprecated && <span className={styles.deprecated}>deprecated</span>}
      </div>
      <div className={styles.v}>
        <TypeLine tree={t} service={service} />
        {!compact && (t.description ? <span className={styles.d}>{t.description}</span> : <span className={`${styles.d} muted`}>No description</span>)}
        {(enumValues.length > 0 || t.const !== undefined) && (
          <div className={styles.chips}>
            {t.const !== undefined && <span className={`mono ${styles.chip}`}>const {JSON.stringify(t.const)}</span>}
            {enumValues.map((e, i) => (
              <span key={i} className={`mono ${styles.chip}`}>
                {JSON.stringify(e)}
              </span>
            ))}
          </div>
        )}
        {(constraints.length > 0 || t.default !== undefined || t.goType) && !compact && (
          <span className={styles.meta}>
            {[...constraints, ...(t.default !== undefined ? [`default ${JSON.stringify(t.default)}`] : [])].join(" · ")}
            {t.goType && (
              <>
                {constraints.length > 0 || t.default !== undefined ? " · " : ""}Go <span className="mono">{t.goType}</span>
              </>
            )}
          </span>
        )}
        {expandable && (
          <button type="button" className={styles.toggle} aria-expanded={open} onClick={() => setOpen(!open)}>
            <ChevronIcon size={12} className={open ? undefined : styles.closedIcon} />
            {open ? "Hide" : "Show"} {kindOf(t) === "json" ? "options" : "properties"}
          </button>
        )}
        {expandable && open && <Children tree={t} service={service} compact={compact} depth={depth} />}
      </div>
    </div>
  );
}
