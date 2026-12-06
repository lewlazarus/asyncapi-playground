import { useEffect, useState } from "react";

// Route is the screen a URL hash points at.
export type Route =
  | { screen: "playground"; ref?: string }
  | { screen: "reference"; service?: string; kind?: string; id?: string }
  | { screen: "explorer"; subject?: string };

// decode undoes encodeURIComponent; a hand-typed stray "%" is kept as is
// rather than breaking the whole page.
function decode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

export function parseHash(hash: string): Route {
  const raw = hash.replace(/^#\/?/, "");
  const [path, query = ""] = raw.split("?", 2);
  const parts = path.split("/").filter(Boolean).map(decode);
  switch (parts[0]) {
    case "reference":
      return { screen: "reference", service: parts[1], kind: parts[2], id: parts.slice(3).join("/") || undefined };
    case "explorer": {
      const subject = new URLSearchParams(query).get("subject") ?? undefined;
      return { screen: "explorer", subject };
    }
    case "playground":
      return { screen: "playground", ref: parts[1] };
    default:
      return { screen: "playground" };
  }
}

export function routeHref(r: Route): string {
  const enc = encodeURIComponent;
  switch (r.screen) {
    case "playground":
      return r.ref ? `#/playground/${enc(r.ref)}` : "#/playground";
    case "reference": {
      const parts = [r.service, r.kind, r.id].filter((p): p is string => !!p).map(enc);
      return ["#/reference", ...parts].join("/");
    }
    case "explorer":
      return r.subject ? `#/explorer?subject=${enc(r.subject)}` : "#/explorer";
  }
}

export function useRoute(): Route {
  const [route, setRoute] = useState(() => parseHash(window.location.hash));
  useEffect(() => {
    const onChange = () => setRoute(parseHash(window.location.hash));
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);
  return route;
}
