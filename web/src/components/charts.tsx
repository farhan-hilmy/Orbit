import { useEffect, useRef, useState, type ReactNode } from "react";
import { Table2, BarChart3 } from "lucide-react";
import { fmtNum, fmtDay, fmtTime } from "../lib/format";

export type Series<K extends string> = { key: K; label: string; color: string };

function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [w, setW] = useState(600);
  useEffect(() => {
    if (!ref.current) return;
    const ro = new ResizeObserver(([e]) => setW(Math.max(200, e.contentRect.width)));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, []);
  return [ref, w] as const;
}

/** Round the max up to a readable tick step. */
function niceTicks(max: number, count = 4): number[] {
  if (max <= 0) return [0, 1];
  const raw = max / count;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
  const ticks = [];
  for (let v = 0; v <= max + step * 0.001; v += step) ticks.push(Math.round(v * 100) / 100);
  if (ticks[ticks.length - 1] < max) ticks.push(ticks[ticks.length - 1] + step);
  return ticks;
}

function bucketLabel(iso: string, hourly: boolean, long = false) {
  if (hourly) return long ? `${fmtDay(iso)} ${fmtTime(iso)}` : fmtTime(iso);
  return long ? new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : fmtDay(iso);
}

/**
 * Stacked bars over time. Stacking order follows `series`; the top segment of
 * each bar gets the rounded end; segments are separated by a 2px surface gap.
 * Hovering a column shows every series' value. A table view is one click away.
 */
export function StackedBars<K extends string, P extends { t: string } & Record<K, number>>({
  points,
  series,
  bucketHours,
  height = 200,
  title,
}: {
  points: P[];
  series: Series<K>[];
  bucketHours: number;
  height?: number;
  title: string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const [table, setTable] = useState(false);
  const hourly = bucketHours < 24;
  // Hourly buckets are labelled with times; coarser ones with dates, once per day.
  const showLabel = (i: number) => {
    if (bucketHours === 1) return i % labelEvery === 0;
    if (bucketHours < 24) {
      const h = new Date(points[i].t).getHours();
      const dayIdx = Math.floor(i / (24 / bucketHours));
      return h < bucketHours && dayIdx % Math.max(1, Math.round(labelEvery / (24 / bucketHours))) === 0;
    }
    return i % labelEvery === 0;
  };

  const padL = 36,
    padB = 22,
    padT = 6;
  const innerW = width - padL;
  const innerH = height - padB - padT;
  const totals = points.map((p) => series.reduce((s, x) => s + (p[x.key] || 0), 0));
  const ticks = niceTicks(Math.max(...totals, 0));
  const yMax = ticks[ticks.length - 1] || 1;
  const n = points.length || 1;
  const slot = innerW / n;
  const barW = Math.max(2, Math.min(28, slot * 0.68));
  const y = (v: number) => padT + innerH - (v / yMax) * innerH;
  const labelEvery = Math.ceil(n / Math.max(2, Math.floor(innerW / 64)));

  const legend = (
    <div className="legend">
      {series.map((s) => (
        <span key={s.key}>
          <i className="swatch" style={{ background: s.color }} />
          {s.label}
        </span>
      ))}
    </div>
  );

  return (
    <div className="chart" ref={ref}>
      <div className="row" style={{ marginBottom: 10 }}>
        {legend}
        <span className="spacer" />
        <button className="btn btn-sm btn-ghost" onClick={() => setTable((t) => !t)} aria-pressed={table} title={table ? "Show chart" : "Show as table"}>
          {table ? <BarChart3 size={13} /> : <Table2 size={13} />}
          {table ? "Chart" : "Table"}
        </button>
      </div>
      {table ? (
        <div className="table-wrap" style={{ maxHeight: height + 40, overflowY: "auto" }}>
          <table className="table">
            <caption className="sr-only">{title}</caption>
            <thead>
              <tr>
                <th>Period</th>
                {series.map((s) => (
                  <th key={s.key} className="r">
                    {s.label}
                  </th>
                ))}
                <th className="r">Total</th>
              </tr>
            </thead>
            <tbody>
              {points.map((p, i) => (
                <tr key={p.t}>
                  <td>{bucketLabel(p.t, hourly, true)}</td>
                  {series.map((s) => (
                    <td key={s.key} className="r num">
                      {fmtNum(p[s.key])}
                    </td>
                  ))}
                  <td className="r num">{fmtNum(totals[i])}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <svg width={width} height={height} role="img" aria-label={title} onMouseLeave={() => setHover(null)}>
          {ticks.map((t) => (
            <g key={t}>
              <line className={t === 0 ? "baseline" : "gridline"} x1={padL} x2={width} y1={y(t)} y2={y(t)} />
              <text className="tick" x={padL - 6} y={y(t) + 3.5} textAnchor="end">
                {t >= 1000 ? `${t / 1000}k` : t}
              </text>
            </g>
          ))}
          {points.map((p, i) => {
            const x = padL + i * slot + (slot - barW) / 2;
            let acc = 0;
            const visible = series.filter((s) => p[s.key] > 0);
            return (
              <g key={p.t}>
                {visible.map((s, si) => {
                  const v = p[s.key];
                  const y1 = y(acc + v);
                  const y0 = y(acc);
                  acc += v;
                  const top = si === visible.length - 1;
                  // 2px surface gap between stacked segments.
                  const h = Math.max(1, y0 - y1 - (si > 0 ? 2 : 0));
                  const r = top ? Math.min(4, barW / 2, h) : 0;
                  return <path key={s.key} d={roundedTop(x, y1, barW, h, r)} fill={s.color} opacity={hover === null || hover === i ? 1 : 0.55} />;
                })}
                {showLabel(i) && (
                  <text className="tick" x={padL + i * slot + slot / 2} y={height - 6} textAnchor="middle">
                    {bucketLabel(p.t, bucketHours === 1)}
                  </text>
                )}
                <rect className="hit" x={padL + i * slot} y={padT} width={slot} height={innerH} onMouseEnter={() => setHover(i)} />
              </g>
            );
          })}
        </svg>
      )}
      {!table && hover !== null && points[hover] && (
        <Tooltip x={padL + hover * slot + slot / 2} width={width} top={8}>
          <div className="tt-title">{bucketLabel(points[hover].t, hourly, true)}</div>
          {[...series].reverse().map((s) => (
            <div className="tt-row" key={s.key}>
              <i className="swatch" style={{ background: s.color }} />
              {s.label}
              <b>{fmtNum(points[hover][s.key])}</b>
            </div>
          ))}
          {series.length > 1 && (
            <div className="tt-row" style={{ borderTop: "1px solid var(--border)", marginTop: 4, paddingTop: 4 }}>
              Total<b>{fmtNum(totals[hover])}</b>
            </div>
          )}
        </Tooltip>
      )}
    </div>
  );
}

function roundedTop(x: number, y: number, w: number, h: number, r: number) {
  if (r <= 0) return `M${x},${y}h${w}v${h}h${-w}z`;
  return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}z`;
}

function Tooltip({ x, width, top, children }: { x: number; width: number; top: number; children: ReactNode }) {
  const left = x > width - 170 ? x - 160 : x + 12;
  return (
    <div className="tooltip" style={{ left: Math.max(0, left), top }}>
      {children}
    </div>
  );
}

/** Horizontal bars for a ranked distribution; values are always printed. */
export function HBarList({
  items,
  color = "var(--series-1)",
  empty = "No data in this period",
}: {
  items: { key: string; label: ReactNode; value: number; color?: string; title?: string; onClick?: () => void }[];
  color?: string;
  empty?: string;
}) {
  const max = Math.max(...items.map((i) => i.value), 1);
  if (!items.length) return <div className="muted" style={{ padding: "8px 0" }}>{empty}</div>;
  return (
    <div className="hbars">
      {items.map((it) => (
        <div className="hbar" key={it.key} title={it.title} style={it.onClick ? { cursor: "pointer" } : undefined} onClick={it.onClick}>
          <div className="truncate">{it.label}</div>
          <div className="track">
            <div className="fill" style={{ width: `${(it.value / max) * 100}%`, background: it.color ?? color }} />
          </div>
          <div className="num muted" style={{ minWidth: 40, textAlign: "right" }}>
            {fmtNum(it.value)}
          </div>
        </div>
      ))}
    </div>
  );
}

/** Proportion bar split into labelled parts (e.g. success / failure / neutral). */
export function SplitBar({ parts }: { parts: { label: string; value: number; color: string }[] }) {
  const total = parts.reduce((s, p) => s + p.value, 0);
  if (!total) return <div className="muted">No outcomes reported in this period</div>;
  return (
    <div>
      <div style={{ display: "flex", gap: 2, height: 10, borderRadius: 5, overflow: "hidden" }}>
        {parts
          .filter((p) => p.value > 0)
          .map((p) => (
            <div key={p.label} title={`${p.label}: ${fmtNum(p.value)}`} style={{ flex: p.value, background: p.color }} />
          ))}
      </div>
      <div className="legend" style={{ marginTop: 8 }}>
        {parts.map((p) => (
          <span key={p.label}>
            <i className="swatch" style={{ background: p.color }} />
            {p.label} <b className="num" style={{ color: "var(--text)" }}>{fmtNum(p.value)}</b>
            <span className="faint">({Math.round((p.value / total) * 100)}%)</span>
          </span>
        ))}
      </div>
    </div>
  );
}

/** Tiny accepted/rejected column strip for health cards. */
export function MiniBars({ points, height = 34 }: { points: { accepted: number; rejected: number }[]; height?: number }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const max = Math.max(...points.map((p) => p.accepted + p.rejected), 1);
  const slot = width / (points.length || 1);
  const bw = Math.max(1.5, slot - 2);
  return (
    <div ref={ref} className="chart" aria-hidden>
      <svg width={width} height={height}>
        {points.map((p, i) => {
          const ha = (p.accepted / max) * (height - 2);
          const hr = (p.rejected / max) * (height - 2);
          const x = i * slot + (slot - bw) / 2;
          return (
            <g key={i}>
              {ha > 0 && <rect x={x} y={height - ha} width={bw} height={ha} rx={Math.min(1.5, bw / 2)} fill="var(--series-1)" opacity={0.85} />}
              {hr > 0 && <rect x={x} y={height - ha - hr - (ha > 0 ? 2 : 0)} width={bw} height={Math.max(2, hr)} rx={Math.min(1.5, bw / 2)} fill="var(--crit)" />}
              {ha === 0 && hr === 0 && <rect x={x} y={height - 1} width={bw} height={1} fill="var(--grid)" />}
            </g>
          );
        })}
      </svg>
    </div>
  );
}
