import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import { isAuthenticated } from "./lib/auth";
import { SessionProvider, useSession } from "./lib/session";
import { AppShell } from "./components/AppShell";
import { Login } from "./pages/Login";
import { Register } from "./pages/Register";
import { Dashboard } from "./pages/Dashboard";
import { Agents } from "./pages/Agents";
import { AgentDetail } from "./pages/AgentDetail";
import { AgentWizard } from "./pages/AgentWizard";
import { RoomsNew } from "./pages/RoomsNew";
import { RoomDetail, RoomsWorkspace } from "./pages/RoomDetail";
import { Accounts } from "./pages/Accounts";
import { McpManagement } from "./pages/Mcp";
import { McpDetail } from "./pages/McpDetail";
import { McpServerForm } from "./pages/McpServerForm";
import { Skills } from "./pages/Skills";
import { Tasks } from "./pages/Tasks";
import { Approvals } from "./pages/Approvals";
import { Audit } from "./pages/Audit";
import { Workflows } from "./pages/Workflows";
import { WorkflowDetail } from "./pages/WorkflowDetail";
import { WorkflowBuilder } from "./pages/WorkflowBuilder";
import { WorkflowRunDetail } from "./pages/WorkflowRunDetail";
import { Analytics } from "./pages/Analytics";
import { Notifications } from "./pages/Notifications";
import { Backup } from "./pages/Backup";
import { Gateway } from "./pages/Gateway";
import { Knowledge } from "./pages/Knowledge";
import { KnowledgeDetail } from "./pages/KnowledgeDetail";
import { Settings } from "./pages/Settings";
import { ForgotPassword, Terms, Privacy, OAuthInfo } from "./pages/StaticPages";

function ProtectedArea() {
  const { loading } = useSession();

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center text-sm text-text-muted">
        Memuat…
      </div>
    );
  }

  return (
    <AppShell>
      <Routes>
        <Route path="/" element={<Dashboard />} />
        <Route path="/agents" element={<Agents />} />
        <Route path="/agents/new" element={<AgentWizard />} />
        <Route path="/agents/:agentId" element={<AgentDetail />} />
        <Route path="/accounts" element={<Accounts />} />
        <Route path="/gateway" element={<Gateway />} />
        <Route path="/rooms" element={<RoomsWorkspace />} />
        <Route path="/rooms/new" element={<RoomsNew />} />
        <Route path="/rooms/:roomId" element={<RoomDetail />} />
        <Route path="/workflows" element={<Workflows />} />
        <Route path="/workflows/:workflowId" element={<WorkflowDetail />} />
        <Route path="/workflows/:workflowId/builder" element={<WorkflowBuilder />} />
        <Route path="/workflows/:workflowId/runs/:runId" element={<WorkflowRunDetail />} />
        <Route path="/mcp" element={<McpManagement />} />
        <Route path="/mcp/new" element={<McpServerForm />} />
        <Route path="/mcp/:serverId" element={<McpDetail />} />
        <Route path="/skills" element={<Skills />} />
        <Route path="/tasks" element={<Tasks />} />
        <Route path="/approvals" element={<Approvals />} />
        <Route path="/knowledge" element={<Knowledge />} />
        <Route path="/knowledge/:sourceId" element={<KnowledgeDetail />} />
        <Route path="/analytics" element={<Analytics />} />
        <Route path="/audit" element={<Audit />} />
        <Route path="/notifications" element={<Notifications />} />
        <Route path="/backup" element={<Backup />} />
        <Route path="/settings" element={<Settings />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AppShell>
  );
}

function Gate() {
  return isAuthenticated() ? <ProtectedArea /> : <Navigate to="/login" replace />;
}

export default function App() {
  return (
    <SessionProvider>
      <BrowserRouter>
        <Routes>
          <Route path="/login" element={<Login />} />
          <Route path="/register" element={<Register />} />
          <Route path="/forgot-password" element={<ForgotPassword />} />
          <Route path="/oauth-info" element={<OAuthInfo />} />
          <Route path="/terms" element={<Terms />} />
          <Route path="/privacy" element={<Privacy />} />
          <Route path="/*" element={<Gate />} />
        </Routes>
      </BrowserRouter>
    </SessionProvider>
  );
}