import { createContext, useContext, useEffect, useState } from "react";

export interface Loaded<T> {
  data?: T;
  error?: string;
}

// CatalogVersion changes whenever the documents are reloaded, so every load
// made through useLoad runs again and no page keeps showing old documents.
export const CatalogVersion = createContext("");

// useLoad runs load whenever key or the catalog version changes and keeps
// the latest result. With enabled false it loads nothing.
export function useLoad<T>(key: string, load: () => Promise<T>, enabled = true): Loaded<T> {
  const version = useContext(CatalogVersion);
  const full = enabled ? `${version}|${key}` : "";
  const [state, setState] = useState<Loaded<T> & { key?: string }>({});
  useEffect(() => {
    if (!full) return;
    let live = true;
    load()
      .then((data) => live && setState({ data, key: full }))
      .catch((e: unknown) => live && setState({ error: e instanceof Error ? e.message : String(e), key: full }));
    return () => {
      live = false;
    };
    // load is recreated each render; the key says when to reload.
  }, [full]);
  return full && state.key === full ? state : {};
}
