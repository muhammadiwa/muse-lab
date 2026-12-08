import { useLocation } from "react-router-dom";
import { PageHeader } from "../components/AppShell";
import { Card } from "../components/ui";

const MODULES: Record<string, { title: string; milestone: string }> = {
  "/gateway": { title: "Muse Gateway", milestone: "M3/M6" },
  "/conversations": { title: "Conversations (Agent Room)", milestone: "M2" },
  "/workflows": { title: "Workflows & Automation", milestone: "M6" },
  "/mcp": { title: "MCP Tools", milestone: "M4" },
  "/knowledge": { title: "Knowledge Base", milestone: "P2" },
  "/analytics": { title: "Analytics & Monitoring", milestone: "M6" },
  "/audit": { title: "Logs & Audit", milestone: "M6" },
  "/settings": { title: "Settings", milestone: "M6" },
};

export function ComingSoon() {
  const { pathname } = useLocation();
  const mod = MODULES[pathname] ?? { title: "Modul", milestone: "roadmap" };
  return (
    <div>
      <PageHeader
        crumbs={["AI AGENT PLATFORM", mod.title.toUpperCase()]}
        title={mod.title}
        description="Modul ini belum tersedia pada milestone saat ini."
      />
      <Card className="py-12 text-center text-sm text-text-muted">
        Direncanakan pada milestone <span className="font-semibold text-text">{mod.milestone}</span>.
      </Card>
    </div>
  );
}