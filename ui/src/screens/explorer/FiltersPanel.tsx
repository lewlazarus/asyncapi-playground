import type { Catalog, Graph } from "../../api/types";
import { operationCount, serviceStats, type ActionFilter, type Selection } from "./model";
import styles from "./Explorer.module.css";

interface Props {
  catalog: Catalog;
  graph: Graph;
  hiddenServices: Set<string>;
  hiddenActions: Set<ActionFilter>;
  onToggleService: (name: string) => void;
  onToggleAction: (a: ActionFilter) => void;
  selection: Selection;
  onPickSubject: (id: string) => void;
}

const actions: { id: ActionFilter; label: string; cls: string }[] = [
  { id: "send", label: "send", cls: styles.chipSend },
  { id: "receive", label: "receive", cls: styles.chipRecv },
  { id: "reply", label: "request / reply", cls: styles.chipReq },
];

export function FiltersPanel({ catalog, graph, hiddenServices, hiddenActions, onToggleService, onToggleAction, selection, onPickSubject }: Props) {
  const stats = serviceStats(graph);
  const services = graph.nodes.filter((n) => n.kind === "service");
  const subjects = graph.nodes.filter((n) => n.kind === "subject");
  const docs = catalog.services.filter((s) => s.loaded).map((s) => s.document.path);
  return (
    <aside aria-label="Filters" className={styles.filters}>
      <section className={styles.filterGroup}>
        <h2 className="eyebrow">Services</h2>
        {services.map((n) => {
          const name = n.service!.name;
          const ops = stats.get(name)?.operations ?? 0;
          return (
            <label key={n.id} className={styles.svcFilter}>
              <input type="checkbox" checked={!hiddenServices.has(name)} onChange={() => onToggleService(name)} />
              <span className={styles.svcFilterName}>{n.label}</span>
              <span className="muted">
                {ops} {ops === 1 ? "op" : "ops"}
              </span>
            </label>
          );
        })}
      </section>
      <section className={styles.filterGroup}>
        <h2 className="eyebrow">Action</h2>
        <div className={styles.chips}>
          {actions.map((a) => (
            <button key={a.id} type="button" aria-pressed={!hiddenActions.has(a.id)} className={`${styles.chip} ${a.cls}`} onClick={() => onToggleAction(a.id)}>
              {a.label}
            </button>
          ))}
        </div>
      </section>
      <section className={styles.filterGroup}>
        <h2 className="eyebrow">Subjects</h2>
        <div className={styles.subjectList}>
          {subjects.map((n) => {
            const s = n.subject!;
            return (
              <button
                key={n.id}
                type="button"
                className={`mono ${styles.subjectItem}`}
                aria-current={selection?.kind === "node" && selection.id === n.id ? "true" : undefined}
                onClick={() => onPickSubject(n.id)}
              >
                <span className={styles.subjectName}>{s.address}</span>
                {s.wildcard && <span className={styles.patternTag}>pattern</span>}
                {s.warnings.length > 0 && <span className={styles.warnDot} role="img" aria-label="warning" title={s.warnings.map((w) => w.message).join("\n")} />}
              </button>
            );
          })}
        </div>
      </section>
      <div className={styles.filterFoot}>
        {services.length} {services.length === 1 ? "service" : "services"} · {subjects.length} {subjects.length === 1 ? "subject" : "subjects"} · {operationCount(graph)} operations
        <br />
        Declared in {docs.map((d, i) => (
          <span key={d}>
            {i > 0 && ", "}
            <span className="mono">{d}</span>
          </span>
        ))}
      </div>
    </aside>
  );
}
