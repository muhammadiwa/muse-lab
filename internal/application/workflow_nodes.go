package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Condition, MCP, and adapter node execution for the workflow engine.
// Condition nodes evaluate an expression over a previous step's result
// or status and record branch_result; with a loop target they repeat
// the loop body (QA loop) until the condition holds or the iteration
// cap is reached. MCP/adapter nodes call a registered MCP tool through
// the runtime gateway policy; high/critical tools park on a human
// approval first, exactly like agent tool calls.

// evaluateCondition applies the configured operator to the source step.
func evaluateCondition(step *domain.WorkflowRunStep, steps []domain.WorkflowRunStep) (bool, string) {
	return evaluateConditionWithInput(step, steps, nil)
}

func evaluateConditionWithInput(step *domain.WorkflowRunStep, steps []domain.WorkflowRunStep, input map[string]any) (bool, string) {
	sourceKey := configString(step.Config, "source_step")
	operator := configString(step.Config, "operator")
	// The comparison value may itself be an expression template
	// ({{input}}, {{step.<key>.result.field}}, ...).
	value := renderExpressionTemplate(configString(step.Config, "value"), input, steps, step.StepKey)
	var source *domain.WorkflowRunStep
	for i := range steps {
		if steps[i].StepKey == sourceKey {
			source = &steps[i]
			break
		}
	}
	if source == nil {
		return false, fmt.Sprintf("Kondisi salah: step sumber %q tidak ditemukan.", sourceKey)
	}
	result := ""
	if source.ResultSummary != nil {
		result = *source.ResultSummary
	}
	var outcome bool
	switch operator {
	case "contains":
		outcome = strings.Contains(strings.ToLower(result), strings.ToLower(value))
	case "not_contains":
		outcome = !strings.Contains(strings.ToLower(result), strings.ToLower(value))
	case "equals":
		outcome = strings.TrimSpace(result) == value
	case "not_equals":
		outcome = strings.TrimSpace(result) != value
	case "status_equals":
		outcome = string(source.Status) == strings.ToLower(value)
	case "exists":
		outcome = strings.TrimSpace(result) != ""
	case "greater_than", "less_than":
		got, gerr := strconv.ParseFloat(strings.TrimSpace(result), 64)
		want, werr := strconv.ParseFloat(value, 64)
		if gerr != nil || werr != nil {
			return false, fmt.Sprintf("Kondisi salah: hasil step %q (%q) atau nilai %q bukan angka.",
				source.Name, strings.TrimSpace(result), value)
		}
		if operator == "greater_than" {
			outcome = got > want
		} else {
			outcome = got < want
		}
	default:
		return false, fmt.Sprintf("Kondisi salah: operator %q tidak dikenal.", operator)
	}
	label := "salah"
	if outcome {
		label = "benar"
	}
	return outcome, fmt.Sprintf("Kondisi %s: hasil step %q %s %q.",
		label, source.Name, operator, value)
}

// submitConditionStep evaluates a condition node inline. When the
// outcome is false and a QA loop target is configured with iterations
// left, the loop body (target plus steps between target and this
// condition) resets to pending and the condition itself re-arms; the
// branch decision is only recorded once the loop ends.
func (u *OpsUseCase) submitConditionStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (bool, string, error) {
	attempt := step.Attempt + 1
	outcome, message := evaluateConditionWithInput(step, run.Steps, run.Input)
	loopTarget := configString(step.Config, "loop_target")
	maxIterations := configInt(step.Config, "max_iterations")
	if !outcome && loopTarget != "" && step.Iteration < maxIterations {
		// Reset the loop body: the target and every succeeded step that
		// depends (transitively) on it while this condition depends on
		// it. Attempt counters restart; iteration distinguishes the
		// idempotency keys of repeated agent submissions.
		byKey := make(map[string]*domain.WorkflowRunStep, len(run.Steps))
		for i := range run.Steps {
			byKey[run.Steps[i].StepKey] = &run.Steps[i]
		}
		dependsOn := func(key, ancestor string) bool {
			seen := map[string]bool{}
			var walk func(k string) bool
			walk = func(k string) bool {
				st := byKey[k]
				if st == nil || seen[k] {
					return false
				}
				seen[k] = true
				for _, dep := range st.DependsOn {
					if dep == ancestor || walk(dep) {
						return true
					}
				}
				return false
			}
			return walk(key)
		}
		nextIteration := step.Iteration + 1
		for i := range run.Steps {
			body := &run.Steps[i]
			if body.StepKey == step.StepKey || body.Status != domain.WorkflowStepSucceeded {
				continue
			}
			if body.StepKey != loopTarget &&
				!(dependsOn(body.StepKey, loopTarget) && dependsOn(step.StepKey, body.StepKey)) {
				continue
			}
			iter := body.Iteration + 1
			if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, body.ID, ports.WorkflowRunStepUpdate{
				Status: domain.WorkflowStepPending, ResetForLoop: true, Iteration: &iter,
			}); err != nil {
				return false, "", err
			}
		}
		note := fmt.Sprintf("%s QA loop: mengulang step %q (iterasi %d dari maks %d).",
			message, loopTarget, nextIteration, maxIterations)
		if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepPending, Attempt: &attempt,
			Iteration: &nextIteration, ResultSummary: &note, ClearTask: true,
		}); err != nil {
			return false, "", err
		}
		return false, "", nil
	}
	if !outcome && loopTarget != "" && maxIterations > 0 {
		message += fmt.Sprintf(" QA loop berhenti: maks %d iterasi tercapai, lanjut dengan cabang salah.", maxIterations)
	}
	if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
		Status: domain.WorkflowStepSucceeded, Attempt: &attempt,
		BranchResult: &outcome, ResultSummary: &message,
		MarkStarted: true, MarkFinished: true, ClearNextAttempt: true,
	}); err != nil {
		return false, "", err
	}
	return false, "", nil
}

// mcpNodeTarget extracts server/tool/arguments for an mcp or adapter
// node, rendering argument templates against previous step results.
// Adapter payloads additionally carry the target platform.
func mcpNodeTarget(run *domain.WorkflowRun, step *domain.WorkflowRunStep) (serverRef, toolName string, arguments map[string]any) {
	serverRef = configString(step.Config, "server_id")
	if serverRef == "" {
		serverRef = configString(step.Config, "server_name")
	}
	toolName = configString(step.Config, "tool_name")
	rawArgs := configMap(step.Config, "arguments")
	if step.Kind == domain.WorkflowStepAdapter {
		rawArgs = configMap(step.Config, "payload_mapping")
	}
	arguments = map[string]any{}
	for k, v := range rawArgs {
		if text, ok := v.(string); ok {
			arguments[k] = renderStepPrompt(text, run.Input, run.Steps, step.StepKey)
		} else {
			arguments[k] = v
		}
	}
	if step.Kind == domain.WorkflowStepAdapter {
		if _, exists := arguments["platform"]; !exists {
			arguments["platform"] = configString(step.Config, "platform")
		}
	}
	return serverRef, toolName, arguments
}

// executeMCPNodeStep runs the tool call now (approved=true only after a
// human decided the parked approval) and records the step outcome.
func (u *OpsUseCase) executeMCPNodeStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep, attempt int, approved bool) (bool, string, error) {
	serverRef, toolName, arguments := mcpNodeTarget(run, step)
	output, code, message := u.runtime.ExecuteWorkflowMCPTool(
		ctx, run.WorkspaceID, step.ID, step.AgentID, serverRef, toolName, arguments, approved)
	step.Attempt = attempt
	if code != "" {
		fail, ferr := u.failStepMsg(ctx, run, step, code, message)
		return fail, code, ferr
	}
	result := workflowMCPResultText(output)
	if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
		Status: domain.WorkflowStepSucceeded, Attempt: &attempt,
		ResultSummary: &result, MarkStarted: true, MarkFinished: true,
		ClearNextAttempt: true,
	}); err != nil {
		return false, "", err
	}
	return false, "", nil
}

// submitMCPNodeStep starts an mcp/adapter node: high/critical tools
// park on a human approval; everything else executes inline (and
// fails honestly when the target server/tool is not registered).
func (u *OpsUseCase) submitMCPNodeStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (bool, string, error) {
	attempt := step.Attempt + 1
	serverRef, toolName, _ := mcpNodeTarget(run, step)
	res := u.runtime.ResolveWorkflowMCPToolForAgent(ctx, run.WorkspaceID, step.AgentID, serverRef, toolName)
	if res.Code == "" && WorkflowMCPNeedsApproval(res) {
		appr := &domain.Approval{
			ID: uuid.New(), WorkspaceID: run.WorkspaceID,
			ResourceType: domain.ApprovalResourceWorkflowRun, ResourceID: run.ID,
			ActionSummary: fmt.Sprintf("%s · %s: jalankan tool MCP %s di server %s (risiko %s)",
				run.WorkflowName, step.Name, res.Tool.ToolName, res.Server.Name, res.Tool.RiskLevel),
			RiskLevel: res.Tool.RiskLevel, Status: domain.ApprovalPending,
		}
		if err := u.store.CreateApproval(ctx, appr); err != nil {
			step.Attempt = attempt
			fail, ferr := u.failStep(ctx, run, step, "approval_create_failed")
			return fail, "approval_create_failed", ferr
		}
		u.NotifyApprovalPending(ctx, appr)
		if err := u.store.UpdateWorkflowRunStep(ctx, run.WorkspaceID, step.ID, ports.WorkflowRunStepUpdate{
			Status: domain.WorkflowStepRunning, ApprovalID: &appr.ID,
			Attempt: &attempt, MarkStarted: true, ClearNextAttempt: true,
		}); err != nil {
			return false, "", err
		}
		return false, "", nil
	}
	return u.executeMCPNodeStep(ctx, run, step, attempt, false)
}

// harvestMCPNodeStep resolves a parked mcp/adapter node once its
// approval is decided; approved nodes execute immediately.
func (u *OpsUseCase) harvestMCPNodeStep(ctx context.Context, run *domain.WorkflowRun, step *domain.WorkflowRunStep) (bool, bool, string, error) {
	if step.ApprovalID == nil {
		fail, ferr := u.failStep(ctx, run, step, "approval_missing")
		return true, fail, "approval_missing", ferr
	}
	appr, err := u.store.GetApproval(ctx, run.WorkspaceID, *step.ApprovalID)
	if err != nil {
		return false, false, "", err
	}
	switch appr.Status {
	case domain.ApprovalApproved:
		failRun, code, ferr := u.executeMCPNodeStep(ctx, run, step, step.Attempt, true)
		return true, failRun, code, ferr
	case domain.ApprovalRejected, domain.ApprovalExpired, domain.ApprovalCancelled:
		fail, ferr := u.failStepMsg(ctx, run, step, "approval_rejected",
			"Persetujuan manusia ditolak; tool MCP tidak dijalankan.")
		return true, fail, "approval_rejected", ferr
	default:
		if step.TimeoutSeconds > 0 && step.StartedAt != nil &&
			time.Since(*step.StartedAt) > time.Duration(step.TimeoutSeconds)*time.Second {
			// Expire the parked MCP approval with the step so it cannot
			// be decided later (a retry creates a fresh approval).
			u.closeStepApproval(ctx, run, step, domain.ApprovalExpired,
				"Approval kedaluwarsa: step node MCP/adapter timeout menunggu persetujuan.")
			fail, ferr := u.failStep(ctx, run, step, "step_timeout")
			return true, fail, "step_timeout", ferr
		}
		return false, false, "", nil
	}
}
