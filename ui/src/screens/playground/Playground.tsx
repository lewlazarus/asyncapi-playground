import type { Catalog } from "../../api/types";
import { Sidebar } from "./Sidebar";
import { TargetPanel } from "./TargetPanel";
import styles from "./Playground.module.css";

export function Playground({ catalog, selected }: { catalog: Catalog; selected?: string }) {
  const target = catalog.targets.find((t) => t.ref === selected);
  const svc = catalog.services.find((s) => s.name === target?.service);
  return (
    <div className={styles.layout}>
      <Sidebar catalog={catalog} selected={selected} />
      <main className={styles.main}>
        {selected ? (
          <TargetPanel key={selected} targetRef={selected} serviceTitle={svc?.title || svc?.name || selected.split(".")[0]} />
        ) : (
          <p className={styles.empty}>Choose an operation on the left to compose a message.</p>
        )}
      </main>
    </div>
  );
}
