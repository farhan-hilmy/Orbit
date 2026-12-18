import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, ApiError, type User } from "../lib/api";
import { useSession } from "../lib/context";
import { useQuery } from "../lib/hooks";
import { Logo } from "../components/Layout";
import { Field } from "../components/ui";

function AuthShell({ title, subtitle, children }: { title: string; subtitle: string; children: React.ReactNode }) {
  return (
    <div className="auth-page">
      <div className="card auth-card">
        <div className="row" style={{ gap: 10 }}>
          <Logo size={30} />
          <div>
            <div style={{ fontWeight: 650, fontSize: 16 }}>Orbit</div>
            <div className="faint" style={{ fontSize: 12 }}>
              A new way of connectivity
            </div>
          </div>
        </div>
        <h1 style={{ marginTop: 22 }}>{title}</h1>
        <p className="muted" style={{ margin: "4px 0 0" }}>
          {subtitle}
        </p>
        {children}
      </div>
    </div>
  );
}

export function Login() {
  const { setUser } = useSession();
  const nav = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const cfg = useQuery("config", () => api.get<{ allow_signup: boolean }>("/config"));

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr(undefined);
    try {
      const r = await api.post<{ user: User }>("/auth/login", { email, password });
      setUser(r.user);
      nav("/");
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Sign in" subtitle="Every application's activity, in one place.">
      <form onSubmit={submit}>
        <Field label="Email">
          <input className="input" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus />
        </Field>
        <Field label="Password">
          <input className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </Field>
        {err && <div className="callout crit" role="alert">{err}</div>}
        <button className="btn btn-primary" disabled={busy}>
          {busy && <span className="spinner" />}Sign in
        </button>
        {cfg.data?.allow_signup !== false && (
          <div className="muted" style={{ textAlign: "center" }}>
            New to Orbit? <Link to="/register">Create an account</Link>
          </div>
        )}
      </form>
    </AuthShell>
  );
}

export function Register() {
  const { setUser } = useSession();
  const nav = useNavigate();
  const [f, setF] = useState({ name: "", email: "", password: "", workspace_name: "" });
  const [err, setErr] = useState<ApiError>();
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr(undefined);
    try {
      const r = await api.post<{ user: User }>("/auth/register", f);
      setUser(r.user);
      nav("/");
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Create your workspace" subtitle="Connect applications and see their activity in one feed.">
      <form onSubmit={submit}>
        <Field label="Your name" error={err?.fieldError("name")}>
          <input className="input" value={f.name} onChange={set("name")} required autoFocus autoComplete="name" />
        </Field>
        <Field label="Email" error={err?.fieldError("email")}>
          <input className="input" type="email" value={f.email} onChange={set("email")} required autoComplete="email" />
        </Field>
        <Field label="Password" hint="At least 10 characters" error={err?.fieldError("password")}>
          <input className="input" type="password" value={f.password} onChange={set("password")} required minLength={10} autoComplete="new-password" />
        </Field>
        <Field label="Workspace name" hint="Optional — defaults to your name" error={err?.fieldError("workspace_name")}>
          <input className="input" value={f.workspace_name} onChange={set("workspace_name")} placeholder="Acme Engineering" />
        </Field>
        {err && !err.fields.length && <div className="callout crit" role="alert">{err.message}</div>}
        <button className="btn btn-primary" disabled={busy}>
          {busy && <span className="spinner" />}Create account
        </button>
        <div className="muted" style={{ textAlign: "center" }}>
          Already have an account? <Link to="/login">Sign in</Link>
        </div>
      </form>
    </AuthShell>
  );
}
