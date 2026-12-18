import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { Activity, AppWindow, BarChart3, FileText, HeartPulse, LayoutDashboard, LogOut, Menu, Monitor, Moon, Settings, Sun } from "lucide-react";
import { useInterval, useQuery } from "../lib/hooks";
import { api, type Health } from "../lib/api";
import { usePrefs, useSession, type ThemePref } from "../lib/context";

export function Logo({ size = 26 }: { size?: number }) {
  return <img src="/orbit.svg" width={size} height={size} alt="" />;
}

const NAV = [
  { to: "/", label: "Overview", icon: LayoutDashboard, end: true },
  { to: "/activity", label: "Activity Feed", icon: Activity },
  { to: "/applications", label: "Applications", icon: AppWindow },
  { to: "/health", label: "Integration Health", icon: HeartPulse, badge: true },
  { to: "/analytics", label: "Analytics", icon: BarChart3 },
  { to: "/reports", label: "Reports", icon: FileText },
  { to: "/settings", label: "Settings", icon: Settings },
];

const themeCycle: Record<ThemePref, ThemePref> = { system: "light", light: "dark", dark: "system" };

export function Layout() {
  const { user, logout } = useSession();
  const { theme, setTheme } = usePrefs();
  const [open, setOpen] = useState(false);
  const loc = useLocation();
  useEffect(() => setOpen(false), [loc.pathname]);

  // Count integrations that need attention, for the nav badge.
  const health = useQuery("nav-health", () => api.get<{ data: Health[] }>("/integrations"));
  useInterval(health.reload, 60_000);
  const attention = health.data?.data.filter((h) => h.status === "failing" || h.status === "degraded").length ?? 0;

  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;

  return (
    <div className="shell">
      <aside className={`sidebar${open ? " open" : ""}`} aria-label="Main navigation">
        <div className="brand">
          <Logo />
          <div>
            Orbit
            <small>{user?.workspace_name}</small>
          </div>
        </div>
        <nav style={{ display: "flex", flexDirection: "column", gap: 2 }}>
          {NAV.map((n) => (
            <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => `nav-link${isActive ? " active" : ""}`}>
              <n.icon size={16} />
              {n.label}
              {n.badge && attention > 0 && (
                <span className="nav-count" title={`${attention} integration${attention > 1 ? "s" : ""} need attention`}>
                  {attention}
                </span>
              )}
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-foot">
          <button className="btn btn-ghost btn-sm" style={{ justifyContent: "flex-start" }} onClick={() => setTheme(themeCycle[theme])} title="Change theme">
            <ThemeIcon size={14} /> Theme: {theme}
          </button>
          <div className="user-chip">
            <span className="avatar">{user?.name.charAt(0).toUpperCase()}</span>
            <div className="truncate" style={{ flex: 1 }}>
              <div className="truncate" style={{ fontWeight: 550 }}>
                {user?.name}
              </div>
              <div className="truncate faint" style={{ fontSize: 11.5 }}>
                {user?.email}
              </div>
            </div>
            <button className="btn btn-ghost btn-sm btn-icon" onClick={logout} aria-label="Sign out" title="Sign out">
              <LogOut size={14} />
            </button>
          </div>
        </div>
      </aside>
      {open && <div className="overlay" style={{ zIndex: 45 }} onClick={() => setOpen(false)} />}
      <div className="main">
        <header className="topbar">
          <button className="btn btn-ghost btn-icon" onClick={() => setOpen(true)} aria-label="Open navigation">
            <Menu size={18} />
          </button>
          <Logo size={22} />
          <b>Orbit</b>
        </header>
        <Outlet />
      </div>
    </div>
  );
}
