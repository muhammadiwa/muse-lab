package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var workflowStepKeyRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]*[a-z0-9])?$`)
var workflowScheduleTimeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

const maxWorkflowSteps = 50

type WorkflowStepInput struct {
	StepKey        string
	Name           string
	Kind           string // agent | approval (default agent)
	AgentID        uuid.UUID
	PromptTemplate string
	DependsOn      []string
	TimeoutSeconds int
	MaxRetry       int
	OnError        string // stop | continue (default stop)
	OutputArtifact string
}

type WorkflowInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Slug        string
	Name        string
	Description string
	Steps       []WorkflowStepInput
}

// validateWorkflowSteps checks shape, agent existence, and DAG validity,
// returning steps in execution (topological) order with positions assigned.
func (u *OpsUseCase) validateWorkflowSteps(ctx context.Context, workspaceID uuid.UUID, inputs []WorkflowStepInput) ([]domain.WorkflowStep, error) {
	if len(inputs) == 0 || len(inputs) > maxWorkflowSteps {
		return nil, domain.ErrInvalidInput
	}
	steps := make([]domain.WorkflowStep, 0, len(inputs))
	for i, in := range inputs {
		key := strings.ToLower(strings.TrimSpace(in.StepKey))
		name := strings.TrimSpace(in.Name)
		prompt := strings.TrimSpace(in.PromptTemplate)
		kind := domain.WorkflowStepKind(strings.ToLower(strings.TrimSpace(in.Kind)))
		if kind == "" {
			kind = domain.WorkflowStepAgent
		}
		onError := domain.WorkflowOnError(strings.ToLower(strings.TrimSpace(in.OnError)))
		if onError == "" {
			onError = domain.WorkflowOnErrorStop
		}
		artifact := strings.TrimSpace(in.OutputArtifact)
		if key == "" || len(key) > 64 || !workflowStepKeyRe.MatchString(key) ||
			name == "" || (kind != domain.WorkflowStepAgent && kind != domain.WorkflowStepApproval) ||
			(onError != domain.WorkflowOnErrorStop && onError != domain.WorkflowOnErrorContinue) ||
			in.TimeoutSeconds < 0 || in.TimeoutSeconds > 86400 ||
			in.MaxRetry < 0 || in.MaxRetry > 10 || len(artifact) > 128 {
			return nil, domain.ErrInvalidInput
		}
		var agentID *uuid.UUID
		agentName := ""
		if kind == domain.WorkflowStepAgent {
			if prompt == "" || in.AgentID == uuid.Nil {
				return nil, domain.ErrInvalidInput
			}
		}
		if in.AgentID != uuid.Nil {
			agent, err := u.agents.Get(ctx, workspaceID, in.AgentID)
			if err != nil {
				return nil, err
			}
			if agent.ArchivedAt != nil {
				return nil, domain.ErrConflict
			}
			id := in.AgentID
			agentID = &id
			agentName = agent.DisplayName
		}
		if kind == domain.WorkflowStepApproval && prompt == "" {
			prompt = "Setujui langkah \"" + name + "\" untuk melanjutkan workflow."
		}
		deps := make([]string, 0, len(in.DependsOn))
		for _, d := range in.DependsOn {
			deps = append(deps, strings.ToLower(strings.TrimSpace(d)))
		}
		var artifactPtr *string
		if artifact != "" {
			artifactPtr = &artifact
		}
		steps = append(steps, domain.WorkflowStep{
			StepKey: key, Position: i + 1, Name: name, Kind: kind,
			AgentID: agentID, AgentName: agentName, PromptTemplate: prompt,
			DependsOn: deps, TimeoutSeconds: in.TimeoutSeconds,
			MaxRetry: in.MaxRetry, OnError: onError, OutputArtifact: artifactPtr,
		})
	}
	ordered, err := domain.TopoSortSteps(steps)
	if err != nil {
		return nil, err
	}
	for i := range ordered {
		ordered[i].Position = i + 1
	}
	return ordered, nil
}

func validateWorkflowMeta(in WorkflowInput) (slug, name string, err error) {
	slug = strings.ToLower(strings.TrimSpace(in.Slug))
	name = strings.TrimSpace(in.Name)
	if name == "" || slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
		return "", "", domain.ErrInvalidInput
	}
	return slug, name, nil
}

func (u *OpsUseCase) CreateWorkflow(ctx context.Context, in WorkflowInput) (*domain.Workflow, error) {
	slug, name, err := validateWorkflowMeta(in)
	if err != nil {
		return nil, err
	}
	steps, err := u.validateWorkflowSteps(ctx, in.WorkspaceID, in.Steps)
	if err != nil {
		return nil, err
	}
	w := &domain.Workflow{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Slug: slug, Name: name,
		Description: nilIfEmpty(in.Description), Status: domain.WorkflowDraft,
		CreatedBy: &in.UserID, Steps: steps, Version: 1,
		TriggerType: domain.WorkflowTriggerManual, ScheduleTimezone: "Asia/Jakarta",
	}
	if err := u.store.CreateWorkflow(ctx, w); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID, ActorType: "user", ActorID: in.UserID.String(),
		Action: "workflow.created", ResourceType: "workflow", ResourceID: w.ID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"slug": slug, "steps": len(steps)},
	})
	return u.store.GetWorkflow(ctx, in.WorkspaceID, w.ID)
}

func (u *OpsUseCase) GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error) {
	return u.store.GetWorkflow(ctx, workspaceID, id)
}

func (u *OpsUseCase) ListWorkflows(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error) {
	return u.store.ListWorkflowsPaged(ctx, workspaceID, status, page)
}

// UpdateWorkflow replaces metadata and steps. Editing a published workflow
// is allowed; runs already started keep their step snapshot. Each save
// bumps the version and snapshots a revision for builder history.
func (u *OpsUseCase) UpdateWorkflow(ctx context.Context, workflowID uuid.UUID, in WorkflowInput) (*domain.Workflow, error) {
	existing, err := u.store.GetWorkflow(ctx, in.WorkspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	if existing.Status == domain.WorkflowArchived {
		return nil, domain.ErrConflict
	}
	slug, name, err := validateWorkflowMeta(in)
	if err != nil {
		return nil, err
	}
	steps, err := u.validateWorkflowSteps(ctx, in.WorkspaceID, in.Steps)
	if err != nil {
		return nil, err
	}
	w := &domain.Workflow{
		ID: workflowID, WorkspaceID: in.WorkspaceID, Slug: slug, Name: name,
		Description: nilIfEmpty(in.Description), Steps: steps, CreatedBy: &in.UserID,
	}
	if err := u.store.UpdateWorkflow(ctx, w); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID, ActorType: "user", ActorID: in.UserID.String(),
		Action: "workflow.updated", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"slug": slug, "steps": len(steps), "version": w.Version},
	})
	return u.store.GetWorkflow(ctx, in.WorkspaceID, workflowID)
}

func (u *OpsUseCase) SetWorkflowStatus(ctx context.Context, workspaceID, userID, id uuid.UUID, status domain.WorkflowStatus) (*domain.Workflow, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	switch status {
	case domain.WorkflowPublished:
		if w.Status == domain.WorkflowArchived || len(w.Steps) == 0 {
			return nil, domain.ErrConflict
		}
		if _, err := domain.TopoSortSteps(w.Steps); err != nil {
			return nil, err
		}
	case domain.WorkflowDraft:
		if w.Status != domain.WorkflowPublished {
			return nil, domain.ErrConflict
		}
	case domain.WorkflowArchived:
		// always allowed from draft/published
	default:
		return nil, domain.ErrInvalidInput
	}
	if err := u.store.SetWorkflowStatus(ctx, workspaceID, id, status); err != nil {
		return nil, err
	}
	action := map[domain.WorkflowStatus]string{
		domain.WorkflowPublished: "workflow.published",
		domain.WorkflowDraft:     "workflow.unpublished",
		domain.WorkflowArchived:  "workflow.archived",
	}[status]
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: action, ResourceType: "workflow", ResourceID: id.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
	})
	return u.store.GetWorkflow(ctx, workspaceID, id)
}

// ValidateWorkflow checks a saved definition the way the builder's
// Validate button needs: DAG shape plus every agent step actually
// runnable (published version + enabled primary account binding).
// Returns human-readable issues; empty means valid.
func (u *OpsUseCase) ValidateWorkflow(ctx context.Context, workspaceID, id uuid.UUID) ([]string, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	issues := []string{}
	if len(w.Steps) == 0 {
		issues = append(issues, "Workflow belum punya step.")
	}
	if _, err := domain.TopoSortSteps(w.Steps); err != nil {
		issues = append(issues, "Graf step tidak valid (key duplikat, dependensi tidak dikenal, atau siklus).")
	}
	for _, st := range w.Steps {
		if st.Kind == domain.WorkflowStepApproval {
			continue
		}
		if st.AgentID == nil {
			issues = append(issues, fmt.Sprintf("Step %q belum punya agent.", st.Name))
			continue
		}
		agent, err := u.agents.Get(ctx, workspaceID, *st.AgentID)
		if err != nil {
			issues = append(issues, fmt.Sprintf("Agent step %q tidak ditemukan.", st.Name))
			continue
		}
		if agent.ArchivedAt != nil {
			issues = append(issues, fmt.Sprintf("Agent %q untuk step %q sudah diarsipkan.", agent.DisplayName, st.Name))
			continue
		}
		if agent.ActiveVersionID == nil {
			issues = append(issues, fmt.Sprintf("Agent %q (step %q) belum punya versi published.", agent.DisplayName, st.Name))
		}
		bindings, err := u.store.ListBindings(ctx, workspaceID, *st.AgentID)
		if err == nil {
			hasPrimary := false
			for _, b := range bindings {
				if b.Role == domain.BindingPrimary && b.Enabled {
					hasPrimary = true
				}
			}
			if !hasPrimary {
				issues = append(issues, fmt.Sprintf("Agent %q (step %q) belum terikat akun primary aktif.", agent.DisplayName, st.Name))
			}
		}
	}
	if w.TriggerType == domain.WorkflowTriggerSchedule && w.NextRunAt == nil {
		issues = append(issues, "Trigger schedule aktif tapi jadwal berikutnya kosong; simpan ulang trigger.")
	}
	if w.TriggerType == domain.WorkflowTriggerWebhook && w.WebhookSecretHash == nil {
		issues = append(issues, "Trigger webhook aktif tapi secret belum dibuat; simpan ulang trigger.")
	}
	return issues, nil
}

func (u *OpsUseCase) ListWorkflowRevisions(ctx context.Context, workspaceID, workflowID uuid.UUID) ([]domain.WorkflowRevision, error) {
	if _, err := u.store.GetWorkflow(ctx, workspaceID, workflowID); err != nil {
		return nil, err
	}
	return u.store.ListWorkflowRevisions(ctx, workspaceID, workflowID, 20)
}

// --- Triggers (schedule + webhook) ---

type WorkflowTriggerInput struct {
	TriggerType             string // manual | schedule | webhook
	ScheduleKind            string // daily | interval
	ScheduleTime            string // HH:MM
	ScheduleIntervalMinutes int
	ScheduleTimezone        string
	RotateWebhookSecret     bool
}

// nextDailyRun returns the next HH:MM wall-clock time in loc after now.
func nextDailyRun(now time.Time, hhmm string, loc *time.Location) (time.Time, error) {
	if !workflowScheduleTimeRe.MatchString(hhmm) {
		return time.Time{}, domain.ErrInvalidInput
	}
	var hour, minute int
	if _, err := fmt.Sscanf(hhmm, "%d:%d", &hour, &minute); err != nil {
		return time.Time{}, domain.ErrInvalidInput
	}
	local := now.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next, nil
}

// nextScheduleRun computes the next fire time for a schedule config.
func nextScheduleRun(now time.Time, kind, hhmm string, intervalMinutes int, timezone string) (time.Time, error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, domain.ErrInvalidInput
	}
	switch kind {
	case "daily":
		return nextDailyRun(now, hhmm, loc)
	case "interval":
		if intervalMinutes < 1 || intervalMinutes > 10080 {
			return time.Time{}, domain.ErrInvalidInput
		}
		return now.Add(time.Duration(intervalMinutes) * time.Minute), nil
	default:
		return time.Time{}, domain.ErrInvalidInput
	}
}

func hashWebhookSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// SetWorkflowTrigger replaces the trigger config. For webhook it returns
// the plaintext secret exactly once (when first enabled or rotated);
// only its SHA-256 hash and last-4 hint are stored.
func (u *OpsUseCase) SetWorkflowTrigger(ctx context.Context, workspaceID, userID, id uuid.UUID, in WorkflowTriggerInput) (*domain.Workflow, string, error) {
	existing, err := u.store.GetWorkflow(ctx, workspaceID, id)
	if err != nil {
		return nil, "", err
	}
	if existing.Status == domain.WorkflowArchived {
		return nil, "", domain.ErrConflict
	}
	triggerType := domain.WorkflowTriggerType(strings.ToLower(strings.TrimSpace(in.TriggerType)))
	up := ports.WorkflowTriggerUpdate{TriggerType: triggerType, ScheduleTimezone: "Asia/Jakarta"}
	plainSecret := ""
	switch triggerType {
	case domain.WorkflowTriggerManual:
		// schedule fields stay nil, secret cleared by repository rule
	case domain.WorkflowTriggerSchedule:
		kind := strings.ToLower(strings.TrimSpace(in.ScheduleKind))
		tz := strings.TrimSpace(in.ScheduleTimezone)
		if tz == "" {
			tz = "Asia/Jakarta"
		}
		next, err := nextScheduleRun(time.Now(), kind, strings.TrimSpace(in.ScheduleTime), in.ScheduleIntervalMinutes, tz)
		if err != nil {
			return nil, "", err
		}
		up.ScheduleKind = &kind
		up.ScheduleTimezone = tz
		up.NextRunAt = &next
		if kind == "daily" {
			t := strings.TrimSpace(in.ScheduleTime)
			up.ScheduleTime = &t
		} else {
			iv := in.ScheduleIntervalMinutes
			up.ScheduleIntervalMinutes = &iv
		}
	case domain.WorkflowTriggerWebhook:
		if in.RotateWebhookSecret || existing.WebhookSecretHash == nil {
			raw := make([]byte, 24)
			if _, err := rand.Read(raw); err != nil {
				return nil, "", err
			}
			plainSecret = "whsec_" + hex.EncodeToString(raw)
			hash := hashWebhookSecret(plainSecret)
			hint := plainSecret[len(plainSecret)-4:]
			up.SetWebhookSecret = true
			up.WebhookSecretHash = &hash
			up.WebhookSecretHint = &hint
		}
	default:
		return nil, "", domain.ErrInvalidInput
	}
	if err := u.store.UpdateWorkflowTrigger(ctx, workspaceID, id, up); err != nil {
		return nil, "", err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow.trigger_updated", ResourceType: "workflow", ResourceID: id.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"trigger_type": string(triggerType)},
	})
	wf, err := u.store.GetWorkflow(ctx, workspaceID, id)
	return wf, plainSecret, err
}

// FireWorkflowWebhook starts a run from the public webhook endpoint.
// Only a published workflow with a webhook trigger and a matching secret
// runs; every other case is indistinguishable ErrNotFound/ErrConflict.
func (u *OpsUseCase) FireWorkflowWebhook(ctx context.Context, workflowID uuid.UUID, secret string, input map[string]any) (*domain.WorkflowRun, error) {
	w, err := u.store.GetWorkflowByID(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if w.TriggerType != domain.WorkflowTriggerWebhook || w.WebhookSecretHash == nil || secret == "" {
		return nil, domain.ErrNotFound
	}
	got := hashWebhookSecret(secret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(*w.WebhookSecretHash)) != 1 {
		return nil, domain.ErrNotFound
	}
	if w.Status != domain.WorkflowPublished {
		return nil, domain.ErrConflict
	}
	userID := uuid.Nil
	if w.CreatedBy != nil {
		userID = *w.CreatedBy
	}
	return u.startWorkflowRun(ctx, w, userID, input, "webhook", true)
}

// runDueSchedules fires every due published schedule workflow once. The
// next slot is claimed before starting so a second tick cannot double-fire.
func (u *OpsUseCase) runDueSchedules(ctx context.Context) {
	due, err := u.store.ListDueScheduledWorkflows(ctx, time.Now(), 50)
	if err != nil {
		if u.log != nil && ctx.Err() == nil {
			u.log.Error("workflow schedule list failed", "err", err)
		}
		return
	}
	for i := range due {
		w := &due[i]
		if w.NextRunAt == nil || w.ScheduleKind == nil {
			continue
		}
		hhmm := ""
		if w.ScheduleTime != nil {
			hhmm = *w.ScheduleTime
		}
		interval := 0
		if w.ScheduleIntervalMinutes != nil {
			interval = *w.ScheduleIntervalMinutes
		}
		next, err := nextScheduleRun(time.Now(), *w.ScheduleKind, hhmm, interval, w.ScheduleTimezone)
		if err != nil {
			continue
		}
		claimed, err := u.store.ClaimScheduledWorkflow(ctx, w.ID, *w.NextRunAt, next)
		if err != nil || !claimed {
			continue
		}
		fresh, err := u.store.GetWorkflow(ctx, w.WorkspaceID, w.ID)
		if err != nil {
			continue
		}
		userID := uuid.Nil
		if fresh.CreatedBy != nil {
			userID = *fresh.CreatedBy
		}
		if _, err := u.startWorkflowRun(ctx, fresh, userID,
			map[string]any{"prompt": "Jadwal otomatis: " + fresh.Name}, "schedule", true); err != nil && u.log != nil {
			u.log.Error("scheduled workflow start failed", "workflow_id", w.ID.String(), "err", err)
		}
	}
}

// --- Content pipeline template ---

// contentPipelineTemplate is the Stitch featured template: 9 agent steps
// with fan-out (Research+Ideation, Visual+Video) plus a QA approval gate.
var contentPipelineSteps = []struct {
	Key, Name, Prompt, Artifact string
	Deps                        []string
	Kind                        string
}{
	{"orchestrator", "Orchestrator", "Susun execution plan dari brief berikut: {{input}}. Tentukan angle, audiens, dan pembagian tugas untuk Research, Ideation, Scriptwriter, Visual, Video, dan Platform Optimizer.", "execution_plan.json", nil, "agent"},
	{"research", "Research", "Riset topik dari brief: {{input}}. Kumpulkan fakta, tren, dan sumber yang relevan. Rencana orchestrator: {{step.orchestrator.result}}", "research_brief.json", []string{"orchestrator"}, "agent"},
	{"ideation", "Ideation", "Buat beberapa angle konten dari brief: {{input}}. Rencana orchestrator: {{step.orchestrator.result}}", "ideas.json", []string{"orchestrator"}, "agent"},
	{"scriptwriter", "Scriptwriter", "Tulis naskah konten berdasarkan riset {{step.research.result}} dan ide {{step.ideation.result}}.", "script.md", []string{"research", "ideation"}, "agent"},
	{"visual", "Visual", "Buat arahan visual (carousel/gambar) untuk naskah berikut: {{step.scriptwriter.result}}", "visual_brief.json", []string{"scriptwriter"}, "agent"},
	{"video", "Video", "Buat arahan video pendek (Reels) untuk naskah berikut: {{step.scriptwriter.result}}", "video_brief.json", []string{"scriptwriter"}, "agent"},
	{"optimizer", "Platform Optimizer", "Optimalkan konten untuk Threads, Instagram, dan Facebook. Naskah: {{step.scriptwriter.result}} Visual: {{step.visual.result}} Video: {{step.video.result}}", "platform_pack.json", []string{"visual", "video"}, "agent"},
	{"qa-gate", "QA Gate", "Periksa paket konten hasil Platform Optimizer sebelum diterbitkan. Setujui hanya bila akurat, aman, dan sesuai brief.", "", []string{"optimizer"}, "approval"},
	{"publisher", "Publisher", "Siapkan paket terbit final untuk Threads, Instagram, dan Facebook dari: {{step.optimizer.result}}", "publish_pack.json", []string{"qa-gate"}, "agent"},
	{"analytics", "Analytics", "Susun rencana pengukuran dan loop analitik untuk konten yang diterbitkan: {{step.publisher.result}}", "analytics_plan.json", []string{"publisher"}, "agent"},
}

// CreateWorkflowFromTemplate instantiates the featured content pipeline
// as a draft workflow. Steps bind to agents whose slug/name matches the
// role when present, otherwise the first runnable agent; with no agents
// at all it returns ErrConflict so the UI can say what to do first.
func (u *OpsUseCase) CreateWorkflowFromTemplate(ctx context.Context, workspaceID, userID uuid.UUID, template string) (*domain.Workflow, error) {
	if template != "content-pipeline" {
		return nil, domain.ErrInvalidInput
	}
	agents, err := u.agents.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	usable := make([]domain.Agent, 0, len(agents))
	for _, a := range agents {
		if a.ArchivedAt == nil {
			usable = append(usable, a)
		}
	}
	if len(usable) == 0 {
		return nil, domain.ErrConflict
	}
	pick := func(key string) uuid.UUID {
		for _, a := range usable {
			if strings.Contains(a.Slug, key) || strings.Contains(strings.ToLower(a.DisplayName), key) {
				return a.ID
			}
		}
		// Prefer a runnable agent (published version) as the fallback.
		for _, a := range usable {
			if a.ActiveVersionID != nil {
				return a.ID
			}
		}
		return usable[0].ID
	}
	steps := make([]WorkflowStepInput, 0, len(contentPipelineSteps))
	for _, tpl := range contentPipelineSteps {
		in := WorkflowStepInput{
			StepKey: tpl.Key, Name: tpl.Name, Kind: tpl.Kind,
			PromptTemplate: tpl.Prompt, DependsOn: tpl.Deps,
			TimeoutSeconds: 90, MaxRetry: 2, OnError: "stop",
			OutputArtifact: tpl.Artifact,
		}
		if tpl.Kind == "agent" {
			in.AgentID = pick(tpl.Key)
		}
		steps = append(steps, in)
	}
	slug := "ai-multi-agent-content-creation"
	for attempt := 1; ; attempt++ {
		candidate := slug
		if attempt > 1 {
			candidate = fmt.Sprintf("%s-%d", slug, attempt)
		}
		wf, err := u.CreateWorkflow(ctx, WorkflowInput{
			WorkspaceID: workspaceID, UserID: userID, Slug: candidate,
			Name:        "AI Multi-Agent Content Creation",
			Description: "Template pipeline konten 9 agent + QA gate untuk Threads, Instagram, dan Facebook.",
			Steps:       steps,
		})
		if errors.Is(err, domain.ErrConflict) && attempt < 20 {
			continue
		}
		return wf, err
	}
}

// --- Runs ---

// StartWorkflowRun snapshots the published definition into a run and
// advances it (first ready steps are submitted immediately).
func (u *OpsUseCase) StartWorkflowRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, input map[string]any) (*domain.WorkflowRun, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	return u.startWorkflowRun(ctx, w, userID, input, "manual", true)
}

// StartWorkflowTestRun is the builder's Test Run: allowed on drafts so a
// definition can be proven before Publish. Recorded as trigger test.
func (u *OpsUseCase) StartWorkflowTestRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, input map[string]any) (*domain.WorkflowRun, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	return u.startWorkflowRun(ctx, w, userID, input, "test", false)
}

func (u *OpsUseCase) startWorkflowRun(ctx context.Context, w *domain.Workflow, userID uuid.UUID, input map[string]any, source string, requirePublished bool) (*domain.WorkflowRun, error) {
	if w.Status == domain.WorkflowArchived || (requirePublished && w.Status != domain.WorkflowPublished) {
		return nil, domain.ErrConflict
	}
	ordered, err := domain.TopoSortSteps(w.Steps)
	if err != nil {
		return nil, err
	}
	if input == nil {
		input = map[string]any{}
	}
	var createdBy *uuid.UUID
	if userID != uuid.Nil {
		createdBy = &userID
	}
	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: w.WorkspaceID, WorkflowID: w.ID,
		Status: domain.WorkflowRunQueued, TriggerSource: source,
		Input: input, CreatedBy: createdBy,
	}
	for i, st := range ordered {
		run.Steps = append(run.Steps, domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: i + 1, Name: st.Name,
			Kind: st.Kind, AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, TimeoutSeconds: st.TimeoutSeconds,
			MaxRetry: st.MaxRetry, OnError: st.OnError, OutputArtifact: st.OutputArtifact,
			Status: domain.WorkflowStepPending,
		})
	}
	if err := u.store.CreateWorkflowRun(ctx, run); err != nil {
		return nil, err
	}
	actorType := "user"
	if source == "schedule" || source == "webhook" {
		actorType = "service"
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &w.WorkspaceID, ActorType: actorType, ActorID: userID.String(),
		Action: "workflow_run.started", ResourceType: "workflow_run", ResourceID: run.ID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"workflow_id": w.ID.String(), "steps": len(run.Steps), "trigger_source": source},
	})
	if err := u.AdvanceWorkflowRun(ctx, w.WorkspaceID, run.ID); err != nil && u.log != nil {
		u.log.Error("workflow advance after start failed", "run_id", run.ID.String(), "err", err)
	}
	return u.GetWorkflowRun(ctx, w.WorkspaceID, run.ID)
}

// GetWorkflowRun returns the run with real per-step metrics attached
// (provider-reported tokens and MCP tool invocations).
func (u *OpsUseCase) GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error) {
	run, err := u.store.GetWorkflowRun(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	metrics, err := u.store.WorkflowRunMetrics(ctx, workspaceID, id)
	if err != nil {
		if u.log != nil {
			u.log.Error("workflow run metrics failed", "run_id", id.String(), "err", err)
		}
		return run, nil
	}
	for i := range run.Steps {
		if tokens, ok := metrics.TokensByStep[run.Steps[i].StepKey]; ok {
			t := tokens
			run.Steps[i].Tokens = &t
		}
		run.Steps[i].ToolCalls = []domain.WorkflowToolCall{}
		for _, call := range metrics.ToolCalls {
			if call.StepKey == run.Steps[i].StepKey {
				run.Steps[i].ToolCalls = append(run.Steps[i].ToolCalls, call)
			}
		}
	}
	return run, nil
}

func (u *OpsUseCase) ListWorkflowRuns(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error) {
	if _, err := u.store.GetWorkflow(ctx, workspaceID, workflowID); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	return u.store.ListWorkflowRunsPaged(ctx, workspaceID, workflowID, page)
}

// renderStepPrompt substitutes {{input}}, {{previous_result}}, and
// {{step.<key>.result}} placeholders. Unknown placeholders stay literal.
func renderStepPrompt(template string, input map[string]any, steps []domain.WorkflowRunStep, currentKey string) string {
	inputText, _ := input["prompt"].(string)
	if strings.TrimSpace(inputText) == "" {
		if v, ok := input["input"].(string); ok {
			inputText = v
		}
	}
	results := map[string]string{}
	previous := ""
	for _, st := range steps {
		if st.StepKey == currentKey {
			break
		}
		if st.Status == domain.WorkflowStepSucceeded && st.ResultSummary != nil {
			results[st.StepKey] = *st.ResultSummary
			previous = *st.ResultSummary
		}
	}
	out := template
	out = strings.ReplaceAll(out, "{{input}}", inputText)
	out = strings.ReplaceAll(out, "{{previous_result}}", previous)
	for key, res := range results {
		out = strings.ReplaceAll(out, "{{step."+key+".result}}", res)
	}
	return strings.TrimSpace(out)
}

// AdvanceWorkflowRun moves one run forward as far as current step states
// allow: harvest finished steps, enforce timeout/retry/on-error policy,
// submit every ready step (fan-out branches in parallel), or finish.
func (u *OpsUseCase) AdvanceWorkflowRun(ctx context.Context, workspaceID, runID uuid.UUID) error {
	u.advanceMu.Lock()
	defer u.advanceMu.Unlock()
	return u.advanceWorkflowRunLocked(ctx, workspaceID, runID)
}

// failStep applies the step failure policy. It reports whether the run
// must fail now (stop policy, retries exhausted).
func (u *OpsUseCase) failStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep, code string) (bool, error) {
	if step.Attempt <= step.MaxRetry {
		// Retry: reset to pending; the advance loop resubmits with a new
		// attempt-scoped idempotency key.
		if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepPending, ErrorCode: &code, ClearTask: true,
			Attempt: &step.Attempt,
		}); err != nil {
			return false, err
		}
		return false, nil
	}
	if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
		Status: domain.WorkflowStepFailed, ErrorCode: &code, MarkFinished: true,
		Attempt: &step.Attempt,
	}); err != nil {
		return false, err
	}
	return step.OnError != domain.WorkflowOnErrorContinue, nil
}

func (u *OpsUseCase) advanceWorkflowRunLocked(ctx context.Context, workspaceID, runID uuid.UUID) error {
	for {
		run, err := u.store.GetWorkflowRun(ctx, workspaceID, runID)
		if err != nil {
			return err
		}
		if run.Status.IsTerminal() {
			return nil
		}
		if run.Status == domain.WorkflowRunQueued {
			if err := u.store.UpdateWorkflowRun(ctx, workspaceID, runID, domain.WorkflowRunRunning, nil); err != nil {
				return err
			}
			continue
		}

		// Harvest every running step that reached a terminal state (or
		// timed out). Any harvest restarts the loop with fresh state.
		harvested := false
		for i := range run.Steps {
			step := &run.Steps[i]
			if step.Status != domain.WorkflowStepRunning {
				continue
			}
			changed, failRun, code, err := u.harvestStep(ctx, run, step)
			if err != nil {
				return err
			}
			if failRun {
				return u.failWorkflowRun(ctx, run, nil, code)
			}
			if changed {
				harvested = true
			}
		}
		if harvested {
			continue
		}

		// Dependencies satisfied by succeeded steps, plus failed steps
		// whose on-error policy is continue.
		satisfied := map[string]bool{}
		running, pending := 0, 0
		for _, st := range run.Steps {
			switch st.Status {
			case domain.WorkflowStepSucceeded:
				satisfied[st.StepKey] = true
			case domain.WorkflowStepFailed:
				if st.OnError == domain.WorkflowOnErrorContinue {
					satisfied[st.StepKey] = true
				}
			case domain.WorkflowStepRunning:
				running++
			case domain.WorkflowStepPending:
				pending++
			}
		}
		if pending == 0 {
			if running > 0 {
				return nil // still executing; reconciler will revisit
			}
			// A stop-policy failure would already have failed the run, so
			// reaching here means success (continue-failures included).
			if err := u.store.UpdateWorkflowRun(ctx, workspaceID, runID, domain.WorkflowRunSucceeded, nil); err != nil {
				return err
			}
			u.onWorkflowRunTerminal(ctx, run, domain.WorkflowRunSucceeded, "")
			return nil
		}

		// Submit every ready pending step: fan-out branches become
		// concurrent tasks; the worker pool executes them.
		submitted := false
		for i := range run.Steps {
			step := &run.Steps[i]
			if step.Status != domain.WorkflowStepPending {
				continue
			}
			ready := true
			for _, dep := range step.DependsOn {
				if !satisfied[dep] {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			failRun, code, err := u.submitStep(ctx, run, step)
			if err != nil {
				return err
			}
			if failRun {
				return u.failWorkflowRun(ctx, run, nil, code)
			}
			submitted = true
		}
		if submitted {
			continue
		}
		if running > 0 {
			return nil // waiting on running dependencies
		}
		return u.failWorkflowRun(ctx, run, nil, "dependencies_unsatisfied")
	}
}

// harvestStep checks one running step. changed=true when its state moved;
// failRun=true when a stop-policy failure must fail the whole run.
func (u *OpsUseCase) harvestStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (changed, failRun bool, code string, err error) {
	workspaceID := run.WorkspaceID
	if step.Kind == domain.WorkflowStepApproval {
		if step.ApprovalID == nil {
			fail, ferr := u.failStep(ctx, run, step, "approval_missing")
			return true, fail, "approval_missing", ferr
		}
		appr, aerr := u.store.GetApproval(ctx, workspaceID, *step.ApprovalID)
		if aerr != nil {
			return false, false, "", aerr
		}
		switch appr.Status {
		case domain.ApprovalApproved:
			result := "Disetujui oleh manusia (approval gate)."
			if appr.DecisionNote != nil && *appr.DecisionNote != "" {
				result += " Catatan: " + *appr.DecisionNote
			}
			if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, step.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepSucceeded, ResultSummary: &result, MarkFinished: true,
			}); err != nil {
				return false, false, "", err
			}
			return true, false, "", nil
		case domain.ApprovalRejected, domain.ApprovalExpired, domain.ApprovalCancelled:
			fail, ferr := u.failStep(ctx, run, step, "approval_rejected")
			return true, fail, "approval_rejected", ferr
		default:
			// Pending: enforce timeout by expiring the wait.
			if step.TimeoutSeconds > 0 && step.StartedAt != nil &&
				time.Since(*step.StartedAt) > time.Duration(step.TimeoutSeconds)*time.Second {
				fail, ferr := u.failStep(ctx, run, step, "step_timeout")
				return true, fail, "step_timeout", ferr
			}
			return false, false, "", nil
		}
	}

	if step.TaskRunID == nil {
		fail, ferr := u.failStep(ctx, run, step, "step_task_missing")
		return true, fail, "step_task_missing", ferr
	}
	taskRun, err := u.runtime.GetRun(ctx, workspaceID, *step.TaskRunID)
	if err != nil {
		return false, false, "", err
	}
	switch taskRun.Status {
	case domain.RunSucceeded:
		if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, step.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepSucceeded, ResultSummary: taskRun.ResultSummary,
			MarkFinished: true,
		}); err != nil {
			return false, false, "", err
		}
		return true, false, "", nil
	case domain.RunFailed, domain.RunCancelled:
		code := "step_failed"
		if taskRun.ErrorCode != nil && *taskRun.ErrorCode != "" {
			code = *taskRun.ErrorCode
		}
		if taskRun.Status == domain.RunCancelled {
			code = "step_cancelled"
		}
		fail, ferr := u.failStep(ctx, run, step, code)
		return true, fail, code, ferr
	default:
		if step.TimeoutSeconds > 0 && step.StartedAt != nil &&
			time.Since(*step.StartedAt) > time.Duration(step.TimeoutSeconds)*time.Second {
			createdBy := uuid.Nil
			if run.CreatedBy != nil {
				createdBy = *run.CreatedBy
			}
			_, _ = u.runtime.CancelRun(ctx, workspaceID, createdBy, *step.TaskRunID)
			fail, ferr := u.failStep(ctx, run, step, "step_timeout")
			return true, fail, "step_timeout", ferr
		}
		return false, false, "", nil
	}
}

// submitStep starts one ready step: an approval gate creates a real
// approvals row and pauses; an agent step submits an ordinary task.
func (u *OpsUseCase) submitStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (failRun bool, code string, err error) {
	workspaceID := run.WorkspaceID
	attempt := step.Attempt + 1

	if step.Kind == domain.WorkflowStepApproval {
		summary := renderStepPrompt(step.PromptTemplate, run.Input, run.Steps, step.StepKey)
		if summary == "" {
			summary = step.Name
		}
		if len(summary) > 500 {
			summary = summary[:500]
		}
		appr := &domain.Approval{
			ID: uuid.New(), WorkspaceID: workspaceID,
			ResourceType: domain.ApprovalResourceWorkflowRun, ResourceID: run.ID,
			ActionSummary: fmt.Sprintf("%s · %s: %s", run.WorkflowName, step.Name, summary),
			RiskLevel:     "medium", Status: domain.ApprovalPending,
		}
		if step.AgentID != nil {
			appr.RequestedByAgentID = step.AgentID
		}
		if err := u.store.CreateApproval(ctx, appr); err != nil {
			step.Attempt = attempt
			fail, ferr := u.failStep(ctx, run, step, "approval_create_failed")
			return fail, "approval_create_failed", ferr
		}
		u.NotifyApprovalPending(ctx, appr)
		if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, step.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepRunning, ApprovalID: &appr.ID,
			Attempt: &attempt, MarkStarted: true,
		}); err != nil {
			return false, "", err
		}
		return false, "", nil
	}

	if step.AgentID == nil {
		step.Attempt = attempt
		fail, ferr := u.failStep(ctx, run, step, "agent_missing")
		return fail, "agent_missing", ferr
	}
	prompt := renderStepPrompt(step.PromptTemplate, run.Input, run.Steps, step.StepKey)
	if prompt == "" {
		prompt = step.Name
	}
	createdBy := uuid.Nil
	if run.CreatedBy != nil {
		createdBy = *run.CreatedBy
	}
	task, taskRun, _, err := u.runtime.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: workspaceID, UserID: createdBy, AgentID: *step.AgentID,
		Title: fmt.Sprintf("%s · %s", run.WorkflowName, step.Name),
		Input: map[string]any{
			"prompt": prompt, "workflow_run_id": run.ID.String(),
			"workflow_step_key": step.StepKey,
		},
		IdempotencyKey: fmt.Sprintf("workflow:%s:%s:%d", run.ID.String(), step.StepKey, attempt),
	})
	if err != nil {
		code := "step_submit_failed"
		if errors.Is(err, domain.ErrConflict) {
			code = "agent_not_runnable"
		}
		// Record the attempt so max_retry accounting stays honest.
		step.Attempt = attempt
		fail, ferr := u.failStep(ctx, run, step, code)
		return fail, code, ferr
	}
	_ = u.store.LinkTaskRunWorkflow(ctx, workspaceID, taskRun.ID, run.ID)
	if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, step.ID, ports.WorkflowRunStepUpdate{
		Status: domain.WorkflowStepRunning, TaskID: &task.ID, TaskRunID: &taskRun.ID,
		Attempt: &attempt, MarkStarted: true,
	}); err != nil {
		return false, "", err
	}
	return false, "", nil
}

func (u *OpsUseCase) failWorkflowRun(ctx context.Context, run *domain.WorkflowRun, failedStep *domain.WorkflowRunStep, code string) error {
	fresh, err := u.store.GetWorkflowRun(ctx, run.WorkspaceID, run.ID)
	if err == nil {
		run = fresh
	}
	for _, st := range run.Steps {
		switch st.Status {
		case domain.WorkflowStepPending:
			_ = u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, st.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepSkipped, MarkFinished: true,
			})
		case domain.WorkflowStepRunning:
			// Fan-out siblings still executing: cancel cooperatively.
			if st.TaskRunID != nil {
				createdBy := uuid.Nil
				if run.CreatedBy != nil {
					createdBy = *run.CreatedBy
				}
				_, _ = u.runtime.CancelRun(ctx, run.WorkspaceID, createdBy, *st.TaskRunID)
			}
			_ = u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, st.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepCancelled, MarkFinished: true,
			})
		}
	}
	if failedStep != nil {
		_ = u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, failedStep.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepFailed, ErrorCode: &code, MarkFinished: true,
		})
	}
	if err := u.store.UpdateWorkflowRun(ctx, run.WorkspaceID, run.ID, domain.WorkflowRunFailed, &code); err != nil {
		return err
	}
	u.onWorkflowRunTerminal(ctx, run, domain.WorkflowRunFailed, code)
	return nil
}

// onWorkflowRunTerminal audits and notifies a finished workflow run.
// Notification delivery is wired by the notifications slice; audit always.
func (u *OpsUseCase) onWorkflowRunTerminal(ctx context.Context, run *domain.WorkflowRun, status domain.WorkflowRunStatus, code string) {
	action := "workflow_run.succeeded"
	result := "success"
	if status == domain.WorkflowRunFailed {
		action = "workflow_run.failed"
		result = "failed"
	} else if status == domain.WorkflowRunCancelled {
		action = "workflow_run.cancelled"
	}
	meta := map[string]any{"workflow_id": run.WorkflowID.String()}
	if code != "" {
		meta["error_code"] = code
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &run.WorkspaceID, ActorType: "service", ActorID: "workflow-engine",
		Action: action, ResourceType: "workflow_run", ResourceID: run.ID.String(),
		Result: result, Metadata: meta,
	})
	u.notifyWorkflowRun(ctx, run, status, code)
}

// CancelWorkflowRun cancels the executing step tasks (cooperatively via
// the runtime) and marks remaining steps cancelled/skipped.
func (u *OpsUseCase) CancelWorkflowRun(ctx context.Context, workspaceID, userID, runID uuid.UUID) (*domain.WorkflowRun, error) {
	run, err := u.store.GetWorkflowRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run.Status.IsTerminal() {
		return nil, domain.ErrConflict
	}
	u.advanceMu.Lock()
	defer u.advanceMu.Unlock()
	for _, st := range run.Steps {
		switch st.Status {
		case domain.WorkflowStepRunning:
			if st.TaskRunID != nil {
				// Best effort: a queued run cancels immediately, a claimed
				// run observes the persisted flag. Conflict means it just
				// reached a terminal state on its own.
				_, _ = u.runtime.CancelRun(ctx, workspaceID, userID, *st.TaskRunID)
			}
			_ = u.store.UpdateWorkflowRunStep(ctx, workspaceID, st.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepCancelled, MarkFinished: true,
			})
		case domain.WorkflowStepPending:
			_ = u.store.UpdateWorkflowRunStep(ctx, workspaceID, st.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepSkipped, MarkFinished: true,
			})
		}
	}
	code := "cancelled_by_operator"
	if err := u.store.UpdateWorkflowRun(ctx, workspaceID, runID, domain.WorkflowRunCancelled, &code); err != nil {
		return nil, err
	}
	u.onWorkflowRunTerminal(ctx, run, domain.WorkflowRunCancelled, code)
	return u.GetWorkflowRun(ctx, workspaceID, runID)
}

// RetryWorkflowRun starts a new run from a failed/cancelled one: succeeded
// steps are carried over with their results, the rest re-execute.
func (u *OpsUseCase) RetryWorkflowRun(ctx context.Context, workspaceID, userID, runID uuid.UUID) (*domain.WorkflowRun, error) {
	old, err := u.store.GetWorkflowRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if old.Status != domain.WorkflowRunFailed && old.Status != domain.WorkflowRunCancelled {
		return nil, domain.ErrConflict
	}
	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: workspaceID, WorkflowID: old.WorkflowID,
		Status: domain.WorkflowRunQueued, TriggerSource: "manual", Input: old.Input,
		RetryOfID: &old.ID, CreatedBy: &userID,
	}
	for _, st := range old.Steps {
		next := domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: st.Position, Name: st.Name,
			Kind: st.Kind, AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, TimeoutSeconds: st.TimeoutSeconds,
			MaxRetry: st.MaxRetry, OnError: st.OnError, OutputArtifact: st.OutputArtifact,
			Status: domain.WorkflowStepPending,
		}
		if st.Status == domain.WorkflowStepSucceeded {
			next.Status = domain.WorkflowStepSucceeded
			next.TaskID = st.TaskID
			next.TaskRunID = st.TaskRunID
			next.ApprovalID = st.ApprovalID
			next.Attempt = st.Attempt
			next.ResultSummary = st.ResultSummary
			next.StartedAt = st.StartedAt
			next.FinishedAt = st.FinishedAt
		}
		run.Steps = append(run.Steps, next)
	}
	if err := u.store.CreateWorkflowRun(ctx, run); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow_run.retried", ResourceType: "workflow_run", ResourceID: run.ID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"retry_of": old.ID.String()},
	})
	if err := u.AdvanceWorkflowRun(ctx, workspaceID, run.ID); err != nil && u.log != nil {
		u.log.Error("workflow advance after retry failed", "run_id", run.ID.String(), "err", err)
	}
	return u.GetWorkflowRun(ctx, workspaceID, run.ID)
}

// ReconcileWorkflows fires due schedules and advances every active
// workflow run once. Called by the in-process ticker in main;
// restart-safe because all state is in Postgres.
func (u *OpsUseCase) ReconcileWorkflows(ctx context.Context) {
	u.runDueSchedules(ctx)
	runs, err := u.store.ListActiveWorkflowRuns(ctx, 50)
	if err != nil {
		if u.log != nil && ctx.Err() == nil {
			u.log.Error("workflow reconcile list failed", "err", err)
		}
		return
	}
	for _, run := range runs {
		if err := u.AdvanceWorkflowRun(ctx, run.WorkspaceID, run.ID); err != nil && u.log != nil && ctx.Err() == nil {
			u.log.Error("workflow advance failed", "run_id", run.ID.String(), "err", err)
		}
	}
}
