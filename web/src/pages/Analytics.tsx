import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, qs, type ActivityAnalytics, type AppStat, type Application, type RangeName } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { usePrefs } from "../lib/context";
import { fmtCompact, fmtNum, fmtPct, timeAgo } from "../lib/format";
import { HBarList, SplitBar, StackedBars } from "../components/charts";
import { OUTCOME_SERIES } from "../components/activity";
import { AppRefView, ErrorState, RANGE_OPTIONS, Seg, Skeleton, Stat } from "../components/ui";

const bucketHours: Record<RangeName, number> = { "24h": 1, "7d": 6, "30d": 24, "90d": 24 };
const bucketWord: Record<RangeName, string> = { "24h": "hour", "7d": "6 hours", "30d": "day", "90d": "day" };

export function AnalyticsPage() {
  const nav = useNavigate();
  const { demo } = usePrefs();
  const [range, setRange] = useState<RangeName>("7d");
  const [app, setApp] = useState("");
  const demoQ = demo === "exclude" ? "exclude" : undefined;
  const apps = useQuery("apps", () => api.get<{ data: Application[] }>("/applications"));
  const act = useQuery(`an-act:${range}:${app}:${demo}`, () => api.get<ActivityAnalytics>(`/analytics/activity${qs({ range, application: app, demo: demoQ })}`));
  const per = useQuery(`an-apps:${range}:${demo}`, () => api.get<{ data: AppStat[] }>(`/analytics/applications${qs({ range, demo: demoQ })}`));

  if (act.error) return <div className="page"><ErrorState error={act.error} onRetry={act.reload} /></div>;
  const d = act.data;
  const rejected = d?.ingestion.reduce((s, p) => s + p.rejected, 0) ?? 0;
  const failures = d?.trend.map((p) => ({ t: p.t, failure: p.failure })) ?? [];
  const outcomeOf = (k: string) => d?.outcomes.find((o) => o.key === k)?.count ?? 0;

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Analytics</h1>
          <p>Aggregated activity across every connected application.</p>
        </div>
        <div className="actions">
          <select className="select" value={app} onChange={(e) => setApp(e.target.value)} aria-label="Application">
            <option value="">All applications</option>
            {(apps.data?.data ?? [])
              .filter((a) => !(demo === "exclude" && a.is_demo))
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                  {a.is_demo ? " (demo)" : ""}
                </option>
              ))}
          </select>
          <Seg label="Time range" value={range} onChange={setRange} options={RANGE_OPTIONS} />
        </div>
      </div>

      <div className="stats">
        <Stat label="Events" value={d ? fmtCompact(d.totals.events) : <Skeleton h={24} w={60} />} foot={d && `in the selected period`} />
        <Stat label="Events with an outcome" value={d ? fmtCompact(d.totals.with_outcome) : <Skeleton h={24} w={60} />} foot={d && `${fmtPct(d.totals.with_outcome, d.totals.events)} of events report one`} />
        <Stat label="Success rate" value={d ? fmtPct(d.totals.success, d.totals.with_outcome) : <Skeleton h={24} w={60} />} foot="of events that report an outcome" />
        <Stat label="Failures" value={d ? fmtCompact(d.totals.failure) : <Skeleton h={24} w={60} />} foot={d && `${fmtPct(d.totals.failure, d.totals.with_outcome)} of events with an outcome`} />
        <Stat label="Rejected deliveries" value={d ? fmtCompact(rejected) : <Skeleton h={24} w={60} />} foot="integration errors, not app failures" />
      </div>

      <div className="card" style={{ marginBottom: 14 }}>
        <div className="card-head">
          <h2>Events received over time</h2>
          <span className="sub">per {bucketWord[range]}, by reported outcome</span>
        </div>
        <div className="card-body">{d ? <StackedBars title="Events over time by outcome" points={d.trend} series={OUTCOME_SERIES} bucketHours={bucketHours[range]} height={230} /> : <Skeleton h={260} />}</div>
      </div>

      <div className="grid g-2" style={{ marginBottom: 14 }}>
        <div className="card">
          <div className="card-head">
            <h2>Failure trend</h2>
            <span className="sub">events whose outcome was a failure</span>
          </div>
          <div className="card-body">
            {d ? <StackedBars title="Failures over time" points={failures} series={[{ key: "failure" as const, label: "Failures", color: "var(--crit)" }]} bucketHours={bucketHours[range]} height={170} /> : <Skeleton h={200} />}
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Integration ingestion</h2>
            <span className="sub">deliveries accepted vs rejected by Orbit</span>
          </div>
          <div className="card-body">
            {d ? (
              <StackedBars
                title="Ingestion trend"
                points={d.ingestion}
                series={[
                  { key: "rejected" as const, label: "Rejected", color: "var(--crit)" },
                  { key: "accepted" as const, label: "Accepted", color: "var(--series-1)" },
                ]}
                bucketHours={bucketHours[range]}
                height={170}
              />
            ) : (
              <Skeleton h={200} />
            )}
          </div>
        </div>
      </div>

      <div className="grid g-3" style={{ marginBottom: 14 }}>
        <div className="card">
          <div className="card-head">
            <h2>By application</h2>
          </div>
          <div className="card-body">
            {per.data ? (
              <HBarList
                items={per.data.data
                  .filter((a) => a.events > 0 && (!app || a.id === app))
                  .map((a) => ({ key: a.id, value: a.events, color: a.color || undefined, label: <AppRefView app={{ ...a, is_demo: false }} size={16} />, title: a.is_demo ? `${a.name} (demonstration data)` : a.name, onClick: () => nav(`/activity?application=${a.id}`) }))}
              />
            ) : (
              <Skeleton h={150} />
            )}
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>By category</h2>
          </div>
          <div className="card-body">
            {d ? <HBarList items={d.categories.map((c) => ({ key: c.key, value: c.count, label: <span className="tag">{c.key}</span>, onClick: () => nav(`/activity?category=${encodeURIComponent(c.key)}`) }))} /> : <Skeleton h={150} />}
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Outcomes</h2>
          </div>
          <div className="card-body">
            {d ? (
              <>
                <SplitBar
                  parts={[
                    { label: "Success", value: outcomeOf("success"), color: "var(--good)" },
                    { label: "Failure", value: outcomeOf("failure"), color: "var(--crit)" },
                    { label: "Other", value: outcomeOf("neutral"), color: "var(--neutral-mark)" },
                  ]}
                />
                <p className="faint" style={{ fontSize: 12, marginBottom: 0 }}>
                  {fmtNum(outcomeOf("none"))} events did not report an outcome and are not counted here.
                </p>
              </>
            ) : (
              <Skeleton h={80} />
            )}
          </div>
        </div>
      </div>

      <div className="grid g-main-side">
        <div className="card">
          <div className="card-head">
            <h2>Applications</h2>
            <span className="sub">in the selected period</span>
          </div>
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>Application</th>
                  <th className="r">Events</th>
                  <th className="r">Success</th>
                  <th className="r">Failure</th>
                  <th className="r">Success rate</th>
                  <th className="r">Rejected</th>
                  <th className="hide-sm">Last event</th>
                </tr>
              </thead>
              <tbody>
                {(per.data?.data ?? []).map((a) => (
                  <tr key={a.id} className="clickable" onClick={() => nav(`/applications/${a.id}`)}>
                    <td>
                      <AppRefView app={a} size={18} />
                    </td>
                    <td className="r num">{fmtNum(a.events)}</td>
                    <td className="r num">{a.with_outcome ? fmtNum(a.success) : "—"}</td>
                    <td className="r num">{a.with_outcome ? fmtNum(a.failure) : "—"}</td>
                    <td className="r num" title={a.with_outcome ? `${fmtNum(a.with_outcome)} events reported an outcome` : "This application does not report outcomes"}>
                      {a.with_outcome ? fmtPct(a.success, a.with_outcome) : "n/a"}
                    </td>
                    <td className="r num" style={{ color: a.rejected ? "var(--crit-text)" : undefined }}>
                      {fmtNum(a.rejected)}
                    </td>
                    <td className="muted hide-sm">{timeAgo(a.last_event_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Top event types</h2>
          </div>
          <div className="card-body">
            {d ? (
              <HBarList
                items={d.event_types.map((t) => ({ key: t.key, value: t.count, label: <span className="mono" style={{ fontSize: 12 }}>{t.key}</span>, onClick: () => nav(`/activity?event_type=${encodeURIComponent(t.key)}`) }))}
              />
            ) : (
              <Skeleton h={200} />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
