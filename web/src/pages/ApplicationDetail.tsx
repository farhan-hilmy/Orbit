import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, ArrowRight, KeyRound, Pencil, PlugZap, Trash2, Unplug } from "lucide-react";
import { api, qs, type Activity, type Application, type Credential, type Health, type IssuedCredential } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { useToast } from "../lib/context";
import { fmtDateTime, fmtNum, integrationLabel, timeAgo } from "../lib/format";
import { ActivityRow } from "../components/activity";
import { AppIcon, ConfirmDialog, DemoBadge, EmptyState, ErrorState, HealthBadge, Modal, Skeleton, SkeletonRows, Tabs } from "../components/ui";
import { CredentialReveal, EnvelopeReference, IntegrationSnippets } from "../components/integrate";
import { AppForm } from "./Applications";

type Tab = "overview" | "integrate" | "credentials";

export function ApplicationDetailPage() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  const toast = useToast();
  const app = useQuery(`app:${id}`, () => api.get<{ data: Application }>(`/applications/${id}`));
  const health = useQuery(`health:${id}`, () => api.get<{ data: Health }>(`/integrations/${id}/health`));
  const recent = useQuery(`app-recent:${id}`, () => api.get<{ data: Activity[] }>(`/activities${qs({ application: id, limit: 8 })}`));
  const creds = useQuery(`creds:${id}`, () => api.get<{ data: Credential[] }>(`/applications/${id}/credentials`));
  const [tab, setTab] = useState<Tab>("overview");
  const [dialog, setDialog] = useState<"edit" | "regen" | "disconnect" | "delete" | null>(null);
  const [issued, setIssued] = useState<IssuedCredential>();

  if (app.error) return <div className="page"><ErrorState error={app.error} onRetry={app.reload} /></div>;
  const a = app.data?.data;
  const reloadAll = () => {
    app.reload();
    health.reload();
    creds.reload();
  };

  return (
    <div className="page">
      <div className="breadcrumb">
        <Link to="/applications" className="row" style={{ gap: 4 }}>
          <ArrowLeft size={13} /> Applications
        </Link>
      </div>
      <div className="page-head">
        {a ? (
          <div className="row" style={{ gap: 12 }}>
            <AppIcon name={a.name} color={a.color} iconUrl={a.icon_url} size={40} seed={a.slug} />
            <div>
              <div className="row-wrap">
                <h1>{a.name}</h1>
                {health.data && <HealthBadge status={health.data.data.status} title={health.data.data.status_reason} />}
                {a.is_demo && <DemoBadge />}
              </div>
              <p>
                <span className="mono">{a.slug}</span> · {integrationLabel[a.integration_type]}
                {a.description && <> · {a.description}</>}
              </p>
            </div>
          </div>
        ) : (
          <Skeleton h={40} w={300} />
        )}
        {a && (
          <div className="actions">
            <button className="btn" onClick={() => setDialog("edit")}>
              <Pencil size={14} /> Edit
            </button>
            <button className="btn" onClick={() => setDialog("regen")}>
              {a.status === "disconnected" ? <PlugZap size={14} /> : <KeyRound size={14} />}
              {a.status === "disconnected" ? "Reconnect" : "Regenerate key"}
            </button>
            {a.status === "active" && (
              <button className="btn" onClick={() => setDialog("disconnect")}>
                <Unplug size={14} /> Disconnect
              </button>
            )}
            <button className="btn btn-ghost" style={{ color: "var(--crit-text)" }} onClick={() => setDialog("delete")}>
              <Trash2 size={14} /> Delete
            </button>
          </div>
        )}
      </div>

      {a?.status === "disconnected" && (
        <div className="callout warn" style={{ marginBottom: 14 }}>
          <Unplug size={15} />
          <span>
            This integration is disconnected: its keys are revoked and events are refused. Its history is kept. Reconnect to issue a new key.
          </span>
        </div>
      )}

      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { value: "overview", label: "Overview" },
          { value: "integrate", label: "Integration guide" },
          { value: "credentials", label: "Credentials" },
        ]}
      />

      {tab === "overview" && (
        <div className="grid g-main-side">
          <div className="card">
            <div className="card-head">
              <h2>Recent activity</h2>
              <span className="spacer" />
              <Link to={`/activity?application=${id}`} className="row" style={{ gap: 4, fontSize: 12.5 }}>
                All activity <ArrowRight size={13} />
              </Link>
            </div>
            {!recent.data ? (
              <SkeletonRows rows={5} />
            ) : recent.data.data.length === 0 ? (
              <EmptyState icon={<PlugZap size={20} />} title="No events yet" action={<button className="btn" onClick={() => setTab("integrate")}>Open integration guide</button>}>
                Send a first event with this application's key.
              </EmptyState>
            ) : (
              recent.data.data.map((r) => <ActivityRow key={r.id} a={r} compact onSelect={() => nav(`/activity?event=${r.id}`)} />)
            )}
          </div>
          <div className="card">
            <div className="card-head">
              <h2>Details</h2>
            </div>
            <div className="card-body">
              {a ? (
                <dl className="kv" style={{ gridTemplateColumns: "130px 1fr" }}>
                  <dt>Identifier</dt>
                  <dd className="mono">{a.slug}</dd>
                  <dt>Integration</dt>
                  <dd>{integrationLabel[a.integration_type]}</dd>
                  <dt>Connection</dt>
                  <dd>{a.status === "active" ? "Connected" : "Disconnected"}</dd>
                  <dt>Connected</dt>
                  <dd>{fmtDateTime(a.connected_at)}</dd>
                  <dt>Last event</dt>
                  <dd>{a.last_accepted_at ? `${timeAgo(a.last_accepted_at)} (${fmtDateTime(a.last_accepted_at)})` : "never"}</dd>
                  <dt>Events received</dt>
                  <dd className="num">{fmtNum(a.total_events)}</dd>
                  <dt>Rejected</dt>
                  <dd className="num">
                    {fmtNum(a.rejected_events)} <Link to={`/health/${a.id}`} style={{ fontSize: 12 }}>integration log</Link>
                  </dd>
                  <dt>Active key</dt>
                  <dd className="mono" style={{ fontSize: 11.5 }}>
                    {a.credential?.hint ?? <span className="faint">none</span>}
                  </dd>
                  <dt>Application ID</dt>
                  <dd className="mono faint" style={{ fontSize: 11.5 }}>
                    {a.id}
                  </dd>
                </dl>
              ) : (
                <Skeleton h={200} />
              )}
            </div>
          </div>
        </div>
      )}

      {tab === "integrate" && a && (
        <div className="grid g-2">
          <div className="card">
            <div className="card-head">
              <h2>Send events</h2>
            </div>
            <div className="card-body">
              <p className="muted" style={{ marginTop: 0 }}>
                Use the key shown when the application was registered (it is never displayed again). Lost it? Regenerate it from the Credentials tab.
              </p>
              <IntegrationSnippets app={a} />
              <div className="section-title">Responses</div>
              <dl className="kv" style={{ gridTemplateColumns: "60px 1fr" }}>
                <dt className="mono">202</dt>
                <dd>Accepted and stored.</dd>
                <dt className="mono">200</dt>
                <dd>Duplicate — an event with this id was already stored; nothing changed.</dd>
                <dt className="mono">401</dt>
                <dd>Missing, wrong or revoked key.</dd>
                <dt className="mono">413</dt>
                <dd>Body too large.</dd>
                <dt className="mono">422</dt>
                <dd>Invalid envelope; the response lists every problem field.</dd>
                <dt className="mono">429</dt>
                <dd>Rate limited; retry after the delay in the response.</dd>
              </dl>
            </div>
          </div>
          <div className="card">
            <div className="card-head">
              <h2>Event envelope</h2>
            </div>
            <div className="card-body">
              <EnvelopeReference slug={a.slug} />
            </div>
          </div>
        </div>
      )}

      {tab === "credentials" && (
        <div className="card">
          <div className="card-head">
            <h2>Ingestion keys</h2>
            <span className="sub">only a hash of each key is stored</span>
            <span className="spacer" />
            <button className="btn btn-sm" onClick={() => setDialog("regen")}>
              <KeyRound size={13} /> {a?.status === "disconnected" ? "Reconnect" : "Regenerate"}
            </button>
          </div>
          {!creds.data ? (
            <SkeletonRows rows={3} />
          ) : creds.data.data.length === 0 ? (
            <EmptyState icon={<KeyRound size={20} />} title="No keys">
              Regenerate to issue a key.
            </EmptyState>
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>Key</th>
                    <th>Status</th>
                    <th>Created</th>
                    <th>Last used</th>
                  </tr>
                </thead>
                <tbody>
                  {creds.data.data.map((c) => (
                    <tr key={c.id}>
                      <td className="mono">{c.hint}</td>
                      <td>{c.revoked_at ? <span className="badge">Revoked {timeAgo(c.revoked_at)}</span> : <span className="badge b-good">Active</span>}</td>
                      <td className="muted">{fmtDateTime(c.created_at)}</td>
                      <td className="muted">{timeAgo(c.last_used_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {a && dialog === "edit" && (
        <Modal title={`Edit ${a.name}`} onClose={() => setDialog(null)} wide bare>
          <AppForm
            isEdit
            initial={a}
            submitLabel="Save changes"
            onCancel={() => setDialog(null)}
            onSubmit={async (v) => {
              await api.patch(`/applications/${a.id}`, v);
              setDialog(null);
              toast.push("success", "Application updated");
              reloadAll();
            }}
          />
        </Modal>
      )}
      {a && dialog === "regen" && (
        <ConfirmDialog
          title={a.status === "disconnected" ? `Reconnect ${a.name}?` : `Regenerate the key for ${a.name}?`}
          description={
            a.status === "disconnected"
              ? "A new ingestion key will be issued and the integration will accept events again."
              : "A new key will be issued and the current key stops working immediately. Update the application's configuration before it sends its next event."
          }
          confirmLabel={a.status === "disconnected" ? "Reconnect" : "Regenerate key"}
          danger={a.status !== "disconnected"}
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            const r = await api.post<{ data: Application; credential: IssuedCredential }>(`/applications/${a.id}/credentials`);
            setDialog(null);
            setIssued(r.credential);
            reloadAll();
          }}
        />
      )}
      {a && dialog === "disconnect" && (
        <ConfirmDialog
          title={`Disconnect ${a.name}?`}
          description="All of its keys are revoked and new events are refused. Its activity history stays in Orbit. You can reconnect later with a new key."
          confirmLabel="Disconnect"
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            await api.post(`/applications/${a.id}/disconnect`);
            setDialog(null);
            toast.push("success", `${a.name} disconnected`);
            reloadAll();
          }}
        />
      )}
      {a && dialog === "delete" && (
        <ConfirmDialog
          title={`Delete ${a.name}?`}
          description={`This permanently deletes the application, its keys and all ${fmtNum(a.total_events)} of its events and reports. This cannot be undone.`}
          confirmText={a.slug}
          confirmLabel="Delete application"
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            await api.del(`/applications/${a.id}`);
            toast.push("success", `${a.name} deleted`);
            nav("/applications");
          }}
        />
      )}
      {a && issued && <CredentialReveal app={a} credential={issued} onClose={() => setIssued(undefined)} />}
    </div>
  );
}
