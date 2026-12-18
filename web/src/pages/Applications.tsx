import { useState, type FormEvent } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { AppWindow, Plus } from "lucide-react";
import { api, ApiError, type Application, type Health, type IntegrationType, type IssuedCredential } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { usePrefs } from "../lib/context";
import { fmtNum, integrationLabel, timeAgo } from "../lib/format";
import { AppIcon, DemoBadge, EmptyState, ErrorState, Field, HealthBadge, Modal, SkeletonRows } from "../components/ui";
import { CredentialReveal } from "../components/integrate";

export const APP_COLORS = ["#4f46e5", "#7c3aed", "#0891b2", "#0d9488", "#16a34a", "#d97706", "#dc2626", "#db2777", "#57606a"];

export function slugify(s: string) {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63);
}

const TYPES: { value: IntegrationType; title: string; text: string }[] = [
  { value: "rest", title: "REST API", text: "Your app POSTs envelopes to /events." },
  { value: "webhook", title: "Webhook", text: "Point an existing webhook at Orbit; any JSON is accepted." },
  { value: "sdk", title: "SDK", text: "Send events from code with an Orbit SDK." },
];

export function AppForm({
  initial,
  submitLabel,
  onSubmit,
  onCancel,
  isEdit,
}: {
  initial: Partial<Application>;
  submitLabel: string;
  onSubmit: (v: Record<string, string>) => Promise<void>;
  onCancel: () => void;
  isEdit?: boolean;
}) {
  const [f, setF] = useState({
    name: initial.name ?? "",
    slug: initial.slug ?? "",
    description: initial.description ?? "",
    icon_url: initial.icon_url ?? "",
    color: initial.color || APP_COLORS[0],
    integration_type: initial.integration_type ?? ("rest" as IntegrationType),
  });
  const [slugTouched, setSlugTouched] = useState(Boolean(initial.slug));
  const [err, setErr] = useState<ApiError>();
  const [busy, setBusy] = useState(false);
  const slug = slugTouched ? f.slug : slugify(f.name);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr(undefined);
    try {
      const { slug: _s, ...rest } = f;
      await onSubmit(isEdit ? rest : { ...rest, slug });
    } catch (e) {
      setErr(e as ApiError);
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} style={{ display: "contents" }}>
      <div className="modal-body">
        <Field label="Name" error={err?.fieldError("name")}>
          <input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required maxLength={80} autoFocus placeholder="Entropy" />
        </Field>
        {!isEdit ? (
          <Field label="Application identifier" hint="Used as the event source. Lowercase letters, digits and dashes; cannot be changed later." error={err?.fieldError("slug")}>
            <input
              className="input mono"
              value={slug}
              onChange={(e) => {
                setSlugTouched(true);
                setF({ ...f, slug: e.target.value });
              }}
              required
              pattern="[a-z0-9][a-z0-9\-]{1,62}"
              placeholder="entropy"
            />
          </Field>
        ) : (
          <Field label="Application identifier" hint="Fixed once registered.">
            <input className="input mono" value={initial.slug} disabled />
          </Field>
        )}
        <Field label="Description" error={err?.fieldError("description")}>
          <textarea className="input" rows={2} maxLength={500} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} placeholder="What does this application do?" />
        </Field>
        <div className="field">
          <span>Integration type</span>
          <div className="grid g-3" style={{ gap: 8 }}>
            {TYPES.map((t) => (
              <label key={t.value} className="card" style={{ padding: 10, cursor: "pointer", borderColor: f.integration_type === t.value ? "var(--accent)" : undefined, boxShadow: f.integration_type === t.value ? "var(--focus)" : undefined }}>
                <input type="radio" name="itype" className="sr-only" checked={f.integration_type === t.value} onChange={() => setF({ ...f, integration_type: t.value })} />
                <div style={{ fontWeight: 600 }}>{t.title}</div>
                <div className="faint" style={{ fontSize: 12 }}>
                  {t.text}
                </div>
              </label>
            ))}
          </div>
        </div>
        <div className="grid g-2">
          <div className="field">
            <span>Color</span>
            <div className="row-wrap" role="radiogroup" aria-label="Application color">
              {APP_COLORS.map((c) => (
                <button
                  type="button"
                  key={c}
                  role="radio"
                  aria-checked={f.color === c}
                  aria-label={c}
                  onClick={() => setF({ ...f, color: c })}
                  style={{ width: 22, height: 22, borderRadius: 6, background: c, border: 0, cursor: "pointer", outline: f.color === c ? "2px solid var(--text)" : "none", outlineOffset: 2 }}
                />
              ))}
            </div>
          </div>
          <Field label="Icon URL" hint="Optional https image" error={err?.fieldError("icon_url")}>
            <input className="input" type="url" value={f.icon_url} onChange={(e) => setF({ ...f, icon_url: e.target.value })} placeholder="https://…/logo.png" />
          </Field>
        </div>
        <div className="row">
          <AppIcon name={f.name || "?"} color={f.color} iconUrl={f.icon_url} size={28} />
          <span className="faint">Preview</span>
        </div>
        {err && !err.fields.length && <div className="callout crit">{err.message}</div>}
      </div>
      <div className="modal-foot">
        <button type="button" className="btn" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
        <button className="btn btn-primary" disabled={busy}>
          {busy && <span className="spinner" />}
          {submitLabel}
        </button>
      </div>
    </form>
  );
}

export function ApplicationsPage() {
  const [sp, setSp] = useSearchParams();
  const nav = useNavigate();
  const { demo } = usePrefs();
  const apps = useQuery("apps", () => api.get<{ data: Application[] }>("/applications"));
  const health = useQuery("health-list", () => api.get<{ data: Health[] }>("/integrations"));
  const [issued, setIssued] = useState<{ app: Application; cred: IssuedCredential }>();
  const creating = sp.get("new") === "1";
  const healthOf = (id: string) => health.data?.data.find((h) => h.application_id === id);
  const list = (apps.data?.data ?? []).filter((a) => !(demo === "exclude" && a.is_demo));

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Applications</h1>
          <p>Applications connected to Orbit and how they send events.</p>
        </div>
        <div className="actions">
          <button className="btn btn-primary" onClick={() => setSp({ new: "1" })}>
            <Plus size={14} /> Register application
          </button>
        </div>
      </div>

      <div className="card">
        {apps.error ? (
          <ErrorState error={apps.error} onRetry={apps.reload} />
        ) : !apps.data ? (
          <SkeletonRows rows={5} />
        ) : list.length === 0 ? (
          <EmptyState icon={<AppWindow size={20} />} title="No applications yet" action={<button className="btn btn-primary" onClick={() => setSp({ new: "1" })}><Plus size={14} /> Register application</button>}>
            Each application gets its own ingestion key. Events it sends appear in the activity feed.
          </EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Application</th>
                  <th>Integration</th>
                  <th>Health</th>
                  <th className="r">Events</th>
                  <th>Last activity</th>
                  <th className="hide-sm">Connected</th>
                </tr>
              </thead>
              <tbody>
                {list.map((a) => {
                  const h = healthOf(a.id);
                  return (
                    <tr key={a.id} className="clickable" onClick={() => nav(`/applications/${a.id}`)}>
                      <td style={{ minWidth: 240 }}>
                        <div className="row">
                          <AppIcon name={a.name} color={a.color} iconUrl={a.icon_url} size={28} seed={a.slug} />
                          <div className="truncate">
                            <div className="row" style={{ gap: 6 }}>
                              <b>{a.name}</b>
                              {a.is_demo && <DemoBadge />}
                            </div>
                            <div className="faint mono truncate">{a.slug}</div>
                          </div>
                        </div>
                      </td>
                      <td>{integrationLabel[a.integration_type]}</td>
                      <td>{h ? <HealthBadge status={h.status} title={h.status_reason} /> : a.status}</td>
                      <td className="r num">{fmtNum(a.total_events)}</td>
                      <td className="muted">{timeAgo(a.last_accepted_at)}</td>
                      <td className="muted hide-sm">{a.connected_at ? new Date(a.connected_at).toLocaleDateString() : "—"}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {creating && (
        <Modal title="Register application" description="Orbit will generate an ingestion key for it." onClose={() => setSp({})} wide bare>
          <AppForm
            initial={{}}
            submitLabel="Register and generate key"
            onCancel={() => setSp({})}
            onSubmit={async (v) => {
              const r = await api.post<{ data: Application; credential: IssuedCredential }>("/applications", v);
              setSp({});
              apps.reload();
              health.reload();
              setIssued({ app: r.data, cred: r.credential });
            }}
          />
        </Modal>
      )}
      {issued && (
        <CredentialReveal
          app={issued.app}
          credential={issued.cred}
          onClose={() => {
            const id = issued.app.id;
            setIssued(undefined);
            nav(`/applications/${id}`);
          }}
        />
      )}
    </div>
  );
}
