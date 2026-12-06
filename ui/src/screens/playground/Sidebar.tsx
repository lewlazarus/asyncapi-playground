import { useState } from "react";
import type { Badge, Catalog } from "../../api/types";
import { FilterIcon } from "../../components/icons";
import { routeHref } from "../../router";
import styles from "./Sidebar.module.css";

const badgeCode: Record<Badge, string> = {
  publish: "PUB",
  jetstream: "JS",
  request: "REQ",
  disabled: "OFF",
};

export function Sidebar({ catalog, selected }: { catalog: Catalog; selected?: string }) {
  const [filter, setFilter] = useState("");
  const q = filter.trim().toLowerCase();

  return (
    <nav aria-label="Operations" className={styles.sidebar}>
      <label className={styles.filter}>
        <span className="sr-only">Filter operations</span>
        <FilterIcon size={14} className={styles.filterIcon} />
        <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filter" />
      </label>
      {catalog.services.map((svc) => {
        const targets = catalog.targets.filter(
          (t) =>
            t.service === svc.name &&
            (!q || t.operationId.toLowerCase().includes(q) || t.address.toLowerCase().includes(q)),
        );
        if (q && targets.length === 0) return null;
        return (
          <section key={svc.name} className={svc.loaded ? styles.service : `${styles.service} ${styles.failed}`}>
            <h2 className={styles.serviceHead}>
              <span className="eyebrow">{svc.title || svc.name}</span>
              {svc.version && <span className={styles.version}>{svc.version}</span>}
            </h2>
            {!svc.loaded && (
              <p className={styles.failNote}>
                Failed to load{svc.diagnostics[0] && <>: {svc.diagnostics[0].message}</>}
              </p>
            )}
            {targets.map((t) => (
              <a
                key={t.ref}
                href={routeHref({ screen: "playground", ref: t.ref })}
                className={styles.target}
                aria-current={t.ref === selected ? "page" : undefined}
                title={t.disabled ? t.disabledReason : undefined}
              >
                <span className={`${styles.badge} ${styles[t.badge]}`} title={t.badge}>
                  {badgeCode[t.badge]}
                </span>{" "}
                <span className={styles.names}>
                  <span className={`mono ${styles.opId}`}>{t.operationId}</span>
                  <span className={`mono ${styles.subject}`}>{t.address}</span>
                </span>
              </a>
            ))}
          </section>
        );
      })}
      <p className={styles.legend}>Badge = default mode from the document: PUB publish, JS JetStream, REQ request.</p>
    </nav>
  );
}
