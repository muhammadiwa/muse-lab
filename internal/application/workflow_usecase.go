package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var workflowStepKeyRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]*[a-z0-9])?$`)

const maxWorkflowSteps = 50

type WorkflowStepInput struct {
	StepKey        string
	Name           string
	AgentID        uuid.UUID
	PromptTemplate string
	DependsOn      []string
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
		if key == "" || len(key) > 64 || !workflowStepKeyRe.MatchString(key) ||
			name == "" || prompt == "" || in.AgentID == uuid.Nil {
			return nil, domain.ErrInvalidInput
		}
		agent, err := u.agents.Get(ctx, workspaceID, in.AgentID)
		if err != nil {
			return nil, err
		}
		if agent.ArchivedAt != nil {
			return nil, domain.ErrConflict
		}
		deps := make([]string, 0, len(in.DependsOn))
		for _, d := range in.DependsOn {
			deps = append(deps, strings.ToLower(strings.TrimSpace(d)))
		}
		steps = append(steps, domain.WorkflowStep{
			StepKey: key, Position: i + 1, Name: name, AgentID: in.AgentID,
			AgentName: agent.DisplayName, PromptTemplate: prompt, DependsOn: deps,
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
		CreatedBy: &in.UserID, Steps: steps,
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
// is allowed; runs already started keep their step snapshot.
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
		Description: nilIfEmpty(in.Description), Steps: steps,
	}
	if err := u.store.UpdateWorkflow(ctx, w); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID, ActorType: "user", ActorID: in.UserID.String(),
		Action: "workflow.updated", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"slug": slug, "steps": len(steps)},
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

// StartWorkflowRun snapshots the published definition into a run and
// advances it (first step task is submitted immediately).
func (u *OpsUseCase) StartWorkflowRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, input map[string]any) (*domain.WorkflowRun, error) {
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	if w.Status != domain.WorkflowPublished {
		return nil, domain.ErrConflict
	}
	ordered, err := domain.TopoSortSteps(w.Steps)
	if err != nil {
		return nil, err
	}
	if input == nil {
		input = map[string]any{}
	}
	run := &domain.WorkflowRun{
		ID: uuid.New(), WorkspaceID: workspaceID, WorkflowID: workflowID,
		Status: domain.WorkflowRunQueued, Input: input, CreatedBy: &userID,
	}
	for i, st := range ordered {
		run.Steps = append(run.Steps, domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: i + 1, Name: st.Name,
			AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, Status: domain.WorkflowStepPending,
		})
	}
	if err := u.store.CreateWorkflowRun(ctx, run); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow_run.started", ResourceType: "workflow_run", ResourceID: run.ID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"workflow_id": workflowID.String(), "steps": len(run.Steps)},
	})
	if err := u.AdvanceWorkflowRun(ctx, workspaceID, run.ID); err != nil && u.log != nil {
		u.log.Error("workflow advance after start failed", "run_id", run.ID.String(), "err", err)
	}
	return u.store.GetWorkflowRun(ctx, workspaceID, run.ID)
}

func (u *OpsUseCase) GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error) {
	return u.store.GetWorkflowRun(ctx, workspaceID, id)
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
// allow: harvest a finished step task, fail fast on step failure, submit
// the next ready step as an ordinary task, or finish the run.
func (u *OpsUseCase) AdvanceWorkflowRun(ctx context.Context, workspaceID, runID uuid.UUID) error {
	u.advanceMu.Lock()
	defer u.advanceMu.Unlock()
	return u.advanceWorkflowRunLocked(ctx, workspaceID, runID)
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
		// Harvest the running step, if any.
		var running *domain.WorkflowRunStep
		for i := range run.Steps {
			if run.Steps[i].Status == domain.WorkflowStepRunning {
				running = &run.Steps[i]
				break
			}
		}
		if running != nil {
			if running.TaskRunID == nil {
				return u.failWorkflowRun(ctx, run, running, "step_task_missing")
			}
			taskRun, err := u.runtime.GetRun(ctx, workspaceID, *running.TaskRunID)
			if err != nil {
				return err
			}
			switch taskRun.Status {
			case domain.RunSucceeded:
				if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, running.ID, ports.WorkflowRunStepUpdate{
					Status: domain.WorkflowStepSucceeded, ResultSummary: taskRun.ResultSummary,
					MarkFinished: true,
				}); err != nil {
					return err
				}
				continue
			case domain.RunFailed, domain.RunCancelled:
				code := "step_failed"
				if taskRun.ErrorCode != nil && *taskRun.ErrorCode != "" {
					code = *taskRun.ErrorCode
				}
				if taskRun.Status == domain.RunCancelled {
					code = "step_cancelled"
				}
				if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, running.ID, ports.WorkflowRunStepUpdate{
					Status: domain.WorkflowStepFailed, ErrorCode: &code, MarkFinished: true,
				}); err != nil {
					return err
				}
				return u.failWorkflowRun(ctx, run, nil, code)
			default:
				return nil // still executing; reconciler will revisit
			}
		}
		// Submit the next pending step whose dependencies succeeded.
		succeeded := map[string]bool{}
		for _, st := range run.Steps {
			if st.Status == domain.WorkflowStepSucceeded {
				succeeded[st.StepKey] = true
			}
		}
		var next *domain.WorkflowRunStep
		pending := 0
		for i := range run.Steps {
			st := &run.Steps[i]
			if st.Status != domain.WorkflowStepPending {
				continue
			}
			pending++
			ready := true
			for _, dep := range st.DependsOn {
				if !succeeded[dep] {
					ready = false
					break
				}
			}
			if ready && next == nil {
				next = st
			}
		}
		if next == nil {
			if pending == 0 {
				if err := u.store.UpdateWorkflowRun(ctx, workspaceID, runID, domain.WorkflowRunSucceeded, nil); err != nil {
					return err
				}
				u.onWorkflowRunTerminal(ctx, run, domain.WorkflowRunSucceeded, "")
				return nil
			}
			return u.failWorkflowRun(ctx, run, nil, "dependencies_unsatisfied")
		}
		prompt := renderStepPrompt(next.PromptTemplate, run.Input, run.Steps, next.StepKey)
		if prompt == "" {
			prompt = next.Name
		}
		createdBy := uuid.Nil
		if run.CreatedBy != nil {
			createdBy = *run.CreatedBy
		}
		task, taskRun, _, err := u.runtime.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: workspaceID, UserID: createdBy, AgentID: next.AgentID,
			Title: fmt.Sprintf("%s · %s", run.WorkflowName, next.Name),
			Input: map[string]any{
				"prompt": prompt, "workflow_run_id": run.ID.String(),
				"workflow_step_key": next.StepKey,
			},
			IdempotencyKey: "workflow:" + run.ID.String() + ":" + next.StepKey,
		})
		if err != nil {
			code := "step_submit_failed"
			if errors.Is(err, domain.ErrConflict) {
				code = "agent_not_runnable"
			}
			_ = u.store.UpdateWorkflowRunStep(ctx, workspaceID, next.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepFailed, ErrorCode: &code, MarkStarted: true, MarkFinished: true,
			})
			return u.failWorkflowRun(ctx, run, nil, code)
		}
		_ = u.store.LinkTaskRunWorkflow(ctx, workspaceID, taskRun.ID, run.ID)
		if err := u.store.UpdateWorkflowRunStep(ctx, workspaceID, next.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepRunning, TaskID: &task.ID, TaskRunID: &taskRun.ID,
			MarkStarted: true,
		}); err != nil {
			return err
		}
		return nil
	}
}

func (u *OpsUseCase) failWorkflowRun(ctx context.Context, run *domain.WorkflowRun, failedStep *domain.WorkflowRunStep, code string) error {
	fresh, err := u.store.GetWorkflowRun(ctx, run.WorkspaceID, run.ID)
	if err == nil {
		run = fresh
	}
	for _, st := range run.Steps {
		if st.Status == domain.WorkflowStepPending {
			_ = u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, st.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepSkipped, MarkFinished: true,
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

// CancelWorkflowRun cancels the executing step task (cooperatively via the
// runtime) and marks remaining steps cancelled/skipped.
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
	return u.store.GetWorkflowRun(ctx, workspaceID, runID)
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
		Status: domain.WorkflowRunQueued, Input: old.Input,
		RetryOfID: &old.ID, CreatedBy: &userID,
	}
	for _, st := range old.Steps {
		next := domain.WorkflowRunStep{
			ID: uuid.New(), StepKey: st.StepKey, Position: st.Position, Name: st.Name,
			AgentID: st.AgentID, PromptTemplate: st.PromptTemplate,
			DependsOn: st.DependsOn, Status: domain.WorkflowStepPending,
		}
		if st.Status == domain.WorkflowStepSucceeded {
			next.Status = domain.WorkflowStepSucceeded
			next.TaskID = st.TaskID
			next.TaskRunID = st.TaskRunID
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
	return u.store.GetWorkflowRun(ctx, workspaceID, run.ID)
}

// ReconcileWorkflows advances every active workflow run once. Called by the
// in-process ticker in main; restart-safe because all state is in Postgres.
func (u *OpsUseCase) ReconcileWorkflows(ctx context.Context) {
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
