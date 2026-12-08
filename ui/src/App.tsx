import { lazy, Suspense } from "react";
import { Header } from "./components/Header";
import { Playground } from "./screens/playground/Playground";
import { Reference } from "./screens/reference/Reference";
import { useRoute } from "./router";
import { useCatalog } from "./useCatalog";
import { CatalogVersion } from "./useLoad";
import styles from "./App.module.css";

// The Explorer brings the graph library and its styles, so it loads only when
// it is first opened.
const Explorer = lazy(() => import("./screens/explorer/Explorer").then((m) => ({ default: m.Explorer })));

export function App() {
  const route = useRoute();
  const { catalog, error, reloading, reloadProblems, reload } = useCatalog();

  return (
    <div className={route.screen === "explorer" ? `${styles.app} ${styles.fixed}` : styles.app}>
      <Header route={route} catalog={catalog} reloading={reloading} reloadProblems={reloadProblems} onReload={reload} />
      {error && <p className={styles.error}>Could not load the catalog: {error}</p>}
      {!error && !catalog && <p className={styles.note}>Loading…</p>}
      {catalog && (
        <CatalogVersion.Provider value={catalog.loadedAt}>
          {route.screen === "playground" && <Playground catalog={catalog} selected={route.ref} />}
          {route.screen === "reference" && <Reference catalog={catalog} service={route.service} kind={route.kind} id={route.id} />}
          {route.screen === "explorer" && (
            <Suspense fallback={<p className={styles.note}>Loading…</p>}>
              <Explorer catalog={catalog} subject={route.subject} />
            </Suspense>
          )}
        </CatalogVersion.Provider>
      )}
    </div>
  );
}
