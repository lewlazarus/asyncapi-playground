import { api } from "../../api/client";
import type { Catalog } from "../../api/types";
import { ChannelPage, Footer, MessagePage, OperationPage, Overview, SchemaPage, Servers } from "./Pages";
import { RefNav } from "./RefNav";
import { useLoad } from "../../useLoad";
import styles from "./Reference.module.css";

interface Props {
  catalog: Catalog;
  service?: string;
  kind?: string;
  id?: string;
}

export function Reference({ catalog, service: wanted, kind, id }: Props) {
  const service = wanted ?? catalog.services.find((s) => s.loaded)?.name ?? catalog.services[0]?.name;
  const svc = catalog.services.find((s) => s.name === service);
  const index = useLoad(`index|${service}`, () => api.reference(service!), !!svc?.loaded);

  if (!service) return <p className={styles.empty}>No services are loaded.</p>;

  let page: React.ReactNode = null;
  if (!svc) page = <p className={styles.errorText}>There is no service named {service}.</p>;
  else if (!svc.loaded)
    page = (
      <div className={styles.failed}>
        <h1 className={styles.h1}>{svc.title || svc.name}</h1>
        <p>This service's document failed to load:</p>
        <ul>
          {svc.diagnostics.map((d, i) => (
            <li key={i}>
              {d.code && <span className="mono">{d.code} </span>}
              {d.message}
            </li>
          ))}
        </ul>
      </div>
    );
  else if (index.error) page = <p className={styles.errorText}>{index.error}</p>;
  else if (!index.data) page = <p className="muted">Loading…</p>;
  else {
    const ix = index.data;
    const body =
      kind === "servers" ? (
        <Servers index={ix} />
      ) : kind === "operations" && id ? (
        <OperationPage key={id} index={ix} id={id} />
      ) : kind === "channels" && id ? (
        <ChannelPage key={id} index={ix} id={id} />
      ) : kind === "messages" && id ? (
        <MessagePage key={id} index={ix} id={id} />
      ) : kind === "schemas" && id ? (
        <SchemaPage key={id} index={ix} id={id} />
      ) : (
        <Overview index={ix} />
      );
    page = (
      <>
        {body}
        <Footer index={ix} />
      </>
    );
  }

  return (
    <div className={styles.layout}>
      <RefNav catalog={catalog} index={svc?.loaded ? index.data : undefined} service={service} kind={kind} id={id} />
      <main className={styles.main}>
        <div className={styles.content}>{page}</div>
      </main>
    </div>
  );
}
