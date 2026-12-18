import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import "./styles.css";
import { PrefsProvider, SessionProvider, ToastProvider, useSession } from "./lib/context";
import { Layout, Logo } from "./components/Layout";
import { Login, Register } from "./pages/Auth";
import { OverviewPage } from "./pages/Overview";
import { ActivityFeedPage, ActivityPage } from "./pages/ActivityFeed";
import { ApplicationsPage } from "./pages/Applications";
import { ApplicationDetailPage } from "./pages/ApplicationDetail";
import { HealthPage, IntegrationDetailPage } from "./pages/Health";
import { AnalyticsPage } from "./pages/Analytics";
import { ReportsPage } from "./pages/Reports";
import { SettingsPage } from "./pages/Settings";

function Gate() {
  const { user } = useSession();
  if (user === undefined)
    return (
      <div className="auth-page" aria-busy="true">
        <Logo size={36} />
      </div>
    );
  if (user === null)
    return (
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route path="/register" element={<Register />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    );
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<OverviewPage />} />
        <Route path="activity" element={<ActivityFeedPage />} />
        <Route path="activity/:id" element={<ActivityPage />} />
        <Route path="applications" element={<ApplicationsPage />} />
        <Route path="applications/:id" element={<ApplicationDetailPage />} />
        <Route path="health" element={<HealthPage />} />
        <Route path="health/:id" element={<IntegrationDetailPage />} />
        <Route path="analytics" element={<AnalyticsPage />} />
        <Route path="reports" element={<ReportsPage />} />
        <Route path="settings" element={<SettingsPage />} />
      </Route>
      <Route path="/login" element={<Navigate to="/" replace />} />
      <Route path="/register" element={<Navigate to="/" replace />} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BrowserRouter>
      <PrefsProvider>
        <ToastProvider>
          <SessionProvider>
            <Gate />
          </SessionProvider>
        </ToastProvider>
      </PrefsProvider>
    </BrowserRouter>
  </StrictMode>,
);
