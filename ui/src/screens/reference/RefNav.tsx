import type { Catalog, ReferenceIndex } from "../../api/types";
import { routeHref } from "../../router";
import styles from "./Reference.module.css";

interface Props {
  catalog: Catalog;
  index?: ReferenceIndex;
  service: string;
  kind?: string;
  id?: string;
}

export function RefNav({ catalog, index, service, kind, id }: Props) {
  const link = (k?: string, i?: string) => routeHref({ screen: "reference", service, kind: k, id: i });
  const current = (k?: string, i?: string) => (k === kind && i === id ? "page" : undefined);
  return (
    <nav aria-label="Reference" className={styles.nav}>
      <label className={styles.serviceSelect}>
        <span className="eyebrow">Service</span>
        <select
          className="in"
          value={service}
          onChange={(e) => {
            window.location.hash = routeHref({ screen: "reference", service: e.target.value });
          }}
        >
          {catalog.services.map((s) => (
            <option key={s.name} value={s.name} disabled={!s.loaded}>
              {s.title || s.name}
              {s.version ? ` · ${s.version}` : ""}
              {!s.loaded ? " (failed to load)" : ""}
            </option>
          ))}
        </select>
      </label>
      <div className={styles.navGroup}>
        <a href={link()} className={styles.navLink} aria-current={current()}>
          Overview
        </a>
        <a href={link("servers")} className={styles.navLink} aria-current={current("servers")}>
          Servers
        </a>
      </div>
      {index && (
        <>
          <div className={styles.navGroup}>
            <span className={`eyebrow ${styles.navHead}`}>Operations</span>
            {index.operations.map((o) => (
              <a key={o.id} href={link("operations", o.id)} className={styles.navLink} aria-current={current("operations", o.id)}>
                <span className={o.action === "send" ? styles.sendBadge : styles.recvBadge}>{o.action === "send" ? "SEND" : "RECV"}</span>{" "}
                <span className="mono">{o.id}</span>
              </a>
            ))}
          </div>
          <div className={styles.navGroup}>
            <span className={`eyebrow ${styles.navHead}`}>Channels</span>
            {index.channels.map((c) => (
              <a key={c.id} href={link("channels", c.id)} className={`mono ${styles.navLink}`} aria-current={current("channels", c.id)}>
                {c.id}
              </a>
            ))}
          </div>
          <div className={styles.navGroup}>
            <span className={`eyebrow ${styles.navHead}`}>Messages</span>
            {index.messages.map((m) => (
              <a key={m.key} href={link("messages", m.key)} className={`mono ${styles.navLink}`} aria-current={current("messages", m.key)}>
                {m.key}
              </a>
            ))}
          </div>
          <div className={styles.navGroup}>
            <span className={`eyebrow ${styles.navHead}`}>Schemas</span>
            {index.schemas.map((s) => (
              <a key={s.name} href={link("schemas", s.name)} className={`mono ${styles.navLink}`} aria-current={current("schemas", s.name)}>
                {s.name}
              </a>
            ))}
          </div>
        </>
      )}
    </nav>
  );
}
