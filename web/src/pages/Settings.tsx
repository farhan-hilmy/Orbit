import { useState } from "react";
import { FlaskConical, ScrollText } from "lucide-react";
import { api, type AuditLog } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { usePrefs, useSession, useToast } from "../lib/context";
import { fmtDateTime, fmtNum } from "../lib/format";
import { ConfirmDialog, EmptyState, ErrorState, Seg, SkeletonRows } from "../components/ui";
import { usePublicUrl } from "../components/integrate";

const ENDPOINTS: [string, string, string][] = [
  ["POST", "/api/v1/events", "Ingest one event (application key)"],
  ["POST", "/api/v1/events/batch", "Ingest up to 100 events (application key)"],
  ["POST", "/api/v1/webhooks", "Ingest any JSON body as an event (application key)"],
  ["GET", "/api/v1/applications", "List applications"],
  ["POST", "/api/v1/applications", "Register an application"],
  ["GET · PATCH · DELETE", "/api/v1/applications/{id}", "Read, edit, delete"],
  ["POST", "/api/v1/applications/{id}/credentials", "Regenerate key (reconnects)"],
  ["POST", "/api/v1/applications/{id}/disconnect", "Revoke keys, keep history"],
  ["GET", "/api/v1/activities", "Activity feed (filters, search, cursor)"],
  ["GET", "/api/v1/activities/{id}", "Activity detail with original envelope"],
  ["GET", "/api/v1/integrations", "Health of every integration"],
  ["GET", "/api/v1/integrations/{id}/health", "Health and ingestion trend"],
  ["GET", "/api/v1/integrations/{id}/activities", "Integration log"],
  ["GET", "/api/v1/analytics/overview · /activity · /applications", "Aggregates"],
  ["GET", "/api/v1/reports · /reports/{id}", "Report Center"],
];

export function SettingsPage() {
  const { user } = useSession();
  const { theme, setTheme, demo, setDemo } = usePrefs();
  const toast = useToast();
  const base = usePublicUrl();
  const demoState = useQuery("demo", () => api.get<{ present: boolean; applications: number; events: number }>("/demo"));
  const audit = useQuery("audit", () => api.get<{ data: AuditLog[] }>("/audit-logs?limit=100"));
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [busy, setBusy] = useState(false);

  return (
    <div className="page" style={{ maxWidth: 1100 }}>
      <div className="page-head">
        <div>
          <h1>Settings</h1>
          <p>
            {user?.workspace_name} · signed in as {user?.email}
          </p>
        </div>
      </div>

      <div className="stack">
        <div className="card">
          <div className="card-head">
            <h2>Appearance</h2>
          </div>
          <div className="card-body row-wrap" style={{ gap: 16 }}>
            <span className="muted" style={{ minWidth: 120 }}>
              Theme
            </span>
            <Seg
              label="Theme"
              value={theme}
              onChange={setTheme}
              options={[
                { value: "system", label: "System" },
                { value: "light", label: "Light" },
                { value: "dark", label: "Dark" },
              ]}
            />
          </div>
        </div>

        <div className="card" id="demo">
          <div className="card-head">
            <FlaskConical size={15} />
            <h2>Demonstration data</h2>
          </div>
          <div className="card-body stack" style={{ gap: 12 }}>
            <p className="muted" style={{ margin: 0 }}>
              Five sample applications (Entropy, Synapse, Clockwork, GitHub, CI/CD) with three weeks of activity. Everything is labelled{" "}
              <span className="badge b-demo">Demo</span> and kept apart from real ingested events. Demo events go through the same validation as real
              ones.
            </p>
            <div className="row-wrap">
              {demoState.data?.present ? (
                <>
                  <span>
                    Loaded: <b>{fmtNum(demoState.data.applications)}</b> applications, <b>{fmtNum(demoState.data.events)}</b> events.
                  </span>
                  <span className="spacer" />
                  <button className="btn" onClick={() => setConfirmRemove(true)}>
                    Remove demonstration data
                  </button>
                </>
              ) : (
                <button
                  className="btn btn-primary"
                  disabled={busy || !demoState.data}
                  onClick={async () => {
                    setBusy(true);
                    try {
                      await api.post("/demo");
                      toast.push("success", "Demonstration data loaded");
                      demoState.reload();
                      audit.reload();
                    } catch (e) {
                      toast.push("error", (e as Error).message);
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  {busy && <span className="spinner" />}
                  Load demonstration data
                </button>
              )}
            </div>
            <div className="row-wrap" style={{ gap: 16 }}>
              <span className="muted" style={{ minWidth: 120 }}>
                In dashboards
              </span>
              <Seg
                label="Demonstration data in views"
                value={demo}
                onChange={setDemo}
                options={[
                  { value: "include", label: "Include demo data" },
                  { value: "exclude", label: "Real data only" },
                ]}
              />
            </div>
          </div>
        </div>

        <div className="card">
          <div className="card-head">
            <h2>Ingestion API</h2>
            <span className="sub">base URL {base}</span>
          </div>
          <div className="table-wrap">
            <table className="table">
              <tbody>
                {ENDPOINTS.map(([m, p, d]) => (
                  <tr key={p + m}>
                    <td className="mono" style={{ whiteSpace: "nowrap", color: "var(--text-3)" }}>
                      {m}
                    </td>
                    <td className="mono">{p}</td>
                    <td className="muted">{d}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="card-body faint" style={{ fontSize: 12.5, borderTop: "1px solid var(--border)" }}>
            Ingestion endpoints authenticate with an application key (<code>Authorization: Bearer orb_…</code> or <code>X-Orbit-Key</code>). Everything else
            uses your signed-in session. Orbit only observes: no endpoint triggers anything in a connected application.
          </div>
        </div>

        <div className="card">
          <div className="card-head">
            <ScrollText size={15} />
            <h2>Audit log</h2>
            <span className="sub">changes to applications, keys and workspace data</span>
          </div>
          {audit.error ? (
            <ErrorState error={audit.error} onRetry={audit.reload} />
          ) : !audit.data ? (
            <SkeletonRows rows={4} />
          ) : audit.data.data.length === 0 ? (
            <EmptyState icon={<ScrollText size={20} />} title="No changes recorded yet" />
          ) : (
            <div className="table-wrap" style={{ maxHeight: 460, overflowY: "auto" }}>
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Who</th>
                    <th>Action</th>
                    <th>Target</th>
                    <th className="hide-sm">IP</th>
                  </tr>
                </thead>
                <tbody>
                  {audit.data.data.map((l) => (
                    <tr key={l.id} title={Object.keys(l.details).length ? JSON.stringify(l.details) : undefined}>
                      <td className="muted" style={{ whiteSpace: "nowrap" }}>
                        {fmtDateTime(l.created_at)}
                      </td>
                      <td>{l.actor_email}</td>
                      <td>
                        <span className="tag">{l.action}</span>
                      </td>
                      <td>{l.target_name || <span className="faint">{l.target_type}</span>}</td>
                      <td className="muted mono hide-sm">{l.ip}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>

      {confirmRemove && (
        <ConfirmDialog
          title="Remove demonstration data?"
          description="Deletes the demo applications with their events, integration log and reports. Applications you registered are not touched."
          confirmLabel="Remove demo data"
          onClose={() => setConfirmRemove(false)}
          onConfirm={async () => {
            await api.del("/demo");
            setConfirmRemove(false);
            toast.push("success", "Demonstration data removed");
            demoState.reload();
            audit.reload();
          }}
        />
      )}
    </div>
  );
}
