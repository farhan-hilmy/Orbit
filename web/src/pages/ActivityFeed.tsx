import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { Activity as ActivityIcon, ArrowLeft, ChevronDown, Filter, Maximize2, Plus, Search, SearchX, X } from "lucide-react";
import { api, qs, type Activity, type Application } from "../lib/api";
import { useDebounced, useInterval, useQuery } from "../lib/hooks";
import { usePrefs } from "../lib/context";
import { fmtNum } from "../lib/format";
import { ActivityDetail, ActivityRow } from "../components/activity";
import { AppIcon, Drawer, EmptyState, ErrorState, SkeletonRows } from "../components/ui";

type Facet = { value: string; count: number };
type Facets = { categories: Facet[]; event_types: Facet[]; outcomes: Facet[] };
type Page = { data: Activity[]; next_cursor: string | null };

const PRESETS: { value: string; label: string; hours: number }[] = [
  { value: "1h", label: "Last hour", hours: 1 },
  { value: "24h", label: "Last 24 hours", hours: 24 },
  { value: "7d", label: "Last 7 days", hours: 24 * 7 },
  { value: "30d", label: "Last 30 days", hours: 24 * 30 },
];
const OUTCOMES = [
  { value: "success", label: "Success" },
  { value: "failure", label: "Failure" },
  { value: "neutral", label: "Other outcome" },
  { value: "none", label: "No outcome" },
];

function dayLabel(iso: string) {
  const d = new Date(iso);
  const today = new Date();
  const yest = new Date(Date.now() - 864e5);
  if (d.toDateString() === today.toDateString()) return "Today";
  if (d.toDateString() === yest.toDateString()) return "Yesterday";
  return d.toLocaleDateString(undefined, { weekday: "long", month: "short", day: "numeric", year: d.getFullYear() === today.getFullYear() ? undefined : "numeric" });
}

/** A dropdown of checkboxes. */
function MultiSelect({ label, options, value, onChange }: { label: string; options: { value: string; label: React.ReactNode; count?: number }[]; value: string[]; onChange: (v: string[]) => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const fn = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", fn);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", fn);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  return (
    <div ref={ref} style={{ position: "relative" }}>
      <button type="button" className="btn" aria-expanded={open} onClick={() => setOpen(!open)}>
        {label}
        {value.length > 0 && <span className="badge b-accent" style={{ height: 18 }}>{value.length}</span>}
        <ChevronDown size={14} />
      </button>
      {open && (
        <div className="card" style={{ position: "absolute", zIndex: 20, top: 36, left: 0, minWidth: 230, maxHeight: 320, overflowY: "auto", padding: 6, boxShadow: "var(--shadow-lg)" }}>
          {options.length === 0 && <div className="faint" style={{ padding: 8 }}>Nothing to filter yet</div>}
          {options.map((o) => (
            <label key={o.value} className="check" style={{ padding: "6px 8px", borderRadius: 5, width: "100%" }}>
              <input
                type="checkbox"
                checked={value.includes(o.value)}
                onChange={(e) => onChange(e.target.checked ? [...value, o.value] : value.filter((v) => v !== o.value))}
              />
              <span className="truncate" style={{ flex: 1 }}>
                {o.label}
              </span>
              {o.count !== undefined && <span className="faint num" style={{ fontSize: 12 }}>{fmtNum(o.count)}</span>}
            </label>
          ))}
          {value.length > 0 && (
            <button className="btn btn-sm btn-ghost" style={{ width: "100%", marginTop: 4 }} onClick={() => onChange([])}>
              Clear
            </button>
          )}
        </div>
      )}
    </div>
  );
}

export function ActivityFeedPage() {
  const [sp, setSp] = useSearchParams();
  const nav = useNavigate();
  const { demo } = usePrefs();
  const list = (k: string) => (sp.get(k) ? sp.get(k)!.split(",") : []);
  const update = (k: string, v: string | string[] | null) => {
    const next = new URLSearchParams(sp);
    const val = Array.isArray(v) ? v.join(",") : v;
    if (val) next.set(k, val);
    else next.delete(k);
    if (k !== "event") next.delete("event");
    setSp(next, { replace: k !== "event" });
  };

  const [search, setSearch] = useState(sp.get("q") ?? "");
  const debounced = useDebounced(search, 350);
  useEffect(() => {
    if ((sp.get("q") ?? "") !== debounced) update("q", debounced);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [debounced]);

  const apps = useQuery("apps", () => api.get<{ data: Application[] }>("/applications"));
  const facets = useQuery("facets", () => api.get<Facets>("/activities/facets"));

  const range = sp.get("range") ?? "";
  const fromParam = sp.get("from") ?? "";
  const toParam = sp.get("to") ?? "";
  // Presets resolve to a concrete "from" when the filter is applied.
  const from = useMemo(() => {
    const p = PRESETS.find((x) => x.value === range);
    if (p) return new Date(Date.now() - p.hours * 3600e3).toISOString().replace(/\.\d+Z$/, "Z");
    return fromParam ? new Date(fromParam).toISOString().replace(/\.\d+Z$/, "Z") : "";
  }, [range, fromParam]);
  // meta.<key>=<value>: match a metadata field, e.g. meta.targets=clockwork.
  const metaFilters = [...new Set([...sp.keys()].filter((k) => k.startsWith("meta.")))].map((k) => [k, sp.get(k) ?? ""] as const);
  const to = toParam ? new Date(new Date(toParam).getTime() + 864e5).toISOString().replace(/\.\d+Z$/, "Z") : "";

  const filterQS = qs({
    q: sp.get("q"),
    application: list("application"),
    category: list("category"),
    event_type: list("event_type"),
    outcome: list("outcome"),
    subject_id: sp.get("subject_id"),
    ...Object.fromEntries(metaFilters),
    from,
    to,
    demo: demo === "exclude" ? "exclude" : undefined,
  });

  const [items, setItems] = useState<Activity[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const first = useQuery(`feed:${filterQS}`, () => api.get<Page>(`/activities${filterQS}${filterQS ? "&" : "?"}limit=50`));
  useEffect(() => {
    if (first.data) {
      setItems(first.data.data);
      setCursor(first.data.next_cursor);
    }
  }, [first.data]);

  // Live updates: poll the first page and offer the new items.
  const [incoming, setIncoming] = useState<Activity[]>([]);
  useEffect(() => setIncoming([]), [filterQS]);
  useInterval(() => {
    if (!items.length) {
      first.reload();
      return;
    }
    api
      .get<Page>(`/activities${filterQS}${filterQS ? "&" : "?"}limit=50`)
      .then((p) => {
        const known = new Set(items.map((i) => i.id));
        setIncoming(p.data.filter((a) => !known.has(a.id) && a.occurred_at >= items[0].occurred_at));
      })
      .catch(() => {});
  }, 15_000);

  async function loadMore() {
    if (!cursor) return;
    setLoadingMore(true);
    try {
      const p = await api.get<Page>(`/activities${filterQS}${filterQS ? "&" : "?"}limit=50&cursor=${encodeURIComponent(cursor)}`);
      setItems((x) => [...x, ...p.data]);
      setCursor(p.next_cursor);
    } finally {
      setLoadingMore(false);
    }
  }

  const appOptions = (apps.data?.data ?? []).map((a) => ({
    value: a.id,
    label: (
      <span className="row" style={{ gap: 6 }}>
        <AppIcon name={a.name} color={a.color} iconUrl={a.icon_url} size={16} seed={a.slug} />
        {a.name}
        {a.is_demo && <span className="faint" style={{ fontSize: 11 }}>demo</span>}
      </span>
    ),
  }));
  const appName = (id: string) => apps.data?.data.find((a) => a.id === id)?.name ?? "Application";

  const chips: { key: string; label: string; clear: () => void }[] = [];
  list("application").forEach((id) => chips.push({ key: "a" + id, label: appName(id), clear: () => update("application", list("application").filter((x) => x !== id)) }));
  list("category").forEach((c) => chips.push({ key: "c" + c, label: `category: ${c}`, clear: () => update("category", list("category").filter((x) => x !== c)) }));
  list("event_type").forEach((t) => chips.push({ key: "t" + t, label: t, clear: () => update("event_type", list("event_type").filter((x) => x !== t)) }));
  list("outcome").forEach((o) => chips.push({ key: "o" + o, label: `outcome: ${OUTCOMES.find((x) => x.value === o)?.label ?? o}`, clear: () => update("outcome", list("outcome").filter((x) => x !== o)) }));
  if (sp.get("subject_id")) chips.push({ key: "s", label: `resource: ${sp.get("subject_id")}`, clear: () => update("subject_id", null) });
  metaFilters.forEach(([k, v]) => chips.push({ key: k, label: `${k.slice("meta.".length)}: ${v}`, clear: () => update(k, null) }));
  if (sp.get("q")) chips.push({ key: "q", label: `“${sp.get("q")}”`, clear: () => { setSearch(""); update("q", null); } });
  if (range) chips.push({ key: "r", label: PRESETS.find((p) => p.value === range)?.label ?? range, clear: () => update("range", null) });
  if (fromParam || toParam) chips.push({ key: "d", label: `${fromParam || "…"} → ${toParam || "now"}`, clear: () => { const n = new URLSearchParams(sp); n.delete("from"); n.delete("to"); setSp(n, { replace: true }); } });

  const selected = sp.get("event");
  const noApps = apps.data && apps.data.data.length === 0;
  const [showCustom, setShowCustom] = useState(Boolean(fromParam || toParam));

  // Group by day for separators.
  let lastDay = "";

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>Activity Feed</h1>
          <p>Everything your connected applications reported, newest first.</p>
        </div>
        <div className="actions">
          <span className="row muted" style={{ fontSize: 12.5 }} title="The feed checks for new activity every 15 seconds">
            <span className="live-dot" /> Live
          </span>
        </div>
      </div>

      <div className="card">
        <div className="filters">
          <div className="input-icon">
            <Search size={14} />
            <input className="input" type="search" placeholder="Search event type, summary, resource or event ID…" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search activity" />
          </div>
          <MultiSelect label="Application" options={appOptions} value={list("application")} onChange={(v) => update("application", v)} />
          <MultiSelect label="Category" options={(facets.data?.categories ?? []).map((f) => ({ value: f.value, label: f.value, count: f.count }))} value={list("category")} onChange={(v) => update("category", v)} />
          <MultiSelect
            label="Event type"
            options={(facets.data?.event_types ?? []).map((f) => ({ value: f.value, label: <span className="mono">{f.value}</span>, count: f.count }))}
            value={list("event_type")}
            onChange={(v) => update("event_type", v)}
          />
          <MultiSelect label="Outcome" options={OUTCOMES} value={list("outcome")} onChange={(v) => update("outcome", v)} />
          <select
            className="select"
            aria-label="Date range"
            value={showCustom ? "custom" : range}
            onChange={(e) => {
              const v = e.target.value;
              if (v === "custom") {
                setShowCustom(true);
                update("range", null);
              } else {
                setShowCustom(false);
                const n = new URLSearchParams(sp);
                n.delete("from");
                n.delete("to");
                if (v) n.set("range", v);
                else n.delete("range");
                setSp(n, { replace: true });
              }
            }}
          >
            <option value="">Any time</option>
            {PRESETS.map((p) => (
              <option key={p.value} value={p.value}>
                {p.label}
              </option>
            ))}
            <option value="custom">Custom range…</option>
          </select>
          {showCustom && (
            <span className="row">
              <input className="input" type="date" aria-label="From date" value={fromParam} onChange={(e) => update("from", e.target.value)} />
              <span className="faint">→</span>
              <input className="input" type="date" aria-label="To date" value={toParam} onChange={(e) => update("to", e.target.value)} />
            </span>
          )}
        </div>
        {chips.length > 0 && (
          <div className="filter-chips">
            <Filter size={13} className="faint" style={{ alignSelf: "center" }} />
            {chips.map((c) => (
              <span className="chip" key={c.key}>
                {c.label}
                <button onClick={c.clear} aria-label={`Remove filter ${c.label}`}>
                  <X size={12} />
                </button>
              </span>
            ))}
            <button
              className="btn btn-sm btn-ghost"
              onClick={() => {
                setSearch("");
                setShowCustom(false);
                setSp(new URLSearchParams(), { replace: true });
              }}
            >
              Clear all
            </button>
          </div>
        )}

        {incoming.length > 0 && (
          <button
            className="new-banner"
            onClick={() => {
              setIncoming([]);
              first.reload();
            }}
          >
            {incoming.length >= 50 ? "50+" : incoming.length} new {incoming.length === 1 ? "activity" : "activities"} — show
          </button>
        )}

        {first.error ? (
          <ErrorState error={first.error} onRetry={first.reload} />
        ) : first.loading && !items.length ? (
          <SkeletonRows rows={10} />
        ) : noApps ? (
          <EmptyState
            icon={<ActivityIcon size={20} />}
            title="No applications connected yet"
            action={
              <div className="row" style={{ justifyContent: "center" }}>
                <Link className="btn btn-primary" to="/applications?new=1">
                  <Plus size={14} /> Register an application
                </Link>
                <Link className="btn" to="/settings#demo">
                  Load demonstration data
                </Link>
              </div>
            }
          >
            Register an application and send its first event — it will show up here within seconds.
          </EmptyState>
        ) : items.length === 0 ? (
          chips.length ? (
            <EmptyState icon={<SearchX size={20} />} title="No activity matches these filters" action={<button className="btn" onClick={() => { setSearch(""); setSp(new URLSearchParams(), { replace: true }); }}>Clear filters</button>}>
              Try a wider date range or fewer filters.
            </EmptyState>
          ) : (
            <EmptyState icon={<ActivityIcon size={20} />} title="Waiting for the first event">
              Your applications are registered but have not sent anything yet. Open an application to see its integration snippet.
            </EmptyState>
          )
        ) : (
          <div style={{ opacity: first.loading ? 0.6 : 1, transition: "opacity .15s" }}>
            {items.map((a) => {
              const d = dayLabel(a.occurred_at);
              const sep = d !== lastDay;
              lastDay = d;
              return (
                <div key={a.id}>
                  {sep && <div className="day-sep">{d}</div>}
                  <ActivityRow a={a} selected={selected === a.id} onSelect={() => update("event", a.id)} />
                </div>
              );
            })}
            <div style={{ padding: 12, textAlign: "center" }}>
              {cursor ? (
                <button className="btn" onClick={loadMore} disabled={loadingMore}>
                  {loadingMore && <span className="spinner" />}
                  Load older activity
                </button>
              ) : (
                <span className="faint" style={{ fontSize: 12 }}>
                  {fmtNum(items.length)} {items.length === 1 ? "activity" : "activities"} · end of history
                </span>
              )}
            </div>
          </div>
        )}
      </div>

      {selected && (
        <Drawer
          title={<span className="muted">Activity details</span>}
          onClose={() => update("event", null)}
          actions={
            <button className="btn btn-ghost btn-sm" onClick={() => nav(`/activity/${selected}`)} title="Open as page">
              <Maximize2 size={13} /> Open
            </button>
          }
        >
          <ActivityDetail id={selected} onNavigate={(id) => update("event", id)} />
        </Drawer>
      )}
    </div>
  );
}

/** Stand-alone, linkable activity page. */
export function ActivityPage() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  return (
    <div className="page" style={{ maxWidth: 900 }}>
      <div className="breadcrumb">
        <Link to="/activity" className="row" style={{ gap: 4 }}>
          <ArrowLeft size={13} /> Activity Feed
        </Link>
      </div>
      <div className="card card-body">
        <ActivityDetail id={id} onNavigate={(nid) => nav(`/activity/${nid}`)} />
      </div>
    </div>
  );
}
