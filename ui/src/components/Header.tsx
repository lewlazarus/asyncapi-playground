import type { Catalog, Diagnostic } from "../api/types";
import { routeHref, type Route } from "../router";
import { ago, useNow } from "../time";
import { LogoIcon, ReloadIcon } from "./icons";
import { Search } from "./Search";
import styles from "./Header.module.css";

const screens = [
  { screen: "playground", label: "Playground" },
  { screen: "explorer", label: "Explorer" },
  { screen: "reference", label: "Reference" },
] as const;

interface Props {
  route: Route;
  catalog?: Catalog;
  reloading: boolean;
  reloadProblems: Diagnostic[];
  onReload: () => void;
}

// latestChange is the newest modification time of the loaded documents.
function latestChange(c: Catalog): Date | undefined {
  let t: number | undefined;
  for (const s of c.services) {
    if (s.loaded && s.document.modTime) {
      const m = Date.parse(s.document.modTime);
      if (t === undefined || m > t) t = m;
    }
  }
  return t === undefined ? undefined : new Date(t);
}

export function Header({ route, catalog, reloading, reloadProblems, onReload }: Props) {
  const now = useNow();
  const loaded = catalog?.services.filter((s) => s.loaded).length ?? 0;
  const changed = catalog && latestChange(catalog);

  return (
    <header className={styles.header}>
      <span className={styles.brand}>
        <span className={styles.logo} aria-hidden="true">
          <LogoIcon />
        </span>
        asyncapi-playground
      </span>
      <nav aria-label="Main" className={styles.nav}>
        {screens.map((s) => (
          <a
            key={s.screen}
            href={routeHref({ screen: s.screen })}
            aria-current={route.screen === s.screen ? "page" : undefined}
            className={styles.navLink}
          >
            {s.label}
          </a>
        ))}
      </nav>
      <Search />
      {catalog && (
        <div className={styles.project}>
          <span className={`mono ${styles.path}`} title={catalog.project.configPath}>
            <span dir="ltr">{catalog.project.configPath}</span>
          </span>
          <span className={styles.docs}>
            {loaded} {loaded === 1 ? "document" : "documents"}
            {changed && <> · updated {ago(changed, now)}</>}
          </span>
          {reloadProblems.length > 0 && (
            <span className={styles.problem} title={reloadProblems.map((d) => d.message).join("\n")}>
              Reload failed; showing the previous documents
            </span>
          )}
          <button type="button" className={styles.reload} onClick={onReload} disabled={reloading}>
            <ReloadIcon size={14} className={styles.reloadIcon} />
            {reloading ? "Reloading…" : "Reload"}
          </button>
        </div>
      )}
    </header>
  );
}
