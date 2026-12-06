import styles from "./JsonView.module.css";

const tokenRe = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g;

function highlight(text: string): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  let last = 0;
  let i = 0;
  for (const m of text.matchAll(tokenRe)) {
    const at = m.index ?? 0;
    if (at > last) out.push(text.slice(last, at));
    if (m[1] !== undefined) {
      out.push(
        <span key={i++} className={m[2] ? styles.key : styles.string}>
          {m[1]}
        </span>,
      );
      if (m[2]) out.push(m[2]);
    } else {
      out.push(
        <span key={i++} className={styles.literal}>
          {m[0]}
        </span>,
      );
    }
    last = at + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

// JsonView shows a value as pretty-printed, highlighted JSON.
export function JsonView({ value, text, className }: { value?: unknown; text?: string; className?: string }) {
  const src = text ?? JSON.stringify(value, null, 2) ?? "";
  return <pre className={`mono ${styles.view} ${className ?? ""}`}>{highlight(src)}</pre>;
}
