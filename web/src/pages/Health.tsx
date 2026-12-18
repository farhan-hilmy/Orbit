import { Fragment, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, ChevronDown, ChevronRight, HeartPulse, ScrollText } from "lucide-react";
import { api, qs, type Health, type HealthStatus, type IngestPoint, type LogEntry, type RangeName } from "../lib/api";
import { useInterval, useQuery } from "../lib/hooks";
import { usePrefs } from "../lib/context";
import { fmtDateTime, fmtNum, integrationLabel, timeAgo } from "../lib/format";
import { StackedBars } from "../components/charts";
import { AppIcon, AppRefView, DemoBadge, EmptyState, ErrorState, HealthBadge, JsonView, RANGE_OPTIONS, Seg, SeverityBadge, Skeleton, SkeletonRows, Stat, healthLabel } from "../components/ui";

const ORDER: HealthStatus[] = ["failing", "degraded", "awaiting", "healthy", "idle", "disconnected"];
const INGEST_SERIES = [
  { key: "rejected" as const, label: "Rejected", color: "var(--crit)" },
  { key: "accepted" as const, label: "Accepted", color: "var(--series-1)" },
];

const typeLabel: Record<string, string> = {
  "ingestion.rejected": "Invalid payload",
  "ingestion.auth_failed": "Authentication failure",
  "ingestion.malformed": "Malformed request",
  "ingestion.rate_limited": "Rate limited",
  "ingestion.duplicate": "Duplicate ignored",
  "ingestion.first_event": "First event",
  "integration.connected": "Connected",
  "integration.disconnected": "Disconnected",
  "credential.issued": "Key issued",
  "credential.rotated": "Key rotated",
};

export function IntegrationLog({ appId, showApp }: { appId?: string; showApp?: boolean }) {
  const [severity, setSeverity] = useState<"" | "error" | "warning,error">("");
  const [extra, setExtra] = useState<LogEntry[]>([]);
  const [next, setNext] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const base = appId ? `/integrations/${appId}/activities` : "/integrations/activities";
  const q = useQuery(`ilog:${base}:${severity}`, async () => {
    const r = await api.get<{ data: LogEntry[]; next_before: string | null }>(base + qs({ severity, limit: 50 }));
    setExtra([]);
    setNext(r.next_before);
    return r;
  });
  const rows = [...(q.data?.data ?? []), ...extra];

  return (
    <div className="card">
      <div className="card-head">
        <ScrollText size={15} />
        <h2>Integration log</h2>
        <span className="sub hide-sm">delivery and connection events — not application activity</span>
        <span className="spacer" />
        <Seg
          label="Severity"
          value={severity}
          onChange={setSeverity}
          options={[
            { value: "", label: "All" },
            { value: "warning,error", label: "Problems" },
            { value: "error", label: "Errors" },
          ]}
        />
      </div>
      {q.error ? (
        <ErrorState error={q.error} onRetry={q.reload} />
      ) : !q.data ? (
        <SkeletonRows rows={5} />
      ) : rows.length === 0 ? (
        <EmptyState icon={<HeartPulse size={20} />} title={severity ? "No problems recorded" : "Nothing recorded yet"}>
          {severity ? "Every delivery in the log was accepted." : "Connection changes and delivery problems will be listed here."}
        </EmptyState>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th style={{ width: 24 }} />
                <th>When</th>
                {showApp && <th>Application</th>}
                <th>Type</th>
                <th>Message</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e) => (
                <Fragment key={e.id}>
                  <tr className="clickable" onClick={() => setOpen(open === e.id ? null : e.id)} aria-expanded={open === e.id}>
                    <td>{open === e.id ? <ChevronDown size={14} /> : <ChevronRight size={14} />}</td>
                    <td className="muted" style={{ whiteSpace: "nowrap" }} title={fmtDateTime(e.occurred_at)}>
                      {timeAgo(e.occurred_at)}
                    </td>
                    {showApp && (
                      <td>
                        {e.application_name ? (
                          <AppRefView app={{ name: e.application_name, slug: e.application_slug ?? undefined, color: e.application_color, is_demo: e.is_demo }} size={16} />
                        ) : (
                          "—"
                        )}
                      </td>
                    )}
                    <td style={{ whiteSpace: "nowrap" }}>
                      <span className="row" style={{ gap: 6 }}>
                        <SeverityBadge severity={e.severity} />
                        {typeLabel[e.type] ?? e.type}
                      </span>
                    </td>
                    <td className="truncate" style={{ maxWidth: 460 }}>
                      {e.message}
                    </td>
                  </tr>
                  {open === e.id && (
                    <tr>
                      <td />
                      <td colSpan={showApp ? 4 : 3}>
                        <div className="faint" style={{ fontSize: 12, marginBottom: 6 }}>
                          {fmtDateTime(e.occurred_at)} · <span className="mono">{e.type}</span>
                        </div>
                        <div style={{ marginBottom: 6, overflowWrap: "anywhere" }}>{e.message}</div>
                        {Object.keys(e.details).length > 0 && <JsonView value={e.details} />}
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
          {next && (
            <div style={{ padding: 12, textAlign: "center" }}>
              <button
                className="btn"
                onClick={async () => {
                  const r = await api.get<{ data: LogEntry[]; next_before: string | null }>(base + qs({ severity, limit: 50, before: next }));
                  setExtra((x) => [...x, ...r.data]);
                  setNext(r.next_before);
                }}
              >
                Load older entries
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function HealthPage() {
  const nav = useNavigate();
  const { demo } = usePrefs();
  const q = useQuery("health-list", () => api.get<{ data: Health[]; summary: Record<HealthStatus, number> }>("/integrations"));
  useInterval(q.reload, 30_000);
  const list = (q.data?.data ?? []).filter((h) => !(demo === "exclude" && h.is_demo)).sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status));
  const counts = ORDER.map((s) => [s, list.filter((h) => h.status === s).length] as const).filter(([, n]) => n > 0);

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Integration Health</h1>
          <p>Is every application able to deliver events to Orbit?</p>
        </div>
        <div className="actions status-strip">
          {counts.map(([s, n]) => (
            <span key={s} className="row" style={{ gap: 4 }}>
              <HealthBadge status={s} /> <b className="num">{n}</b>
            </span>
          ))}
        </div>
      </div>

      {q.error ? (
        <ErrorState error={q.error} onRetry={q.reload} />
      ) : !q.data ? (
        <div className="health-grid">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} h={170} />
          ))}
        </div>
      ) : list.length === 0 ? (
        <div className="card">
          <EmptyState icon={<HeartPulse size={20} />} title="No integrations" action={<Link className="btn btn-primary" to="/applications?new=1">Register an application</Link>}>
            Integration health appears once an application is registered.
          </EmptyState>
        </div>
      ) : (
        <div className="health-grid" style={{ marginBottom: 16 }}>
          {list.map((h) => (
            <button key={h.application_id} className="card health-card" onClick={() => nav(`/health/${h.application_id}`)}>
              <div className="row">
                <AppIcon name={h.name} color={h.color} iconUrl={h.icon_url} size={26} seed={h.slug} />
                <div className="truncate" style={{ flex: 1 }}>
                  <div className="row" style={{ gap: 6 }}>
                    <b className="truncate">{h.name}</b>
                    {h.is_demo && <DemoBadge />}
                  </div>
                  <div className="faint" style={{ fontSize: 12 }}>
                    {integrationLabel[h.integration_type]}
                  </div>
                </div>
                <HealthBadge status={h.status} />
              </div>
              <div className="muted" style={{ fontSize: 12.5 }}>
                {h.status_reason}
              </div>
              <div className="mini-stats">
                <div>
                  <b>{fmtNum(h.last_24h.accepted)}</b>
                  <span>accepted · 24h</span>
                </div>
                <div>
                  <b style={{ color: h.last_24h.rejected ? "var(--crit-text)" : undefined }}>{fmtNum(h.last_24h.rejected)}</b>
                  <span>rejected · 24h</span>
                </div>
                <div>
                  <b style={{ fontSize: 13 }}>{timeAgo(h.last_successful_event_at)}</b>
                  <span>last success</span>
                </div>
              </div>
              {h.last_error && (
                <div className="faint truncate" style={{ fontSize: 12 }} title={h.last_error.message}>
                  Last error {timeAgo(h.last_error.occurred_at)}: {h.last_error.message}
                </div>
              )}
            </button>
          ))}
        </div>
      )}

      <IntegrationLog showApp />
    </div>
  );
}

export function IntegrationDetailPage() {
  const { id = "" } = useParams();
  const [range, setRange] = useState<RangeName>("24h");
  const q = useQuery(`ihealth:${id}:${range}`, () => api.get<{ data: Health; trend: IngestPoint[] }>(`/integrations/${id}/health${qs({ range })}`));
  useInterval(q.reload, 30_000);
  if (q.error) return <div className="page"><ErrorState error={q.error} onRetry={q.reload} /></div>;
  const h = q.data?.data;
  const w = h?.last_24h;

  return (
    <div className="page">
      <div className="breadcrumb">
        <Link to="/health" className="row" style={{ gap: 4 }}>
          <ArrowLeft size={13} /> Integration Health
        </Link>
      </div>
      <div className="page-head">
        {h ? (
          <div className="row" style={{ gap: 12 }}>
            <AppIcon name={h.name} color={h.color} iconUrl={h.icon_url} size={36} seed={h.slug} />
            <div>
              <div className="row-wrap">
                <h1>{h.name}</h1>
                <HealthBadge status={h.status} />
                {h.is_demo && <DemoBadge />}
              </div>
              <p>{h.status_reason}</p>
            </div>
          </div>
        ) : (
          <Skeleton h={36} w={260} />
        )}
        <div className="actions">
          <Link className="btn" to={`/applications/${id}`}>
            Application settings
          </Link>
        </div>
      </div>

      <div className="stats">
        <Stat label="Connection" value={h ? (h.connection_status === "active" ? "Connected" : "Disconnected") : <Skeleton h={24} w={80} />} foot={h && `since ${fmtDateTime(h.connected_at)}`} />
        <Stat label="Last successful event" value={h ? timeAgo(h.last_successful_event_at) : <Skeleton h={24} w={80} />} foot={h && fmtDateTime(h.last_successful_event_at)} />
        <Stat label="Last delivery attempt" value={h ? timeAgo(h.last_event_at) : <Skeleton h={24} w={80} />} foot="accepted or rejected" />
        <Stat label="Events received" value={h ? fmtNum(h.total_events) : <Skeleton h={24} w={80} />} foot="all time" />
        <Stat label="Rejected deliveries" value={h ? fmtNum(h.rejected_events) : <Skeleton h={24} w={80} />} foot="all time" />
      </div>

      <div className="grid g-main-side" style={{ marginBottom: 14 }}>
        <div className="card">
          <div className="card-head">
            <h2>Event ingestion</h2>
            <span className="sub">accepted vs rejected deliveries</span>
            <span className="spacer" />
            <Seg label="Time range" value={range} onChange={setRange} options={RANGE_OPTIONS} />
          </div>
          <div className="card-body">
            {q.data ? (
              <StackedBars title="Accepted and rejected deliveries" points={q.data.trend} series={INGEST_SERIES} bucketHours={range === "24h" ? 1 : range === "7d" ? 6 : 24} height={200} />
            ) : (
              <Skeleton h={230} />
            )}
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Last 24 hours</h2>
          </div>
          <div className="card-body">
            {w ? (
              <dl className="kv" style={{ gridTemplateColumns: "1fr auto" }}>
                <dt>Accepted events</dt>
                <dd className="num">{fmtNum(w.accepted)}</dd>
                <dt>Rejected deliveries</dt>
                <dd className="num" style={{ fontWeight: 600 }}>
                  {fmtNum(w.rejected)}
                </dd>
                <dt>· Authentication failures</dt>
                <dd className="num">{fmtNum(w.auth_failures)}</dd>
                <dt>· Invalid payloads</dt>
                <dd className="num">{fmtNum(w.invalid_payloads)}</dd>
                <dt>· Malformed / too large</dt>
                <dd className="num">{fmtNum(w.malformed)}</dd>
                <dt>· Rate limited</dt>
                <dd className="num">{fmtNum(w.rate_limited)}</dd>
                <dt>Duplicates ignored</dt>
                <dd className="num">{fmtNum(w.duplicates)}</dd>
              </dl>
            ) : (
              <Skeleton h={180} />
            )}
            {h?.last_error && (
              <div className="callout crit" style={{ marginTop: 12 }}>
                <div>
                  <b>Most recent error · {timeAgo(h.last_error.occurred_at)}</b>
                  <div style={{ overflowWrap: "anywhere" }}>{h.last_error.message}</div>
                </div>
              </div>
            )}
            {h && <p className="faint" style={{ fontSize: 12, marginBottom: 0 }}>Status is {healthLabel(h.status).toLowerCase()}: {h.status_reason.toLowerCase()}.</p>}
          </div>
        </div>
      </div>

      <IntegrationLog appId={id} />
    </div>
  );
}
