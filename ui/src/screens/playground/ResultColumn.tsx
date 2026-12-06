import { useState } from "react";
import type { Diagnostic, Mode, PathError, SendResult } from "../../api/types";
import { AlertCircleIcon, CheckIcon, CopyIcon } from "../../components/icons";
import { JsonView } from "../../components/JsonView";
import { placeMissing } from "../../form/model";
import { ago, useNow } from "../../time";
import styles from "./ResultColumn.module.css";

export type Outcome =
  | { kind: "sent"; res: SendResult; at: Date; timeoutMs?: number }
  | { kind: "broker" | "rejected"; diagnostics: Diagnostic[]; at: Date; subject: string; mode: Mode };

interface ValidationSummary {
  pending: boolean;
  errors: PathError[];
  headerErrors: PathError[];
  others: Diagnostic[];
  message: string;
}

interface Props {
  outcome?: Outcome;
  tab: "json" | "form";
  payloadText: string;
  validation: ValidationSummary;
  onFocusField: (path: string) => void;
}

export function ResultColumn({ outcome, tab, payloadText, validation, onFocusField }: Props) {
  return (
    <aside className={styles.column}>
      {outcome && <OutcomeCards outcome={outcome} />}
      {tab === "form" && <ValidationCard v={validation} onFocusField={onFocusField} />}
      {tab === "form" && <PreviewCard text={payloadText} />}
      {!outcome && tab === "json" && (
        <section aria-label="Result" className="card">
          <div className="card-head">
            <h2>Result</h2>
          </div>
          <p className={styles.empty}>Nothing sent yet. The result of the last send shows here.</p>
        </section>
      )}
    </aside>
  );
}

const titles: Record<string, string> = {
  PG4001: "Cannot reach NATS",
  PG4002: "No responders",
  PG4003: "Timed out",
  PG4004: "No stream",
  PG4005: "Wrong stream",
  PG4006: "Publish rejected",
};

function bytes(n: number): string {
  return n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KiB`;
}

function ms(n: number): string {
  return n < 10 ? `${n.toFixed(1)} ms` : `${Math.round(n)} ms`;
}

function When({ at }: { at: Date }) {
  const now = useNow(15_000);
  return <span className={styles.when}>{ago(at, now)}</span>;
}

function Status({ tone, title, sub }: { tone: "ok" | "bad"; title: React.ReactNode; sub: React.ReactNode }) {
  return (
    <div className={styles.status}>
      <span className={tone === "ok" ? styles.iconOk : styles.iconBad}>{tone === "ok" ? <CheckIcon size={20} /> : <AlertCircleIcon size={20} />}</span>
      <div className={styles.statusText}>
        <span className={styles.statusTitle}>{title}</span>
        <span className={`mono ${styles.sub}`}>{sub}</span>
      </div>
    </div>
  );
}

function Headers({ h }: { h: Record<string, string[]> | null }) {
  const entries = Object.entries(h ?? {});
  return (
    <div className={styles.block}>
      <span className="eyebrow">Headers</span>
      {entries.length === 0 ? (
        <span className={styles.none}>none</span>
      ) : (
        <dl className={styles.headers}>
          {entries.map(([k, vs]) => (
            <div key={k}>
              <dt className="mono">{k}</dt>
              <dd className="mono">{vs.join(", ")}</dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

function OutcomeCards({ outcome }: { outcome: Outcome }) {
  if (outcome.kind !== "sent") {
    const d = outcome.diagnostics[0];
    const broker = outcome.kind === "broker";
    return (
      <section aria-label="Result" className="card">
        <div className="card-head">
          <h2>{outcome.mode === "request" ? "Reply" : "Result"}</h2>
          <When at={outcome.at} />
        </div>
        <div className={styles.body}>
          <Status
            tone="bad"
            title={broker ? (titles[d?.code ?? ""] ?? "Not sent") : "Not sent"}
            sub={
              <>
                {outcome.subject}
                {d?.code && <> · {d.code}</>}
              </>
            }
          />
          {outcome.diagnostics.map((x, i) => (
            <p key={i} className={styles.para}>
              {x.message}
              {x.hint && <span className={styles.hint}>{x.hint}</span>}
              {placeMissing(x.errors ?? []).map((e, j) => (
                <span key={j} className={styles.errLine}>
                  <span className="mono">{e.path || "/"}</span> {e.message}
                </span>
              ))}
            </p>
          ))}
        </div>
      </section>
    );
  }

  const { res, at, timeoutMs } = outcome;
  if (res.mode === "request") {
    const r = res.reply;
    return (
      <>
        <section aria-label="Reply" className="card">
          <div className="card-head">
            <h2>Reply</h2>
            <When at={at} />
          </div>
          {r && (
            <div className={styles.body}>
              {r.valid === true && (
                <Status
                  tone="ok"
                  title={
                    <>
                      Reply matches <span className="mono">{r.message}</span>
                    </>
                  }
                  sub={`${res.subject} · ${ms(res.latencyMs)} · ${bytes(r.size)}`}
                />
              )}
              {r.valid === false && (
                <>
                  <Status
                    tone="bad"
                    title={
                      <>
                        Reply does not match {r.message ? <span className="mono">{r.message}</span> : "the documented reply"}
                      </>
                    }
                    sub={`${res.subject} · ${ms(res.latencyMs)} · ${bytes(r.size)}`}
                  />
                  <div className={styles.errBox}>
                    {placeMissing(r.errors ?? []).map((e, i) => (
                      <span key={i} className={styles.errLine}>
                        <span className="mono">{e.path || "/"}</span> {e.message}
                        {e.replyMessage && <span className="muted"> ({e.replyMessage})</span>}
                      </span>
                    ))}
                  </div>
                </>
              )}
              {r.valid === null && <Status tone="ok" title="Reply received · not checked" sub={`${res.subject} · ${ms(res.latencyMs)} · ${bytes(r.size)}`} />}
              {r.valid === null && <p className={styles.para}>This operation documents no reply, so the reply cannot be checked against a schema.</p>}
              <Headers h={r.headers} />
              <div className={styles.block}>
                <span className="eyebrow">Body</span>
                <JsonView value={r.body} className={styles.code} />
              </div>
            </div>
          )}
        </section>
        <section aria-label="Request sent" className={`card ${styles.sent}`}>
          <h2 className="h2">Request sent</h2>
          <span className={`mono ${styles.sub}`}>
            {res.subject} · {res.message} · {bytes(res.size)}
            {timeoutMs ? ` · timeout ${timeoutMs} ms` : ""}
          </span>
          {res.forced && <span className={styles.forced}>Sent without passing validation.</span>}
        </section>
      </>
    );
  }

  const js = !!res.ack;
  return (
    <section aria-label="Result" className="card">
      <div className="card-head">
        <h2>Result</h2>
        <When at={at} />
      </div>
      <div className={styles.body}>
        <Status tone="ok" title={js ? "Stored in JetStream" : "Published"} sub={res.subject} />
        <div className={styles.tiles}>
          <div className={styles.tile}>
            <div className={styles.tileLabel}>Latency</div>
            <div className={styles.tileValue}>{ms(res.latencyMs)}</div>
          </div>
          <div className={styles.tile}>
            <div className={styles.tileLabel}>Size</div>
            <div className={styles.tileValue}>{bytes(res.size)}</div>
          </div>
          {res.ack && (
            <>
              <div className={styles.tile}>
                <div className={styles.tileLabel}>Stream</div>
                <div className={`mono ${styles.tileValue}`}>{res.ack.stream}</div>
              </div>
              <div className={styles.tile}>
                <div className={styles.tileLabel}>Sequence</div>
                <div className={`mono ${styles.tileValue}`}>{res.ack.sequence}</div>
              </div>
            </>
          )}
        </div>
        {res.ack?.duplicate && <p className="note">JetStream reported this message as a duplicate (same message ID), so it was not stored again.</p>}
        {res.forced && <p className="note">Sent without passing validation.</p>}
        {res.note && <p className={`note ${styles.noteMuted}`}>{res.note}</p>}
        {res.server && <span className={styles.server}>Server {res.server}</span>}
      </div>
    </section>
  );
}

function ValidationCard({ v, onFocusField }: { v: ValidationSummary; onFocusField: (path: string) => void }) {
  const n = v.errors.length + v.headerErrors.length + v.others.length;
  return (
    <section aria-label="Validation" className="card">
      <div className="card-head">
        <h2>Validation</h2>
        {v.pending ? (
          <span className={`${styles.when} muted`}>checking…</span>
        ) : n > 0 ? (
          <span className={styles.badgeBad}>{n === 1 ? "1 error" : `${n} errors`}</span>
        ) : (
          <span className={styles.badgeOk}>valid</span>
        )}
      </div>
      {v.errors.map((e, i) => (
        <button key={i} type="button" className={styles.errItem} onClick={() => onFocusField(e.path)}>
          <span className={styles.dot} />
          <span className={styles.errText}>
            <span className="mono">{e.path || "/"}</span>
            <span className={styles.errMsg}>{e.message}</span>
          </span>
        </button>
      ))}
      {v.headerErrors.map((e, i) => (
        <div key={`h${i}`} className={styles.errItem}>
          <span className={styles.dot} />
          <span className={styles.errText}>
            <span>
              header <span className="mono">{e.path.slice(1)}</span>
            </span>
            <span className={styles.errMsg}>{e.message}</span>
          </span>
        </div>
      ))}
      {v.others.map((d, i) => (
        <div key={i} className={styles.errItem}>
          <span className={styles.dot} />
          <span className={styles.errText}>
            <span>{d.message}</span>
            {d.hint && <span className={styles.errMsg}>{d.hint}</span>}
          </span>
        </div>
      ))}
      <p className={styles.foot}>
        Checked by the playground server{v.message && (
          <>
            {" "}
            against <span className="mono">{v.message}</span>
          </>
        )}
        .
      </p>
    </section>
  );
}

function PreviewCard({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  const copy = () => {
    void navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <section aria-label="JSON preview" className={`card ${styles.preview}`}>
      <div className="card-head">
        <h2>JSON preview</h2>
        <span className={styles.when}>what will be sent</span>
        <button type="button" className="icon-button small" style={{ marginLeft: "auto" }} aria-label={copied ? "Copied" : "Copy JSON"} onClick={copy}>
          {copied ? <CheckIcon size={14} /> : <CopyIcon size={14} />}
        </button>
      </div>
      <JsonView text={text} className={styles.previewCode} />
      <p className={styles.foot}>Empty optional fields are left out of the payload.</p>
    </section>
  );
}


