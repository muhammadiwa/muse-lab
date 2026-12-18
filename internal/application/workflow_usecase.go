package application

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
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
	Kind           string // agent | approval | mcp | adapter | condition
	AgentID        uuid.UUID
	PromptTemplate string
	DependsOn      []string
	TimeoutSeconds int
	MaxRetry       int
	OnError        string // stop | continue | escalate (default stop)
	OutputArtifact string
	// Config holds kind-specific settings (see validateWorkflowSteps).
	Config              map[string]any
	PosX                float64
	PosY                float64
	RetryBackoffSeconds int
	EscalateTo          string
}

// configString reads one string value from a step config map.
func configString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	v, _ := config[key].(string)
	return strings.TrimSpace(v)
}

// configInt reads one numeric value from a step config map.
func configInt(config map[string]any, key string) int {
	if config == nil {
		return 0
	}
	switch v := config[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

// configMap reads one nested object from a step config map.
func configMap(config map[string]any, key string) map[string]any {
	if config == nil {
		return nil
	}
	v, _ := config[key].(map[string]any)
	return v
}

type WorkflowInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Slug        string
	Name        string
	Description string
	Steps       []WorkflowStepInput
}

// validateWorkflowSteps checks shape, agent existence, kind-specific
// config, branch/escalation wiring, and DAG validity, returning steps
// in execution (topological) order with positions assigned.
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
		escalateTo := strings.ToLower(strings.TrimSpace(in.EscalateTo))
		config := in.Config
		if config == nil {
			config = map[string]any{}
		}
		validKind := kind == domain.WorkflowStepAgent || kind == domain.WorkflowStepApproval ||
			kind == domain.WorkflowStepMCP || kind == domain.WorkflowStepAdapter ||
			kind == domain.WorkflowStepCondition
		validOnError := onError == domain.WorkflowOnErrorStop ||
			onError == domain.WorkflowOnErrorContinue || onError == domain.WorkflowOnErrorEscalate
		if key == "" || len(key) > 64 || !workflowStepKeyRe.MatchString(key) ||
			name == "" || !validKind || !validOnError ||
			in.TimeoutSeconds < 0 || in.TimeoutSeconds > 86400 ||
			in.MaxRetry < 0 || in.MaxRetry > 10 || len(artifact) > 128 ||
			in.RetryBackoffSeconds < 0 || in.RetryBackoffSeconds > 3600 ||
			in.PosX < 0 || in.PosX > 100000 || in.PosY < 0 || in.PosY > 100000 {
			return nil, domain.ErrInvalidInput
		}
		if onError == domain.WorkflowOnErrorEscalate {
			if escalateTo == "" || escalateTo == key || !workflowStepKeyRe.MatchString(escalateTo) {
				return nil, domain.ErrInvalidInput
			}
		} else {
			escalateTo = ""
		}
		// Kind-specific config. MCP/adapter nodes may be saved before
		// their target server is registered (the run then fails with a
		// clear message), but the target fields themselves are required.
		switch kind {
		case domain.WorkflowStepAgent:
			if prompt == "" || in.AgentID == uuid.Nil {
				return nil, domain.ErrInvalidInput
			}
		case domain.WorkflowStepApproval:
			if prompt == "" {
				prompt = "Setujui langkah \"" + name + "\" untuk melanjutkan workflow."
			}
		case domain.WorkflowStepMCP:
			if configString(config, "server_name") == "" && configString(config, "server_id") == "" {
				return nil, domain.ErrInvalidInput
			}
			if configString(config, "tool_name") == "" {
				return nil, domain.ErrInvalidInput
			}
			if prompt == "" {
				prompt = "Panggil tool MCP " + configString(config, "tool_name")
			}
		case domain.WorkflowStepAdapter:
			platform := strings.ToLower(configString(config, "platform"))
			if platform != "threads" && platform != "instagram" && platform != "facebook" {
				return nil, domain.ErrInvalidInput
			}
			config["platform"] = platform
			if configString(config, "server_name") == "" && configString(config, "server_id") == "" {
				return nil, domain.ErrInvalidInput
			}
			if configString(config, "tool_name") == "" {
				return nil, domain.ErrInvalidInput
			}
			if prompt == "" {
				prompt = "Kirim ke " + platform + " lewat MCP " + configString(config, "tool_name")
			}
		case domain.WorkflowStepCondition:
			if configString(config, "source_step") == "" {
				return nil, domain.ErrInvalidInput
			}
			switch configString(config, "operator") {
			case "contains", "not_contains", "equals", "not_equals",
				"status_equals", "greater_than", "less_than", "exists":
			default:
				return nil, domain.ErrInvalidInput
			}
			if configString(config, "operator") != "exists" && configString(config, "value") == "" {
				return nil, domain.ErrInvalidInput
			}
			if loopTarget := configString(config, "loop_target"); loopTarget != "" {
				maxIter := configInt(config, "max_iterations")
				if maxIter < 1 || maxIter > 10 || loopTarget == key {
					return nil, domain.ErrInvalidInput
				}
			}
			if prompt == "" {
				prompt = "Evaluasi kondisi atas hasil step " + configString(config, "source_step")
			}
		}
		if branchOf := configString(config, "branch_of"); branchOf != "" {
			branch := strings.ToLower(configString(config, "branch"))
			if branch != "true" && branch != "false" || branchOf == key {
				return nil, domain.ErrInvalidInput
			}
			config["branch"] = branch
		}
		if err := validateStepExpressions(name, prompt, config); err != nil {
			return nil, err
		}
		var agentID *uuid.UUID
		agentName := ""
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
		deps := make([]string, 0, len(in.DependsOn))
		for _, d := range in.DependsOn {
			deps = append(deps, strings.ToLower(strings.TrimSpace(d)))
		}
		var artifactPtr, escalatePtr *string
		if artifact != "" {
			artifactPtr = &artifact
		}
		if escalateTo != "" {
			escalatePtr = &escalateTo
		}
		steps = append(steps, domain.WorkflowStep{
			StepKey: key, Position: i + 1, Name: name, Kind: kind,
			AgentID: agentID, AgentName: agentName, PromptTemplate: prompt,
			DependsOn: deps, TimeoutSeconds: in.TimeoutSeconds,
			MaxRetry: in.MaxRetry, OnError: onError, OutputArtifact: artifactPtr,
			Config: config, PosX: in.PosX, PosY: in.PosY,
			RetryBackoffSeconds: in.RetryBackoffSeconds, EscalateTo: escalatePtr,
		})
	}
	ordered, err := domain.TopoSortSteps(steps)
	if err != nil {
		return nil, err
	}
	for i := range ordered {
		ordered[i].Position = i + 1
	}
	// Cross-step wiring: condition sources, branch membership, loop
	// targets, and escalation targets must reference real steps in a
	// position the engine can honor (ancestors via depends_on).
	byKey := make(map[string]*domain.WorkflowStep, len(ordered))
	for i := range ordered {
		byKey[ordered[i].StepKey] = &ordered[i]
	}
	ancestors := func(key string) map[string]bool {
		out := map[string]bool{}
		var walk func(k string)
		walk = func(k string) {
			st := byKey[k]
			if st == nil {
				return
			}
			for _, dep := range st.DependsOn {
				if !out[dep] {
					out[dep] = true
					walk(dep)
				}
			}
		}
		walk(key)
		return out
	}
	escalationSources := map[string]string{}
	for i := range ordered {
		st := &ordered[i]
		anc := ancestors(st.StepKey)
		if st.Kind == domain.WorkflowStepCondition {
			source := configString(st.Config, "source_step")
			if byKey[source] == nil || !anc[source] {
				return nil, domain.ErrInvalidInput
			}
			if loopTarget := configString(st.Config, "loop_target"); loopTarget != "" {
				if byKey[loopTarget] == nil || !anc[loopTarget] {
					return nil, domain.ErrInvalidInput
				}
			}
		}
		if branchOf := configString(st.Config, "branch_of"); branchOf != "" {
			cond := byKey[branchOf]
			if cond == nil || cond.Kind != domain.WorkflowStepCondition || !anc[branchOf] {
				return nil, domain.ErrInvalidInput
			}
		}
		if st.OnError == domain.WorkflowOnErrorEscalate && st.EscalateTo != nil {
			target := byKey[*st.EscalateTo]
			if target == nil {
				return nil, domain.ErrInvalidInput
			}
			// The escalation step must not wait on the failed step
			// itself, and one step escalates from a single source.
			if ancestors(*st.EscalateTo)[st.StepKey] {
				return nil, domain.ErrInvalidInput
			}
			if prev, dup := escalationSources[*st.EscalateTo]; dup && prev != st.StepKey {
				return nil, domain.ErrInvalidInput
			}
			escalationSources[*st.EscalateTo] = st.StepKey
		}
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

// UpdateWorkflow replaces metadata and steps (the draft). Editing a
// published workflow does NOT change the live definition: trigger and
// manual runs keep executing the published snapshot until the operator
// publishes again (HasUnpublishedChanges). Runs already started keep
// their own step snapshot. Each save bumps the version and snapshots a
// revision for builder history.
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
	// Orphan pins must not survive a definition change: a pin keyed by a
	// removed step would otherwise resurrect when the key is reused for
	// a different node (e.g. a new approval gate).
	newKeys := map[string]bool{}
	for _, st := range steps {
		newKeys[st.StepKey] = true
	}
	removedPins := []string{}
	for _, pin := range existing.PinnedData {
		if newKeys[pin.StepKey] {
			continue
		}
		if err := u.store.DeleteWorkflowPinnedData(ctx, in.WorkspaceID, workflowID, pin.StepKey); err == nil {
			removedPins = append(removedPins, pin.StepKey)
		}
	}
	meta := map[string]any{"slug": slug, "steps": len(steps), "version": w.Version}
	if len(removedPins) > 0 {
		meta["removed_orphan_pins"] = removedPins
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID, ActorType: "user", ActorID: in.UserID.String(),
		Action: "workflow.updated", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: meta,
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
		// Publish gate (PRD acceptance): the full validation must pass —
		// DAG shape, every agent runnable (published version, enabled
		// primary binding, not archived), every MCP/adapter target
		// registered, and the trigger fully configured. Publishing from
		// the list/detail must not bypass what the builder's Validate
		// button checks.
		issues, err := u.validateWorkflowDefinition(ctx, w)
		if err != nil {
			return nil, err
		}
		if len(issues) > 0 {
			return nil, &domain.ValidationError{
				Message: "Workflow belum bisa dipublish: " + strings.Join(issues, " "),
			}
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
	if status == domain.WorkflowPublished {
		// (Re-)publish: snapshot the current draft as the live definition.
		if err := u.store.PublishWorkflow(ctx, w); err != nil {
			return nil, err
		}
	} else if err := u.store.SetWorkflowStatus(ctx, workspaceID, id, status); err != nil {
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
// Returns human-readable issues; empty means valid. The publish gate in
// SetWorkflowStatus runs the same check, so no publish path bypasses it.
func (u *OpsUseCase) ValidateWorkflow(ctx context.Context, workspaceID, id uuid.UUID) ([]string, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return u.validateWorkflowDefinition(ctx, w)
}

// validateWorkflowDefinition is ValidateWorkflow over an already-loaded
// definition (publish gate + Validate button share one implementation).
func (u *OpsUseCase) validateWorkflowDefinition(ctx context.Context, w *domain.Workflow) ([]string, error) {
	workspaceID := w.WorkspaceID
	issues := []string{}
	if len(w.Steps) == 0 {
		issues = append(issues, "Workflow belum punya step.")
	}
	if _, err := domain.TopoSortSteps(w.Steps); err != nil {
		issues = append(issues, "Graf step tidak valid (key duplikat, dependensi tidak dikenal, atau siklus).")
	}
	for _, st := range w.Steps {
		switch st.Kind {
		case domain.WorkflowStepApproval, domain.WorkflowStepCondition:
			continue
		case domain.WorkflowStepMCP, domain.WorkflowStepAdapter:
			serverRef := configString(st.Config, "server_id")
			if serverRef == "" {
				serverRef = configString(st.Config, "server_name")
			}
			res := u.runtime.ResolveWorkflowMCPToolForAgent(ctx, workspaceID, st.AgentID, serverRef, configString(st.Config, "tool_name"))
			if res.Code != "" {
				issues = append(issues, fmt.Sprintf("Node %q: %s", st.Name, res.Message))
			}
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
	if w.TriggerType == domain.WorkflowTriggerGitHub && w.GitHubSecretRefID == nil {
		issues = append(issues, "Trigger GitHub aktif tapi secret belum dibuat; simpan ulang trigger.")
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
	TriggerType             string // manual | schedule | webhook | github
	ScheduleKind            string // daily | interval
	ScheduleTime            string // HH:MM
	ScheduleIntervalMinutes int
	ScheduleTimezone        string
	RotateWebhookSecret     bool
	// GitHubEvents filters deliveries: "issues.opened", "push", or a
	// bare event name matching any action. Empty means the default set.
	GitHubEvents []string
}

var workflowGitHubEventRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)?$`)

// normalizeGitHubEvents validates/dedupes the event filter.
func normalizeGitHubEvents(events []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range events {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !workflowGitHubEventRe.MatchString(e) {
			return nil, domain.ErrInvalidInput
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		out = []string{"issues.opened", "push"}
	}
	if len(out) > 20 {
		return nil, domain.ErrInvalidInput
	}
	return out, nil
}

// gitHubEventMatches reports whether a delivery (event + action) passes
// the configured filter.
func gitHubEventMatches(filter []string, event, action string) bool {
	event = strings.ToLower(strings.TrimSpace(event))
	action = strings.ToLower(strings.TrimSpace(action))
	for _, f := range filter {
		if f == event {
			return true
		}
		if action != "" && f == event+"."+action {
			return true
		}
	}
	return false
}

// verifyGitHubSignature checks X-Hub-Signature-256 (sha256=<hex HMAC>)
// in constant time.
func verifyGitHubSignature(secret string, body []byte, signatureHeader string) bool {
	sig := strings.TrimSpace(signatureHeader)
	if !strings.HasPrefix(sig, "sha256=") {
		return false
	}
	want, err := hex.DecodeString(strings.TrimPrefix(sig, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), want)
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
			// Default: the workspace timezone from Settings.
			tz = "Asia/Jakarta"
			if st, serr := u.store.GetWorkspaceSettings(ctx, workspaceID); serr == nil && st.Timezone != "" {
				tz = st.Timezone
			}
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
	case domain.WorkflowTriggerGitHub:
		events, err := normalizeGitHubEvents(in.GitHubEvents)
		if err != nil {
			return nil, "", err
		}
		up.GitHubEvents = events
		if in.RotateWebhookSecret || existing.GitHubSecretRefID == nil {
			if u.vault == nil || u.secrets == nil {
				return nil, "", domain.ErrConflict
			}
			raw := make([]byte, 24)
			if _, err := rand.Read(raw); err != nil {
				return nil, "", err
			}
			plainSecret = "ghsec_" + hex.EncodeToString(raw)
			ciphertext, wrapped, err := u.vault.Encrypt([]byte(plainSecret))
			if err != nil {
				return nil, "", err
			}
			hint := plainSecret[len(plainSecret)-4:]
			if existing.GitHubSecretRefID != nil {
				// Rotation reuses the vault reference.
				if err := u.secrets.UpdateSecretValue(ctx, *existing.GitHubSecretRefID,
					ciphertext, wrapped, u.vault.Fingerprint(), maskHint(plainSecret)); err != nil {
					return nil, "", err
				}
				up.SetGitHubSecret = true
				up.GitHubSecretRefID = existing.GitHubSecretRefID
				up.GitHubSecretHint = &hint
			} else {
				ref := &domain.SecretRef{
					ID: uuid.New(), WorkspaceID: workspaceID,
					Provider: "github", VaultKey: "workflows/" + id.String() + "/github-webhook",
					SecretType:          "github_webhook_secret",
					EncryptedCiphertext: ciphertext, WrappedDataKey: wrapped,
					KekFingerprint: u.vault.Fingerprint(), MaskedHint: maskHint(plainSecret),
					CreatedBy: &userID,
				}
				if err := u.secrets.CreateSecretRef(ctx, ref); err != nil {
					return nil, "", err
				}
				up.SetGitHubSecret = true
				up.GitHubSecretRefID = &ref.ID
				up.GitHubSecretHint = &hint
			}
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
	run, _, err := u.FireWorkflowWebhookIdempotent(ctx, workflowID, secret, input, "")
	return run, err
}

// FireWorkflowWebhookIdempotent is FireWorkflowWebhook with a delivery
// idempotency key: a redelivery with the same key returns the original
// run (deduped=true) instead of starting a second one.
func (u *OpsUseCase) FireWorkflowWebhookIdempotent(ctx context.Context, workflowID uuid.UUID, secret string, input map[string]any, deliveryKey string) (*domain.WorkflowRun, bool, error) {
	w, err := u.store.GetWorkflowByID(ctx, workflowID)
	if err != nil {
		return nil, false, err
	}
	if w.TriggerType != domain.WorkflowTriggerWebhook || w.WebhookSecretHash == nil || secret == "" {
		return nil, false, domain.ErrNotFound
	}
	got := hashWebhookSecret(secret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(*w.WebhookSecretHash)) != 1 {
		return nil, false, domain.ErrNotFound
	}
	if w.Status != domain.WorkflowPublished {
		return nil, false, domain.ErrConflict
	}
	userID := uuid.Nil
	if w.CreatedBy != nil {
		userID = *w.CreatedBy
	}
	return u.startWorkflowRun(ctx, w, userID, input, workflowRunOptions{source: "webhook", requirePublished: true, idempotencyKey: deliveryKey})
}

// FireGitHubWebhook verifies a GitHub delivery (HMAC-SHA256 signature
// over the raw body, secret decrypted from the vault), applies the
// event filter, and starts a run of the published workflow. It returns
// (run, matched, error): matched=false means the event was filtered out
// (acknowledge without running). Bad signature/unknown workflow is
// ErrNotFound; an unpublished workflow is ErrConflict.
func (u *OpsUseCase) FireGitHubWebhook(ctx context.Context, workflowID uuid.UUID, event, signatureHeader string, body []byte, payload map[string]any) (*domain.WorkflowRun, bool, error) {
	run, matched, _, err := u.FireGitHubWebhookIdempotent(ctx, workflowID, event, signatureHeader, body, payload, "")
	return run, matched, err
}

// FireGitHubWebhookIdempotent additionally dedupes on the GitHub
// delivery id (X-GitHub-Delivery): GitHub redeliveries of the same
// delivery return the original run instead of starting a second one.
// Returns (run, matched, deduped, error).
func (u *OpsUseCase) FireGitHubWebhookIdempotent(ctx context.Context, workflowID uuid.UUID, event, signatureHeader string, body []byte, payload map[string]any, deliveryID string) (*domain.WorkflowRun, bool, bool, error) {
	w, err := u.store.GetWorkflowByID(ctx, workflowID)
	if err != nil {
		return nil, false, false, err
	}
	if w.TriggerType != domain.WorkflowTriggerGitHub || w.GitHubSecretRefID == nil {
		return nil, false, false, domain.ErrNotFound
	}
	if u.vault == nil || u.secrets == nil {
		return nil, false, false, domain.ErrConflict
	}
	ref, err := u.secrets.GetSecretRef(ctx, *w.GitHubSecretRefID)
	if err != nil {
		return nil, false, false, err
	}
	if ref.RevokedAt != nil {
		return nil, false, false, domain.ErrNotFound
	}
	plain, err := u.vault.Decrypt(ref.EncryptedCiphertext, ref.WrappedDataKey)
	if err != nil {
		return nil, false, false, err
	}
	if !verifyGitHubSignature(string(plain), body, signatureHeader) {
		return nil, false, false, domain.ErrNotFound
	}
	if w.Status != domain.WorkflowPublished {
		return nil, false, false, domain.ErrConflict
	}
	action, _ := payload["action"].(string)
	if !gitHubEventMatches(w.GitHubEvents, event, action) {
		return nil, false, false, nil
	}
	input := map[string]any{
		"github_event":  strings.ToLower(strings.TrimSpace(event)),
		"github_action": action,
		"payload":       payload,
	}
	// A human-readable prompt from the common payload shapes so
	// {{input}} is useful in agent steps.
	switch {
	case payload["issue"] != nil:
		if issue, ok := payload["issue"].(map[string]any); ok {
			title, _ := issue["title"].(string)
			bodyText, _ := issue["body"].(string)
			input["prompt"] = strings.TrimSpace("GitHub issue: " + title + "\n" + bodyText)
		}
	case payload["head_commit"] != nil:
		if commit, ok := payload["head_commit"].(map[string]any); ok {
			msg, _ := commit["message"].(string)
			input["prompt"] = "GitHub push: " + msg
		}
	}
	userID := uuid.Nil
	if w.CreatedBy != nil {
		userID = *w.CreatedBy
	}
	key := ""
	if strings.TrimSpace(deliveryID) != "" {
		key = "github:" + w.ID.String() + ":" + strings.TrimSpace(deliveryID)
	}
	run, deduped, err := u.startWorkflowRun(ctx, w, userID, input, workflowRunOptions{source: "github", requirePublished: true, idempotencyKey: key})
	return run, err == nil, deduped, err
}

// UpdateWorkflowStepPositions persists canvas drag positions.
func (u *OpsUseCase) UpdateWorkflowStepPositions(ctx context.Context, workspaceID, id uuid.UUID, positions []ports.WorkflowStepPosition) (*domain.Workflow, error) {
	for _, pos := range positions {
		if pos.PosX < 0 || pos.PosX > 100000 || pos.PosY < 0 || pos.PosY > 100000 ||
			!workflowStepKeyRe.MatchString(pos.StepKey) {
			return nil, domain.ErrInvalidInput
		}
	}
	if err := u.store.UpdateWorkflowStepPositions(ctx, workspaceID, id, positions); err != nil {
		return nil, err
	}
	return u.store.GetWorkflow(ctx, workspaceID, id)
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
		if _, _, err := u.startWorkflowRun(ctx, fresh, userID,
			map[string]any{"prompt": "Jadwal otomatis: " + fresh.Name}, workflowRunOptions{source: "schedule", requirePublished: true}); err != nil && u.log != nil {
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
	run, _, err := u.StartWorkflowRunIdempotent(ctx, workspaceID, userID, workflowID, input, "")
	return run, err
}

// StartWorkflowRunIdempotent starts a manual run of the LIVE published
// definition; a repeated idempotency key returns the original run
// (deduped=true) instead of double-submitting.
func (u *OpsUseCase) StartWorkflowRunIdempotent(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, input map[string]any, idempotencyKey string) (*domain.WorkflowRun, bool, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, false, err
	}
	key := ""
	if strings.TrimSpace(idempotencyKey) != "" {
		key = "manual:" + w.ID.String() + ":" + strings.TrimSpace(idempotencyKey)
	}
	return u.startWorkflowRun(ctx, w, userID, input, workflowRunOptions{source: "manual", requirePublished: true, idempotencyKey: key})
}

// StartWorkflowTestRun is the builder's Test Run: allowed on drafts so a
// definition can be proven before Publish. Recorded as trigger test.
func (u *OpsUseCase) StartWorkflowTestRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, input map[string]any) (*domain.WorkflowRun, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	run, _, err := u.startWorkflowRun(ctx, w, userID, input, workflowRunOptions{source: "test"})
	return run, err
}

// workflowRunOptions selects how a run starts: trigger source, publish
// gate, and partial execution start node ("" = full run).
type workflowRunOptions struct {
	source           string
	requirePublished bool
	partialFrom      string
	// idempotencyKey dedupes submission: an existing run with this key
	// is returned (deduped) instead of creating a second run.
	idempotencyKey string
}

func (u *OpsUseCase) startWorkflowRun(ctx context.Context, w *domain.Workflow, userID uuid.UUID, input map[string]any, opts workflowRunOptions) (*domain.WorkflowRun, bool, error) {
	if w.Status == domain.WorkflowArchived || (opts.requirePublished && w.Status != domain.WorkflowPublished) {
		return nil, false, domain.ErrConflict
	}
	if opts.idempotencyKey != "" {
		if existing, err := u.store.GetWorkflowRunByIdempotencyKey(ctx, w.WorkspaceID, opts.idempotencyKey); err == nil {
			return existing, true, nil
		}
	}
	// Draft-vs-live: published runs (trigger/manual) execute the live
	// snapshot; test/partial runs execute the draft being edited.
	definition := w.Steps
	if opts.requirePublished {
		definition = w.LiveSteps()
	}
	ordered, err := domain.TopoSortSteps(definition)
	if err != nil {
		return nil, false, err
	}
	if input == nil {
		input = map[string]any{}
	}
	var createdBy *uuid.UUID
	if userID != uuid.Nil {
		createdBy = &userID
	}

	// Pin data is an editor/test affordance (n8n parity): it substitutes
	// execution only in manual, test, and partial runs. Production
	// trigger runs (webhook/schedule/github) ignore pins entirely so a
	// stale pin can never silently skip an approval gate, MCP/adapter
	// node, or agent step; the ignored keys are recorded on the run.
	honorPins := opts.source == "manual" || opts.source == "test" || opts.source == "partial"
	stepKeys := map[string]bool{}
	for _, st := range ordered {
		stepKeys[st.StepKey] = true
	}
	pins := map[string]domain.WorkflowPinnedData{}
	ignoredPinKeys := []string{}
	for _, pin := range w.PinnedData {
		if !stepKeys[pin.StepKey] {
			continue // orphan pin (step removed); cleaned up on update
		}
		if honorPins {
			pins[pin.StepKey] = pin
		} else {
			ignoredPinKeys = append(ignoredPinKeys, pin.StepKey)
		}
	}
	if len(ignoredPinKeys) > 0 {
		sort.Strings(ignoredPinKeys)
		copied := make(map[string]any, len(input)+1)
		for k, v := range input {
			copied[k] = v
		}
		copied["pinned_steps_ignored"] = ignoredPinKeys
		input = copied
	}

	// Partial execution sets: execute = start node + downstream (plus
	// escalation targets of executing steps); needed = ancestors the
	// executing set depends on; everything else is skipped honestly.
	execute := map[string]bool{}
	needed := map[string]bool{}
	if opts.partialFrom != "" {
		dependents := map[string][]string{}
		byKey := map[string]domain.WorkflowStep{}
		for _, st := range ordered {
			byKey[st.StepKey] = st
			for _, dep := range st.DependsOn {
				dependents[dep] = append(dependents[dep], st.StepKey)
			}
		}
		queue := []string{opts.partialFrom}
		for len(queue) > 0 {
			key := queue[0]
			queue = queue[1:]
			if execute[key] {
				continue
			}
			execute[key] = true
			queue = append(queue, dependents[key]...)
			if st, ok := byKey[key]; ok && st.OnError == domain.WorkflowOnErrorEscalate && st.EscalateTo != nil {
				queue = append(queue, *st.EscalateTo)
			}
		}
		var markAncestors func(key string)
		markAncestors = func(key string) {
			for _, dep := range byKey[key].DependsOn {
				if execute[dep] || needed[dep] {
					continue
				}
				needed[dep] = true
				markAncestors(dep)
			}
		}
		for key := range execute {
			markAncestors(key)
		}
	}

	// Upstream data for partial execution: pin first, then the latest
	// succeeded run result. Missing data rejects the start before any
	// run row exists, naming the nodes that need data.
	var latest map[string]ports.LatestWorkflowStepResult
	if len(needed) > 0 {
		latest, err = u.store.LatestWorkflowStepResults(ctx, w.WorkspaceID, w.ID)
		if err != nil {
			return nil, false, err
		}
		var missing []string
		for _, st := range ordered {
			if !needed[st.StepKey] {
				continue
			}
			if _, pinned := pins[st.StepKey]; pinned {
				continue
			}
			if _, ok := latest[st.StepKey]; !ok {
				missing = append(missing, fmt.Sprintf("%q (%s)", st.Name, st.StepKey))
			}
		}
		if len(missing) > 0 {
			return nil, false, &domain.ValidationError{
				Message: fmt.Sprintf(
					"Partial execution dari node %q belum bisa jalan: node upstream %s belum punya data pin dan belum pernah sukses di run sebelumnya. Jalankan workflow penuh dulu, atau pin data node tersebut, lalu coba lagi.",
					opts.partialFrom, strings.Join(missing, ", ")),
			}
		}
	}

	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: w.WorkspaceID, WorkflowID: w.ID,
		Status: domain.WorkflowRunQueued, TriggerSource: opts.source,
		Input: input, CreatedBy: createdBy,
	}
	if opts.idempotencyKey != "" {
		key := opts.idempotencyKey
		run.IdempotencyKey = &key
	}
	if opts.partialFrom != "" {
		from := opts.partialFrom
		run.PartialFromStepKey = &from
	}
	now := time.Now()
	pinnedCount, reusedCount := 0, 0
	for i, st := range ordered {
		step := domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: i + 1, Name: st.Name,
			Kind: st.Kind, AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, TimeoutSeconds: st.TimeoutSeconds,
			MaxRetry: st.MaxRetry, OnError: st.OnError, OutputArtifact: st.OutputArtifact,
			Config: st.Config, RetryBackoffSeconds: st.RetryBackoffSeconds,
			EscalateTo: st.EscalateTo,
			Status:     domain.WorkflowStepPending,
		}
		pin, pinned := pins[st.StepKey]
		switch {
		case opts.partialFrom != "" && !execute[st.StepKey] && !needed[st.StepKey]:
			reason := fmt.Sprintf("Dilewati: partial execution mulai dari node %q; node ini di luar jalur eksekusi.", opts.partialFrom)
			step.Status = domain.WorkflowStepSkipped
			step.ResultSummary = &reason
			step.StartedAt = &now
			step.FinishedAt = &now
		case needed[st.StepKey] && !pinned:
			// Upstream of a partial run: carry the latest succeeded
			// result without re-executing (attempt stays 0).
			result := latest[st.StepKey]
			step.Status = domain.WorkflowStepSucceeded
			step.DataSource = "reused"
			step.ResultSummary = &result.Result
			step.BranchResult = result.BranchResult
			step.StartedAt = &now
			step.FinishedAt = &now
			reusedCount++
		case pinned:
			// Pinned data substitutes execution in manual/test/partial
			// runs only; trigger runs never reach this branch because
			// their pins were filtered out above.
			text := pinnedDataResultText(pin.Data)
			step.Status = domain.WorkflowStepSucceeded
			step.DataSource = "pinned"
			step.ResultSummary = &text
			step.BranchResult = pinnedBranchResult(pin.Data)
			step.StartedAt = &now
			step.FinishedAt = &now
			pinnedCount++
		}
		run.Steps = append(run.Steps, step)
	}
	if err := u.store.CreateWorkflowRun(ctx, run); err != nil {
		// Concurrent duplicate submission won the unique index: return
		// its run instead of erroring or double-running.
		if opts.idempotencyKey != "" && errors.Is(err, domain.ErrConflict) {
			if existing, gerr := u.store.GetWorkflowRunByIdempotencyKey(ctx, w.WorkspaceID, opts.idempotencyKey); gerr == nil {
				return existing, true, nil
			}
		}
		return nil, false, err
	}
	actorType := "user"
	if opts.source == "schedule" || opts.source == "webhook" || opts.source == "github" {
		actorType = "service"
	}
	meta := map[string]any{
		"workflow_id": w.ID.String(), "steps": len(run.Steps),
		"trigger_source": opts.source, "pinned_steps": pinnedCount,
	}
	if len(ignoredPinKeys) > 0 {
		meta["ignored_pinned_steps"] = ignoredPinKeys
	}
	if opts.partialFrom != "" {
		meta["partial_from_step_key"] = opts.partialFrom
		meta["reused_steps"] = reusedCount
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &w.WorkspaceID, ActorType: actorType, ActorID: userID.String(),
		Action: "workflow_run.started", ResourceType: "workflow_run", ResourceID: run.ID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: meta,
	})
	if err := u.AdvanceWorkflowRun(ctx, w.WorkspaceID, run.ID); err != nil && u.log != nil {
		u.log.Error("workflow advance after start failed", "run_id", run.ID.String(), "err", err)
	}
	created, err := u.GetWorkflowRun(ctx, w.WorkspaceID, run.ID)
	return created, false, err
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

// renderStepPrompt substitutes expression templates ({{input}},
// {{previous_result}}, {{step.<key>.result}} plus JSON field access).
// See workflow_expression.go.
func renderStepPrompt(template string, input map[string]any, steps []domain.WorkflowRunStep, currentKey string) string {
	return renderExpressionTemplate(template, input, steps, currentKey)
}

// AdvanceWorkflowRun moves one run forward as far as current step states
// allow: harvest finished steps, enforce timeout/retry/on-error policy,
// submit every ready step (fan-out branches in parallel), or finish.
func (u *OpsUseCase) AdvanceWorkflowRun(ctx context.Context, workspaceID, runID uuid.UUID) error {
	u.advanceMu.Lock()
	defer u.advanceMu.Unlock()
	return u.advanceWorkflowRunLocked(ctx, workspaceID, runID)
}

// retryBackoffDelay is the scheduled delay before the next attempt:
// base * 2^(attempt-1), capped at one hour. Base 0 means immediate.
func retryBackoffDelay(baseSeconds, attempt int) time.Duration {
	if baseSeconds <= 0 {
		return 0
	}
	delay := baseSeconds
	for i := 1; i < attempt && delay < 3600; i++ {
		delay *= 2
	}
	if delay > 3600 {
		delay = 3600
	}
	return time.Duration(delay) * time.Second
}

// failStep applies the step failure policy. It reports whether the run
// must fail now (stop policy, retries exhausted). With retries left the
// step returns to pending behind its backoff gate (next_attempt_at);
// with on-error=escalate the run survives and the escalation step runs;
// with continue dependents proceed. message is the human-readable
// failure detail recorded on the step.
func (u *OpsUseCase) failStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep, code string) (bool, error) {
	return u.failStepMsg(ctx, run, step, code, "")
}

func (u *OpsUseCase) failStepMsg(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep, code, message string) (bool, error) {
	var msgPtr *string
	if strings.TrimSpace(message) != "" {
		msgPtr = &message
	}
	if step.Attempt <= step.MaxRetry {
		delay := retryBackoffDelay(step.RetryBackoffSeconds, step.Attempt)
		delaySeconds := int(delay / time.Second)
		up := ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepPending, ErrorCode: &code, ClearTask: true,
			Attempt: &step.Attempt, ResultSummary: msgPtr,
			LastBackoffSeconds: &delaySeconds,
		}
		if delay > 0 {
			next := time.Now().Add(delay)
			up.NextAttemptAt = &next
		} else {
			up.ClearNextAttempt = true
		}
		if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, up); err != nil {
			return false, err
		}
		return false, nil
	}
	if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
		Status: domain.WorkflowStepFailed, ErrorCode: &code, MarkFinished: true,
		Attempt: &step.Attempt, ResultSummary: msgPtr, ClearNextAttempt: true,
	}); err != nil {
		return false, err
	}
	// stop fails the run; continue and escalate let the engine proceed
	// (escalate runs its target step, whose own policy then decides).
	return step.OnError == domain.WorkflowOnErrorStop, nil
}

// branchMembership computes, per condition step key, which branch
// ("true"/"false") each step belongs to. Explicit branch_of/branch
// config wins; otherwise membership is inherited when all dependencies
// that belong to a branch agree. Steps depending on both branches are
// merge steps and belong to neither.
func branchMembership(steps []domain.WorkflowRunStep) map[string]map[string]string {
	byKey := make(map[string]*domain.WorkflowRunStep, len(steps))
	for i := range steps {
		byKey[steps[i].StepKey] = &steps[i]
	}
	conditions := []string{}
	for i := range steps {
		if steps[i].Kind == domain.WorkflowStepCondition {
			conditions = append(conditions, steps[i].StepKey)
		}
	}
	out := map[string]map[string]string{}
	for _, condKey := range conditions {
		membership := map[string]string{}
		var resolve func(key string, seen map[string]bool) string
		resolve = func(key string, seen map[string]bool) string {
			if v, ok := membership[key]; ok {
				return v
			}
			st := byKey[key]
			if st == nil || seen[key] {
				return ""
			}
			seen[key] = true
			result := ""
			if configString(st.Config, "branch_of") == condKey {
				result = strings.ToLower(configString(st.Config, "branch"))
			} else {
				agreed := ""
				conflict := false
				for _, dep := range st.DependsOn {
					b := resolve(dep, seen)
					if b == "" {
						continue
					}
					if agreed == "" {
						agreed = b
					} else if agreed != b {
						conflict = true
					}
				}
				if !conflict {
					result = agreed
				}
			}
			membership[key] = result
			return result
		}
		for i := range steps {
			resolve(steps[i].StepKey, map[string]bool{})
		}
		out[condKey] = membership
	}
	return out
}

// escalationSources maps escalation step key -> source step key.
func escalationSources(steps []domain.WorkflowRunStep) map[string]string {
	out := map[string]string{}
	for _, st := range steps {
		if st.OnError == domain.WorkflowOnErrorEscalate && st.EscalateTo != nil {
			out[*st.EscalateTo] = st.StepKey
		}
	}
	return out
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

		byKey := make(map[string]*domain.WorkflowRunStep, len(run.Steps))
		for i := range run.Steps {
			byKey[run.Steps[i].StepKey] = &run.Steps[i]
		}
		escSources := escalationSources(run.Steps)

		// Branch + escalation skips: a pending step in the losing branch
		// of an evaluated condition is skipped honestly; an escalation
		// step whose source succeeded (or was skipped) is not needed.
		membership := branchMembership(run.Steps)
		skippedAny := false
		for i := range run.Steps {
			step := &run.Steps[i]
			if step.Status != domain.WorkflowStepPending {
				continue
			}
			skipReason := ""
			for condKey, members := range membership {
				branch := members[step.StepKey]
				cond := byKey[condKey]
				if branch == "" || cond == nil || cond.Status != domain.WorkflowStepSucceeded ||
					cond.BranchResult == nil {
					continue
				}
				outcome := "false"
				if *cond.BranchResult {
					outcome = "true"
				}
				if branch != outcome {
					skipReason = fmt.Sprintf("Dilewati: kondisi %q bernilai %s, step ini cabang %s.",
						cond.Name, outcome, branch)
				}
			}
			if skipReason == "" {
				if sourceKey, isEscalation := escSources[step.StepKey]; isEscalation {
					if src := byKey[sourceKey]; src != nil &&
						(src.Status == domain.WorkflowStepSucceeded || src.Status == domain.WorkflowStepSkipped) {
						skipReason = fmt.Sprintf("Dilewati: eskalasi tidak dibutuhkan, step %q tidak gagal.", src.Name)
					}
				}
			}
			if skipReason != "" {
				if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, step.ID, ports.WorkflowRunStepUpdate{
					Status: domain.WorkflowStepSkipped, ResultSummary: &skipReason, MarkFinished: true,
				}); err != nil {
					return err
				}
				skippedAny = true
			}
		}
		if skippedAny {
			continue
		}

		// Dependencies satisfied by succeeded steps, failed steps whose
		// on-error policy is continue, failed steps whose escalation
		// step succeeded, and branch/escalation-skipped steps (merge
		// steps proceed with whichever branch ran).
		satisfied := map[string]bool{}
		running, pending := 0, 0
		for _, st := range run.Steps {
			switch st.Status {
			case domain.WorkflowStepSucceeded, domain.WorkflowStepSkipped:
				satisfied[st.StepKey] = true
			case domain.WorkflowStepFailed:
				if st.OnError == domain.WorkflowOnErrorContinue {
					satisfied[st.StepKey] = true
				} else if st.OnError == domain.WorkflowOnErrorEscalate && st.EscalateTo != nil {
					if esc := byKey[*st.EscalateTo]; esc != nil &&
						(esc.Status == domain.WorkflowStepSucceeded ||
							(esc.Status == domain.WorkflowStepFailed && esc.OnError == domain.WorkflowOnErrorContinue)) {
						satisfied[st.StepKey] = true
					}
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
			// reaching here means success (continue/escalated failures
			// and branch skips included).
			if err := u.store.UpdateWorkflowRun(ctx, workspaceID, runID, domain.WorkflowRunSucceeded, nil); err != nil {
				return err
			}
			u.onWorkflowRunTerminal(ctx, run, domain.WorkflowRunSucceeded, "")
			return nil
		}

		// Submit every ready pending step: fan-out branches become
		// concurrent tasks; condition/MCP/adapter nodes execute inline.
		// Escalation steps become ready only when their source failed
		// terminally; retry steps wait behind their backoff gate.
		submitted := false
		waitingBackoff := false
		now := time.Now()
		for i := range run.Steps {
			step := &run.Steps[i]
			if step.Status != domain.WorkflowStepPending {
				continue
			}
			if step.NextAttemptAt != nil && step.NextAttemptAt.After(now) {
				waitingBackoff = true
				continue
			}
			ready := true
			for _, dep := range step.DependsOn {
				if !satisfied[dep] {
					ready = false
					break
				}
			}
			if sourceKey, isEscalation := escSources[step.StepKey]; isEscalation {
				src := byKey[sourceKey]
				if src == nil || src.Status != domain.WorkflowStepFailed {
					ready = false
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
		if running > 0 || waitingBackoff {
			return nil // waiting on running dependencies or backoff gate
		}
		return u.failWorkflowRun(ctx, run, nil, "dependencies_unsatisfied")
	}
}

// harvestStep checks one running step. changed=true when its state moved;
// failRun=true when a stop-policy failure must fail the whole run.
func (u *OpsUseCase) harvestStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (changed, failRun bool, code string, err error) {
	workspaceID := run.WorkspaceID
	if step.Kind == domain.WorkflowStepMCP || step.Kind == domain.WorkflowStepAdapter {
		return u.harvestMCPNodeStep(ctx, run, step)
	}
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
			// Pending: enforce timeout by expiring the wait. The
			// approval itself expires too, even when the step will be
			// retried (a fresh approval is created per attempt).
			if step.TimeoutSeconds > 0 && step.StartedAt != nil &&
				time.Since(*step.StartedAt) > time.Duration(step.TimeoutSeconds)*time.Second {
				u.closeStepApproval(ctx, run, step, domain.ApprovalExpired,
					"Approval kedaluwarsa: step approval gate timeout.")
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

	if step.Kind == domain.WorkflowStepCondition {
		return u.submitConditionStep(ctx, run, step)
	}
	if step.Kind == domain.WorkflowStepMCP || step.Kind == domain.WorkflowStepAdapter {
		return u.submitMCPNodeStep(ctx, run, step)
	}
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
			Attempt: &attempt, MarkStarted: true, ClearNextAttempt: true,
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
		IdempotencyKey: fmt.Sprintf("workflow:%s:%s:%d:%d", run.ID.String(), step.StepKey, step.Iteration, attempt),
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
		Attempt: &attempt, MarkStarted: true, ClearNextAttempt: true,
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

// closePendingRunApprovals cancels/expires every still-pending approval
// belonging to a workflow run (approval gates and parked MCP nodes) so
// no orphan approval stays decidable after the run moved on.
func (u *OpsUseCase) closePendingRunApprovals(ctx context.Context, run *domain.WorkflowRun, status domain.ApprovalStatus, note string) {
	if _, err := u.store.CancelPendingApprovalsByResource(ctx, run.WorkspaceID,
		domain.ApprovalResourceWorkflowRun, run.ID, status, note); err != nil && u.log != nil {
		u.log.Error("close pending workflow approvals failed",
			"run_id", run.ID.String(), "err", err)
	}
}

// closeStepApproval expires/cancels the pending approval of one step
// (timeout path) without touching sibling approvals of the same run.
func (u *OpsUseCase) closeStepApproval(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep, status domain.ApprovalStatus, note string) {
	if step.ApprovalID == nil {
		return
	}
	if _, err := u.store.CancelPendingApproval(ctx, run.WorkspaceID, *step.ApprovalID, status, note); err != nil && u.log != nil {
		u.log.Error("close step approval failed",
			"run_id", run.ID.String(), "step_key", step.StepKey, "err", err)
	}
}

// onWorkflowRunTerminal audits and notifies a finished workflow run.
// Notification delivery is wired by the notifications slice; audit always.
func (u *OpsUseCase) onWorkflowRunTerminal(ctx context.Context, run *domain.WorkflowRun, status domain.WorkflowRunStatus, code string) {
	// A terminal run must not leave pending approvals behind (cancel,
	// timeout-fail, or success with a parked sibling): close them so
	// the approval queue never shows decidable orphans.
	u.closePendingRunApprovals(ctx, run, domain.ApprovalCancelled,
		fmt.Sprintf("Approval ditutup otomatis: run workflow sudah %s.", status))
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
// steps are carried over with their results, the rest re-execute. A run
// can be retried only once (atomic claim in the repository; retry the
// retry run for another attempt) and never after its workflow is archived.
func (u *OpsUseCase) RetryWorkflowRun(ctx context.Context, workspaceID, userID, runID uuid.UUID) (*domain.WorkflowRun, error) {
	old, err := u.store.GetWorkflowRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if old.Status != domain.WorkflowRunFailed && old.Status != domain.WorkflowRunCancelled {
		return nil, domain.ErrConflict
	}
	wf, err := u.store.GetWorkflow(ctx, workspaceID, old.WorkflowID)
	if err != nil {
		return nil, err
	}
	if wf.Status == domain.WorkflowArchived || wf.ArchivedAt != nil {
		return nil, &domain.ValidationError{
			Message: "Workflow sudah diarsipkan, run-nya tidak bisa di-retry. Buat workflow baru atau pulihkan definisinya dari backup.",
		}
	}
	// Close any legacy orphan approvals of the old run before retrying.
	u.closePendingRunApprovals(ctx, old, domain.ApprovalCancelled,
		"Approval ditutup otomatis: run di-retry sebagai run baru.")
	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: workspaceID, WorkflowID: old.WorkflowID,
		Status: domain.WorkflowRunQueued, TriggerSource: "manual", Input: old.Input,
		PartialFromStepKey: old.PartialFromStepKey,
		RetryOfID:          &old.ID, CreatedBy: &userID,
	}
	for _, st := range old.Steps {
		next := domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: st.Position, Name: st.Name,
			Kind: st.Kind, AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, TimeoutSeconds: st.TimeoutSeconds,
			MaxRetry: st.MaxRetry, OnError: st.OnError, OutputArtifact: st.OutputArtifact,
			Config: st.Config, RetryBackoffSeconds: st.RetryBackoffSeconds,
			EscalateTo: st.EscalateTo, Iteration: st.Iteration,
			Status: domain.WorkflowStepPending,
		}
		if st.Status == domain.WorkflowStepSucceeded {
			next.Status = domain.WorkflowStepSucceeded
			next.TaskID = st.TaskID
			next.TaskRunID = st.TaskRunID
			next.ApprovalID = st.ApprovalID
			next.Attempt = st.Attempt
			next.BranchResult = st.BranchResult
			next.DataSource = st.DataSource
			next.ResultSummary = st.ResultSummary
			next.StartedAt = st.StartedAt
			next.FinishedAt = st.FinishedAt
		}
		run.Steps = append(run.Steps, next)
	}
	if err := u.store.CreateWorkflowRunRetry(ctx, run); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return nil, &domain.ValidationError{
				Message: "Run ini sudah pernah di-retry. Retry run hasil retry-nya bila masih gagal.",
			}
		}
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
