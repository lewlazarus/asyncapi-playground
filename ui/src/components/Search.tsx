import { useEffect, useId, useRef, useState } from "react";
import { api } from "../api/client";
import type { SearchResult } from "../api/types";
import { routeHref } from "../router";
import styles from "./Search.module.css";

const kindLabel: Record<SearchResult["kind"], string> = {
  operation: "OP",
  subject: "SUBJ",
  message: "MSG",
  schema: "SCHEMA",
};

// primaryHref is where choosing a result goes: its Reference entry, or the
// Explorer for a subject, which has no entry of its own.
export function primaryHref(r: SearchResult): string {
  switch (r.kind) {
    case "operation":
      return routeHref({ screen: "reference", service: r.service, kind: "operations", id: r.id });
    case "message":
      return routeHref({ screen: "reference", service: r.service, kind: "messages", id: r.id });
    case "schema":
      return routeHref({ screen: "reference", service: r.service, kind: "schemas", id: r.id });
    case "subject":
      return routeHref({ screen: "explorer", subject: r.address ?? r.id });
  }
}

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);

export function Search() {
  const [q, setQ] = useState("");
  const [results, setResults] = useState<SearchResult[]>([]);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [searched, setSearched] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const listId = useId();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // ⌘K on macOS, where Ctrl+K is the editor's "delete to line end".
      const mod = isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
      if (mod && e.key.toLowerCase() === "k") {
        e.preventDefault();
        input.current?.focus();
        input.current?.select();
        setOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    const term = q.trim();
    if (!term) {
      setResults([]);
      setSearched("");
      return;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      api
        .search(term, ctrl.signal)
        .then((r) => {
          setResults(r);
          setSearched(term);
          setActive(0);
        })
        .catch(() => {
          if (!ctrl.signal.aborted) setResults([]);
        });
    }, 150);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [q]);

  const go = (href: string) => {
    window.location.hash = href;
    setOpen(false);
    input.current?.blur();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setOpen(true);
      setActive((a) => Math.min(a + 1, results.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      // Results still belong to an earlier query until the search returns.
      if (searched === q.trim() && results[active]) go(primaryHref(results[active]));
    } else if (e.key === "Escape") {
      setOpen(false);
    }
  };

  const showList = open && q.trim() !== "";
  return (
    <div
      className={styles.wrap}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) setOpen(false);
      }}
    >
      <label className={styles.box}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
          <circle cx="11" cy="11" r="7" />
          <path d="M20 20l-3.5-3.5" />
        </svg>
        <span className="sr-only">Search</span>
        <input
          ref={input}
          type="search"
          role="combobox"
          aria-expanded={showList}
          aria-controls={listId}
          aria-activedescendant={showList && results[active] ? `${listId}-${active}` : undefined}
          aria-autocomplete="list"
          placeholder="Search operations, subjects, messages…"
          value={q}
          onChange={(e) => {
            setQ(e.target.value);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onKeyDown={onKeyDown}
        />
        <kbd className={`mono ${styles.kbd}`}>{isMac ? "⌘K" : "Ctrl K"}</kbd>
      </label>
      {showList && (
        <div className={styles.popup}>
          <ul id={listId} role="listbox" aria-label="Search results" className={styles.list}>
            {results.map((r, i) => (
              <li
                key={`${r.kind}|${r.service}|${r.id}`}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === active}
                className={i === active ? `${styles.item} ${styles.active}` : styles.item}
                onMouseEnter={() => setActive(i)}
              >
                <a href={primaryHref(r)} className={styles.main} onClick={() => setOpen(false)} tabIndex={-1}>
                  <span className={`${styles.kind} ${styles[r.kind]}`}>{kindLabel[r.kind]}</span>
                  <span className={styles.text}>
                    <span className={`mono ${styles.label}`}>{r.label}</span>
                    {r.kind === "operation" && r.address && <span className={`mono ${styles.sub}`}>{r.address}</span>}
                  </span>
                </a>
                {r.kind === "operation" && r.ref && (
                  <a href={routeHref({ screen: "playground", ref: r.ref })} className={styles.action} onClick={() => setOpen(false)} tabIndex={-1}>
                    Open in Playground
                  </a>
                )}
                {r.kind === "subject" && (
                  <span className={styles.actionNote}>Show in Explorer</span>
                )}
              </li>
            ))}
          </ul>
          {results.length === 0 && searched === q.trim() && <p className={styles.empty}>Nothing matches “{q.trim()}”.</p>}
        </div>
      )}
    </div>
  );
}
