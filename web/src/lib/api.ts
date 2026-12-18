// Typed client for the Orbit REST API. The session is an HttpOnly cookie, so
// requests only need credentials: "same-origin".

export type User = { id: string; email: string; name: string; workspace_id: string; workspace_name: string };

export type Credential = {
  id: string;
  key_id: string;
  hint: string;
  created_at: string;
  last_used_at: string | null;
  revoked_at?: string | null;
};
export type IssuedCredential = Credential & { key: string };

export type IntegrationType = "rest" | "webhook" | "sdk";

export type Application = {
  id: string;
  slug: string;
  name: string;
  description: string;
  icon_url: string;
  color: string;
  integration_type: IntegrationType;
  status: "active" | "disconnected";
  is_demo: boolean;
  created_at: string;
  updated_at: string;
  connected_at: string | null;
  disconnected_at: string | null;
  last_event_at: string | null;
  last_accepted_at: string | null;
  total_events: number;
  rejected_events: number;
  credential: Credential | null;
};

export type AppRef = { id: string; slug: string; name: string; color: string; icon_url: string; is_demo: boolean };
export type OutcomeClass = "success" | "failure" | "neutral";

export type Link = { rel?: string; href: string; title?: string; category?: string; description?: string };

export type Activity = {
  id: string;
  event_id: string;
  application: AppRef;
  source: string;
  event_type: string;
  category: string;
  schema_version: string;
  occurred_at: string;
  received_at: string;
  subject: { type: string | null; id: string | null; name: string | null };
  outcome: { status: string | null; class: OutcomeClass | null };
  summary: string | null;
  links: Link[];
  is_demo: boolean;
  metadata?: unknown;
  payload?: unknown;
  envelope?: unknown;
};

export type HealthStatus = "healthy" | "degraded" | "failing" | "idle" | "awaiting" | "disconnected";

export type Window = {
  accepted: number;
  rejected: number;
  auth_failures: number;
  invalid_payloads: number;
  malformed: number;
  rate_limited: number;
  duplicates: number;
};

export type LogEntry = {
  id: string;
  application_id: string | null;
  application_name: string | null;
  application_slug: string | null;
  application_color: string | null;
  type: string;
  severity: "info" | "warning" | "error";
  message: string;
  details: Record<string, unknown>;
  occurred_at: string;
  is_demo: boolean;
};

export type Health = {
  application_id: string;
  slug: string;
  name: string;
  color: string;
  icon_url: string;
  integration_type: IntegrationType;
  is_demo: boolean;
  connection_status: "active" | "disconnected";
  status: HealthStatus;
  status_reason: string;
  connected_at: string | null;
  last_successful_event_at: string | null;
  last_event_at: string | null;
  total_events: number;
  rejected_events: number;
  last_1h: Window;
  last_24h: Window;
  last_error: LogEntry | null;
};

export type RangeName = "24h" | "7d" | "30d" | "90d";
export type Range = { name: RangeName; bucket: string; from: string; to: string };
export type Point = { t: string; total: number; success: number; failure: number; neutral: number; none: number };
export type IngestPoint = { t: string; accepted: number; rejected: number };
export type Bucket = { key: string; count: number; success: number; failure: number };
export type Totals = { events: number; success: number; failure: number; with_outcome: number };
export type AppStat = {
  id: string;
  slug: string;
  name: string;
  color: string;
  icon_url: string;
  is_demo: boolean;
  status: string;
  events: number;
  success: number;
  failure: number;
  with_outcome: number;
  rejected: number;
  last_event_at: string | null;
};

export type Overview = {
  range: Range;
  applications: { registered: number; active: number; health: Partial<Record<HealthStatus, number>> };
  events: { all_time: Totals; in_range: Totals; previous_range: Totals };
  rejected_last_24h: number;
  trend: Point[];
  top_applications: AppStat[];
};

export type ActivityAnalytics = {
  range: Range;
  totals: Totals;
  trend: Point[];
  categories: Bucket[];
  event_types: Bucket[];
  outcomes: Bucket[];
  ingestion: IngestPoint[];
};

export type Report = {
  id: string;
  title: string;
  category: string;
  description: string;
  url: string;
  created_at: string;
  is_demo: boolean;
  application: { id: string; slug: string; name: string; color: string };
  event: { id: string; event_type: string; outcome_class: OutcomeClass | null; summary: string | null } | null;
};

export type AuditLog = {
  id: string;
  actor_email: string;
  action: string;
  target_type: string;
  target_id: string;
  target_name: string;
  details: Record<string, unknown>;
  ip: string;
  created_at: string;
};

export type FieldError = { field: string; message: string };

export class ApiError extends Error {
  status: number;
  code: string;
  fields: FieldError[];
  constructor(status: number, code: string, message: string, fields: FieldError[] = []) {
    super(message);
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
  fieldError(name: string): string | undefined {
    return this.fields.find((f) => f.field === name)?.message;
  }
}

// Called when any request gets a 401, so the app can return to sign-in.
let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch("/api/v1" + path, {
      method,
      credentials: "same-origin",
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "network_error", "Orbit could not be reached. Check your connection and try again.");
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const e = data?.error;
    if (res.status === 401 && !path.startsWith("/auth/")) onUnauthorized();
    throw new ApiError(
      res.status,
      e?.code ?? "error",
      e?.message ?? `Request failed (${res.status})`,
      Array.isArray(e?.details) ? e.details : [],
    );
  }
  return data as T;
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  post: <T>(path: string, body?: unknown) => request<T>("POST", path, body ?? {}),
  patch: <T>(path: string, body: unknown) => request<T>("PATCH", path, body),
  del: <T = void>(path: string) => request<T>("DELETE", path),
};

/** Builds a query string, skipping empty values. Arrays are comma-joined. */
export function qs(params: Record<string, string | number | string[] | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "") continue;
    if (Array.isArray(v)) {
      if (v.length) p.set(k, v.join(","));
    } else p.set(k, String(v));
  }
  const s = p.toString();
  return s ? "?" + s : "";
}
