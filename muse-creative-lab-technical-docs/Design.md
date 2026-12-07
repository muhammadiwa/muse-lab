# 07 — Design System & UI Specification

## 1. Design direction

Mengikuti gambar referensi: **clean enterprise dashboard, warm white canvas, soft green accent, rounded cards, subtle shadows, compact sidebar, friendly agent avatars, high information density tanpa terasa padat**.

Tujuan UI adalah membuat workspace terasa seperti ruang kerja tim AI yang profesional, bukan panel developer yang penuh konfigurasi teknis.

## 2. Visual principles

1. Background utama off-white / very light neutral.
2. Green adalah warna brand dan primary action.
3. White cards dengan border tipis, shadow lembut, radius konsisten.
4. Sidebar fixed pada desktop, collapsible pada tablet, drawer pada mobile.
5. Status menggunakan badge semantik (Online, Busy, Degraded, Offline, Error).
6. Avatar agent konsisten dan mudah dibedakan; avatar bukan satu-satunya pembeda, selalu sertakan nama/role.
7. Gunakan whitespace dan hierarchy; hindari terlalu banyak gradient/glow.
8. Semua data status harus berasal dari backend; mock data hanya untuk prototype.

## 3. Design tokens

```css
:root {
  --color-brand-900: #064E32;
  --color-brand-800: #08643E;
  --color-brand-700: #0B7A4B;
  --color-brand-100: #DDF4E8;
  --color-brand-50: #F0FAF4;
  --color-bg: #F7F8F6;
  --color-surface: #FFFFFF;
  --color-surface-muted: #F4F6F3;
  --color-border: #E5E9E5;
  --color-text: #17211B;
  --color-text-muted: #68736C;
  --color-success: #16834A;
  --color-warning: #B7791F;
  --color-danger: #C43D3D;
  --color-info: #3976C6;
  --radius-sm: 8px;
  --radius-md: 12px;
  --radius-lg: 18px;
  --shadow-card: 0 2px 8px rgba(20, 40, 28, .06);
  --shadow-popover: 0 12px 32px rgba(20, 40, 28, .14);
}
```

Typography: Inter atau system sans; heading semibold/bold. Body 14–16px, caption 12–13px. Hindari font kecil di bawah 12px untuk data penting. Spacing scale 4/8/12/16/20/24/32. Icon set Lucide.

## 4. Global application shell

### Desktop layout
- Left sidebar width 224–248px, fixed, white surface.
- Main content max-width fluid, padding 24px.
- Top header area: breadcrumb, page title, description, primary action, user/workspace menu.
- Content grid 12 columns; card gap 16–20px.
- Sidebar groups: Workspace, Management, Integrations, Operations, Settings.

### Sidebar navigation
1. Dashboard
2. Agents
3. Multi Account
4. Agent Room
5. MCP Tools
6. Gateway
7. Workflow
8. Logs & Monitor
9. Settings

Bottom: workspace selector, user avatar, role, help/version.

### Responsive
- ≥1280px: full sidebar + 4-column dashboard cards.
- 768–1279px: collapsible sidebar + 2-column cards.
- <768px: drawer navigation, single-column cards, tables become responsive list/cards, chat member panel collapsible.

## 5. Screen specifications

### 5.1 Dashboard Utama
**Purpose:** satu pandangan kondisi workspace dan agent team.

Header hero:
- Workspace breadcrumb `AI AGENT PLATFORM > MUSE CREATIVE LAB`.
- Welcome title dan deskripsi.
- Mascot/agent illustration di sisi kanan atau kiri.
- Primary CTA `Buka Multi Agent Play`; secondary `Buat Task`, `Buat Agent`, `Pengaturan`.

KPI cards:
- Agent Aktif
- Akun Muse Terhubung
- Total Task
- Agent Room
- Optional: task success rate, pending approval.

Agent presence cards (4 across desktop): avatar, name, persona, status badge, short role, current task, heartbeat/last active, utilization/availability. Jangan menampilkan jam kerja seolah-olah agent adalah karyawan manusia; gunakan `Runtime aktif` atau `Aktivitas hari ini`.

Below: Recent tasks, room activity, account health, pending approvals, usage chart.

Empty state: onboarding checklist + CTA connect account/create first agent.

### 5.2 Manajemen Agent
- Page header + `Buat Agent`.
- Search, status filter, role filter, provider filter.
- Table columns: Agent, Persona/Peran, Account, Model/Provider, Status, Last Active, Actions.
- Detail page/drawer tabs: Overview, Persona, Model & Account, Skills, Tools, Activity, Versions.
- Create/edit wizard: Identity → Persona → Provider/Account → Tools/Skills → Review.
- Status indicator and validation errors visible inline.

### 5.3 Multi-Account Muse
- KPI: Connected accounts, active bindings, usage/available quota when provider exposes it.
- Account table: label, masked identity, provider, connection status, usage, bound agents, last health check, actions.
- Add account wizard: choose supported provider → official auth → confirm metadata → health check.
- Detail drawer: connection history, bindings, usage, reconnect/disconnect.
- Never render raw tokens/cookies. Credential input field should be write-only and masked.

### 5.4 Agent Room
- Grid/list room cards with room name, purpose, agent avatars, active task count, last activity.
- Create room modal: name, description, template, members, visibility.
- Room detail uses split layout: conversation center, members right panel, tabs Chat/Tasks/Files/Activity.
- Room settings include membership, shared context, retention, notification settings.

### 5.5 Komunikasi Antar-Agent
- Chat timeline with sender avatar/name/role/time.
- Message types: user, agent, system, tool result, approval request.
- Streaming indicator and per-agent progress.
- Composer: multiline input, mention autocomplete, attachment, send.
- Execution mode selector: Parallel, Sequential Review, A2A Relay.
- Show recipients resolved before dispatch; display task/run link.
- Agent-to-agent messages visually distinct from user messages.
- Provide stop/cancel for active run and clear status when canceled.

### 5.6 MCP Tools
- Header `Integrasi MCP` + `Tambah MCP`.
- Summary cards: servers, tools discovered, connected, errors.
- Tabs: Servers, Tools, Invocations, Policies.
- Server row: name, transport, endpoint host (safe display), health, tools count, enabled toggle, actions.
- Add server wizard: transport → endpoint/config → credentials → test → discover tools → select allowlist → save.
- Tool detail: description, input schema viewer, allowed agents, approval mode, invocation history.
- Warning panel for untrusted server and egress scope.

### 5.7 Muse Gateway
- Visual topology: Agents → Orchestrator/Gateway → MCP/Providers/External services.
- Status cards: Gateway status, queue depth, latency, throughput, worker count.
- Routing table: agent, provider/account binding, policy, concurrency, health.
- Tabs: Overview, Routes, Workers, Policies, Events.
- Show degraded route and reason; do not claim zero latency or no failures.
- Actions: pause dispatch, drain workers, test route; privileged actions confirmation.

### 5.8 Workflow & Automasi
- Workflow list with name, trigger, steps, status, last run, success rate.
- `Buat Workflow` opens builder.
- MVP builder can be step-based with reorderable nodes; future canvas graph.
- Node types: Agent Task, MCP Tool, Condition, Approval, Delay, Notify, Transform.
- Detail: version, validation, run history, logs, input/output, retry/cancel.
- Draft vs Published status visually distinct.

### 5.9 Logs & Monitor
- KPI: active runs, queue backlog, failed runs, provider health.
- Filter bar: time, severity, agent, room, run, source.
- Log table with timestamp, severity, component, message, trace ID.
- Run trace detail timeline; redact sensitive values.
- Metrics: task duration, success rate, tool latency, account health, queue depth.

### 5.10 Settings & Integrations
Tabs:
- General: workspace name, locale, timezone, theme.
- Accounts: provider connection policy.
- Gateway: worker limits, timeout, queue settings.
- MCP: egress and tool policies.
- Models: supported providers/model catalog.
- Security: MFA, session duration, secret policy, retention, audit.
- Team: members and roles.
- Notifications: in-app/email/webhook.
- Backup: export/restore with explicit confirmation.

## 6. Shared components

- `AppShell`, `Sidebar`, `Topbar`, `Breadcrumbs`.
- `PageHeader`, `StatCard`, `AgentAvatar`, `AgentCard`, `StatusBadge`.
- `DataTable`, `FilterBar`, `SearchInput`, `EmptyState`, `ErrorState`, `Skeleton`.
- `ConfirmDialog`, `FormDrawer`, `WizardStepper`, `Toast`.
- `ChatMessage`, `ChatComposer`, `RunProgress`, `ApprovalCard`.
- `UsageBar`, `HealthIndicator`, `EventTimeline`, `Code/JSONViewer`.

## 7. Interaction and accessibility

- Every icon-only button has accessible label and tooltip.
- Keyboard focus visible; dialog focus trap; Escape closes non-destructive modal.
- Color is never the only status indicator; include text/icon.
- Loading, empty, error, success states designed for every data-driven view.
- Destructive action requires confirmation and explains impact.
- Tables support sorting/filtering with clear state.
- Respect reduced motion.

## 8. Design acceptance checklist

- [ ] Consistent tokens, typography, radius, spacing.
- [ ] Sidebar navigation consistent across all pages.
- [ ] Responsive at desktop/tablet/mobile.
- [ ] All 10 core screens and important empty/loading/error states implemented.
- [ ] No fake real-time status in production UI.
- [ ] Secret values never rendered.
- [ ] Keyboard/accessibility baseline met.
- [ ] Visual regression screenshots reviewed against reference.
