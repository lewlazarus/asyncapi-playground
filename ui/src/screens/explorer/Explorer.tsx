import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ReactFlowProvider } from "@xyflow/react";
import { api } from "../../api/client";
import type { Catalog, Graph } from "../../api/types";
import { routeHref } from "../../router";
import { useLoad } from "../../useLoad";
import { Details } from "./Details";
import { buildScene, downloadPng, downloadSvg } from "./exportImage";
import { FiltersPanel } from "./FiltersPanel";
import { GraphCanvas } from "./GraphCanvas";
import { layoutGraph, loadPositions, savePositions, type Positions } from "./layout";
import { related, visibleParts, type ActionFilter, type Selection } from "./model";
import styles from "./Explorer.module.css";

// focusIds is a node and everything its selection highlights, so the view
// shows the whole neighbourhood.
function focusIds(g: Graph, id: string): string[] {
  return [...(related(g, { kind: "node", id })?.nodes ?? [id])];
}

function baseName(path: string): string {
  return path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() ?? "";
}

export function Explorer({ catalog, subject }: { catalog: Catalog; subject?: string }) {
  const graph = useLoad("graph", () => api.graph());
  return (
    <div className={styles.layout}>
      {graph.error && <p className={styles.error}>{graph.error}</p>}
      {!graph.error && !graph.data && <p className={styles.loading}>Loading…</p>}
      {graph.data && (
        <ReactFlowProvider>
          <ExplorerView catalog={catalog} graph={graph.data} subject={subject} />
        </ReactFlowProvider>
      )}
    </div>
  );
}

function ExplorerView({ catalog, graph, subject }: { catalog: Catalog; graph: Graph; subject?: string }) {
  const project = catalog.project.configPath;
  const [auto, setAuto] = useState<Positions>();
  const [dragged, setDragged] = useState<Positions>(() => loadPositions(project));
  const [layoutError, setLayoutError] = useState<string>();
  const [hiddenServices, setHiddenServices] = useState<Set<string>>(new Set());
  const [hiddenActions, setHiddenActions] = useState<Set<ActionFilter>>(new Set());
  const [tags, setTags] = useState<Set<string>>(new Set());
  const [selection, setSelection] = useState<Selection>(subject ? { kind: "node", id: `subject:${subject}` } : undefined);
  const [focus, setFocus] = useState<{ ids: string[]; n: number }>();
  // selected mirrors selection for the URL effect below, which must not
  // re-center the view on a subject the user just clicked.
  const selected = useRef<Selection>(selection);

  useEffect(() => {
    let live = true;
    layoutGraph(graph.nodes, graph.edges)
      .then((p) => live && setAuto(p))
      .catch((e: unknown) => live && setLayoutError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, [graph]);

  // A subject named in the URL (a shared link or a search result) is
  // selected and brought into view.
  useEffect(() => {
    if (!subject) return;
    const id = `subject:${subject}`;
    if (selected.current?.kind === "node" && selected.current.id === id) return;
    selected.current = { kind: "node", id };
    setSelection({ kind: "node", id });
    setFocus((f) => ({ ids: focusIds(graph, id), n: (f?.n ?? 0) + 1 }));
  }, [subject, graph]);

  const positions = useMemo<Positions>(() => ({ ...(auto ?? {}), ...dragged }), [auto, dragged]);
  const visible = useMemo(() => visibleParts(graph, { hiddenServices, hiddenActions, tags }), [graph, hiddenServices, hiddenActions, tags]);
  const highlight = useMemo(() => related(graph, selection), [graph, selection]);

  const select = useCallback((s: Selection) => {
    selected.current = s;
    setSelection(s);
    // The address names the selected subject, so it can be shared. Replacing
    // it still updates the route, which keeps later links and searches for
    // another (or the same) subject working.
    const subj = s?.kind === "node" && s.id.startsWith("subject:") ? s.id.slice("subject:".length) : undefined;
    window.location.replace(routeHref({ screen: "explorer", subject: subj }));
  }, []);

  const onMoved = useCallback(
    (id: string, x: number, y: number) => {
      setDragged((d) => {
        const next = { ...d, [id]: { x, y } };
        savePositions(project, next);
        return next;
      });
    },
    [project],
  );

  const autoLayout = () => {
    setDragged({});
    savePositions(project, {});
    setFocus(undefined);
  };

  const [exportError, setExportError] = useState<string>();
  const menu = useRef<HTMLDetailsElement>(null);
  // The menu closes on a click anywhere outside it.
  useEffect(() => {
    const close = (e: PointerEvent) => {
      if (menu.current && !menu.current.contains(e.target as Node)) menu.current.removeAttribute("open");
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, []);
  const download = (format: "png" | "svg") => {
    menu.current?.removeAttribute("open");
    setExportError(undefined);
    const scene = buildScene(graph, positions, visible);
    const name = `${baseName(catalog.project.dir) || "asyncapi"}-explorer`;
    try {
      if (format === "svg") downloadSvg(scene, name);
      else downloadPng(scene, name).catch((e: unknown) => setExportError(e instanceof Error ? e.message : String(e)));
    } catch (e) {
      setExportError(e instanceof Error ? e.message : String(e));
    }
  };

  const toggle = <T,>(set: Set<T>, v: T): Set<T> => {
    const next = new Set(set);
    if (next.has(v)) next.delete(v);
    else next.add(v);
    return next;
  };

  return (
    <>
      <FiltersPanel
        catalog={catalog}
        graph={graph}
        hiddenServices={hiddenServices}
        hiddenActions={hiddenActions}
        onToggleService={(s) => setHiddenServices((h) => toggle(h, s))}
        onToggleAction={(a) => setHiddenActions((h) => toggle(h, a))}
        tags={tags}
        onToggleTag={(t) => setTags((s) => toggle(s, t))}
        onClearTags={() => setTags(new Set())}
        selection={selection}
        onPickSubject={(id) => {
          select({ kind: "node", id });
          setFocus((f) => ({ ids: focusIds(graph, id), n: (f?.n ?? 0) + 1 }));
        }}
      />
      <main className={styles.main}>
        <div className={styles.titleRow}>
          <h1 className={styles.h1}>Explorer</h1>
          <span className={styles.declared}>Declared in the documents, not observed at run time</span>
          <button type="button" className={styles.autoLayout} onClick={autoLayout} disabled={Object.keys(dragged).length === 0} title="Forget dragged positions and lay the graph out again">
            Auto-layout
          </button>
          <details ref={menu} className={styles.download}>
            <summary className={styles.downloadButton} title="Save the services, subjects and links shown, as an image">
              Download image
            </summary>
            <div className={styles.downloadMenu} role="menu">
              <button type="button" role="menuitem" onClick={() => download("png")} disabled={!auto}>PNG</button>
              <button type="button" role="menuitem" onClick={() => download("svg")} disabled={!auto}>SVG</button>
            </div>
          </details>
        </div>
        {exportError && <p className={styles.error}>Could not save the image: {exportError}</p>}
        <div className={styles.canvas}>
          <div className={styles.legend} aria-label="Legend">
            <span><i className={styles.lPub} />publishes</span>
            <span><i className={styles.lSub} />subscribes</span>
            <span><i className={styles.lReq} />request / reply</span>
            <span><i className={styles.lPat} />pattern match</span>
          </div>
          {layoutError && <p className={styles.error}>Could not lay out the graph: {layoutError}</p>}
          {graph.nodes.length === 0 && <p className={styles.loading}>No services are loaded.</p>}
          {auto && (
            <GraphCanvas
              graph={graph}
              positions={positions}
              visible={visible}
              highlight={highlight}
              selection={selection}
              focus={focus}
              onSelect={select}
              onMoved={onMoved}
            />
          )}
        </div>
      </main>
      <Details graph={graph} catalog={catalog} selection={selection} onSelect={select} />
    </>
  );
}
