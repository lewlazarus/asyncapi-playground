import { createContext, useContext, useEffect, useId, useState } from "react";
import type { SchemaTree } from "../api/types";
import { ChevronIcon, CloseIcon, PlusIcon } from "../components/icons";
import { errorsUnder, isNullable, kindOf, pointer, refName, resolve, setIn, typeChip, type Json } from "./model";
import styles from "./FormEditor.module.css";

// Expansion lets "Expand all / Collapse all" reach every group.
interface Expansion {
  open: boolean;
  generation: number;
}
const ExpansionContext = createContext<Expansion>({ open: true, generation: 0 });
const ErrorsContext = createContext<Map<string, string[]>>(new Map());

// fieldId is the DOM id of a field's input, so the validation list can
// move focus to it.
export function fieldId(ptr: string): string {
  return "field" + ptr.replace(/[^A-Za-z0-9_-]/g, (c) => `_${c.charCodeAt(0).toString(16)}`);
}

interface Props {
  schema: SchemaTree;
  value: Json | undefined;
  onChange: (v: Json | undefined) => void;
  errors: Map<string, string[]>;
  expansion: Expansion;
  readOnly?: boolean;
}

export function FormEditor({ schema, value, onChange, errors, expansion, readOnly }: Props) {
  const root = resolve(schema);
  // Clearing the whole payload leaves the empty value of its type, so a
  // payload that is a single string or number does not turn into an object.
  const set = (path: (string | number)[], v: Json | undefined) => onChange(setIn(value, path, v) ?? emptyFor(root));
  return (
    <ExpansionContext.Provider value={expansion}>
      <ErrorsContext.Provider value={errors}>
        <fieldset className={styles.root} disabled={readOnly}>
          {kindOf(root) === "object" ? (
            <Fields tree={root} value={value} path={[]} set={set} layout="stack" />
          ) : (
            <Field name="payload" tree={root} required value={value} path={[]} set={set} />
          )}
        </fieldset>
      </ErrorsContext.Provider>
    </ExpansionContext.Provider>
  );
}

type Setter = (path: (string | number)[], v: Json | undefined) => void;

function asObject(v: Json | undefined): { [k: string]: Json } | undefined {
  return v && typeof v === "object" && !Array.isArray(v) ? v : undefined;
}

// Fields lays out an object's properties: scalars in a grid, groups below.
function Fields({ tree, value, path, set, layout }: { tree: SchemaTree; value: Json | undefined; path: (string | number)[]; set: Setter; layout: "stack" | "grid" }) {
  const obj = asObject(value);
  const props = tree.properties ?? [];
  const isGroup = (s: SchemaTree) => ["object", "array", "map", "json"].includes(kindOf(s));
  const scalars = props.filter((p) => !isGroup(p.schema));
  const groups = props.filter((p) => isGroup(p.schema));
  const render = (p: (typeof props)[number]) => (
    <Field key={p.name} name={p.name} tree={p.schema} required={!!p.required} value={obj?.[p.name]} path={[...path, p.name]} set={set} />
  );
  if (layout === "stack") {
    // Top level keeps document order, grouping runs of scalars into grids.
    const out: React.ReactNode[] = [];
    let run: typeof props = [];
    const flush = () => {
      if (run.length) out.push(<div key={`g${out.length}`} className={styles.grid}>{run.map(render)}</div>);
      run = [];
    };
    for (const p of props) {
      if (isGroup(p.schema)) {
        flush();
        out.push(render(p));
      } else run.push(p);
    }
    flush();
    return <div className={styles.stack}>{out}</div>;
  }
  return (
    <div className={styles.stack}>
      {scalars.length > 0 && <div className={styles.grid}>{scalars.map(render)}</div>}
      {groups.map(render)}
    </div>
  );
}

interface FieldProps {
  name: string;
  tree: SchemaTree;
  required: boolean;
  value: Json | undefined;
  path: (string | number)[];
  set: Setter;
  // parentLabel prefixes a nested group's name, e.g. "customer.".
  parentLabel?: string;
  // inCard renders nested objects as a fieldset rather than a collapsible group.
  inCard?: boolean;
}

function Field(p: FieldProps) {
  const tree = resolve(p.tree);
  switch (kindOf(tree)) {
    case "object":
      return p.inCard ? <ObjectFieldset {...p} tree={tree} /> : <ObjectGroup {...p} tree={tree} />;
    case "array":
      return <ArrayGroup {...p} tree={tree} />;
    case "map":
      return <MapField {...p} tree={tree} />;
    case "json":
      return <JsonField {...p} tree={tree} />;
    default:
      return <ScalarField {...p} tree={tree} />;
  }
}

function FieldHead({ name, tree, required, htmlFor }: { name: string; tree: SchemaTree; required: boolean; htmlFor?: string }) {
  const chip = typeChip(tree);
  const Tag = htmlFor ? "label" : "span";
  return (
    <Tag className={styles.head} htmlFor={htmlFor}>
      <span className={`mono ${styles.name}`}>{name}</span>
      {required ? (
        <span className="rq" aria-label="required">
          *
        </span>
      ) : (
        <span className={styles.optional}>optional</span>
      )}
      <span className={chip.named ? "chip-to" : "chip-ty"}>{chip.text}</span>
    </Tag>
  );
}

function Messages({ ptr, description }: { ptr: string; description?: string }) {
  const errs = useContext(ErrorsContext).get(ptr) ?? [];
  return (
    <>
      {errs.map((m, i) => (
        <span key={i} className={styles.error}>
          {m}
        </span>
      ))}
      {description && <span className={styles.description}>{description}</span>}
    </>
  );
}

function useGroupOpen(initial = true): [boolean, (v: boolean) => void] {
  const exp = useContext(ExpansionContext);
  const [open, setOpen] = useState(initial);
  useEffect(() => {
    if (exp.generation > 0) setOpen(exp.open);
  }, [exp.generation, exp.open]);
  return [open, setOpen];
}

function ErrorCount({ ptr }: { ptr: string }) {
  const n = errorsUnder(useContext(ErrorsContext), ptr);
  if (n === 0) return null;
  return <span className={styles.groupErrors}>{n === 1 ? "1 error" : `${n} errors`}</span>;
}

function GroupHead({ open, onToggle, label, parentLabel, required, tree, ptr, extra }: { open: boolean; onToggle: () => void; label: string; parentLabel?: string; required: boolean; tree: SchemaTree; ptr: string; extra?: React.ReactNode }) {
  const chip = typeChip(tree);
  return (
    <button type="button" aria-expanded={open} onClick={onToggle} className={styles.groupHead}>
      <ChevronIcon size={14} className={open ? styles.chevron : `${styles.chevron} ${styles.closed}`} />
      <span className="mono">
        {parentLabel && <span className={styles.parent}>{parentLabel}</span>}
        <span className={styles.name}>{label}</span>
      </span>
      {required ? <span className="rq">*</span> : <span className={styles.optional}>optional</span>}
      <span className={chip.named ? "chip-to" : "chip-ty"}>{chip.text}</span>
      <span className={styles.groupRight}>
        <ErrorCount ptr={ptr} />
        {extra}
      </span>
    </button>
  );
}

function ObjectGroup({ name, tree, required, value, path, set, parentLabel }: FieldProps) {
  const [open, setOpen] = useGroupOpen();
  const ptr = pointer(path);
  const nested = path.length > 1 || !!parentLabel;
  return (
    <div className={nested ? `${styles.group} ${styles.nested}` : styles.group}>
      <GroupHead open={open} onToggle={() => setOpen(!open)} label={name} parentLabel={parentLabel} required={required} tree={tree} ptr={ptr} />
      {open && (
        <div className={styles.groupBody}>
          <Messages ptr={ptr} description={tree.description} />
          <FieldsWithParent tree={tree} value={value} path={path} set={set} parent={`${parentLabel ?? ""}${name}.`} />
        </div>
      )}
    </div>
  );
}

// FieldsWithParent is Fields where nested groups show their parent's name.
function FieldsWithParent({ tree, value, path, set, parent, inCard }: { tree: SchemaTree; value: Json | undefined; path: (string | number)[]; set: Setter; parent?: string; inCard?: boolean }) {
  const obj = asObject(value);
  const props = tree.properties ?? [];
  const isGroup = (s: SchemaTree) => ["object", "array", "map", "json"].includes(kindOf(s));
  const scalars = props.filter((p) => !isGroup(p.schema));
  const groups = props.filter((p) => isGroup(p.schema));
  return (
    <div className={styles.stack}>
      {scalars.length > 0 && (
        <div className={styles.grid}>
          {scalars.map((p) => (
            <Field key={p.name} name={p.name} tree={p.schema} required={!!p.required} value={obj?.[p.name]} path={[...path, p.name]} set={set} />
          ))}
        </div>
      )}
      {groups.map((p) => (
        <Field key={p.name} name={p.name} tree={p.schema} required={!!p.required} value={obj?.[p.name]} path={[...path, p.name]} set={set} parentLabel={parent} inCard={inCard} />
      ))}
    </div>
  );
}

function ObjectFieldset({ name, tree, required, value, path, set }: FieldProps) {
  const chip = typeChip(tree);
  return (
    <fieldset className={styles.fieldset}>
      <legend className={styles.legend}>
        <span className={`mono ${styles.name}`}>{name}</span>
        {required ? <span className="rq">*</span> : <span className={styles.optional}>optional</span>}
        <span className={chip.named ? "chip-to" : "chip-ty"}>{chip.text}</span>
      </legend>
      <Messages ptr={pointer(path)} description={tree.description} />
      <FieldsWithParent tree={tree} value={value} path={path} set={set} inCard />
    </fieldset>
  );
}

function emptyFor(t: SchemaTree): Json {
  switch (kindOf(t)) {
    case "object":
    case "map":
      return {};
    case "array":
      return [];
    case "boolean":
      return false;
    default:
      return "";
  }
}

function summary(v: Json): string {
  if (v && typeof v === "object" && !Array.isArray(v)) {
    const parts: string[] = [];
    const walk = (x: Json) => {
      if (parts.length >= 4) return;
      if (x && typeof x === "object") Object.values(x).forEach(walk);
      else if (x !== null && x !== "") parts.push(String(x));
    };
    walk(v);
    return parts.join(" · ");
  }
  return JSON.stringify(v);
}

function ArrayGroup({ name, tree, required, value, path, set, parentLabel }: FieldProps) {
  const [open, setOpen] = useGroupOpen();
  const items = Array.isArray(value) ? value : [];
  const itemTree = resolve(tree.items!);
  const itemKind = kindOf(itemTree);
  const itemName = refName(itemTree) ?? (itemKind === "object" ? "item" : itemKind);
  const ptr = pointer(path);
  const add = () => set(path, [...items, itemKind === "object" ? {} : emptyFor(itemTree)]);
  return (
    <div className={styles.group}>
      <GroupHead
        open={open}
        onToggle={() => setOpen(!open)}
        label={name}
        parentLabel={parentLabel}
        required={required}
        tree={tree}
        ptr={ptr}
        extra={<span className="muted">{items.length === 1 ? "1 item" : `${items.length} items`}</span>}
      />
      {open && (
        <div className={styles.groupBody}>
          <Messages ptr={ptr} description={tree.description} />
          {itemKind === "object"
            ? items.map((item, i) => <ItemCard key={i} label={`${name}[${i}]`} typeName={itemName} tree={itemTree} value={item} path={[...path, i]} set={set} />)
            : items.map((item, i) => (
                <div key={i} className={styles.row}>
                  <ScalarInput tree={itemTree} value={item} path={[...path, i]} set={set} label={`${name}[${i}]`} />
                  <button type="button" className="icon-button" aria-label={`Remove ${name}[${i}]`} onClick={() => set([...path, i], undefined)}>
                    <CloseIcon size={14} />
                  </button>
                </div>
              ))}
          <button type="button" className={styles.addItem} onClick={add}>
            <PlusIcon size={14} />
            Add {itemName}
          </button>
        </div>
      )}
    </div>
  );
}

function ItemCard({ label, typeName, tree, value, path, set }: { label: string; typeName: string; tree: SchemaTree; value: Json; path: (string | number)[]; set: Setter }) {
  const [open, setOpen] = useGroupOpen();
  return (
    <div className={styles.card}>
      <div className={styles.cardHead}>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className={styles.cardToggle}>
          <ChevronIcon size={14} className={open ? styles.chevron : `${styles.chevron} ${styles.closed}`} />
          <span className={`mono ${styles.name}`}>{label}</span>
          <span className="muted">{open ? typeName : summary(value)}</span>
          <ErrorCount ptr={pointer(path)} />
        </button>
        <button type="button" className="icon-button small" aria-label={`Remove ${label}`} onClick={() => set(path, undefined)}>
          <CloseIcon size={13} />
        </button>
      </div>
      {open && (
        <div className={styles.cardBody}>
          <FieldsWithParent tree={tree} value={value} path={path} set={set} inCard />
        </div>
      )}
    </div>
  );
}

function same(a: Json | undefined, b: Json | undefined): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

// useDraft keeps what the user is typing while the field's value is still
// the one this input last produced. When the value changes from outside (a
// new starting point, an array item removed before this one) the draft is
// replaced by the new value.
function useDraft<T>(value: Json | undefined, show: (v: Json | undefined) => T): [T, (draft: T, produced: Json | undefined) => void] {
  const [s, setS] = useState(() => ({ draft: show(value), produced: value }));
  const update = (draft: T, produced: Json | undefined) => setS({ draft, produced });
  if (!same(s.produced, value)) {
    const next = { draft: show(value), produced: value };
    setS(next);
    return [next.draft, update];
  }
  return [s.draft, update];
}

interface MapRow {
  key: string;
  value: Json;
  // text is what was typed for a scalar value, kept so "1." stays as typed.
  text?: string;
}

function MapField({ name, tree, required, value, path, set }: FieldProps) {
  const valueTree = resolve(tree.additionalProperties!);
  const scalar = !["object", "array", "map", "json"].includes(kindOf(valueTree));
  const [rows, update] = useDraft<MapRow[]>(value, (v) => Object.entries(asObject(v) ?? {}).map(([key, x]) => ({ key, value: x })));
  const commit = (next: MapRow[]) => {
    const obj: { [k: string]: Json } = {};
    for (const r of next) if (r.key) obj[r.key] = r.value;
    const produced = next.length === 0 && !required ? undefined : obj;
    update(next, produced);
    set(path, produced);
  };
  const rowText = (r: MapRow) => r.text ?? (typeof r.value === "string" ? r.value : JSON.stringify(r.value));
  return (
    <div className={styles.field}>
      <FieldHead name={name} tree={tree} required={required} />
      {rows.map((r, i) => (
        <div key={i} className={styles.mapRow}>
          <label>
            <span className="sr-only">Key</span>
            <input className="in mono" value={r.key} onChange={(e) => commit(rows.map((x, j) => (j === i ? { ...x, key: e.target.value } : x)))} />
          </label>
          <label>
            <span className="sr-only">Value</span>
            {scalar ? (
              <input
                className="in mono"
                value={rowText(r)}
                onChange={(e) => commit(rows.map((x, j) => (j === i ? { ...x, text: e.target.value, value: parseScalar(valueTree, e.target.value) ?? "" } : x)))}
              />
            ) : (
              <InlineJson value={r.value} onChange={(v) => commit(rows.map((x, j) => (j === i ? { ...x, value: v ?? null } : x)))} label={`${name} value`} />
            )}
          </label>
          <button type="button" className="icon-button" aria-label="Remove entry" onClick={() => commit(rows.filter((_, j) => j !== i))}>
            <CloseIcon size={14} />
          </button>
        </div>
      ))}
      <button type="button" className={`link-button ${styles.addEntry}`} onClick={() => update([...rows, { key: "", value: emptyFor(valueTree) }], value)}>
        + Add entry
      </button>
      <Messages ptr={pointer(path)} description={tree.description} />
    </div>
  );
}

function InlineJson({ value, onChange, label, id }: { value: Json | undefined; onChange: (v: Json | undefined) => void; label: string; id?: string }) {
  const [text, update] = useDraft(value, (v) => (v === undefined ? "" : JSON.stringify(v)));
  let bad = false;
  if (text.trim() !== "") {
    try {
      JSON.parse(text);
    } catch {
      bad = true;
    }
  }
  return (
    <>
      <textarea
        id={id}
        aria-label={label}
        className={`mono ${styles.json}`}
        rows={Math.min(8, Math.max(1, text.split("\n").length))}
        value={text}
        aria-invalid={bad || undefined}
        onChange={(e) => {
          const t = e.target.value;
          if (t.trim() === "") {
            update(t, undefined);
            onChange(undefined);
            return;
          }
          try {
            const v = JSON.parse(t) as Json;
            update(t, v);
            onChange(v);
          } catch {
            // Keep the last valid value in the payload until the text parses.
            update(t, value);
          }
        }}
      />
      {bad && <span className={styles.error}>Not valid JSON yet; the payload keeps the last valid value.</span>}
    </>
  );
}

function JsonField({ name, tree, required, value, path, set }: FieldProps) {
  const id = fieldId(pointer(path));
  return (
    <div className={styles.field}>
      <FieldHead name={name} tree={tree} required={required} htmlFor={id} />
      <InlineJson id={id} value={value} onChange={(v) => set(path, v)} label={name} />
      <span className={styles.description}>The form cannot express this schema, so this field is edited as JSON.</span>
      <Messages ptr={pointer(path)} description={tree.description} />
    </div>
  );
}

// parseScalar turns typed text into the field's JSON value. Empty text means
// "not set". Text that is not a valid number is kept as a string so the
// server reports it.
function parseScalar(t: SchemaTree, text: string): Json | undefined {
  if (text === "") return undefined;
  const k = kindOf(t);
  if (k === "integer" || k === "number") {
    const n = Number(text);
    return text.trim() !== "" && Number.isFinite(n) ? n : text;
  }
  return text;
}

function ScalarInput({ tree, value, path, set, label, id, disabled }: { tree: SchemaTree; value: Json | undefined; path: (string | number)[]; set: Setter; label?: string; id?: string; disabled?: boolean }) {
  const kind = kindOf(tree);
  const invalid = (useContext(ErrorsContext).get(pointer(path))?.length ?? 0) > 0;
  const common = { id, "aria-label": label, "aria-invalid": invalid || undefined, disabled };
  if (kind === "boolean") {
    return <input type="checkbox" className="check" checked={value === true} onChange={(e) => set(path, e.target.checked)} {...common} />;
  }
  if (kind === "enum") {
    const options = tree.enum ?? [];
    const idx = options.findIndex((o) => JSON.stringify(o) === JSON.stringify(value));
    return (
      <select className="in" value={idx < 0 ? "" : String(idx)} onChange={(e) => set(path, e.target.value === "" ? undefined : (options[Number(e.target.value)] as Json))} {...common}>
        <option value="">{value === undefined ? "Not set" : idx < 0 ? `${JSON.stringify(value)} (not in enum)` : "Not set"}</option>
        {options.map((o, i) => (
          <option key={i} value={String(i)}>
            {typeof o === "string" ? o : JSON.stringify(o)}
          </option>
        ))}
      </select>
    );
  }
  return <TextInput tree={tree} value={value} path={path} set={set} common={common} disabled={disabled} />;
}

// TextInput edits strings and numbers. Numbers keep the typed text, so a
// half-typed "19." is not turned into 19 while typing.
function TextInput({ tree, value, path, set, common, disabled }: { tree: SchemaTree; value: Json | undefined; path: (string | number)[]; set: Setter; common: object; disabled?: boolean }) {
  const kind = kindOf(tree);
  const [text, update] = useDraft(value, (v) => (v === undefined || v === null ? "" : typeof v === "string" ? v : JSON.stringify(v)));
  const mono = kind !== "string" || !!tree.format || tree.ref !== undefined;
  return (
    <input
      className={mono ? "in mono" : "in"}
      inputMode={kind === "integer" ? "numeric" : kind === "number" ? "decimal" : undefined}
      value={text}
      placeholder={disabled ? "null" : tree.examples?.[0] !== undefined ? `e.g. ${String(tree.examples[0])}` : "Not set (left out)"}
      onChange={(e) => {
        const v = parseScalar(tree, e.target.value);
        update(e.target.value, v);
        set(path, v);
      }}
      {...common}
    />
  );
}

function ScalarField({ name, tree, required, value, path, set }: FieldProps) {
  const ptr = pointer(path);
  const id = fieldId(ptr);
  const nullToggle = required && isNullable(tree);
  const isNull = value === null;
  const nullId = useId();
  if (kindOf(tree) === "boolean") {
    const chip = typeChip(tree);
    return (
      <div className={styles.field}>
        <label className={styles.boolean} htmlFor={id}>
          <ScalarInput tree={tree} value={value} path={path} set={set} id={id} />
          <span className={`mono ${styles.name}`}>{name}</span>
          {required && <span className="rq">*</span>}
          <span className={chip.named ? "chip-to" : "chip-ty"}>{chip.text}</span>
        </label>
        <Messages ptr={ptr} description={tree.description} />
      </div>
    );
  }
  return (
    <div className={styles.field}>
      <FieldHead name={name} tree={tree} required={required} htmlFor={id} />
      {nullToggle ? (
        <div className={styles.nullRow}>
          <ScalarInput tree={tree} value={value} path={path} set={set} id={id} disabled={isNull} />
          <label className={styles.nullToggle} htmlFor={nullId}>
            <input id={nullId} type="checkbox" className="check" checked={isNull} onChange={(e) => set(path, e.target.checked ? null : undefined)} />
            null
          </label>
        </div>
      ) : (
        <ScalarInput tree={tree} value={value} path={path} set={set} id={id} />
      )}
      <Messages ptr={ptr} description={tree.description} />
      {nullToggle && isNull && (
        <span className={styles.description}>
          Required but may be null; sent as <span className="mono">"{name}": null</span>.
        </span>
      )}
    </div>
  );
}
