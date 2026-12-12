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
	workflowPromptNoteMax     = 8000
	workflowWorkerParallel    = 4
)

// RunWorkflowWorker polls for claimable workflow runs until ctx is
// cancelled. Each claimed run executes in its own goroutine (bounded)
// so one long agent_task poll cannot starve the queue.
func (u *RuntimeUseCase) RunWorkflowWorker(ctx context.Context, owner string, poll time.Duration) {
	sem := make(chan struct{}, workflowWorkerParallel)
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		case <-time.After(poll):
			continue
		}
		run, claimed, err := u.claimWorkflowRun(ctx)
		if err != nil {
			<-sem
			if ctx.Err() == nil && u.log != nil {
				u.log.Error("workflow claim failed", "err", err)
			}
			continue
		}
		if !claimed {
			<-sem
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
			continue
		}
		go func(run *domain.WorkflowRun) {
			defer func() {
				<-sem
				if rec := recover(); rec != nil && u.log != nil {
					u.log.Error("workflow execution panic", "workflow_run_id", run.ID, "recover", rec)
				}
			}()
			if err := u.executeWorkflowRun(ctx, owner, run); err != nil && ctx.Err() == nil && u.log != nil {
				u.log.Error("workflow execution failed", "workflow_run_id", run.ID, "err", err)
			}
		}(run)
	}
}

func (u *RuntimeUseCase) claimWorkflowRun(ctx context.Context) (*domain.WorkflowRun, bool, error) {
	repo, err := u.wfRepo()
	if err != nil {
		return nil, false, err
	}
	run, err := repo.ClaimNextWorkflowRun(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return run, true, nil
}

// ProcessNextWorkflowRun claims and executes at most one workflow run
// synchronously. Runtime tests use it to drive the engine deterministically.
func (u *RuntimeUseCase) ProcessNextWorkflowRun(ctx context.Context, owner string) (processed bool, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			processed = true
			err = fmt.Errorf("workflow execution panic: %v", rec)
		}
	}()
	run, claimed, err := u.claimWorkflowRun(ctx)
	if err != nil || !claimed {
		return claimed, err
	}
	return true, u.executeWorkflowRun(ctx, owner, run)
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
	u         *RuntimeUseCase
	owner     string
	repo      ports.WorkflowRepository
	run       *domain.WorkflowRun
	def       domain.WorkflowDefinition
	byKey     map[string]domain.WorkflowNodeDef
	preds     map[string][]domain.WorkflowEdgeDef
	order     []string
	results   []domain.WorkflowNodeResult
	discard   map[string]domain.WorkflowNodeResult
}

func (e *workflowExecutor) persist(ctx context.Context, status domain.WorkflowRunStatus, current *string, nextAt *time.Time) error {
	if e.results == nil {
		e.results = []domain.WorkflowNodeResult{}
	}
	return e.repo.UpdateWorkflowRunState(ctx, e.run.WorkspaceID, e.run.ID, status, current, e.results, nextAt, e.run.Attempt)
}

func (e *workflowExecutor) isCancelled(ctx context.Context) bool {
	fresh, err := e.repo.GetWorkflowRun(ctx, e.run.WorkspaceID, e.run.ID)
	return err == nil && fresh.Status == domain.WorkflowRunCancelled
}

func (e *workflowExecutor) workflowInactive(ctx context.Context) bool {
	wf, err := e.repo.GetWorkflowAny(ctx, e.run.WorkspaceID, e.run.WorkflowID)
	if err != nil {
		return true
	}
	return wf.Status == domain.WorkflowPaused || wf.Status == domain.WorkflowArchived || wf.ArchivedAt != nil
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

// edgeState reports how one incoming edge resolved: "success" when the
// source succeeded and (for condition sources) chose this target,
// "skipped" when the source was skipped or a condition chose another
// target, and "pending" otherwise.
func (e *workflowExecutor) edgeState(edge domain.WorkflowEdgeDef) string {
	src := findNodeResult(e.results, edge.Source)
	if src == nil {
		return "pending"
	}
	switch src.Status {
	case "skipped":
		return "skipped"
	case "succeeded":
		if e.byKey[edge.Source].Type == string(domain.WorkflowNodeCondition) {
			chosen, _ := src.Output["chosen_target"].(string)
			if chosen != edge.Target {
				return "skipped"
			}
		}
		return "success"
	default:
		return "pending"
	}
}

// readyNode returns the next node to execute in definition order, or
// marks a node skipped when every predecessor edge resolved skipped.
// It returns "" when no node is ready and none can be skipped.
func (e *workflowExecutor) readyNode() string {
	for _, key := range e.order {
		node := e.byKey[key]
		if res := findNodeResult(e.results, key); res != nil && (res.Status == "succeeded" || res.Status == "skipped") {
			continue
		}
		preds := e.preds[key]
		if len(preds) == 0 {
			if node.Type == string(domain.WorkflowNodeStart) {
				return key
			}
			continue
		}
		allResolved, anySuccess := true, false
		for _, p := range preds {
			switch e.edgeState(p) {
			case "success":
				anySuccess = true
			case "skipped":
			default:
				allResolved = false
			}
		}
		if !allResolved {
			continue
		}
		if !anySuccess {
			e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
				NodeKey: key, NodeType: node.Type, Status: "skipped",
			})
			continue
		}
		return key
	}
	return ""
}

func (u *RuntimeUseCase) executeWorkflowRun(ctx context.Context, owner string, run *domain.WorkflowRun) error {
	ctx = WithTraceID(ctx, run.TraceID.String())
	repo, err := u.wfRepo()
	if err != nil {
		return err
	}
	ws := run.WorkspaceID
	if run.Attempt > workflowMaxAttempts {
		return repo.UpdateWorkflowRunState(ctx, ws, run.ID, domain.WorkflowRunFailed, run.CurrentNodeKey, run.NodeResults, nil, run.Attempt)
	}
	version, err := repo.GetWorkflowVersion(ctx, ws, run.VersionID)
	if errors.Is(err, domain.ErrNotFound) {
		_ = repo.UpdateWorkflowRunState(ctx, ws, run.ID, domain.WorkflowRunFailed, run.CurrentNodeKey, run.NodeResults, nil, run.Attempt)
		return nil
	}
	if err != nil {
		// Transient load failure: leave the run running for reclaim.
		return err
	}
	def := version.Definition
	byKey := make(map[string]domain.WorkflowNodeDef, len(def.Nodes))
	preds := make(map[string][]domain.WorkflowEdgeDef, len(def.Nodes))
	order := make([]string, 0, len(def.Nodes))
	for _, n := range def.Nodes {
		if _, dup := byKey[n.Key]; dup {
			continue
		}
		byKey[n.Key] = n
		order = append(order, n.Key)
	}
	for _, edge := range def.Edges {
		preds[edge.Target] = append(preds[edge.Target], edge)
	}
	ex := &workflowExecutor{
		u: u, owner: owner, repo: repo, run: run, def: def, byKey: byKey,
		preds: preds, order: order, results: run.NodeResults,
		discard: map[string]domain.WorkflowNodeResult{},
	}
	if ex.results == nil {
		ex.results = []domain.WorkflowNodeResult{}
	}
	maxIter := len(def.Nodes)*2 + 10
	for iter := 0; iter < maxIter; iter++ {
		if ex.isCancelled(ctx) || ex.workflowInactive(ctx) {
			return nil
		}
		key := ex.readyNode()
		if key == "" {
			return ex.persist(ctx, domain.WorkflowRunFailed, run.CurrentNodeKey, nil)
		}
		node := byKey[key]
		parked, err := ex.executeNode(ctx, node)
		if err != nil {
			return err
		}
		if parked {
			return nil
		}
		if err := ex.persist(ctx, domain.WorkflowRunRunning, &node.Key, ex.run.NextRunAt); err != nil {
			return err
		}
	}
	last := run.CurrentNodeKey
	if last == nil {
		empty := ""
		last = &empty
	}
	return ex.persist(ctx, domain.WorkflowRunFailed, last, nil)
}

// executeNode runs one ready node. parked=true means execution parked
// (delay wake, approval wait) or terminated (end/failure persisted).
func (e *workflowExecutor) executeNode(ctx context.Context, node domain.WorkflowNodeDef) (bool, error) {
	existing := findNodeResult(e.results, node.Key)
	if existing != nil && existing.Status == "failed" {
		e.discard[node.Key] = *existing
		filtered := make([]domain.WorkflowNodeResult, 0, len(e.results))
		for _, r := range e.results {
			if r.NodeKey != node.Key {
				filtered = append(filtered, r)
			}
		}
		e.results = filtered
		existing = nil
	}
	switch domain.WorkflowNodeType(node.Type) {
	case domain.WorkflowNodeStart:
		e.succeedNode(node, map[string]any{})
		return false, nil
	case domain.WorkflowNodeEnd:
		e.succeedNode(node, map[string]any{})
		if err := e.persist(ctx, domain.WorkflowRunSucceeded, &node.Key, nil); err != nil {
			return true, err
		}
		if e.u.audit != nil {
			e.u.audit.Record(ctx, &ports.AuditEvent{
				WorkspaceID: &e.run.WorkspaceID, ActorType: "service", ActorID: e.owner,
				Action: "workflow.run_succeeded", ResourceType: "workflow_run", ResourceID: e.run.ID.String(),
				Result: "success", TraceID: e.run.TraceID.String(),
			})
		}
		return true, nil
	case domain.WorkflowNodeDelay:
		return e.executeDelay(ctx, node, existing)
	case domain.WorkflowNodeApproval:
		return e.executeApproval(ctx, node, existing)
	case domain.WorkflowNodeAgentTask:
		return e.executeAgentTask(ctx, node, existing)
	case domain.WorkflowNodeMCPTool:
		return e.executeMCPTool(ctx, node)
	case domain.WorkflowNodeNotify:
		e.succeedNode(node, map[string]any{"message": configString(node.Config, "message")})
		return false, nil
	case domain.WorkflowNodeTransform:
		e.succeedNode(node, map[string]any{"note": configString(node.Config, "note")})
		return false, nil
	case domain.WorkflowNodeCondition:
		return e.executeCondition(ctx, node)
	default:
		return true, e.failNode(ctx, node, "unsupported_node_type")
	}
}

func configString(cfg map[string]any, key string) string {
	if s, ok := cfg[key].(string); ok {
		return s
	}
	return ""
}

func (e *workflowExecutor) executeDelay(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (bool, error) {
	secs := int64(0)
	if f, ok := toFloat(node.Config["seconds"]); ok && f > 0 {
		secs = int64(f)
	}
	if existing == nil && e.run.NextRunAt == nil {
		next := time.Now().Add(time.Duration(secs) * time.Second)
		e.run.NextRunAt = &next
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, &next); err != nil {
			return true, err
		}
		return true, nil
	}
	if e.run.NextRunAt != nil && time.Now().Before(*e.run.NextRunAt) {
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, e.run.NextRunAt); err != nil {
			return true, err
		}
		return true, nil
	}
	e.run.NextRunAt = nil
	e.succeedNode(node, map[string]any{"seconds": secs})
	return false, nil
}

func (e *workflowExecutor) executeApproval(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (bool, error) {
	ws := e.run.WorkspaceID
	if e.u.approvals == nil {
		return true, e.failNode(ctx, node, "approval_unavailable")
	}
	if existing == nil || existing.ApprovalID == "" {
		// Adopt a pending approval for this run left by a crashed
		// pass instead of minting a duplicate orphan.
		if latest, lerr := e.u.approvals.GetApprovalByResource(ctx, ws, domain.ApprovalResourceWorkflowRun, e.run.ID); lerr == nil && latest.Status == domain.ApprovalPending {
			e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
				NodeKey: node.Key, NodeType: node.Type, Status: "waiting", ApprovalID: latest.ID.String(),
			})
			if err := e.persist(ctx, domain.WorkflowRunWaitingApproval, &node.Key, nil); err != nil {
				return true, err
			}
			return true, nil
		}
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
			return true, e.failNode(ctx, node, "approval_create_failed")
		}
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "waiting", ApprovalID: appr.ID.String(),
		})
		if err := e.persist(ctx, domain.WorkflowRunWaitingApproval, &node.Key, nil); err != nil {
			return true, err
		}
		return true, nil
	}
	apprID, perr := uuid.Parse(existing.ApprovalID)
	if perr != nil || apprID == uuid.Nil {
		return true, e.failNode(ctx, node, "approval_unavailable")
	}
	appr, err := e.u.approvals.GetApproval(ctx, ws, apprID)
	if err != nil {
		return true, e.failNode(ctx, node, "approval_unavailable")
	}
	if appr.Status == domain.ApprovalPending && appr.ExpiresAt != nil && time.Now().After(*appr.ExpiresAt) {
		updated, exerr := e.u.expireApprovalIfNeeded(ctx, appr)
		if exerr == nil && updated != nil {
			appr = updated
		}
		if e.isCancelled(ctx) {
			return true, nil
		}
	}
	switch appr.Status {
	case domain.ApprovalApproved:
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "succeeded", ApprovalID: existing.ApprovalID,
		})
		return false, nil
	case domain.ApprovalPending:
		if err := e.persist(ctx, domain.WorkflowRunWaitingApproval, &node.Key, nil); err != nil {
			return true, err
		}
		return true, nil
	case domain.ApprovalExpired:
		return true, e.failNode(ctx, node, "approval_expired")
	default:
		return true, e.failNode(ctx, node, "approval_rejected")
	}
}

// conditionContext merges outputs of succeeded nodes in result order.
func (e *workflowExecutor) conditionContext() map[string]any {
	ctxMap := map[string]any{}
	for _, r := range e.results {
		if r.Status != "succeeded" {
			continue
		}
		for k, v := range r.Output {
			ctxMap[k] = v
		}
		ctxMap[r.NodeKey] = r.Output
	}
	return ctxMap
}

func evalConditionExpr(expr string, ctxMap map[string]any) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "default" || expr == "true" {
		return true
	}
	for _, op := range []string{"==", "!=", ">=", "<=", ">", "<"} {
		idx := strings.Index(expr, op)
		if idx < 0 {
			continue
		}
		field := strings.TrimSpace(expr[:idx])
		raw := strings.TrimSpace(expr[idx+len(op):])
		return compareConditionValue(ctxMap[field], op, raw)
	}
	if strings.HasSuffix(expr, " exists") {
		field := strings.TrimSpace(strings.TrimSuffix(expr, " exists"))
		_, ok := ctxMap[field]
		return ok
	}
	return false
}

func compareConditionValue(actual any, op, raw string) bool {
	if af, ok := toFloat(actual); ok {
		if rf, ferr := parseConditionNumber(raw); ferr == nil {
			switch op {
			case "==":
				return af == rf
			case "!=":
				return af != rf
			case ">=":
				return af >= rf
			case "<=":
				return af <= rf
			case ">":
				return af > rf
			case "<":
				return af < rf
			}
		}
	}
	as := fmt.Sprint(actual)
	switch op {
	case "==":
		return as == raw
	case "!=":
		return as != raw
	}
	return false
}

func parseConditionNumber(s string) (float64, error) {
	var f float64
	_, err := fmt.Sscanf(s, "%g", &f)
	return f, err
}

func (e *workflowExecutor) executeCondition(ctx context.Context, node domain.WorkflowNodeDef) (bool, error) {
	ctxMap := e.conditionContext()
	var fallback string
	chosen := ""
	for _, edge := range e.def.Edges {
		if edge.Source != node.Key {
			continue
		}
		cond := strings.TrimSpace(edge.Condition)
		if cond == "" || cond == "default" {
			if fallback == "" {
				fallback = edge.Target
			}
			continue
		}
		if evalConditionExpr(cond, ctxMap) {
			chosen = edge.Target
			break
		}
	}
	if chosen == "" {
		chosen = fallback
	}
	if chosen == "" {
		return true, e.failNode(ctx, node, "condition_no_match")
	}
	e.succeedNode(node, map[string]any{"chosen_target": chosen})
	return false, nil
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
	joined := strings.Join(parts, "\n")
	if len([]rune(joined)) > workflowPromptNoteMax {
		runes := []rune(joined)
		joined = string(runes[len(runes)-workflowPromptNoteMax:])
	}
	return "\n\nHasil langkah sebelumnya:\n" + joined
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

func (e *workflowExecutor) executeAgentTask(ctx context.Context, node domain.WorkflowNodeDef, existing *domain.WorkflowNodeResult) (bool, error) {
	ws := e.run.WorkspaceID
	if e.u.runtime == nil {
		return true, e.failNode(ctx, node, "agent_unavailable")
	}
	var taskRunID uuid.UUID
	if existing != nil && existing.TaskRunID != "" {
		taskRunID = mustUUID(existing.TaskRunID)
	} else {
		agentID, err := uuid.Parse(configString(node.Config, "agent_id"))
		if err != nil || agentID == uuid.Nil {
			return true, e.failNode(ctx, node, "agent_invalid")
		}
		if e.run.CreatedBy == nil {
			return true, e.failNode(ctx, node, "workflow_run_creator_missing")
		}
		prompt := configString(node.Config, "prompt") + e.previousOutputsNote()
		if strings.TrimSpace(prompt) == "" {
			return true, e.failNode(ctx, node, "agent_prompt_empty")
		}
		// A retry after a failed task must not replay the failed run
		// through the idempotency key; suffix with the discarded
		// task run id when one exists.
		keySuffix := "new"
		if discarded, ok := e.discard[node.Key]; ok && discarded.TaskRunID != "" {
			keySuffix = discarded.TaskRunID
		}
		workflowID := e.run.ID
		_, taskRun, _, serr := e.u.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: ws, UserID: *e.run.CreatedBy, AgentID: agentID,
			Title:          fmt.Sprintf("Workflow %s — %s", e.run.WorkflowID.String()[:8], node.Key),
			Input:          map[string]any{"prompt": prompt},
			IdempotencyKey: fmt.Sprintf("wf:%s:%s:%s", e.run.ID.String(), node.Key, keySuffix),
			WorkflowRunID:  &workflowID,
		})
		if serr != nil || taskRun == nil {
			return true, e.failNode(ctx, node, "agent_submit_failed")
		}
		taskRunID = taskRun.ID
		e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
			NodeKey: node.Key, NodeType: node.Type, Status: "running", TaskRunID: taskRunID.String(),
		})
		if err := e.persist(ctx, domain.WorkflowRunRunning, &node.Key, nil); err != nil {
			return true, err
		}
	}

	deadline := time.Now().Add(workflowAgentNodeTimeout)
	lastBeat := time.Now()
	consecutiveErrs := 0
	var cancelGrace *time.Time
	for {
		if e.isCancelled(ctx) {
			if cancelGrace == nil {
				if e.run.CreatedBy != nil {
					if _, cerr := e.u.CancelRun(ctx, ws, *e.run.CreatedBy, taskRunID); cerr != nil && e.u.log != nil {
						e.u.log.Error("cancel agent task for cancelled workflow failed", "workflow_run_id", e.run.ID, "task_run_id", taskRunID, "err", cerr)
					}
				}
				grace := time.Now().Add(10 * time.Second)
				cancelGrace = &grace
			}
			if time.Now().After(*cancelGrace) {
				return true, nil
			}
		}
		tr, err := e.u.runtime.GetRun(ctx, ws, taskRunID)
		if err != nil {
			consecutiveErrs++
			if consecutiveErrs >= 5 {
				return true, e.failNode(ctx, node, "agent_run_unavailable")
			}
			select {
			case <-ctx.Done():
				return true, ctx.Err()
			case <-time.After(workflowAgentPollEvery):
			}
			continue
		}
		consecutiveErrs = 0
		if tr.Status.IsTerminal() {
			if cancelGrace != nil {
				return true, nil
			}
			if tr.Status == domain.RunSucceeded {
				e.results = upsertNodeResult(e.results, domain.WorkflowNodeResult{
					NodeKey: node.Key, NodeType: node.Type, Status: "succeeded", TaskRunID: taskRunID.String(),
					Output: map[string]any{"summary": e.taskRunOutput(ctx, tr), "task_run_id": taskRunID.String()},
				})
				return false, nil
			}
			code := "agent_run_failed"
			if tr.ErrorCode != nil && *tr.ErrorCode != "" {
				code = *tr.ErrorCode
			}
			return true, e.failNode(ctx, node, code)
		}
		if time.Now().After(deadline) {
			return true, e.failNode(ctx, node, "agent_run_timeout")
		}
		if time.Since(lastBeat) >= time.Minute {
			_ = e.repo.HeartbeatWorkflowRun(ctx, ws, e.run.ID, e.run.Attempt)
			lastBeat = time.Now()
		}
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-time.After(workflowAgentPollEvery):
		}
	}
}

func mustUUID(s string) uuid.UUID {
	id, _ := uuid.Parse(s)
	return id
}

// executeMCPTool runs one catalog tool directly through the MCP client
// with the same checks as the gateway/TestMCPTool path: enabled tool
// and server, input schema validation, egress, redaction, output cap
// and schema validation, with a durable invocation record.
func (e *workflowExecutor) executeMCPTool(ctx context.Context, node domain.WorkflowNodeDef) (bool, error) {
	ws := e.run.WorkspaceID
	if e.u.mcpClient == nil || e.u.tools == nil {
		return true, e.failNode(ctx, node, "mcp_client_unavailable")
	}
	toolID, err := uuid.Parse(configString(node.Config, "tool_id"))
	if err != nil || toolID == uuid.Nil {
		return true, e.failNode(ctx, node, "tool_invalid")
	}
	tool, terr := e.u.tools.GetMCPTool(ctx, ws, toolID)
	if terr != nil {
		return true, e.failNode(ctx, node, "tool_unknown")
	}
	if !tool.Enabled {
		return true, e.failNode(ctx, node, "tool_disabled")
	}
	server, serr := e.u.tools.GetMCPServer(ctx, ws, tool.ServerID)
	if serr != nil {
		return true, e.failNode(ctx, node, "tool_server_unknown")
	}
	if server.ArchivedAt != nil {
		return true, e.failNode(ctx, node, "tool_server_archived")
	}
	if server.Status == domain.MCPServerDisabled {
		return true, e.failNode(ctx, node, "tool_server_disabled")
	}
	args := map[string]any{}
	if raw, ok := node.Config["arguments"].(map[string]any); ok {
		args = raw
	} else if raw, ok := node.Config["input"].(map[string]any); ok {
		args = raw
	}
	if ferrs := ValidateToolArguments(args, tool.InputSchema); len(ferrs) > 0 {
		return true, e.failNode(ctx, node, "schema_invalid")
	}
	allowPrivate := false
	if v, ok := server.EgressPolicy["allow_local"].(bool); ok && v {
		allowPrivate = true
	}
	if egressBlockedForServer(server, allowPrivate, args) {
		return true, e.failNode(ctx, node, "egress_blocked")
	}
	target, terr := e.u.mcpTargetFor(ctx, server)
	if terr != nil {
		return true, e.failNode(ctx, node, "mcp_config_error")
	}
	inv := &domain.ToolInvocation{
		ID:            uuid.New(),
		WorkspaceID:   ws,
		ToolID:        &tool.ID,
		ToolName:      tool.ToolName,
		ToolCallID:    fmt.Sprintf("wf:%s:%s", e.run.ID.String(), node.Key),
		Status:        domain.InvocationRunning,
		InputRedacted: redactMap(args),
		TraceID:       e.run.TraceID,
	}
	if cerr := e.u.tools.CreateToolInvocation(ctx, inv); cerr != nil {
		return true, e.failNode(ctx, node, "tool_invocation_failed")
	}
	started := time.Now()
	duration := func() *int64 {
		ms := time.Since(started).Milliseconds()
		return &ms
	}
	finish := func(status domain.ToolInvocationStatus, output map[string]any, code string) {
		var codePtr *string
		if code != "" {
			codePtr = &code
		}
		_ = e.u.tools.UpdateInvocation(ctx, ws, inv.ID, status, output, codePtr, nil, nil, duration())
	}
	out, callErr := e.u.mcpClient.CallTool(ctx, target, tool.ToolName, args)
	if callErr != nil {
		code := "tool_error"
		status := domain.InvocationFailed
		if errors.Is(callErr, context.DeadlineExceeded) || errors.Is(callErr, ports.ErrMCPTimeout) {
			code = "tool_timeout"
			status = domain.InvocationTimedOut
		}
		finish(status, nil, code)
		return true, e.failNode(ctx, node, code)
	}
	if len(tool.OutputSchema) > 0 {
		if ferrs := ValidateToolArguments(out, tool.OutputSchema); len(ferrs) > 0 {
			finish(domain.InvocationFailed, nil, "output_invalid")
			return true, e.failNode(ctx, node, "output_invalid")
		}
	}
	redacted := capToolOutput(redactMap(out), defaultMaxToolOutputBytes)
	finish(domain.InvocationSucceeded, redacted, "")
	e.succeedNode(node, map[string]any{"invocation_id": inv.ID.String(), "output": redacted})
	return false, nil
}
