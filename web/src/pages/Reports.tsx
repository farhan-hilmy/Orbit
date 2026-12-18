import { useState } from "react";
import { Link } from "react-router-dom";
import { ExternalLink, FileText, Search } from "lucide-react";
import { api, qs, type Application, type Report } from "../lib/api";
import { useDebounced, useQuery } from "../lib/hooks";
import { usePrefs } from "../lib/context";
import { fmtDateTime, timeAgo } from "../lib/format";
import { AppRefView, EmptyState, ErrorState, OutcomeBadge, SkeletonRows } from "../components/ui";

export function ReportsPage() {
  const { demo } = usePrefs();
  const [app, setApp] = useState("");
  const [category, setCategory] = useState("");
  const [search, setSearch] = useState("");
  const q = useDebounced(search, 300);
  const apps = useQuery("apps", () => api.get<{ data: Application[] }>("/applications"));
  const reports = useQuery(`reports:${app}:${category}:${q}:${demo}`, () =>
    api.get<{ data: Report[]; categories: string[] }>(`/reports${qs({ application: app, category, q, demo: demo === "exclude" ? "exclude" : undefined })}`),
  );
  const filtered = Boolean(app || category || q);

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Reports</h1>
          <p>Reports published by your applications. Orbit links to them where they live; nothing is copied.</p>
        </div>
      </div>
      <div className="card">
        <div className="filters">
          <div className="input-icon">
            <Search size={14} />
            <input className="input" type="search" placeholder="Search reports…" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search reports" />
          </div>
          <select className="select" value={app} onChange={(e) => setApp(e.target.value)} aria-label="Application">
            <option value="">All applications</option>
            {(apps.data?.data ?? []).map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
          <select className="select" value={category} onChange={(e) => setCategory(e.target.value)} aria-label="Category">
            <option value="">All categories</option>
            {(reports.data?.categories ?? []).map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
        </div>
        {reports.error ? (
          <ErrorState error={reports.error} onRetry={reports.reload} />
        ) : !reports.data ? (
          <SkeletonRows rows={6} />
        ) : reports.data.data.length === 0 ? (
          <EmptyState icon={<FileText size={20} />} title={filtered ? "No reports match" : "No reports yet"}>
            {filtered ? (
              "Try other filters."
            ) : (
              <>
                Applications register a report by attaching a link with <code>"rel": "report"</code> to any event. Orbit lists it here with the event
                it came from.
              </>
            )}
          </EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Report</th>
                  <th>Source</th>
                  <th>Category</th>
                  <th>Related event</th>
                  <th>Created</th>
                </tr>
              </thead>
              <tbody>
                {reports.data.data.map((r) => (
                  <tr key={r.id}>
                    <td style={{ maxWidth: 420 }}>
                      <a href={r.url} target="_blank" rel="noopener noreferrer" className="row" style={{ gap: 6, fontWeight: 550 }}>
                        <FileText size={14} style={{ flexShrink: 0 }} />
                        <span className="truncate">{r.title}</span>
                        <ExternalLink size={12} style={{ flexShrink: 0 }} />
                      </a>
                      {r.description && (
                        <div className="faint truncate" style={{ fontSize: 12, marginTop: 2 }}>
                          {r.description}
                        </div>
                      )}
                    </td>
                    <td>
                      <AppRefView app={{ ...r.application, is_demo: r.is_demo }} size={16} />
                    </td>
                    <td>
                      <span className="tag">{r.category}</span>
                    </td>
                    <td>
                      {r.event ? (
                        <Link to={`/activity?event=${r.event.id}`} className="row" style={{ gap: 6 }}>
                          <span className="mono" style={{ fontSize: 12 }}>
                            {r.event.event_type}
                          </span>
                          <OutcomeBadge cls={r.event.outcome_class} status={r.event.outcome_class} />
                        </Link>
                      ) : (
                        <span className="faint">—</span>
                      )}
                    </td>
                    <td className="muted" title={fmtDateTime(r.created_at)} style={{ whiteSpace: "nowrap" }}>
                      {timeAgo(r.created_at)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
