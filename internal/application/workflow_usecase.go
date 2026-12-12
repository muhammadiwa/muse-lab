package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// ErrWorkflowRepoNotWired surfaces as INTERNAL when the workflow
// repository was not injected (main always wires it).
var ErrWorkflowRepoNotWired = errors.New("workflow repository belum terpasang")

func (u *RuntimeUseCase) wfRepo() (ports.WorkflowRepository, error) {
	if u.workflows == nil {
		return nil, ErrWorkflowRepoNotWired
	}
	return u.workflows, nil
}

// SetWorkflowRepository wires the workflow persistence port.
func (u *RuntimeUseCase) SetWorkflowRepository(r ports.WorkflowRepository) {
	u.workflows = r
}

func workflowDefinitionHash(def domain.WorkflowDefinition) string {
	b, _ := json.Marshal(def)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func normalizeWorkflowDefinition(def domain.WorkflowDefinition) domain.WorkflowDefinition {
	out := domain.WorkflowDefinition{
		Nodes: make([]domain.WorkflowNodeDef, 0, len(def.Nodes)),
		Edges: make([]domain.WorkflowEdgeDef, 0, len(def.Edges)),
	}
	for _, n := range def.Nodes {
		cfg := n.Config
		if cfg == nil {
			cfg = map[string]any{}
		}
		out.Nodes = append(out.Nodes, domain.WorkflowNodeDef{
			Key:   strings.TrimSpace(n.Key),
			Type:  strings.ToLower(strings.TrimSpace(n.Type)),
			Config: cfg,
		})
	}
	for _, e := range def.Edges {
		out.Edges = append(out.Edges, domain.WorkflowEdgeDef{
			Source:    strings.TrimSpace(e.Source),
			Target:    strings.TrimSpace(e.Target),
			Condition: strings.TrimSpace(e.Condition),
		})
	}
	return out
}

func (u *RuntimeUseCase) auditWorkflow(ctx context.Context, ws, userID uuid.UUID, action string, workflowID uuid.UUID) {
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &ws, ActorType: "user", ActorID: userID.String(),
		Action: action, ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
	})
}

// CreateWorkflow creates a draft workflow with a start -> end skeleton
// version so the builder always has a valid starting shape.
func (u *RuntimeUseCase) CreateWorkflow(ctx context.Context, ws, userID uuid.UUID, name, description string) (*domain.Workflow, *domain.WorkflowVersion, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil, domain.ErrInvalidInput
	}
	w := &domain.Workflow{
		ID: uuid.New(), WorkspaceID: ws, Name: name,
		Description: nilIfEmpty(strings.TrimSpace(description)),
		Status: domain.WorkflowDraft, CreatedBy: &userID,
	}
	def := domain.DefaultWorkflowDefinition()
	v := &domain.WorkflowVersion{
		ID: uuid.New(), WorkspaceID: ws, WorkflowID: w.ID, VersionNo: 1,
		Definition: def, DefinitionHash: workflowDefinitionHash(def), CreatedBy: &userID,
	}
	if err := repo.CreateWorkflowWithVersion(ctx, w, v); err != nil {
		return nil, nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.created", w.ID)
	return w, v, nil
}

// WorkflowDetail bundles the workflow row with its latest version
// (editable draft when unpublished) and its published version.
type WorkflowDetail struct {
	Workflow  *domain.Workflow
	Latest    *domain.WorkflowVersion
	Published *domain.WorkflowVersion
}

func (u *RuntimeUseCase) GetWorkflowDetail(ctx context.Context, ws, id uuid.UUID) (*WorkflowDetail, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	w, err := repo.GetWorkflow(ctx, ws, id)
	if errors.Is(err, domain.ErrNotFound) {
		// Archived workflows stay inspectable with their runs.
		w, err = repo.GetWorkflowAny(ctx, ws, id)
	}
	if err != nil {
		return nil, err
	}
	detail := &WorkflowDetail{Workflow: w}
	if latest, lerr := repo.GetLatestWorkflowVersion(ctx, ws, id); lerr == nil {
		detail.Latest = latest
	} else if !errors.Is(lerr, domain.ErrNotFound) {
		return nil, lerr
	}
	if published, perr := repo.GetPublishedWorkflowVersion(ctx, ws, id); perr == nil {
		detail.Published = published
	} else if !errors.Is(perr, domain.ErrNotFound) {
		return nil, perr
	}
	return detail, nil
}

func (u *RuntimeUseCase) ListWorkflowsPaged(ctx context.Context, ws uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error) {
	repo, err := u.wfRepo()
	if err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	if status != "" && !domain.WorkflowStatus(status).IsValid() {
		return domain.PageResult[domain.Workflow]{}, domain.ErrInvalidInput
	}
	return repo.ListWorkflowsPaged(ctx, ws, status, page)
}

func (u *RuntimeUseCase) UpdateWorkflow(ctx context.Context, ws, userID, id uuid.UUID, name, description, status *string) (*domain.Workflow, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	existing, err := repo.GetWorkflow(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" {
			return nil, domain.ErrInvalidInput
		}
		name = &trimmed
	}
	if status != nil {
		st := domain.WorkflowStatus(strings.TrimSpace(*status))
		switch st {
		case domain.WorkflowDraft, domain.WorkflowPaused, domain.WorkflowArchived:
		case domain.WorkflowPublished:
			// Restoring the published mirror is allowed only when a
			// published version actually exists.
			if _, perr := repo.GetPublishedWorkflowVersion(ctx, ws, id); perr != nil {
				return nil, domain.ErrConflict
			}
		default:
			return nil, domain.ErrInvalidInput
		}
		if st == domain.WorkflowDraft {
			if _, perr := repo.GetPublishedWorkflowVersion(ctx, ws, id); perr == nil {
				// Demoting a published workflow to draft would leave
				// a runnable published version under a draft status.
				return nil, domain.ErrConflict
			}
		}
		s := string(st)
		status = &s
		if st == domain.WorkflowArchived {
			if name != nil || description != nil {
				if err := repo.UpdateWorkflow(ctx, ws, id, name, description, nil); err != nil {
					return nil, err
				}
			}
			if err := repo.ArchiveWorkflow(ctx, ws, id); err != nil {
				return nil, err
			}
			u.auditWorkflow(ctx, ws, userID, "workflow.archived", id)
			existing.Status = domain.WorkflowArchived
			now := time.Now()
			existing.ArchivedAt = &now
			return existing, nil
		}
	}
	if err := repo.UpdateWorkflow(ctx, ws, id, name, description, status); err != nil {
		return nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.updated", id)
	return repo.GetWorkflow(ctx, ws, id)
}

// SaveWorkflowDefinition persists a draft definition. When the latest
// version is an unpublished draft it is updated in place; otherwise a
// new draft version is created so published versions stay immutable.
// Full DAG validation is deliberately not enforced here — drafts may
// be incomplete; validate/publish enforce the graph rules.
func (u *RuntimeUseCase) SaveWorkflowDefinition(ctx context.Context, ws, userID, workflowID uuid.UUID, def domain.WorkflowDefinition) (*domain.WorkflowVersion, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	if _, err := repo.GetWorkflow(ctx, ws, workflowID); err != nil {
		return nil, err
	}
	def = normalizeWorkflowDefinition(def)
	if len(def.Nodes) == 0 {
		return nil, domain.ErrInvalidInput
	}
	if shapeErrs := ValidateWorkflowShape(def); len(shapeErrs) > 0 {
		return nil, domain.ErrInvalidInput
	}
	hash := workflowDefinitionHash(def)
	latest, lerr := repo.GetLatestWorkflowVersion(ctx, ws, workflowID)
	if lerr != nil && !errors.Is(lerr, domain.ErrNotFound) {
		return nil, lerr
	}
	if latest != nil && latest.PublishedAt == nil {
		if err := repo.UpdateWorkflowVersionDefinition(ctx, ws, latest.ID, def, hash, latest.DefinitionHash); err != nil {
			return nil, err
		}
		latest.Definition = def
		latest.DefinitionHash = hash
		u.auditWorkflow(ctx, ws, userID, "workflow.definition_saved", workflowID)
		return latest, nil
	}
	nextNo := 1
	if latest != nil {
		nextNo = latest.VersionNo + 1
	}
	v := &domain.WorkflowVersion{
		ID: uuid.New(), WorkspaceID: ws, WorkflowID: workflowID, VersionNo: nextNo,
		Definition: def, DefinitionHash: hash, CreatedBy: &userID,
	}
	if err := repo.CreateWorkflowVersion(ctx, v); err != nil {
		return nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.definition_saved", workflowID)
	return v, nil
}

// ValidateWorkflowDefinition checks a definition when one is supplied,
// otherwise the latest version's definition.
func (u *RuntimeUseCase) ValidateWorkflowDefinition(ctx context.Context, ws, workflowID uuid.UUID, def *domain.WorkflowDefinition) ([]WorkflowValidationError, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	if _, err := repo.GetWorkflow(ctx, ws, workflowID); err != nil {
		return nil, err
	}
	if def != nil {
		return ValidateWorkflowDefinition(normalizeWorkflowDefinition(*def)), nil
	}
	latest, lerr := repo.GetLatestWorkflowVersion(ctx, ws, workflowID)
	if lerr != nil {
		return nil, lerr
	}
	return ValidateWorkflowDefinition(latest.Definition), nil
}

// PublishWorkflow validates the latest draft and publishes it. On
// validation failure it returns the errors and no version.
func (u *RuntimeUseCase) PublishWorkflow(ctx context.Context, ws, userID, workflowID uuid.UUID) (*domain.WorkflowVersion, []WorkflowValidationError, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, nil, err
	}
	wf, err := repo.GetWorkflow(ctx, ws, workflowID)
	if err != nil {
		return nil, nil, err
	}
	if wf.Status == domain.WorkflowPaused {
		return nil, nil, domain.ErrConflict
	}
	latest, lerr := repo.GetLatestWorkflowVersion(ctx, ws, workflowID)
	if lerr != nil {
		return nil, nil, lerr
	}
	if latest.PublishedAt != nil {
		return nil, nil, domain.ErrConflict
	}
	if errs := ValidateWorkflowDefinition(latest.Definition); len(errs) > 0 {
		return nil, errs, nil
	}
	if err := repo.PublishWorkflowAtomic(ctx, ws, latest.ID, workflowID, latest.DefinitionHash); err != nil {
		return nil, nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.published", workflowID)
	published, err := repo.GetWorkflowVersion(ctx, ws, latest.ID)
	if err != nil {
		return nil, nil, err
	}
	return published, nil, nil
}

// RunWorkflow queues a manual run of the published version. Node
// execution belongs to the workflow engine (M6-03); until it claims
// the run it remains queued.
func (u *RuntimeUseCase) RunWorkflow(ctx context.Context, ws, userID, workflowID uuid.UUID) (*domain.WorkflowRun, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	w, err := repo.GetWorkflow(ctx, ws, workflowID)
	if err != nil {
		return nil, err
	}
	if w.Status == domain.WorkflowArchived || w.Status == domain.WorkflowPaused {
		return nil, domain.ErrConflict
	}
	published, perr := repo.GetPublishedWorkflowVersion(ctx, ws, workflowID)
	if perr != nil {
		if errors.Is(perr, domain.ErrNotFound) {
			return nil, domain.ErrConflict
		}
		return nil, perr
	}
	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: ws, WorkflowID: workflowID, VersionID: published.ID,
		Status: domain.WorkflowRunQueued, TriggerType: "manual", TraceID: uuid.New(),
		CreatedBy: &userID, NodeResults: []domain.WorkflowNodeResult{},
	}
	if err := repo.CreateWorkflowRun(ctx, run); err != nil {
		return nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.run_created", workflowID)
	return run, nil
}

// RetryWorkflowRun requeues a failed run; the engine resumes at the
// failed node and discards its failed result entry.
func (u *RuntimeUseCase) RetryWorkflowRun(ctx context.Context, ws, userID, id uuid.UUID) (*domain.WorkflowRun, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	run, err := repo.GetWorkflowRun(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if run.Status != domain.WorkflowRunFailed {
		return nil, domain.ErrConflict
	}
	if err := repo.RetryWorkflowRun(ctx, ws, id, userID); err != nil {
		return nil, err
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.run_retried", run.WorkflowID)
	return repo.GetWorkflowRun(ctx, ws, id)
}

func (u *RuntimeUseCase) ListWorkflowRunsPaged(ctx context.Context, ws, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error) {
	repo, err := u.wfRepo()
	if err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	if _, err := repo.GetWorkflowAny(ctx, ws, workflowID); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	return repo.ListWorkflowRunsPaged(ctx, ws, workflowID, page)
}

func (u *RuntimeUseCase) GetWorkflowRun(ctx context.Context, ws, id uuid.UUID) (*domain.WorkflowRun, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	return repo.GetWorkflowRun(ctx, ws, id)
}

func (u *RuntimeUseCase) CancelWorkflowRun(ctx context.Context, ws, userID, id uuid.UUID) (*domain.WorkflowRun, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, err
	}
	run, err := repo.GetWorkflowRun(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if err := repo.CancelWorkflowRun(ctx, ws, id); err != nil {
		return nil, err
	}
	// A run cancelled while parked on approval must not leave a
	// decidable zombie approval behind.
	if run.Status == domain.WorkflowRunWaitingApproval && u.approvals != nil {
		if appr, aerr := u.approvals.GetApprovalByResource(ctx, ws, domain.ApprovalResourceWorkflowRun, id); aerr == nil && appr.Status == domain.ApprovalPending {
			note := "workflow run dibatalkan operator"
			_, _ = u.DecideApproval(ctx, ws, userID, appr.ID, "rejected", &note)
		}
	}
	u.auditWorkflow(ctx, ws, userID, "workflow.run_cancelled", run.WorkflowID)
	return repo.GetWorkflowRun(ctx, ws, id)
}

