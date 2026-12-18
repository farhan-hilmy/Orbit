import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  CircleDashed,
  CircleSlash,
  Clock,
  Copy,
  Check,
  MinusCircle,
  PauseCircle,
  RefreshCw,
  X,
  XCircle,
} from "lucide-react";
import type { ApiError, HealthStatus, OutcomeClass } from "../lib/api";
import { appColor } from "../lib/format";

// ---- application identity ----

export function AppIcon({ name, color, iconUrl, size = 22, seed }: { name: string; color?: string; iconUrl?: string; size?: number; seed?: string }) {
  const [broken, setBroken] = useState(false);
  const bg = appColor(color, seed ?? name);
  return (
    <span className="app-icon" style={{ width: size, height: size, background: bg, fontSize: size * 0.48 }} aria-hidden>
      {iconUrl && !broken ? <img src={iconUrl} alt="" onError={() => setBroken(true)} referrerPolicy="no-referrer" /> : name.trim().charAt(0).toUpperCase()}
    </span>
  );
}

export function AppRefView({ app, size = 18 }: { app: { name: string; slug?: string; color?: string | null; icon_url?: string; is_demo?: boolean }; size?: number }) {
  return (
    <span className="app-ref">
      <AppIcon name={app.name} color={app.color ?? undefined} iconUrl={app.icon_url} size={size} seed={app.slug} />
      <span className="truncate">{app.name}</span>
      {app.is_demo && <DemoBadge />}
    </span>
  );
}

export function DemoBadge() {
  return (
    <span className="badge b-demo" title="Demonstration data — not received from a real integration">
      Demo
    </span>
  );
}

// ---- status badges (always icon + label, never colour alone) ----

const healthMeta: Record<HealthStatus, { label: string; cls: string; icon: ReactNode }> = {
  healthy: { label: "Healthy", cls: "b-good", icon: <CheckCircle2 size={13} /> },
  degraded: { label: "Degraded", cls: "b-warn", icon: <AlertTriangle size={13} /> },
  failing: { label: "Failing", cls: "b-crit", icon: <XCircle size={13} /> },
  idle: { label: "Idle", cls: "", icon: <PauseCircle size={13} /> },
  awaiting: { label: "Awaiting events", cls: "b-info", icon: <Clock size={13} /> },
  disconnected: { label: "Disconnected", cls: "", icon: <CircleSlash size={13} /> },
};

export function HealthBadge({ status, title }: { status: HealthStatus; title?: string }) {
  const m = healthMeta[status];
  return (
    <span className={`badge ${m.cls}`} title={title}>
      {m.icon}
      {m.label}
    </span>
  );
}

export const healthLabel = (s: HealthStatus) => healthMeta[s].label;

export function OutcomeBadge({ cls, status }: { cls: OutcomeClass | null; status: string | null }) {
  if (!cls || !status) return null;
  const m =
    cls === "success"
      ? { c: "b-good", i: <CheckCircle2 size={12} /> }
      : cls === "failure"
        ? { c: "b-crit", i: <XCircle size={12} /> }
        : { c: "", i: <MinusCircle size={12} /> };
  return (
    <span className={`badge ${m.c}`} title={`Outcome reported by the application: ${status}`}>
      {m.i}
      {status}
    </span>
  );
}

export function OutcomeIcon({ cls }: { cls: OutcomeClass | null }) {
  if (cls === "success") return <CheckCircle2 size={16} color="var(--good)" aria-label="success" />;
  if (cls === "failure") return <XCircle size={16} color="var(--crit)" aria-label="failure" />;
  if (cls === "neutral") return <MinusCircle size={16} color="var(--neutral-mark)" aria-label="neutral outcome" />;
  return <CircleDashed size={16} color="var(--text-3)" aria-label="no outcome" />;
}

export function SeverityBadge({ severity }: { severity: "info" | "warning" | "error" }) {
  if (severity === "error")
    return (
      <span className="badge b-crit">
        <AlertCircle size={12} />
        Error
      </span>
    );
  if (severity === "warning")
    return (
      <span className="badge b-warn">
        <AlertTriangle size={12} />
        Warning
      </span>
    );
  return <span className="badge b-info">Info</span>;
}

// ---- states ----

export function EmptyState({ icon, title, children, action }: { icon: ReactNode; title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty">
      <div className="icon">{icon}</div>
      <h3>{title}</h3>
      {children && <p>{children}</p>}
      {action}
    </div>
  );
}

export function ErrorState({ error, onRetry }: { error: ApiError; onRetry?: () => void }) {
  return (
    <div className="empty" role="alert">
      <div className="icon" style={{ background: "var(--crit-soft)", color: "var(--crit-text)" }}>
        <AlertCircle size={20} />
      </div>
      <h3>{error.status === 404 ? "Not found" : "Something went wrong"}</h3>
      <p>{error.message}</p>
      {onRetry && (
        <button className="btn" onClick={onRetry}>
          <RefreshCw size={14} /> Try again
        </button>
      )}
    </div>
  );
}

export function Skeleton({ h = 14, w = "100%", style }: { h?: number; w?: number | string; style?: React.CSSProperties }) {
  return <div className="skeleton" style={{ height: h, width: w, ...style }} />;
}

export function SkeletonRows({ rows = 6 }: { rows?: number }) {
  return (
    <div style={{ padding: 14, display: "flex", flexDirection: "column", gap: 14 }} aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="row" style={{ gap: 12 }}>
          <Skeleton h={20} w={20} />
          <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: 6 }}>
            <Skeleton h={12} w={`${40 + ((i * 17) % 40)}%`} />
            <Skeleton h={10} w={`${25 + ((i * 23) % 30)}%`} />
          </div>
        </div>
      ))}
    </div>
  );
}

// ---- overlays ----

function useEscape(onClose: () => void) {
  useEffect(() => {
    const fn = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  }, [onClose]);
}

export function Modal({ title, description, children, footer, onClose, wide, bare }: { title: string; description?: ReactNode; children?: ReactNode; footer?: ReactNode; onClose: () => void; wide?: boolean; bare?: boolean }) {
  useEscape(onClose);
  const id = useId();
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`modal${wide ? " wide" : ""}`} role="dialog" aria-modal="true" aria-labelledby={id}>
        <div className="modal-head">
          <h2 id={id}>{title}</h2>
          {description && <p>{description}</p>}
        </div>
        {children && (bare ? children : <div className="modal-body">{children}</div>)}
        {footer && <div className="modal-foot">{footer}</div>}
      </div>
    </div>
  );
}

/** Confirmation for destructive actions. With `confirmText`, the user must type it. */
export function ConfirmDialog({
  title,
  description,
  confirmLabel,
  confirmText,
  danger = true,
  onConfirm,
  onClose,
}: {
  title: string;
  description: ReactNode;
  confirmLabel: string;
  confirmText?: string;
  danger?: boolean;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ok = !confirmText || typed === confirmText;
  return (
    <Modal
      title={title}
      description={description}
      onClose={() => !busy && onClose()}
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button
            className={`btn ${danger ? "btn-danger" : "btn-primary"}`}
            disabled={!ok || busy}
            onClick={async () => {
              setBusy(true);
              setErr(undefined);
              try {
                await onConfirm();
              } catch (e) {
                setErr((e as Error).message);
                setBusy(false);
              }
            }}
          >
            {busy && <span className="spinner" />}
            {confirmLabel}
          </button>
        </>
      }
    >
      {confirmText && (
        <label className="field">
          <span>
            Type <code>{confirmText}</code> to confirm
          </span>
          <input className="input" value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
        </label>
      )}
      {err && <div className="callout crit">{err}</div>}
    </Modal>
  );
}

export function Drawer({ children, onClose, title, actions }: { children: ReactNode; onClose: () => void; title: ReactNode; actions?: ReactNode }) {
  useEscape(onClose);
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <aside className="drawer" role="dialog" aria-modal="true">
        <div className="drawer-head">
          <div className="truncate" style={{ flex: 1 }}>
            {title}
          </div>
          {actions}
          <button className="btn btn-ghost btn-icon" onClick={onClose} aria-label="Close">
            <X size={16} />
          </button>
        </div>
        <div className="drawer-body">{children}</div>
      </aside>
    </div>
  );
}

// ---- misc ----

export function CopyButton({ text, label }: { text: string; label?: string }) {
  const [done, setDone] = useState(false);
  const t = useRef<number>(undefined);
  return (
    <button
      type="button"
      className={label ? "btn btn-sm" : "btn btn-sm btn-ghost btn-icon"}
      aria-label={label ?? "Copy to clipboard"}
      title="Copy to clipboard"
      onClick={() => {
        navigator.clipboard?.writeText(text).then(() => {
          setDone(true);
          clearTimeout(t.current);
          t.current = window.setTimeout(() => setDone(false), 1500);
        });
      }}
    >
      {done ? <Check size={13} /> : <Copy size={13} />}
      {label && (done ? "Copied" : label)}
    </button>
  );
}

/** Pretty-printed, syntax-highlighted JSON. Rendered as text nodes (no HTML injection). */
export function JsonView({ value }: { value: unknown }) {
  const text = JSON.stringify(value, null, 2) ?? "null";
  const parts: ReactNode[] = [];
  const re = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let i = 0;
  while ((m = re.exec(text))) {
    if (m.index > last) parts.push(text.slice(last, m.index));
    if (m[1]) {
      parts.push(
        <span key={i++} className={m[2] ? "k" : "s"}>
          {m[1]}
        </span>,
      );
      if (m[2]) parts.push(m[2]);
    } else if (m[3]) parts.push(<span key={i++} className="b">{m[3]}</span>);
    else parts.push(<span key={i++} className="n">{m[4]}</span>);
    last = re.lastIndex;
  }
  parts.push(text.slice(last));
  return (
    <div style={{ position: "relative" }}>
      <div style={{ position: "absolute", top: 6, right: 6 }}>
        <CopyButton text={text} />
      </div>
      <pre className="json">{parts}</pre>
    </div>
  );
}

export function Seg<T extends string>({ value, options, onChange, label }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; label: string }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={value === o.value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Tabs<T extends string>({ value, tabs, onChange }: { value: T; tabs: { value: T; label: ReactNode }[]; onChange: (v: T) => void }) {
  return (
    <div className="tabs" role="tablist">
      {tabs.map((t) => (
        <button key={t.value} role="tab" aria-selected={value === t.value} onClick={() => onChange(t.value)}>
          {t.label}
        </button>
      ))}
    </div>
  );
}

export function Stat({ label, value, foot, icon }: { label: string; value: ReactNode; foot?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="card stat">
      <div className="stat-label">
        {icon}
        {label}
      </div>
      <div className="stat-value num">{value}</div>
      {foot && <div className="stat-foot">{foot}</div>}
    </div>
  );
}

export function Field({ label, hint, error, children }: { label: string; hint?: ReactNode; error?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
      {error ? <span className="err">{error}</span> : hint ? <span className="hint">{hint}</span> : null}
    </label>
  );
}

export const RANGE_OPTIONS = [
  { value: "24h" as const, label: "24h" },
  { value: "7d" as const, label: "7d" },
  { value: "30d" as const, label: "30d" },
  { value: "90d" as const, label: "90d" },
];
