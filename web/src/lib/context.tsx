import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, setUnauthorizedHandler, type User } from "./api";
import { useLocalStorage } from "./hooks";

// ---- session ----

type Session = {
  user: User | null | undefined; // undefined while loading
  setUser: (u: User | null) => void;
  logout: () => Promise<void>;
};

const SessionCtx = createContext<Session>(null as unknown as Session);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null | undefined>(undefined);
  useEffect(() => {
    setUnauthorizedHandler(() => setUser(null));
    api
      .get<{ user: User }>("/auth/me")
      .then((r) => setUser(r.user))
      .catch(() => setUser(null));
  }, []);
  const value = useMemo<Session>(
    () => ({
      user,
      setUser,
      logout: async () => {
        await api.post("/auth/logout").catch(() => {});
        setUser(null);
      },
    }),
    [user],
  );
  return <SessionCtx.Provider value={value}>{children}</SessionCtx.Provider>;
}

export const useSession = () => useContext(SessionCtx);

// ---- preferences: theme and demonstration data ----

export type ThemePref = "system" | "light" | "dark";
export type DemoPref = "include" | "exclude";

type Prefs = {
  theme: ThemePref;
  setTheme: (t: ThemePref) => void;
  resolvedTheme: "light" | "dark";
  demo: DemoPref;
  setDemo: (d: DemoPref) => void;
};

const PrefsCtx = createContext<Prefs>(null as unknown as Prefs);

export function PrefsProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useLocalStorage<ThemePref>("orbit.theme", "system");
  const [demo, setDemo] = useLocalStorage<DemoPref>("orbit.demo", "include");
  const [systemDark, setSystemDark] = useState(() => matchMedia("(prefers-color-scheme: dark)").matches);

  useEffect(() => {
    const mq = matchMedia("(prefers-color-scheme: dark)");
    const fn = () => setSystemDark(mq.matches);
    mq.addEventListener("change", fn);
    return () => mq.removeEventListener("change", fn);
  }, []);

  const resolvedTheme = theme === "system" ? (systemDark ? "dark" : "light") : theme;
  useEffect(() => {
    document.documentElement.dataset.theme = resolvedTheme;
  }, [resolvedTheme]);

  return (
    <PrefsCtx.Provider value={{ theme, setTheme, resolvedTheme, demo, setDemo }}>{children}</PrefsCtx.Provider>
  );
}

export const usePrefs = () => useContext(PrefsCtx);

// ---- toasts ----

type Toast = { id: number; kind: "success" | "error" | "info"; text: string };
type ToastApi = { push: (kind: Toast["kind"], text: string) => void };
const ToastCtx = createContext<ToastApi>({ push: () => {} });

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const push = (kind: Toast["kind"], text: string) => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, kind, text }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 4500);
  };
  return (
    <ToastCtx.Provider value={useMemo(() => ({ push }), [])}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id} className={`toast toast-${t.kind}`}>
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export const useToast = () => useContext(ToastCtx);
