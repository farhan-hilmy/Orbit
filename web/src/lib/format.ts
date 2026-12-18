const nf = new Intl.NumberFormat();
const compact = new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 });

export const fmtNum = (n: number) => nf.format(n);
export const fmtCompact = (n: number) => (Math.abs(n) < 10000 ? nf.format(n) : compact.format(n));

export function fmtPct(part: number, whole: number): string {
  if (!whole) return "—";
  const p = (part / whole) * 100;
  return (p < 10 && p > 0 ? p.toFixed(1) : Math.round(p).toString()) + "%";
}

export function fmtDateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

export function fmtTime(iso: string): string {
  return new Date(iso).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

export function fmtDay(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export function timeAgo(iso: string | null | undefined): string {
  if (!iso) return "never";
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 0) return "in the future";
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  const d = Math.round(h / 24);
  if (d < 30) return `${d}d ago`;
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
}

/** Difference between when an event happened and when Orbit received it. */
export function delay(occurred: string, received: string): string {
  const ms = new Date(received).getTime() - new Date(occurred).getTime();
  if (Math.abs(ms) < 1000) return `${ms} ms`;
  const s = ms / 1000;
  if (Math.abs(s) < 120) return `${s.toFixed(1)} s`;
  const m = s / 60;
  if (Math.abs(m) < 120) return `${Math.round(m)} min`;
  const h = m / 60;
  if (Math.abs(h) < 48) return `${Math.round(h)} h`;
  return `${Math.round(h / 24)} d`;
}

export const integrationLabel: Record<string, string> = { rest: "REST API", webhook: "Webhook", sdk: "SDK" };

/** Stable fallback color for an application without one. */
export function appColor(color: string | null | undefined, seed: string): string {
  if (color) return color;
  const palette = ["#4f46e5", "#0891b2", "#d97706", "#db2777", "#16a34a", "#7c3aed", "#dc2626", "#0d9488"];
  let h = 0;
  for (const c of seed) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return palette[h % palette.length];
}
