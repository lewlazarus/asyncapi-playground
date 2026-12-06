import { useCallback, useEffect, useState } from "react";
import { api } from "./api/client";
import type { Catalog, Diagnostic } from "./api/types";

export interface CatalogState {
  catalog?: Catalog;
  error?: string;
  reloading: boolean;
  // Diagnostics of the last reload that failed; the previous catalog stays.
  reloadProblems: Diagnostic[];
  reload: () => void;
}

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function useCatalog(): CatalogState {
  const [catalog, setCatalog] = useState<Catalog>();
  const [error, setError] = useState<string>();
  const [reloading, setReloading] = useState(false);
  const [reloadProblems, setReloadProblems] = useState<Diagnostic[]>([]);

  useEffect(() => {
    let live = true;
    api
      .catalog()
      .then((c) => live && setCatalog(c))
      .catch((e: unknown) => live && setError(message(e)));
    return () => {
      live = false;
    };
  }, []);

  const reload = useCallback(() => {
    setReloading(true);
    api
      .reload()
      .then((r) => {
        setCatalog(r.catalog);
        setReloadProblems(r.reloaded ? [] : r.diagnostics);
      })
      .catch((e: unknown) => setReloadProblems([{ code: "", severity: "error", message: message(e) }]))
      .finally(() => setReloading(false));
  }, []);

  return { catalog, error, reloading, reloadProblems, reload };
}
