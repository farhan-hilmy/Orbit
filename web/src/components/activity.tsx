import { useState } from "react";
import { Link } from "react-router-dom";
import { ExternalLink, FileText, Link2 } from "lucide-react";
import { api, type Activity, type Application } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { delay, fmtDateTime, timeAgo } from "../lib/format";
import { AppRefView, CopyButton, ErrorState, JsonView, OutcomeBadge, OutcomeIcon, SkeletonRows, Tabs } from "./ui";

export const OUTCOME_SERIES = [
  { key: "failure" as const, label: "Failure", color: "var(--crit)" },
  { key: "success" as const, label: "Success", color: "var(--good)" },
  { key: "neutral" as const, label: "Other outcome", color: "var(--neutral-mark)" },
  { key: "none" as const, label: "No outcome", color: "var(--none-mark)" },
];

export function ActivityRow({ a, selected, onSelect, compact }: { a: Activity; selected?: boolean; onSelect: () => void; compact?: boolean }) {
  return (
    <button className={`feed-item${selected ? " selected" : ""}`} onClick={onSelect} aria-current={selected || undefined}>
      <span style={{ paddingTop: 1 }}>
        <OutcomeIcon cls={a.outcome.class} />
      </span>
      <div style={{ minWidth: 0 }}>
        <div className="line1">
          <AppRefView app={a.application} size={16} />
          <span className="event-type">{a.event_type}</span>
          <OutcomeBadge cls={a.outcome.class} status={a.outcome.status} />
        </div>
        {a.summary && <div className="summary truncate">{a.summary}</div>}
        {!compact && (
          <div className="meta">
            <span className="tag">{a.category}</span>
            {a.subject.id && (
              <span className="truncate" title="Related resource">
                {a.subject.type ?? "resource"}: <span className="mono">{a.subject.id}</span>
              </span>
            )}
            {a.links.length > 0 && (
              <span className="row" style={{ gap: 3 }}>
                <Link2 size={12} />
                {a.links.length}
              </span>
            )}
          </div>
        )}
      </div>
      <div className="when">
        <div title={`Occurred ${fmtDateTime(a.occurred_at)}`}>{timeAgo(a.occurred_at)}</div>
        {!compact && (
          <div className="hide-sm" style={{ fontSize: 11 }} title={`Received ${fmtDateTime(a.received_at)}`}>
            {new Date(a.occurred_at).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" })}
          </div>
        )}
      </div>
    </button>
  );
}

type DetailResponse = { data: Activity; related: Activity[]; reports: { id: string; title: string; url: string }[] };

// metadata.targets: the systems an activity is about (e.g. the services an
// Entropy experiment broke), as a list of names.
function metaTargets(metadata: unknown): string[] {
  if (!metadata || typeof metadata !== "object") return [];
  const t = (metadata as Record<string, unknown>).targets;
  if (typeof t === "string") return [t];
  return Array.isArray(t) ? t.filter((x): x is string => typeof x === "string" && x !== "").slice(0, 20) : [];
}

export function ActivityDetail({ id, onNavigate }: { id: string; onNavigate?: (id: string) => void }) {
  const q = useQuery(`activity:${id}`, () => api.get<DetailResponse>(`/activities/${id}`));
  const apps = useQuery("apps", () => api.get<{ data: Application[] }>("/applications"));
  const [tab, setTab] = useState<"payload" | "metadata" | "envelope">("payload");

  if (q.error) return <ErrorState error={q.error} onRetry={q.reload} />;
  if (!q.data || q.data.data.id !== id) return <SkeletonRows rows={8} />;
  const { data: a, related, reports } = q.data;
  const targets = metaTargets(a.metadata);

  return (
    <div>
      <div className="row-wrap" style={{ marginBottom: 6 }}>
        <AppRefView app={a.application} size={20} />
        <OutcomeBadge cls={a.outcome.class} status={a.outcome.status} />
      </div>
      <h2 className="mono" style={{ fontSize: 16, marginBottom: 4 }}>
        {a.event_type}
      </h2>
      {a.summary && <p style={{ margin: "0 0 4px", color: "var(--text-2)" }}>{a.summary}</p>}

      <div className="section-title">Event</div>
      <dl className="kv">
        <dt>Event ID</dt>
        <dd className="row" style={{ gap: 4 }}>
          <span className="mono">{a.event_id}</span>
          <CopyButton text={a.event_id} />
        </dd>
        <dt>Source</dt>
        <dd>
          <Link to={`/applications/${a.application.id}`}>{a.application.name}</Link> <span className="tag">{a.source}</span>
        </dd>
        <dt>Category</dt>
        <dd>
          <span className="tag">{a.category}</span>
        </dd>
        <dt>Schema version</dt>
        <dd className="mono">{a.schema_version}</dd>
        <dt>Occurred at</dt>
        <dd>{fmtDateTime(a.occurred_at)}</dd>
        <dt>Received at</dt>
        <dd>
          {fmtDateTime(a.received_at)} <span className="faint">({delay(a.occurred_at, a.received_at)} after it occurred)</span>
        </dd>
        <dt>Outcome</dt>
        <dd>
          {a.outcome.status ? (
            <>
              <span className="mono">{a.outcome.status}</span> <span className="faint">· classified as {a.outcome.class}</span>
            </>
          ) : (
            <span className="faint">Not reported by the application</span>
          )}
        </dd>
        <dt>Related resource</dt>
        <dd>
          {a.subject.id ? (
            <>
              <span className="tag">{a.subject.type ?? "resource"}</span> <span className="mono">{a.subject.id}</span>
              {a.subject.name && <span className="muted"> — {a.subject.name}</span>}{" "}
              <Link to={`/activity?subject_id=${encodeURIComponent(a.subject.id)}`} style={{ fontSize: 12 }}>
                All activity for this resource
              </Link>
            </>
          ) : (
            <span className="faint">None</span>
          )}
        </dd>
        {targets.length > 0 && (
          <>
            <dt>Targets</dt>
            <dd className="stack" style={{ gap: 4 }}>
              {targets.map((t) => {
                // A target named like a connected application links to it.
                const app = apps.data?.data.find((x) => x.slug === t);
                return (
                  <span key={t} className="row-wrap" style={{ gap: 8 }}>
                    <span className="mono">{t}</span>
                    {app && (
                      <Link to={`/activity?application=${app.id}`} style={{ fontSize: 12 }}>
                        {app.name}'s activity
                      </Link>
                    )}
                    <Link to={`/activity?meta.targets=${encodeURIComponent(t)}`} style={{ fontSize: 12 }}>
                      Everything targeting {t}
                    </Link>
                  </span>
                );
              })}
            </dd>
          </>
        )}
        <dt>Orbit ID</dt>
        <dd className="mono faint">{a.id}</dd>
      </dl>

      {(a.links.length > 0 || reports.length > 0) && (
        <>
          <div className="section-title">Links & reports</div>
          <div className="stack" style={{ gap: 6 }}>
            {a.links.map((l, i) => (
              <a key={i} href={l.href} target="_blank" rel="noopener noreferrer" className="row" style={{ gap: 6 }}>
                {l.rel === "report" ? <FileText size={14} /> : <ExternalLink size={14} />}
                <span className="truncate">{l.title || l.href}</span>
                {l.rel && <span className="tag">{l.rel}</span>}
              </a>
            ))}
            {reports.length > 0 && (
              <div className="faint" style={{ fontSize: 12 }}>
                {reports.length === 1 ? "This report is" : `These ${reports.length} reports are`} listed in the <Link to="/reports">Report Center</Link>.
              </div>
            )}
          </div>
        </>
      )}

      <div className="section-title">Data</div>
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { value: "payload", label: "Payload" },
          { value: "metadata", label: "Metadata" },
          { value: "envelope", label: "Original envelope" },
        ]}
      />
      {tab === "envelope" && (
        <p className="faint" style={{ margin: "0 0 8px", fontSize: 12 }}>
          Exactly as the application sent it, including attributes Orbit does not interpret.
        </p>
      )}
      <JsonView value={tab === "payload" ? a.payload : tab === "metadata" ? a.metadata : a.envelope} />

      {related.length > 0 && (
        <>
          <div className="section-title">Other activity for {a.subject.id}</div>
          <div className="card">
            {related.map((r) => (
              <ActivityRow key={r.id} a={r} compact onSelect={() => onNavigate?.(r.id)} />
            ))}
          </div>
        </>
      )}
    </div>
  );
}
