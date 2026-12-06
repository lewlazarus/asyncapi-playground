import { useContext, useEffect, useMemo, useState } from "react";
import { ApiError, api } from "../../api/client";
import type { Diagnostic, MessageInfo, Mode, Operation, SendInput, SendResult } from "../../api/types";
import { AlertCircleIcon, CheckCircleIcon, CloseIcon, LockIcon, SendIcon } from "../../components/icons";
import { JsonEditor } from "../../components/JsonEditor";
import { FormEditor, fieldId } from "../../form/FormEditor";
import { fieldErrors, fits, placeMissing, type Json } from "../../form/model";
import { routeHref } from "../../router";
import { CatalogVersion } from "../../useLoad";
import { ResultColumn, type Outcome } from "./ResultColumn";
import { useValidation } from "./useValidation";
import styles from "./TargetPanel.module.css";

export function TargetPanel({ targetRef, serviceTitle }: { targetRef: string; serviceTitle: string }) {
  const [op, setOp] = useState<Operation>();
  const [error, setError] = useState<string>();
  const version = useContext(CatalogVersion);

  // A reload fetches the operation again; the composer keeps what was typed.
  useEffect(() => {
    let live = true;
    api
      .target(targetRef)
      .then((o) => {
        if (!live) return;
        setOp(o);
        setError(undefined);
      })
      .catch((e: unknown) => live && setError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, [targetRef, version]);

  if (error) return <p className={styles.loadError}>{error}</p>;
  if (!op) return <p className="muted">Loading…</p>;
  return <Composer op={op} serviceTitle={serviceTitle} />;
}

type Start = { kind: "example"; index: number } | { kind: "skeleton" };

function startOptions(m?: MessageInfo): { key: string; label: string; start: Start }[] {
  if (!m) return [];
  const out: { key: string; label: string; start: Start }[] = m.examples.map((ex, i) => ({
    key: `ex${i}`,
    label: ex.name || ex.summary || `Example ${i + 1}`,
    start: { kind: "example", index: i },
  }));
  if (m.skeleton !== null) out.push({ key: "skeleton", label: "Generated from schema", start: { kind: "skeleton" } });
  return out;
}

function startText(m: MessageInfo | undefined, s: Start | undefined): string {
  if (!m || !s) return "";
  if (s.kind === "example") return JSON.stringify(m.examples[s.index]?.payload ?? null, null, 2);
  return m.skeleton === null ? "" : JSON.stringify(JSON.parse(m.skeleton), null, 2);
}

// startHeaders takes the example's headers, or else one empty row per
// header the message's headers schema requires.
function startHeaders(m: MessageInfo | undefined, s: Start | undefined): HeaderRow[] {
  if (!m) return [];
  const h = s?.kind === "example" ? m.examples[s.index]?.headers : undefined;
  if (h) return Object.entries(h).map(([name, v]) => ({ name, value: typeof v === "string" ? v : JSON.stringify(v) }));
  return (m.headers?.properties ?? []).filter((p) => p.required).map((p) => ({ name: p.name, value: "" }));
}

const headersInvalid = "PG3013";

interface HeaderRow {
  name: string;
  value: string;
}

function headerMap(rows: HeaderRow[]): Record<string, string[]> | undefined {
  const out: Record<string, string[]> = {};
  for (const r of rows) {
    if (!r.name.trim()) continue;
    (out[r.name.trim()] ??= []).push(r.value);
  }
  return Object.keys(out).length ? out : undefined;
}

function parseJson(text: string): { ok: true; value: Json } | { ok: false } {
  try {
    return { ok: true, value: JSON.parse(text) as Json };
  } catch {
    return { ok: false };
  }
}

// subjectParts splits an address template into text and {param} pieces.
function subjectParts(address: string): { text: string; param: boolean }[] {
  return address.split(/(\{[^}]+\})/).filter(Boolean).map((t) => ({ text: t, param: t.startsWith("{") }));
}

function fillSubject(address: string, params: Record<string, string>): string {
  return address.replace(/\{([^}]+)\}/g, (m, name: string) => params[name] || m);
}

function Composer({ op, serviceTitle }: { op: Operation; serviceTitle: string }) {
  const single = op.messages.length === 1 ? op.messages[0].name : "";
  const [messageName, setMessageName] = useState(single);
  const message = op.messages.find((m) => m.name === messageName);
  const [startKey, setStartKey] = useState(() => startOptions(message)[0]?.key ?? "");
  const [payload, setPayload] = useState(() => startText(message, startOptions(message)[0]?.start));
  const [headers, setHeaders] = useState<HeaderRow[]>(() => startHeaders(message, startOptions(message)[0]?.start));
  const [params, setParams] = useState<Record<string, string>>({});
  const [subject, setSubject] = useState("");
  const [mode, setMode] = useState<Mode>(op.defaultMode);
  const [core, setCore] = useState(false);
  const [force, setForce] = useState(false);
  const [timeoutMs, setTimeoutMs] = useState("5000");
  const [tab, setTab] = useState<"json" | "form">("json");
  const [expansion, setExpansion] = useState({ open: true, generation: 0 });
  const [sending, setSending] = useState(false);
  const [outcome, setOutcome] = useState<Outcome>();

  const options = startOptions(message);
  const applyStart = (m: MessageInfo | undefined, key: string) => {
    const s = startOptions(m).find((o) => o.key === key)?.start;
    setStartKey(key);
    setPayload(startText(m, s));
    setHeaders(startHeaders(m, s));
  };
  const chooseMessage = (name: string) => {
    setMessageName(name);
    const m = op.messages.find((x) => x.name === name);
    applyStart(m, startOptions(m)[0]?.key ?? "");
  };

  const stream = !!op.stream;
  const effectiveMode: Mode = stream ? "publish" : mode;
  const timeout = Number(timeoutMs);
  const input = useMemo<SendInput | undefined>(() => {
    if (op.disabled) return undefined;
    return {
      target: op.ref,
      params: op.wildcard || op.parameters.length === 0 ? undefined : params,
      subject: op.wildcard ? subject : null,
      headers: headerMap(headers),
      message: messageName || null,
      mode: effectiveMode,
      payload,
      core: stream && core,
      timeoutMs: effectiveMode === "request" && Number.isFinite(timeout) && timeout > 0 ? timeout : undefined,
    };
  }, [op, params, subject, headers, messageName, effectiveMode, payload, stream, core, timeout]);
  const validation = useValidation(input);
  const diags = validation.diagnostics;
  const rawErrors = diags.filter((d) => d.code !== headersInvalid).flatMap((d) => d.errors ?? []);
  const headerErrors = placeMissing(diags.filter((d) => d.code === headersInvalid).flatMap((d) => d.errors ?? []));
  const payloadErrors = placeMissing(rawErrors);
  const otherDiags = diags.filter((d) => !d.errors?.length && d.severity === "error");
  const invalid = !validation.result?.valid && diags.some((d) => d.severity === "error");
  const errorCount = payloadErrors.length + headerErrors.length + otherDiags.length;
  const headerError = (name: string) => headerErrors.filter((e) => e.path === `/${name}` || e.path.startsWith(`/${name}/`));

  const send = () => {
    if (!input) return;
    setSending(true);
    const sentAt = new Date();
    api
      .send({ ...input, force })
      .then((res: SendResult) => setOutcome({ kind: "sent", res, at: sentAt, timeoutMs: input.timeoutMs }))
      .catch((e: unknown) => {
        const ds: Diagnostic[] =
          e instanceof ApiError && e.diagnostics.length > 0 ? e.diagnostics : [{ code: "", severity: "error", message: e instanceof Error ? e.message : String(e) }];
        const broker = e instanceof ApiError && e.status === 502;
        setOutcome({ kind: broker ? "broker" : "rejected", diagnostics: ds, at: sentAt, subject: validation.result?.subject ?? op.address, mode: effectiveMode });
      })
      .finally(() => setSending(false));
  };

  // Form tab state.
  const parsed = parseJson(payload);
  const schema = message?.payload ?? null;
  const formFits = parsed.ok && schema !== null && fits(schema, parsed.value);
  const errMap = fieldErrors(rawErrors);
  const onForm = (v: Json | undefined) => setPayload(v === undefined ? "" : JSON.stringify(v, null, 2));
  const allOpen = expansion.open;

  const isDefault = (m: Mode) => m === op.defaultMode;
  const modeNote =
    !stream && mode !== op.defaultMode
      ? mode === "request"
        ? op.hasReply
          ? null
          : "This operation documents no reply. The playground will wait for one and show it, but cannot check it against a schema."
        : op.hasReply
          ? "This operation documents a reply. Publishing sends the message without waiting for it, so the reply goes nowhere."
          : null
      : null;

  const baseLabel = effectiveMode === "request" ? "Send request" : stream && !core ? "Publish to JetStream" : "Publish";
  const forcing = force && invalid;
  const sendLabel = forcing ? `${baseLabel} anyway` : baseLabel;
  const sendDisabled = op.disabled || sending || (invalid && !force);
  const resolved = op.wildcard ? subject : (validation.result?.subject ?? fillSubject(op.address, params));
  const hint =
    effectiveMode === "request"
      ? "Waits for a reply or the timeout"
      : stream && !core
        ? `JetStream publish to stream ${op.stream}`
        : `Core NATS publish to ${resolved}`;

  const replyNames = op.reply?.messages.map((m) => m.name) ?? [];
  const hasParams = !op.wildcard && op.parameterDetails.length > 0;

  return (
    <div className={styles.main}>
      <section aria-label="Compose message" className={`card ${styles.composer}`}>
        <div className={styles.section}>
          <div className={styles.titleRow}>
            <span className={styles.service}>{serviceTitle}</span>
            <span aria-hidden="true" className={styles.slash}>
              /
            </span>
            <h1 className={`mono ${styles.title}`}>{op.operationId}</h1>
            <span className={op.action === "send" ? styles.pillSend : styles.pillReceive}>
              {op.action}
              {op.hasReply ? " · replies" : ""}
            </span>
            {op.stream && <span className={styles.pillStream}>JetStream · {op.stream}</span>}
            <a className={styles.refLink} href={routeHref({ screen: "reference", service: op.service, kind: "operations", id: op.operationId })}>
              View in Reference
            </a>
          </div>
          <p className={styles.description}>
            {op.description || op.summary}{" "}
            {op.action === "send" ? (
              <>
                {serviceTitle} publishes this subject; sending here imitates it to test its consumers.
              </>
            ) : (
              <>
                {serviceTitle} consumes this subject
                {op.queue && (
                  <>
                    {" "}
                    (queue <span className="mono">{op.queue}</span>)
                  </>
                )}
                {replyNames.length > 0 ? (
                  <>
                    {" "}
                    and replies with <span className="mono">{replyNames.join(" or ")}</span>.
                  </>
                ) : (
                  "."
                )}
              </>
            )}
          </p>
          {(op.goSymbol || op.goAddressConst) && (
            <span className={styles.goLine}>
              {op.goSymbol && (
                <>
                  Go <span className="mono">{op.goSymbol}</span>
                </>
              )}
              {op.goSymbol && op.goAddressConst && " · "}
              {op.goAddressConst && (
                <>
                  subject const <span className="mono">{op.goAddressConst}</span>
                </>
              )}
            </span>
          )}
        </div>

        {op.disabled && <p className={`note ${styles.inset}`}>This target cannot be sent to: {op.disabledReason}</p>}

        <div className={`${styles.section} ${styles.topGrid}`}>
          {!hasParams && !op.wildcard && (
            <div className={styles.fl}>
              <span className="lbl">Subject</span>
              <span className={styles.locked}>
                <LockIcon size={14} />
                <span className="mono">{op.address}</span>
              </span>
            </div>
          )}
          {op.wildcard && (
            <label className={styles.fl}>
              <span className="lbl">Subject</span>
              <input className="in mono" value={subject} placeholder={op.address} onChange={(e) => setSubject(e.target.value)} />
              <span className={styles.small}>
                The address <span className="mono">{op.address}</span> has wildcards; enter a concrete subject that matches it.
              </span>
            </label>
          )}
          <div className={styles.fl}>
            <span className="lbl" id="mode-label">
              Mode
            </span>
            <div role="radiogroup" aria-labelledby="mode-label" className={styles.segment}>
              {(["publish", "request"] as const).map((m) => {
                const available = op.modes.includes(m) && !(stream && m === "request");
                if (!available && !(stream && m === "request")) return null;
                const checked = effectiveMode === m;
                return (
                  <button
                    key={m}
                    type="button"
                    role="radio"
                    aria-checked={checked}
                    disabled={!available || op.disabled}
                    onClick={() => setMode(m)}
                    className={checked ? `${styles.segBtn} ${styles.segOn}` : styles.segBtn}
                  >
                    {m === "publish" ? "Publish" : "Request"}
                    {isDefault(m) && available ? " (default)" : ""}
                  </button>
                );
              })}
            </div>
            {stream && (
              <>
                <span className={styles.small}>JetStream operations are publish only.</span>
                <label className={styles.checkLabel}>
                  <input type="checkbox" className="check" checked={core} onChange={(e) => setCore(e.target.checked)} />
                  Core NATS instead of JetStream
                </label>
              </>
            )}
          </div>
        </div>

        {hasParams && (
          <div className={styles.section}>
            <div className={styles.subjectHead}>
              <h2 className="h2">Subject</h2>
              <span className={`mono ${styles.template}`}>
                {subjectParts(op.address).map((p, i) =>
                  p.param ? (
                    <span key={i} className={styles.param}>
                      {p.text}
                    </span>
                  ) : (
                    p.text
                  ),
                )}
              </span>
            </div>
            <div className={styles.paramGrid}>
              {op.parameterDetails.map((p) => (
                <label key={p.name} className={styles.fl}>
                  <span className={styles.paramHead}>
                    <span className="mono" style={{ fontWeight: 500 }}>
                      {p.name}
                    </span>
                    <span className="rq" aria-label="required">
                      *
                    </span>
                    {p.description && <span className={styles.small}>{p.description}</span>}
                  </span>
                  <input className="in mono" value={params[p.name] ?? ""} onChange={(e) => setParams({ ...params, [p.name]: e.target.value })} />
                </label>
              ))}
              <div className={styles.locked}>
                <LockIcon size={14} />
                <span className="sr-only">Resolved subject</span>
                <span className="mono">{resolved}</span>
              </div>
            </div>
            <span className={styles.small}>Each parameter is one subject token: no dots, spaces, * or &gt;.</span>
          </div>
        )}

        {op.messages.length > 1 && (
          <div className={styles.section}>
            <label className={styles.fl} style={{ maxWidth: 420 }}>
              <span className="lbl">Message</span>
              <select className="in" value={messageName} onChange={(e) => chooseMessage(e.target.value)}>
                <option value="">Choose a message…</option>
                {op.messages.map((m) => (
                  <option key={m.name} value={m.name}>
                    {m.title ? `${m.name} — ${m.title}` : m.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
        )}

        <div className={styles.toolbar}>
          <h2 className="h2">Payload</h2>
          {message && <span className={`mono ${styles.msgName}`}>{message.name}</span>}
          <div className={styles.toolbarRight}>
            {tab === "form" && formFits && (
              <button type="button" className="link-button" onClick={() => setExpansion({ open: !allOpen, generation: expansion.generation + 1 })}>
                {allOpen ? "Collapse all" : "Expand all"}
              </button>
            )}
            {options.length > 0 && (
              <label className={styles.startFrom}>
                <span>Start from</span>
                <select className="in" value={startKey} onChange={(e) => applyStart(message, e.target.value)}>
                  {options.map((o) => (
                    <option key={o.key} value={o.key}>
                      {o.label}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <div role="tablist" aria-label="Editor" className={styles.tabs}>
              {(["json", "form"] as const).map((t) => (
                <button key={t} type="button" role="tab" aria-selected={tab === t} onClick={() => setTab(t)} className={tab === t ? `${styles.tab} ${styles.tabOn}` : styles.tab}>
                  {t === "json" ? "JSON" : "Form"}
                </button>
              ))}
            </div>
          </div>
        </div>

        {tab === "json" ? (
          <>
            <div className={styles.editor}>
              <JsonEditor value={payload} onChange={setPayload} label="Payload JSON" />
            </div>
            <ValidationLine pending={validation.pending} valid={!!validation.result?.valid} message={validation.result?.message || messageName} errors={payloadErrors} others={otherDiags} />
          </>
        ) : (
          <div className={styles.formWrap}>
            {schema === null ? (
              <p className="note">This message documents no payload schema, so there is no form. Use the JSON tab.</p>
            ) : !formFits ? (
              <>
                <p className="note">
                  {parsed.ok
                    ? "The JSON was edited in a way the form cannot show (a value of another type, or a field the schema does not have). The form is read-only; edit in the JSON tab or pick a new starting point."
                    : "The JSON is not valid, so the form cannot show it. Fix it in the JSON tab."}
                </p>
                {parsed.ok && <FormEditor schema={schema} value={parsed.value} onChange={() => {}} errors={errMap} expansion={expansion} readOnly />}
              </>
            ) : (
              <FormEditor schema={schema} value={parsed.ok ? parsed.value : undefined} onChange={onForm} errors={errMap} expansion={expansion} />
            )}
            {otherDiags.length > 0 && <ValidationLine pending={false} valid={false} message="" errors={[]} others={otherDiags} />}
          </div>
        )}

        <div className={styles.section} style={{ borderBottom: 0 }}>
          <div className={styles.headersHead}>
            <h2 className="h2">Headers</h2>
            {message && message.headers === null && <span className={styles.small}>no headers schema documented</span>}
            {message?.headers && (
              <span className={styles.small}>
                checked against <span className="mono">{message.headers.ref ?? "the headers schema"}</span>
              </span>
            )}
            <button type="button" className="link-button" style={{ marginLeft: "auto" }} onClick={() => setHeaders([...headers, { name: "", value: "" }])}>
              + Add header
            </button>
          </div>
          {headers.length === 0 && <span className={styles.small}>No headers.</span>}
          {headers.map((h, i) => (
            <div key={i} className={styles.headerRow}>
              <label>
                <span className="sr-only">Header name</span>
                <input className="in mono" placeholder="Name" value={h.name} aria-invalid={headerError(h.name.trim()).length > 0 || undefined} onChange={(e) => setHeaders(headers.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} />
              </label>
              <label>
                <span className="sr-only">Header value</span>
                <input className="in mono" placeholder="Value" value={h.value} onChange={(e) => setHeaders(headers.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))} />
              </label>
              <button type="button" className="icon-button" aria-label="Remove header" onClick={() => setHeaders(headers.filter((_, j) => j !== i))}>
                <CloseIcon size={14} />
              </button>
            </div>
          ))}
          {headerErrors.length > 0 && (
            <div className={styles.problems} style={{ margin: 0 }}>
              {headerErrors.map((e, i) => (
                <span key={i} className={styles.problem}>
                  <span className="mono">{e.path.slice(1) || "headers"}</span> {e.message}
                </span>
              ))}
            </div>
          )}
          {effectiveMode === "request" && (
            <label className={styles.timeout}>
              <span className="lbl">Reply timeout</span>
              <input className="in" inputMode="numeric" value={timeoutMs} onChange={(e) => setTimeoutMs(e.target.value.replace(/[^0-9]/g, ""))} />
              <span className={styles.small}>ms</span>
            </label>
          )}
        </div>

        {modeNote && <p className={`note ${styles.inset}`}>{modeNote}</p>}

        <div className={styles.sendBar}>
          {tab === "form" && errorCount > 0 && (
            <span className={styles.errorCount}>
              <AlertCircleIcon size={16} />
              {errorCount === 1 ? "1 error" : `${errorCount} errors`}
            </span>
          )}
          <label className={styles.checkLabel}>
            <input type="checkbox" className="check" checked={force} onChange={(e) => setForce(e.target.checked)} />
            Send anyway if invalid
          </label>
          <span className={styles.small}>{hint}</span>
          <button type="button" className={forcing ? `${styles.send} ${styles.sendForce}` : styles.send} disabled={sendDisabled} onClick={send}>
            <SendIcon size={16} />
            {sending ? "Sending…" : sendLabel}
          </button>
        </div>
      </section>

      <ResultColumn
        outcome={outcome}
        tab={tab}
        payloadText={payload}
        validation={{ pending: validation.pending, errors: payloadErrors, headerErrors, others: otherDiags, message: validation.result?.message || messageName }}
        onFocusField={(path) => {
          const el = document.getElementById(fieldId(path));
          el?.focus();
          el?.scrollIntoView({ block: "center" });
        }}
      />
    </div>
  );
}

function ValidationLine({ pending, valid, message, errors, others }: { pending: boolean; valid: boolean; message: string; errors: { path: string; message: string }[]; others: Diagnostic[] }) {
  if (pending) return <div className={`${styles.validLine} muted`}>Checking…</div>;
  if (valid)
    return (
      <div className={styles.validLine}>
        <CheckCircleIcon size={16} />
        Valid against <span className="mono">{message}</span>
      </div>
    );
  if (errors.length === 0 && others.length === 0) return null;
  return (
    <div className={styles.problems}>
      {errors.map((e, i) => (
        <span key={`e${i}`} className={styles.problem}>
          <span className="mono">{e.path || "/"}</span> <span>{e.message}</span>
        </span>
      ))}
      {others.map((d, i) => (
        <span key={`d${i}`} className={styles.problem}>
          <span>{d.message}</span>
          {d.hint && <span className="muted"> — {d.hint}</span>}
        </span>
      ))}
    </div>
  );
}

