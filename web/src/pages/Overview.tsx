import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Activity as ActivityIcon, AppWindow, ArrowRight, CheckCircle2, HeartPulse, Plus, ShieldAlert, Sparkles, XCircle } from "lucide-react";
import { api, qs, type Activity, type Health, type Overview, type RangeName } from "../lib/api";
import { useInterval, useQuery } from "../lib/hooks";
import { usePrefs, useToast } from "../lib/context";
import { fmtCompact, fmtNum, fmtPct, timeAgo } from "../lib/format";
import { HBarList, StackedBars } from "../components/charts";
import { ActivityRow, OUTCOME_SERIES } from "../components/activity";
import { AppIcon, EmptyState, ErrorState, HealthBadge, RANGE_OPTIONS, Seg, Skeleton, SkeletonRows, Stat } from "../components/ui";

const bucketHours: Record<RangeName, number> = { "24h": 1, "7d": 6, "30d": 24, "90d": 24 };
const rangeWord: Record<RangeName, string> = { "24h": "24 hours", "7d": "7 days", "30d": "30 days", "90d": "90 days" };

function Delta({ now, prev }: { now: number; prev: number }) {
  if (!prev) return <span>no data for the previous period</span>;
  const d = ((now - prev) / prev) * 100;
  const up = d >= 0;
  return (
    <span>
      <span style={{ color: "var(--text-2)", fontWeight: 600 }}>
        {up ? "▲" : "▼"} {Math.abs(d).toFixed(0)}%
      </span>{" "}
      vs previous period
    </span>
  );
}

export function OverviewPage() {
  const { demo } = usePrefs();
  const nav = useNavigate();
  const toast = useToast();
  const [range, setRange] = useState<RangeName>("7d");
  const demoQ = demo === "exclude" ? "exclude" : undefined;
  const ov = useQuery(`overview:${range}:${demo}`, () => api.get<Overview>(`/analytics/overview${qs({ range, demo: demoQ })}`));
  const recent = useQuery(`recent:${demo}`, () => api.get<{ data: Activity[] }>(`/activities${qs({ limit: 8, demo: demoQ })}`));
  const health = useQuery("health-list", () => api.get<{ data: Health[] }>("/integrations"));
  useInterval(() => {
    ov.reload();
    recent.reload();
    health.reload();
  }, 30_000);
  const [seeding, setSeeding] = useState(false);

  if (ov.error) return <div className="page"><ErrorState error={ov.error} onRetry={ov.reload} /></div>;
  const o = ov.data;
  const healthList = (health.data?.data ?? []).filter((h) => !(demo === "exclude" && h.is_demo));

  if (o && o.applications.registered === 0) {
    return (
      <div className="page">
        <div className="page-head">
          <div>
            <h1>Welcome to Orbit</h1>
            <p>Connect applications, collect their activity, and understand everything in one place.</p>
          </div>
        </div>
        <div className="card">
          <EmptyState
            icon={<Sparkles size={20} />}
            title="Connect your first application"
            action={
              <div className="row" style={{ justifyContent: "center" }}>
                <Link className="btn btn-primary" to="/applications?new=1">
                  <Plus size={14} /> Register an application
                </Link>
                <button
                  className="btn"
                  disabled={seeding}
                  onClick={async () => {
                    setSeeding(true);
                    try {
                      await api.post("/demo");
                      toast.push("success", "Demonstration data loaded");
                      ov.reload();
                      recent.reload();
                      health.reload();
                    } catch (e) {
                      toast.push("error", (e as Error).message);
                    } finally {
                      setSeeding(false);
                    }
                  }}
                >
                  {seeding && <span className="spinner" />}
                  Explore with demonstration data
                </button>
              </div>
            }
          >
            Register an application to get an ingestion key, then send events with one HTTP request. Or load clearly-labelled demonstration data
            to look around first.
          </EmptyState>
        </div>
      </div>
    );
  }

  const attention = healthList.filter((h) => h.status === "failing" || h.status === "degraded");
  const inRange = o?.events.in_range;

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Overview</h1>
          <p>Your connected software ecosystem at a glance.</p>
        </div>
        <div className="actions">
          <Seg label="Time range" value={range} onChange={setRange} options={RANGE_OPTIONS} />
        </div>
      </div>

      <div className="stats">
        <Stat
          label="Applications"
          icon={<AppWindow size={13} />}
          value={o ? fmtNum(o.applications.registered) : <Skeleton h={24} w={50} />}
          foot={o && `${fmtNum(o.applications.active)} active integration${o.applications.active === 1 ? "" : "s"}`}
        />
        <Stat
          label="Integration health"
          icon={<HeartPulse size={13} />}
          value={o ? `${fmtNum(o.applications.health.healthy ?? 0)} / ${fmtNum(o.applications.registered)} healthy` : <Skeleton h={24} w={90} />}
          foot={o && `${attention.length ? `${attention.length} need${attention.length === 1 ? "s" : ""} attention · ` : ""}${fmtNum(o.rejected_last_24h)} rejected deliveries in 24h`}
        />
        <Stat
          label={`Events · last ${rangeWord[range]}`}
          icon={<ActivityIcon size={13} />}
          value={inRange ? fmtCompact(inRange.events) : <Skeleton h={24} w={70} />}
          foot={o && <Delta now={o.events.in_range.events} prev={o.events.previous_range.events} />}
        />
        <Stat
          label="Successful activities"
          icon={<CheckCircle2 size={13} color="var(--good)" />}
          value={inRange ? fmtCompact(inRange.success) : <Skeleton h={24} w={70} />}
          foot={inRange && (inRange.with_outcome ? `${fmtPct(inRange.success, inRange.with_outcome)} of events that report an outcome` : "No events reported an outcome")}
        />
        <Stat
          label="Failed activities"
          icon={<XCircle size={13} color="var(--crit)" />}
          value={inRange ? fmtCompact(inRange.failure) : <Skeleton h={24} w={70} />}
          foot={inRange && (inRange.with_outcome ? `${fmtPct(inRange.failure, inRange.with_outcome)} of events that report an outcome` : "—")}
        />
        <Stat label="Events received · all time" icon={<ActivityIcon size={13} />} value={o ? fmtCompact(o.events.all_time.events) : <Skeleton h={24} w={70} />} />
      </div>

      <div className="grid g-main-side" style={{ marginBottom: 14 }}>
        <div className="card">
          <div className="card-head">
            <h2>Activity trend</h2>
            <span className="sub">events per {range === "24h" ? "hour" : range === "7d" ? "6 hours" : "day"}, by reported outcome</span>
          </div>
          <div className="card-body">
            {o ? <StackedBars title="Activity trend by outcome" points={o.trend} series={OUTCOME_SERIES} bucketHours={bucketHours[range]} height={220} /> : <Skeleton h={250} />}
          </div>
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Most active applications</h2>
            <span className="sub">last {rangeWord[range]}</span>
          </div>
          <div className="card-body">
            {o ? (
              <HBarList
                items={o.top_applications.map((a) => ({
                  key: a.id,
                  value: a.events,
                  color: a.color || undefined,
                  onClick: () => nav(`/activity?application=${a.id}`),
                  title: `${a.name}: ${fmtNum(a.events)} events — click to see them`,
                  label: (
                    <span className="row" style={{ gap: 6 }}>
                      <AppIcon name={a.name} color={a.color} iconUrl={a.icon_url} size={16} seed={a.slug} />
                      <span className="truncate">{a.name}</span>
                    </span>
                  ),
                }))}
              />
            ) : (
              <Skeleton h={160} />
            )}
          </div>
        </div>
      </div>

      <div className="grid g-main-side">
        <div className="card">
          <div className="card-head">
            <h2>Recent activity</h2>
            <span className="spacer" />
            <Link to="/activity" className="row" style={{ gap: 4, fontSize: 12.5 }}>
              Open feed <ArrowRight size={13} />
            </Link>
          </div>
          {recent.error ? (
            <ErrorState error={recent.error} onRetry={recent.reload} />
          ) : !recent.data ? (
            <SkeletonRows rows={6} />
          ) : recent.data.data.length === 0 ? (
            <EmptyState icon={<ActivityIcon size={20} />} title="No activity yet">
              Events appear here as soon as an application sends them.
            </EmptyState>
          ) : (
            recent.data.data.map((a) => <ActivityRow key={a.id} a={a} compact onSelect={() => nav(`/activity?event=${a.id}`)} />)
          )}
        </div>
        <div className="card">
          <div className="card-head">
            <h2>Integration health</h2>
            <span className="spacer" />
            <Link to="/health" className="row" style={{ gap: 4, fontSize: 12.5 }}>
              Details <ArrowRight size={13} />
            </Link>
          </div>
          <div className="card-body flush">
            {!health.data ? (
              <SkeletonRows rows={4} />
            ) : (
              healthList.map((h) => (
                <Link key={h.application_id} to={`/health/${h.application_id}`} className="row" style={{ padding: "10px 14px", borderBottom: "1px solid var(--border)", color: "inherit", textDecoration: "none" }}>
                  <AppIcon name={h.name} color={h.color} iconUrl={h.icon_url} size={20} seed={h.slug} />
                  <div className="truncate" style={{ flex: 1 }}>
                    <div className="truncate" style={{ fontWeight: 550 }}>
                      {h.name}
                    </div>
                    <div className="faint" style={{ fontSize: 12 }}>
                      last event {timeAgo(h.last_successful_event_at)}
                    </div>
                  </div>
                  <HealthBadge status={h.status} title={h.status_reason} />
                </Link>
              ))
            )}
            {attention.length > 0 && (
              <div className="callout warn" style={{ margin: 12 }}>
                <ShieldAlert size={15} />
                <span>
                  {attention.map((a) => a.name).join(", ")} {attention.length === 1 ? "has" : "have"} delivery errors.{" "}
                  <Link to="/health">Investigate</Link>
                </span>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
