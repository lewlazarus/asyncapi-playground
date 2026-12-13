import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { Graph, GraphWarning } from "../../api/types";
import styles from "./Explorer.module.css";

// Long property lists are cut to this many names in the tooltip; the details
// panel lists them all.
const maxProperties = 6;

function serviceTitle(g: Graph, name: string): string {
  return g.nodes.find((n) => n.id === `service:${name}`)?.label ?? name;
}

interface Cause {
  title: string;
  lines: string[];
}

// warningCauses explains each warning in a few short lines.
export function warningCauses(g: Graph, warnings: GraphWarning[]): Cause[] {
  return warnings.map((w) => {
    if (w.kind === "different-brokers") {
      return {
        title: "May be different brokers",
        lines: [
          "The services on this subject name no server host in common, so they may not reach each other:",
          ...(w.hosts ?? []).map((h) => `${serviceTitle(g, h.service)}: ${h.hosts.join(", ") || "no servers"}`),
        ],
      };
    }
    return {
      title: "Schema differs between services",
      lines: (w.mismatches ?? []).map((m) => {
        const shown = m.properties.slice(0, maxProperties).join(", ");
        const more = m.properties.length - maxProperties;
        const props = more > 0 ? `${shown} and ${more} more` : shown;
        const n = m.properties.length;
        return `${m.a} (${m.messageA}) and ${m.b} (${m.messageB}) differ on ${n} ${n === 1 ? "property" : "properties"}: ${props}.`;
      }),
    };
  });
}

// WarningDot marks a subject with warnings. Hovering it, or focusing the
// control it sits in, shows what caused them.
export function WarningDot({ graph, warnings }: { graph: Graph; warnings: GraphWarning[] }) {
  const dot = useRef<HTMLSpanElement>(null);
  const id = useId();
  const [at, setAt] = useState<{ left: number; top: number }>();
  const causes = warningCauses(graph, warnings);

  const show = () => {
    const r = dot.current?.getBoundingClientRect();
    if (r) setAt({ left: r.right + 10, top: r.top + r.height / 2 });
  };
  const hide = () => setAt(undefined);

  // Keyboard users reach the dot through the subject button around it.
  useEffect(() => {
    const host = dot.current?.closest("button");
    if (!host) return;
    const onFocus = () => host.matches(":focus-visible") && show();
    host.addEventListener("focus", onFocus);
    host.addEventListener("blur", hide);
    return () => {
      host.removeEventListener("focus", onFocus);
      host.removeEventListener("blur", hide);
    };
  }, []);

  // A tooltip left open while the list scrolls would point at nothing.
  useEffect(() => {
    if (!at) return;
    window.addEventListener("scroll", hide, true);
    return () => window.removeEventListener("scroll", hide, true);
  }, [at]);

  const text = causes.map((c) => `${c.title}. ${c.lines.join(" ")}`).join(" ");
  return (
    <>
      <span ref={dot} className={styles.warnDot} role="img" aria-label="warning" aria-describedby={id} onMouseEnter={show} onMouseLeave={hide} />
      <span id={id} hidden>
        {text}
      </span>
      {at &&
        createPortal(
          <div role="tooltip" className={styles.warnTip} style={{ left: at.left, top: at.top }}>
            {causes.map((c) => (
              <div key={c.title} className={styles.warnTipCause}>
                <span className={styles.warningTitle}>{c.title}</span>
                {c.lines.map((l) => (
                  <span key={l}>{l}</span>
                ))}
              </div>
            ))}
            <span className={styles.warnTipFoot}>Select the subject for details.</span>
          </div>,
          document.body,
        )}
    </>
  );
}
