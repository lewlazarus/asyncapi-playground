import { api } from "../../api/client";
import type { Catalog, Graph, GraphEdge, GraphNode } from "../../api/types";
import { SchemaView } from "../../components/SchemaView";
import { routeHref } from "../../router";
import { useLoad } from "../../useLoad";
import type { Selection } from "./model";
import styles from "./Explorer.module.css";

interface Props {
  graph: Graph;
  catalog: Catalog;
  selection: Selection;
  onSelect: (s: Selection) => void;
}

function splitRef(ref: string): [string, string] {
  const i = ref.indexOf(".");
  return [ref.slice(0, i), ref.slice(i + 1)];
}

function serviceTitle(g: Graph, name?: string): string {
  return g.nodes.find((n) => n.id === `service:${name}`)?.label ?? name ?? "";
}

export function Details({ graph, catalog, selection, onSelect }: Props) {
  let body: React.ReactNode;
  if (!selection) {
    body = (
      <p className={styles.hint}>
        Select a subject, a service or an arrow to see who publishes and subscribes, the messages, and any warnings.
      </p>
    );
  } else if (selection.kind === "edge") {
    const e = graph.edges.find((x) => x.id === selection.id);
    body = e ? <EdgeDetails graph={graph} edge={e} onSelect={onSelect} /> : null;
  } else {
    const n = graph.nodes.find((x) => x.id === selection.id);
    if (!n) body = <p className={styles.hint}>This subject is not in the loaded documents.</p>;
    else if (n.kind === "subject") body = <SubjectDetails graph={graph} node={n} onSelect={onSelect} />;
    else body = <ServiceDetails graph={graph} catalog={catalog} node={n} onSelect={onSelect} />;
  }
  return (
    <aside aria-label="Selection details" className={styles.details}>
      {body}
    </aside>
  );
}

function OpCard({ graph, e, onSelect, extra }: { graph: Graph; e: GraphEdge; onSelect: (s: Selection) => void; extra?: string }) {
  const [, opId] = splitRef(e.operation ?? "");
  return (
    <button type="button" className={styles.opCard} onClick={() => onSelect({ kind: "edge", id: e.id })}>
      <span className={e.action === "send" ? styles.snd : styles.rcv}>{e.action}</span>{" "}
      <span className={styles.opText}>
        <span className={styles.opService}>{serviceTitle(graph, e.service)}</span>{" "}
        <span className={`mono ${styles.opId}`}>
          {opId}
          {e.queue && ` · queue ${e.queue}`}
          {e.style === "dashed" && " · request / reply"}
          {extra && ` · ${extra}`}
        </span>
      </span>
    </button>
  );
}

function MessageSchema({ service, serviceLabel, operation, name }: { service: string; serviceLabel: string; operation: string; name: string }) {
  const op = useLoad(`${service}|${operation}`, () => api.operation(service, operation));
  const m = op.data?.messages.find((x) => x.name === name);
  return (
    <section className={styles.detailSection}>
      <div className={styles.msgHead}>
        <h3 className={styles.h3}>Message</h3>
        <a className="mono" href={m ? routeHref({ screen: "reference", service, kind: "messages", id: m.key }) : undefined}>
          {name}
        </a>
        <span className={styles.msgMeta}>
          {serviceLabel}
          {m && ` · ${m.contentType}`}
        </span>
      </div>
      {op.error && <span className={styles.hint}>{op.error}</span>}
      {m?.payload && (
        <div className={styles.compactSchema}>
          <SchemaView tree={m.payload} service={service} compact />
        </div>
      )}
    </section>
  );
}

function Actions({ refs }: { refs: string[] }) {
  if (refs.length === 0) return null;
  if (refs.length === 1) {
    const [svc, opId] = splitRef(refs[0]);
    return (
      <div className={styles.actions}>
        <a className={styles.primary} href={routeHref({ screen: "playground", ref: refs[0] })}>
          Try it
        </a>
        <a className={styles.secondary} href={routeHref({ screen: "reference", service: svc, kind: "operations", id: opId })}>
          View in Reference
        </a>
      </div>
    );
  }
  return (
    <section className={styles.detailSection}>
      <h3 className={styles.h3}>Try in Playground</h3>
      {refs.map((r) => {
        const [svc, opId] = splitRef(r);
        return (
          <div key={r} className={styles.pickRow}>
            <a className="mono" href={routeHref({ screen: "playground", ref: r })}>
              {r}
            </a>
            <a className={styles.refSmall} href={routeHref({ screen: "reference", service: svc, kind: "operations", id: opId })}>
              Reference
            </a>
          </div>
        );
      })}
    </section>
  );
}

function SubjectDetails({ graph, node, onSelect }: { graph: Graph; node: GraphNode; onSelect: (s: Selection) => void }) {
  const s = node.subject!;
  const ops = graph.edges.filter((e) => e.kind !== "pattern" && (e.source === node.id || e.target === node.id));
  const publishers = ops.filter((e) => e.kind === "publishes");
  const subscribers = ops.filter((e) => e.kind === "subscribes");
  // Patterns this subject matches, and the services subscribed to them.
  const patterns = graph.edges.filter((e) => e.kind === "pattern" && e.source === node.id);
  const patternSubs = patterns.flatMap((p) => graph.edges.filter((e) => e.kind === "subscribes" && e.source === p.target).map((e) => ({ e, pattern: p.target.slice("subject:".length) })));
  // For a pattern subject: the concrete subjects it matches.
  const matched = graph.edges.filter((e) => e.kind === "pattern" && e.target === node.id).map((e) => e.source);
  const messages = s.messages.filter((m, i) => s.messages.findIndex((x) => x.service === m.service && x.name === m.name) === i);
  const brokers = s.warnings.find((w) => w.kind === "different-brokers");
  const mismatch = s.warnings.find((w) => w.kind === "schema-mismatch");
  return (
    <>
      <div className={styles.detailHead}>
        <span className={styles.kicker}>{s.wildcard ? "Subject pattern" : "Subject"}</span>
        <h2 className={`mono ${styles.detailTitle}`}>{s.address}</h2>
        {s.hosts.length > 0 && !brokers && (
          <span className={styles.hint}>
            Server <span className="mono">{s.hosts.join(", ")}</span>
          </span>
        )}
      </div>
      {s.warnings.length > 0 && (
        // Keyed by subject so each newly selected subject starts collapsed.
        <details key={node.id} className={styles.warnings}>
          <summary className={styles.warningsSummary}>
            <span className={styles.warnDot} aria-hidden="true" />
            Warnings
            <span className={styles.warningsCount}>{s.warnings.length}</span>
          </summary>
          <div className={styles.warningsBody}>
          {brokers && (
            <div className={styles.warning}>
              <span className={styles.warningTitle}>May be different brokers</span>
              <span>The services on this subject name different server hosts, so they may not talk to each other.</span>
              {brokers.hosts?.map((h) => (
                <span key={h.service}>
                  {serviceTitle(graph, h.service)}: <span className="mono">{h.hosts.join(", ") || "no servers"}</span>
                </span>
              ))}
            </div>
          )}
          {mismatch && (
            <div className={styles.warning}>
              <span className={styles.warningTitle}>Schema differs between services</span>
              {mismatch.mismatches?.map((m, i) => (
                <span key={i}>
                  <span className="mono">{m.a}</span> ({m.messageA}) and <span className="mono">{m.b}</span> ({m.messageB}) differ on{" "}
                  {m.properties.map((p, j) => (
                    <span key={p}>
                      {j > 0 && ", "}
                      <span className="mono">{p}</span>
                    </span>
                  ))}
                  .
                </span>
              ))}
              <span>One of the documents may be out of date; regenerate it with asyncapi-gen.</span>
            </div>
          )}
          </div>
        </details>
      )}
      {!s.wildcard && (
        <section className={styles.detailSection}>
          <h3 className={styles.h3}>Publishers</h3>
          {publishers.length === 0 && <span className={styles.hint}>No loaded service publishes this subject.</span>}
          {publishers.map((e) => (
            <OpCard key={e.id} graph={graph} e={e} onSelect={onSelect} />
          ))}
        </section>
      )}
      <section className={styles.detailSection}>
        <h3 className={styles.h3}>Subscribers</h3>
        {subscribers.length === 0 && <span className={styles.hint}>No loaded service subscribes to this subject directly.</span>}
        {subscribers.map((e) => (
          <OpCard key={e.id} graph={graph} e={e} onSelect={onSelect} />
        ))}
        {!s.wildcard &&
          (patternSubs.length === 0 ? (
            <span className={styles.hint}>No wildcard subscriptions match this subject.</span>
          ) : (
            patternSubs.map(({ e, pattern }) => <OpCard key={e.id} graph={graph} e={e} onSelect={onSelect} extra={`via ${pattern}`} />)
          ))}
      </section>
      {s.wildcard && (
        <section className={styles.detailSection}>
          <h3 className={styles.h3}>Matches</h3>
          {matched.length === 0 && <span className={styles.hint}>No concrete subject in the loaded documents matches this pattern.</span>}
          {matched.map((id) => (
            <button key={id} type="button" className={`mono ${styles.linkish}`} onClick={() => onSelect({ kind: "node", id })}>
              {id.slice("subject:".length)}
            </button>
          ))}
        </section>
      )}
      {messages.map((m) => (
        <MessageSchema key={`${m.service}|${m.name}`} service={m.service} serviceLabel={serviceTitle(graph, m.service)} operation={m.operation} name={m.name} />
      ))}
      <Actions refs={ops.map((e) => e.operation!).filter(Boolean)} />
    </>
  );
}

function ServiceDetails({ graph, catalog, node, onSelect }: { graph: Graph; catalog: Catalog; node: GraphNode; onSelect: (s: Selection) => void }) {
  const sv = node.service!;
  const info = catalog.services.find((s) => s.name === sv.name);
  const ops = graph.edges.filter((e) => e.service === sv.name);
  return (
    <>
      <div className={styles.detailHead}>
        <span className={styles.kicker}>Service</span>
        <h2 className={styles.detailTitle}>{node.label}</h2>
        <span className={styles.hint}>
          {sv.version && `${sv.version} · `}
          {info && <span className="mono">{info.document.path}</span>}
        </span>
      </div>
      <section className={styles.detailSection}>
        <h3 className={styles.h3}>Operations</h3>
        {ops.map((e) => (
          <OpCard key={e.id} graph={graph} e={e} onSelect={onSelect} extra={(e.kind === "publishes" ? e.target : e.source).slice("subject:".length)} />
        ))}
      </section>
      <div className={styles.actions}>
        <a className={styles.secondary} href={routeHref({ screen: "reference", service: sv.name })}>
          View in Reference
        </a>
      </div>
    </>
  );
}

function EdgeDetails({ graph, edge, onSelect }: { graph: Graph; edge: GraphEdge; onSelect: (s: Selection) => void }) {
  if (edge.kind === "pattern") {
    const from = edge.source.slice("subject:".length);
    const to = edge.target.slice("subject:".length);
    return (
      <>
        <div className={styles.detailHead}>
          <span className={styles.kicker}>Pattern match</span>
          <h2 className={`mono ${styles.detailTitle}`}>{from}</h2>
          <span className={styles.hint}>
            matches the wildcard subscription <span className="mono">{to}</span>
          </span>
        </div>
        <div className={styles.actionsCol}>
          <button type="button" className={styles.linkish} onClick={() => onSelect({ kind: "node", id: edge.source })}>
            Show {from}
          </button>
          <button type="button" className={styles.linkish} onClick={() => onSelect({ kind: "node", id: edge.target })}>
            Show {to}
          </button>
        </div>
      </>
    );
  }
  return <OperationDetails graph={graph} edge={edge} onSelect={onSelect} />;
}

function OperationDetails({ graph, edge, onSelect }: { graph: Graph; edge: GraphEdge; onSelect: (s: Selection) => void }) {
  const [svc, opId] = splitRef(edge.operation!);
  const op = useLoad(edge.operation!, () => api.operation(svc, opId));
  const subjectId = edge.kind === "publishes" ? edge.target : edge.source;
  const o = op.data;
  return (
    <>
      <div className={styles.detailHead}>
        <span className={styles.kicker}>Operation</span>
        <h2 className={`mono ${styles.detailTitle}`}>{opId}</h2>
        <span className={styles.hint}>
          {serviceTitle(graph, svc)} · <span className={edge.action === "send" ? styles.snd : styles.rcv}>{edge.action}</span>{" "}
          <button type="button" className={`mono ${styles.linkish}`} onClick={() => onSelect({ kind: "node", id: subjectId })}>
            {subjectId.slice("subject:".length)}
          </button>
        </span>
      </div>
      {op.error && <span className={styles.hint}>{op.error}</span>}
      {o && (o.summary || o.description) && <p className={styles.para}>{o.description || o.summary}</p>}
      {o && (
        <dl className={styles.facts}>
          {o.queue && (
            <div>
              <dt>Queue group</dt>
              <dd className="mono">{o.queue}</dd>
            </div>
          )}
          {o.stream && (
            <div>
              <dt>JetStream stream</dt>
              <dd className="mono">{o.stream}</dd>
            </div>
          )}
          {o.reply && (
            <div>
              <dt>Reply</dt>
              <dd>{o.reply.messages.length ? o.reply.messages.map((m) => m.name).join(", ") : "not documented"}</dd>
            </div>
          )}
          {o.goSymbol && (
            <div>
              <dt>Go symbol</dt>
              <dd className="mono">{o.goSymbol}</dd>
            </div>
          )}
        </dl>
      )}
      {o?.messages.map((m) => (
        <section key={m.key} className={styles.detailSection}>
          <div className={styles.msgHead}>
            <h3 className={styles.h3}>Message</h3>
            <a className="mono" href={routeHref({ screen: "reference", service: svc, kind: "messages", id: m.key })}>
              {m.name}
            </a>
            <span className={styles.msgMeta}>{m.contentType}</span>
          </div>
          {m.payload && (
            <div className={styles.compactSchema}>
              <SchemaView tree={m.payload} service={svc} compact />
            </div>
          )}
        </section>
      ))}
      <Actions refs={o && o.target && !o.disabled ? [edge.operation!] : []} />
      {o && (!o.target || o.disabled) && (
        <div className={styles.actions}>
          <a className={styles.secondary} href={routeHref({ screen: "reference", service: svc, kind: "operations", id: opId })}>
            View in Reference
          </a>
        </div>
      )}
    </>
  );
}
