package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const (
	workflowAgentPollEvery    = 500 * time.Millisecond
	workflowAgentNodeTimeout  = 30 * time.Minute
	workflowMaxAttempts       = 5
	workflowStaleNoteMaxRunes = 2000
)

// RunWorkflowWorker polls for claimable workflow runs until ctx is
// cancelled. It runs beside the task-run worker; agent_task nodes
// submit real task runs and wait for the task worker to execute them.
func (u *RuntimeUseCase) RunWorkflowWorker(ctx context.Context, owner string, poll time.Duration) {
	for {
		processed, err := u.ProcessNextWorkflowRun(ctx, owner)
		if err != nil && ctx.Err() == nil && u.log != nil {
			u.log.Error("workflow worker iteration failed", "err", err)
		}
		if ctx.Err() != nil {
			return
		}
		if !processed {
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
		}
	}
}

// ProcessNextWorkflowRun claims and executes at most one workflow run.
func (u *RuntimeUseCase) ProcessNextWorkflowRun(ctx context.Context, owner string) (bool, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return false, err
	}
	run, err := repo.ClaimNextWorkflowRun(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, u.executeWorkflowRun(ctx, owner, repo, run)
}

func upsertNodeResult(results []domain.WorkflowNodeResult, res domain.WorkflowNodeResult) []domain.WorkflowNodeResult {
	for i := range results {
		if results[i].NodeKey == res.NodeKey {
			results[i] = res
			return results
		}
	}
	return append(results, res)
}

func findNodeResult(results []domain.WorkflowNodeResult, key string) *domain.WorkflowNodeResult {
	for i := range results {
		if results[i].NodeKey == key {
			return &results[i]
		}
	}
	return nil
}

type workflowExecutor struct {
	u       *RuntimeUseCase
	owner   string
	repo    ports.WorkflowRepository
	run     *domain.WorkflowRun
	byKey   map[string]domain.WorkflowNodeDef
	adj     map[string][]string
	results []domain.WorkflowNodeResult
}

func (e *workflowExecutor) persist(ctx context.Context, status domain.WorkflowRunStatus, current *string, nextAt *time.Time) error {
	if e.results == nil {
		e.results = []domain.WorkflowNodeResult{}
	}
	return e.repo.UpdateWorkflowRunState(ctx, e.run.WorkspaceID, e.run.ID, status, current, e.results, nextAt)
}

func (e *workflowExecutor) isCancelled(ctx context.Context) bool {
	fresh, err := e.repo.GetWorkflowRun(ctx, e.run.WorkspaceID, e.run.ID)
	return err == nil && fresh.Status == domain.WorkflowRunCancelled
}

func (e *workflowExecutor) failNode(ctx context.Context, node domain.WorkflowNodeDef, code string) error {
	e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
		NodeKey: node.Key, NodeType: node.Type, Status: "failed", Error: code,
	})
	if e.u.log != nil {
		e.u.log.Error("workflow node failed", "workspace_id", e.run.WorkspaceID, "workflow_run_id", e.run.ID, "node_key", node.Key, "error", code)
	}
	return e.persist(ctx, domain.WorkflowRunFailed, &node.Key, nil)
}

func (e *workflowExecutor) succeedNode(node domain.WorkflowNodeDef, output map[string]any) {
	e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
		NodeKey: node.Key, NodeType: node.Type, Status: "succeeded", Output: output,
	})
}

func (u *RuntimeUseCase) executeWorkflowRun(ctx context.Context, owner string, repo ports.WorkflowRepository, run *domain.WorkflowRun) error {
	ctx = WithTraceID(ctx, run.TraceID.String())
	ws := run.WorkspaceID
	if run.Attempt > workflowMaxAttempts {
		return repo.UpdateWorkflowRunState(ctx, ws, run.ID, domain.WorkflowRunFailed, run.CurrentNodeKey, run.NodeResults, nil)
	}
	version, err := repo.GetWorkflowVersion(ctx, ws, run.VersionID)
	if err != nil {
		return repo.UpdateWorkflowRunState(ctx, ws, run.ID, domain.WorkflowRunFailed, run.CurrentNodeKey, run.NodeResults, nil)
	}
	def := version.Definition
	byKey := make(map[string]domain.WorkflowNodeDef, len(def.Nodes))
	adj := make(map[string][]string, len(def.Nodes))
	for _, n := range def.Nodes {
		byKey[n.Key] = n
	}
	for _, edge := range def.Edges {
		adj[edge.Source] = append(adj[edge.Source], edge.Target)
	}
	current := ""
	if run.CurrentNodeKey != nil && *run.CurrentNodeKey != "" {
		current = *run.CurrentNodeKey
	} else {
		for _, n := range def.Nodes {
			if n.Type == string(domain.WorkflowNodeStart) {
				current = n.Key
				break
			}
		}
	}
	ex := &workflowExecutor{u: u, owner: owner, repo: repo, run: run, byKey: byKey, adj: adj, results: run.NodeResults}
	if ex.results == nil {
		ex.results = []domain.WorkflowNodeResult{}
	}
	maxIter := len(def.Nodes)*2 + 10
	for iter := 0; iter < maxIter; iter++ {
		node, ok := byKey[current]
		if !ok {
			return ex.persist(ctx, domain.WorkflowRunFailed, run.CurrentNodeKey, nil)
		}
		if ex.isCancelled(ctx) {
			return nil
		}
		next, done, err := ex.executeNode(ctx, node)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if next == "" {
			return ex.failNode(ctx, node, "missing_edge")
		}
		current = next
	}
	return ex.failNode(ctx, byKey[current], "loop_guard")
}

// executeNode runs one node. It returns the next node key to visit, or
// done=true when execution parked (delay/approval) or terminated.
func (e *workflowExecutor) executeNode(ctx context.Context, node domain.WorkflowNodeDef) (string, bool, error) {
	existing := findNodeResult(e.results, node.Key)
	// A failed entry is discarded so a retry re-executes the node.
	if existing != nil && existing.Status == "failed" {
		filtered := make([]domain.WorkflowNodeResult, 0, len(e.results))
		for _, r := range e.results {
			if r.NodeKey != node.Key {
				filtered = append(filtered, r)
			}
		}
		e.results = filtered
		existing = nil
	}
	advance := func() (string, bool, error) {
		nexts := e.adj[node.Key]
		if len(nexts) == 0 {
			return "", false, nil
		}
		return nexts[0], false, nil
	}
	switch domain.WorkflowNodeType(node.Type) {
	case domain.WorkflowNodeStart:
		e.succeedNode(node, map[string]any{})
		return advance()
	case domain.WorkflowNodeEnd:
		e.succeedNode(node, map[string]any{})
		if err := e.persist(ctx, domain.WorkflowRunSucceeded, &node.Key, nil); err != nil {
			return "", true, err
		}
		e.u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &e.run.WorkspaceID, ActorType: "service", ActorID: e.owner,
			Action: "workflow.run_succeeded", ResourceType: "workflow_run", ResourceID: e.run.ID.String(),
			Result: "success", TraceID: e.run.TraceID.String(),
		})
		return "", true, nil
	case domain.WorkflowNodeDelay:
		return e.executeDelay(ctx, node, existing)
	case domain.WorkflowNodeApproval:
		return e.executeApproval(ctx, node, existing)
	case domain.WorkflowNodeAgentTask:
		return e.executeAgentTask(ctx, node, existing)
	case domain.WorkflowNodeNotify:
		e.succeedNode(node, map[string]any{"message": configString(node.Config, "message")})
		return advance()
	case domain.WorkflowNodeTransform:
		e.succeedNode(node, map[string]any{"note": configString(node.Config, "note")})
		return advance()
	case domain.WorkflowNodeCondition:
		e.succeedNode(node, map[string]any{"note": "condition dilewati: mengikuti edge pertama"})
		return advance()
	default:
		if err := e.failNode(ctx, node, "unsupported_node_type"); err != nil {
			return "", true, err
		}
		return "", true, nil
	}
}

func configString(cfg map[string]any, key string) string {
	if s, ok := cfg[key].(string); ok {
		return s
	}
	return ""
}

func (e *workflowExecutor) executeDelay(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (string, bool, error) {
	secs := int64(0)
	if f, ok := toFloat(node.Config["seconds"]); ok && f > 0 {
		secs = int64(f)
	}
	if existing == nil && e.run.NextRunAt == nil {
		next := time.Now().Add(time.Duration(secs) * time.Second)
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, &next); err != nil {
			return "", true, err
		}
		return "", true, nil
	}
	if e.run.NextRunAt != nil && time.Now().Before(*e.run.NextRunAt) {
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, e.run.NextRunAt); err != nil {
			return "", true, err
		}
		return "", true, nil
	}
	e.succeedNode(node, map[string]any{"seconds": secs})
	return e.nextKey(node), false, nil
}

func (e *workflowExecutor) nextKey(node domain.WorkflowNodeDef) string {
	nexts := e.adj[node.Key]
	if len(nexts) == 0 {
		return ""
	}
	return nexts[0]
}

func (e *workflowExecutor) executeApproval(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (string, bool, error) {
	ws := e.run.WorkspaceID
	if existing == nil || existing.ApprovalID == "" {
		summary := configString(node.Config, "summary")
		if strings.TrimSpace(summary) == "" {
			summary = fmt.Sprintf("Persetujuan langkah workflow %s", node.Key)
		}
		expiresAt := time.Now().Add(approvalTTL)
		appr := &domain.Approval{
			ID: uuid.New(), WorkspaceID: ws, ResourceType: domain.ApprovalResourceWorkflowRun,
			ResourceID: e.run.ID, ActionSummary: summary, RiskLevel: domain.RiskHigh,
			Status: domain.ApprovalPending, ExpiresAt: &expiresAt,
		}
		if err := e.u.approvals.CreateApproval(ctx, appr); err != nil {
			return "", true, e.failNode(ctx, node, "approval_create_failed")
		}
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "waiting", ApprovalID: appr.ID.String(),
		})
		if err := e.persist(ctx, domain.WorkflowRunWaitingApproval, &node.Key, nil); err != nil {
			return "", true, err
		}
		return "", true, nil
	}
	appr, err := e.u.approvals.GetApproval(ctx, ws, mustUUID(existing.ApprovalID))
	if err != nil {
		return "", true, e.failNode(ctx, node, "approval_unavailable")
	}
	switch appr.Status {
	case domain.ApprovalApproved:
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "succeeded", ApprovalID: existing.ApprovalID,
		})
		return e.nextKey(node), false, nil
	case domain.ApprovalPending:
		if err := e.persist(ctx, domain.WorkflowRunWaitingApproval, &node.Key, nil); err != nil {
			return "", true, err
		}
		return "", true, nil
	default:
		if err := e.failNode(ctx, node, "approval_rejected"); err != nil {
			return "", true, err
		}
		return "", true, nil
	}
}

func mustUUID(s string) uuid.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func (e *workflowExecutor) previousOutputsNote() string {
	var parts []string
	for _, r := range e.results {
		if r.Status != "succeeded" {
			continue
		}
		if summary, _ := r.Output["summary"].(string); strings.TrimSpace(summary) != "" {
			parts = append(parts, fmt.Sprintf("[%s] %s", r.NodeKey, truncateRunes(summary, workflowStaleNoteMaxRunes)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "\n\nHasil langkah sebelumnya:\n" + strings.Join(parts, "\n")
}

func (e *workflowExecutor) taskRunOutput(ctx context.Context, taskRun *domain.TaskRun) string {
	if taskRun.ResultSummary != nil && strings.TrimSpace(*taskRun.ResultSummary) != "" {
		return truncateRunes(*taskRun.ResultSummary, workflowStaleNoteMaxRunes)
	}
	events, err := e.u.runtime.ListRunEvents(ctx, taskRun.WorkspaceID, taskRun.ID)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, ev := range events {
		if ev.EventType != "token" {
			continue
		}
		if text, ok := ev.Payload["text"].(string); ok {
			sb.WriteString(text)
		}
	}
	return truncateRunes(sb.String(), workflowStaleNoteMaxRunes)
}

func (e *workflowExecutor) executeAgentTask(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (string, bool, error) {
	ws := e.run.WorkspaceID
	var taskRunID uuid.UUID
	if existing != nil && existing.TaskRunID != "" {
		taskRunID = mustUUID(existing.TaskRunID)
	} else {
		agentID, err := uuid.Parse(configString(node.Config, "agent_id"))
		if err != nil || agentID == uuid.Nil {
			return "", true, e.failNode(ctx, node, "agent_invalid")
		}
		if e.run.CreatedBy == nil {
			return "", true, e.failNode(ctx, node, "workflow_run_creator_missing")
		}
		prompt := configString(node.Config, "prompt") + e.previousOutputsNote()
		if strings.TrimSpace(prompt) == "" {
			return "", true, e.failNode(ctx, node, "agent_prompt_empty")
		}
		workflowID := e.run.ID
		_, taskRun, _, serr := e.u.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: ws, UserID: *e.run.CreatedBy, AgentID: agentID,
			Title:       fmt.Sprintf("Workflow %s — %s", e.run.WorkflowID.String()[:8], node.Key),
			Input:       map[string]any{"prompt": prompt},
			IdempotencyKey: fmt.Sprintf("wf:%s:%s", e.run.ID.String(), node.Key),
			WorkflowRunID:  &workflowID,
		})
		if serr != nil || taskRun == nil {
			return "", true, e.failNode(ctx, node, "agent_submit_failed")
		}
		taskRunID = taskRun.ID
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "running", TaskRunID: taskRunID.String(),
		})
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, nil); err != nil {
			return "", true, err
		}
	}

	deadline := time.Now().Add(workflowAgentNodeTimeout)
	for {
		if e.isCancelled(ctx) {
			if e.run.CreatedBy != nil {
				_, _ = e.u.CancelRun(ctx, ws, *e.run.CreatedBy, taskRunID)
			}
			return "", true, nil
		}
		tr, err := e.u.runtime.GetRun(ctx, ws, taskRunID)
		if err != nil {
			return "", true, e.failNode(ctx, node, "agent_run_unavailable")
		}
		if tr.Status.IsTerminal() {
			if tr.Status == domain.RunSucceeded {
				e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
					NodeKey: node.Key, NodeType: node.Type, Status: "succeeded", TaskRunID: taskRunID.String(),
					Output: map[string]any{"summary": e.taskRunOutput(ctx, tr), "task_run_id": taskRunID.String()},
				})
				return e.nextKey(node), false, nil
			}
			code := "agent_run_failed"
			if tr.ErrorCode != nil && *tr.ErrorCode != "" {
				code = *tr.ErrorCode
			}
			return "", true, e.failNode(ctx, node, code)
		}
		if time.Now().After(deadline) {
			// Leave the task run untouched; the node fails so an
			// operator can retry the workflow run from this node.
			return "", true, e.failNode(ctx, node, "agent_run_timeout")
		}
		select {
		case <-ctx.Done():
			return "", true, ctx.Err()
		case <-time.After(workflowAgentPollEvery):
		}
	}
}
