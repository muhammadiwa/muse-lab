package application

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const (
	runLeaseTTL        = 30 * time.Second
	runHeartbeatEvery  = 10 * time.Second
	runCancelPollEvery = 200 * time.Millisecond
	// runMaxAttempts bounds lease-reclaim executions per run (S302);
	// exceeding it dead-letters the run as failed.
	runMaxAttempts = 3
	// runResultMaxRunes caps the stored result summary.
	runResultMaxRunes = 20000
	// outboxDrainEvery/outboxRetention bound the transactional outbox
	// audit log: pending rows are marked published and terminal rows
	// older than the retention are purged. The work queue is the
	// task_runs claim lease, not the outbox.
	outboxDrainEvery = time.Minute
	outboxRetention  = 7 * 24 * time.Hour
)

// DrainOutboxOnce runs one outbox drain/purge pass.
func (u *RuntimeUseCase) DrainOutboxOnce(ctx context.Context) (published, purged int64, err error) {
	return u.runtime.DrainOutbox(ctx, outboxRetention)
}

// RunWorker polls for claimable runs until ctx is cancelled. A cancelled
// worker stops claiming; an in-flight run releases its lease so another
// worker can reclaim it (restart recovery, QA-005/QA-006).
func (u *RuntimeUseCase) RunWorker(ctx context.Context, owner string, poll time.Duration) {
	var lastDrain time.Time
	for {
		if time.Since(lastDrain) >= outboxDrainEvery {
			lastDrain = time.Now()
			if _, _, err := u.DrainOutboxOnce(ctx); err != nil && ctx.Err() == nil && u.log != nil {
				u.log.Error("outbox drain failed", "err", err)
			}
		}
		processed, err := u.ProcessNext(ctx, owner)
		if err != nil && ctx.Err() == nil && u.log != nil {
			u.log.Error("runtime worker iteration failed", "err", err)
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

// ProcessNext claims and executes at most one run. It reports false when
// no run was claimable.
func (u *RuntimeUseCase) ProcessNext(ctx context.Context, owner string) (bool, error) {
	run, err := u.runtime.ClaimRun(ctx, owner, runLeaseTTL)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, u.executeClaimedRun(ctx, owner, run)
}

func (u *RuntimeUseCase) executeClaimedRun(ctx context.Context, owner string, run *domain.TaskRun) error {
	fail := func(code, detail string) error {
		tr := ports.RunTransition{Status: domain.RunFailed, ErrorCode: &code}
		if detail != "" {
			tr.ErrorDetailRedacted = &detail
		}
		if err := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, tr); err != nil {
			return err
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &run.WorkspaceID,
			ActorType:   "service", ActorID: owner, Action: "run.failed",
			ResourceType: "task_run", ResourceID: run.ID.String(), Result: "failed",
			TraceID: run.TraceID.String(), Metadata: map[string]any{"error_code": code},
		})
		if u.notifier != nil {
			u.notifier.NotifyRunTerminal(ctx, run, domain.RunFailed, code)
		}
		u.afterRunFailed(ctx, run)
		return nil
	}

	if run.Attempt > runMaxAttempts {
		return fail("attempts_exhausted", "")
	}
	// Parent gate (EP-06): chained orchestration stages wait for their
	// parent run to reach a terminal state before executing.
	if run.ParentRunID != nil {
		if parent, perr := u.runtime.GetRun(ctx, run.WorkspaceID, *run.ParentRunID); perr == nil && !parent.Status.IsTerminal() {
			return u.runtime.RequeueRun(ctx, run.WorkspaceID, run.ID, owner)
		}
	}
	ctx = WithTraceID(ctx, run.TraceID.String())
	version, err := u.agents.Version(ctx, run.WorkspaceID, run.AgentVersionID)
	if err != nil {
		return fail("version_unavailable", "")
	}
	task, err := u.runtime.GetTask(ctx, run.WorkspaceID, run.TaskID)
	if err != nil {
		return fail("task_unavailable", "")
	}

	timeout := orInt(version.TimeoutSeconds, 900)
	execCtx, cancelExec := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancelExec()

	var leaseLost atomic.Bool
	hbCtx, stopHeartbeat := context.WithCancel(ctx)
	defer stopHeartbeat()
	go func() {
		ticker := time.NewTicker(runHeartbeatEvery)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				if herr := u.runtime.HeartbeatRun(hbCtx, run.WorkspaceID, run.ID, owner, runLeaseTTL); herr != nil {
					leaseLost.Store(true)
					cancelExec()
					return
				}
			}
		}
	}()

	// Validation (S302): a binding must exist and the concurrency cap
	// must allow execution. Account health/quota gating happens in the
	// account loop below, where an unusable account can fail over to the
	// next bound account (M8-B) instead of failing the run outright.
	if _, _, err := u.agents.ResolveBinding(ctx, run.WorkspaceID, run.AgentID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return fail("no_binding", "")
		}
		return fail("binding_error", "")
	}
	running, err := u.runtime.CountRunningRunsForAgent(ctx, run.WorkspaceID, run.AgentID, run.ID)
	if err != nil {
		return fail("validation_error", "")
	}
	if running >= orInt(version.MaxConcurrency, 1) {
		// Cap reached: hand the run back to the queue untouched.
		return u.runtime.RequeueRun(ctx, run.WorkspaceID, run.ID, owner)
	}
	// The executing provider can change on failover; the cancel poll and
	// cancelledFinish read it through this holder.
	var providerMu sync.Mutex
	var currentProvider ports.ProviderAdapter
	supportsCancel := false
	setProvider := func(p ports.ProviderAdapter) {
		providerMu.Lock()
		currentProvider = p
		supportsCancel = false
		if caps, cerr := p.Capabilities(ctx); cerr == nil {
			supportsCancel = caps.SupportsCancel
		}
		providerMu.Unlock()
	}
	getProvider := func() (ports.ProviderAdapter, bool) {
		providerMu.Lock()
		defer providerMu.Unlock()
		return currentProvider, supportsCancel
	}

	// Cancellation helpers (S403): a persisted cancel request ends the
	// run cancelled; the poll goroutine below cancels the execution
	// context and invokes the adapter Cancel hook when supported.
	isCancelRequested := func() bool {
		cur, gerr := u.runtime.GetRun(ctx, run.WorkspaceID, run.ID)
		return gerr == nil && cur.CancelRequestedAt != nil
	}
	cancelledFinish := func() error {
		if err := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
			Status: domain.RunCancelled,
		}); err != nil {
			return err
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &run.WorkspaceID,
			ActorType:   "service", ActorID: owner, Action: "run.cancelled",
			ResourceType: "task_run", ResourceID: run.ID.String(), Result: "success",
			TraceID:  run.TraceID.String(),
			Metadata: map[string]any{"provider_supports_cancel": func() bool { _, sc := getProvider(); return sc }()},
		})
		if u.notifier != nil {
			u.notifier.NotifyRunTerminal(ctx, run, domain.RunCancelled, "")
		}
		return nil
	}
	releaseLease := func() error {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = u.runtime.ReleaseRunLease(releaseCtx, run.WorkspaceID, run.ID, owner)
		return nil
	}
	if isCancelRequested() {
		return cancelledFinish()
	}

	// Run-level approval gate (S501): when the version policy requires
	// approval, the run parks in waiting_approval until decided. An
	// approved gate falls through; rejected/expired cancels.
	if policyBool(version.ToolPolicy, "require_run_approval") {
		appr, gerr := u.approvals.GetApprovalByResource(ctx, run.WorkspaceID, domain.ApprovalResourceRun, run.ID)
		if gerr != nil && !errors.Is(gerr, domain.ErrNotFound) {
			return fail("validation_error", "")
		}
		if appr == nil {
			expiresAt := time.Now().Add(approvalTTL)
			newAppr := &domain.Approval{
				ID:                 uuid.New(),
				WorkspaceID:        run.WorkspaceID,
				ResourceType:       domain.ApprovalResourceRun,
				ResourceID:         run.ID,
				RequestedByAgentID: &run.AgentID,
				ActionSummary:      fmt.Sprintf("Persetujuan eksekusi run oleh agen %s", version.PersonaName),
				RiskLevel:          policyRisk(version.ToolPolicy, "approval_risk"),
				Status:             domain.ApprovalPending,
				ExpiresAt:          &expiresAt,
			}
			if cerr := u.approvals.CreateApproval(ctx, newAppr); cerr != nil {
				return fail("validation_error", "")
			}
			if u.notifier != nil {
				u.notifier.NotifyApprovalPending(ctx, newAppr)
			}
			return u.runtime.ParkRunForApproval(ctx, run.WorkspaceID, run.ID, owner)
		}
		switch appr.Status {
		case domain.ApprovalApproved:
			// Gate satisfied; proceed to execution.
		case domain.ApprovalPending:
			if approvalOverdue(appr) {
				return cancelledFinish()
			}
			return u.runtime.ParkRunForApproval(ctx, run.WorkspaceID, run.ID, owner)
		default:
			return cancelledFinish()
		}
	}

	skillRefs := []string{}
	versionSkills := make([]any, 0)
	if skills, serr := u.agents.ListVersionSkills(ctx, run.WorkspaceID, version.ID); serr == nil {
		for _, sk := range skills {
			if sk.Enabled {
				skillRefs = append(skillRefs, sk.SkillSlug)
				desc := ""
				if sk.SkillDescription != nil {
					desc = *sk.SkillDescription
				}
				versionSkills = append(versionSkills, map[string]any{"name": sk.SkillName, "description": desc})
			}
		}
	}
	effectiveInput := task.Input
	if run.ParentRunID != nil {
		if parent, perr := u.runtime.GetRun(ctx, run.WorkspaceID, *run.ParentRunID); perr == nil {
			effectiveInput = make(map[string]any, len(task.Input)+1)
			for k, v := range task.Input {
				effectiveInput[k] = v
			}
			note := parentOutcomeNote(parent)
			if promptStr, _ := effectiveInput["prompt"].(string); strings.TrimSpace(promptStr) != "" {
				effectiveInput["prompt"] = promptStr + "\n\n" + note
			} else {
				effectiveInput["prompt"] = note
			}
		}
	}
	if len(versionSkills) > 0 {
		cp := make(map[string]any, len(effectiveInput)+1)
		for k, v := range effectiveInput {
			cp[k] = v
		}
		cp["version_skills"] = versionSkills
		effectiveInput = cp
	}
	// Knowledge retrieval (Stitch 08): sources assigned to this agent are
	// searched with the task prompt and injected as background context.
	// Workflow steps run as ordinary tasks, so they inherit this too.
	if u.knowledge != nil {
		query, _ := effectiveInput["prompt"].(string)
		if strings.TrimSpace(query) == "" {
			if msgs := parseContextMessages(effectiveInput); len(msgs) > 0 {
				query = msgs[len(msgs)-1].Content
			}
		}
		if strings.TrimSpace(query) != "" {
			if chunks, kerr := u.knowledge.RetrieveForAgent(ctx, run.WorkspaceID, run.AgentID, query, 3); kerr == nil && len(chunks) > 0 {
				var b strings.Builder
				for i, c := range chunks {
					if i > 0 {
						b.WriteString("\n\n")
					}
					b.WriteString(fmt.Sprintf("[%s #%d] %s", c.SourceName, c.ChunkIndex, c.Content))
				}
				cp := make(map[string]any, len(effectiveInput)+2)
				for k, v := range effectiveInput {
					cp[k] = v
				}
				cp["knowledge_context"] = b.String()
				cp["knowledge_chunks"] = len(chunks)
				effectiveInput = cp
			}
		}
	}
	built := buildContext(version, run.AgentID, effectiveInput, skillRefs)
	if run.ParentRunID != nil {
		built.Snapshot["parent_run_id"] = run.ParentRunID.String()
	}
	if strings.TrimSpace(built.UserPrompt) == "" {
		return fail("empty_input", "")
	}
	if err := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
		Status: domain.RunRunning, InputSnapshot: built.Snapshot,
	}); err != nil {
		return err
	}

	// Poll for persisted cancel requests (S403): on observation, invoke
	// the adapter Cancel hook once when supported and cancel the
	// execution context so the stream stops at the next boundary.
	if isCancelRequested() {
		return cancelledFinish()
	}
	var cancelDelivered atomic.Bool
	pollCtx, stopPoll := context.WithCancel(ctx)
	defer stopPoll()
	go func() {
		ticker := time.NewTicker(runCancelPollEvery)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				cur, gerr := u.runtime.GetRun(pollCtx, run.WorkspaceID, run.ID)
				if gerr != nil || cur.CancelRequestedAt == nil {
					continue
				}
				if p, sc := getProvider(); sc && p != nil && cancelDelivered.CompareAndSwap(false, true) {
					_ = p.Cancel(pollCtx, run.ID.String())
				}
				cancelExec()
				return
			}
		}
	}()
	// Thread binding (§12.21): room runs reuse the bound gateway node
	// lane per (agent, account). A failed attempt that produced no text
	// invalidates the binding so the next attempt starts a fresh lane.
	var roomID uuid.UUID
	if task.RoomID != nil {
		roomID = *task.RoomID
	}

	// Account loop (M8-B): resolve an account, execute with transient
	// retries, and on an account-attributable failure before any text
	// was emitted, fail over to the next bound account (bounded by the
	// workspace failover cap). After text, failures are final.
	maxAccounts := u.failoverMaxAccounts(ctx, run.WorkspaceID)
	tried := map[uuid.UUID]bool{}
	accountsTried := 0
	var lastFailCode, lastFailDetail string
	for {
		_, acc, rerr := u.agents.ResolveBindingExcluding(ctx, run.WorkspaceID, run.AgentID, tried)
		if errors.Is(rerr, domain.ErrNotFound) {
			if accountsTried == 0 {
				return fail("no_binding", "")
			}
			return fail(lastFailCode, lastFailDetail)
		}
		if rerr != nil {
			return fail("binding_error", "")
		}
		tried[acc.ID] = true
		accountsTried++

		// Gate: unusable or quota-exhausted accounts fail over when an
		// alternative may exist; otherwise the run fails honestly.
		gateReason, gateCode := "", ""
		if !acc.UsableForRun(time.Now()) {
			gateReason, gateCode = "auth", "account_not_connected"
			if acc.ConnectionStatus == domain.ConnDegraded || acc.InCooldown(time.Now()) {
				gateReason = "transient"
			}
		} else if acc.QuotaExhausted() {
			gateReason, gateCode = "quota", "quota_exhausted"
		}
		if gateCode != "" {
			lastFailCode, lastFailDetail = gateCode, ""
			if accountsTried < maxAccounts {
				if _, next, nerr := u.agents.ResolveBindingExcluding(ctx, run.WorkspaceID, run.AgentID, tried); nerr == nil && next.UsableForRun(time.Now()) && !next.QuotaExhausted() {
					u.appendFailoverEvent(ctx, run, acc, next, gateReason, gateCode)
					continue
				}
			}
			return fail(gateCode, "")
		}

		provider, perr := u.agents.providerFor(acc.ProviderKey)
		if perr != nil {
			return fail("provider_unsupported", "")
		}
		setProvider(provider)
		plain, cerr := u.agents.credentialForAccount(ctx, acc)
		if cerr != nil {
			// Unreadable credential is an auth failure of this account.
			lastFailCode, lastFailDetail = "credential_error", ""
			u.markAccountAfterFailover(ctx, acc, "auth", "credential_unreadable")
			if accountsTried < maxAccounts {
				if _, next, nerr := u.agents.ResolveBindingExcluding(ctx, run.WorkspaceID, run.AgentID, tried); nerr == nil && next.UsableForRun(time.Now()) && !next.QuotaExhausted() {
					u.appendFailoverEvent(ctx, run, acc, next, "auth", "credential_unreadable")
					continue
				}
			}
			return fail("credential_error", "")
		}
		_ = u.runtime.SetRunAccount(ctx, run.WorkspaceID, run.ID, owner, acc.ID)
		run.AccountID = &acc.ID
		// M8-C: the attempt carries the account + its resolved egress;
		// failover re-resolves per account, so each account exits
		// through its own proxy (or fails closed).
		attemptCtx := providerCallContext(execCtx, u.agents.secrets, u.agents.vault, acc)
		if plain != "" {
			attemptCtx = ports.WithProviderCredential(attemptCtx, plain)
		}
		invalidateOnSilentFailure := func(o streamOutcome) {
			if !o.sawText {
				u.invalidateThreadBinding(ctx, run.WorkspaceID, roomID, run.AgentID, acc.ID)
			}
		}

		// Execution loop (S403): transient provider failures retry
		// within the same account with backoff.
		var outcome streamOutcome
		for execAttempt := 1; ; execAttempt++ {
			nodeID, _ := u.nodeIDForRun(ctx, run.WorkspaceID, roomID, run.AgentID, acc.ID)
			stream, serr := provider.Execute(attemptCtx, ports.ExecuteRequest{
				AgentVersion:   version,
				SystemPrompt:   built.SystemPrompt,
				UserPrompt:     built.UserPrompt,
				TimeoutSeconds: timeout,
				NodeID:         nodeID,
			})
			if serr != nil {
				outcome = u.classifyStop(ctx, attemptCtx, run, &leaseLost, serr)
			} else {
				outcome = u.consumeStream(ctx, attemptCtx, owner, run, version, stream, &leaseLost)
			}
			switch outcome.kind {
			case outcomeParked:
				return u.runtime.ParkRunForApproval(ctx, run.WorkspaceID, run.ID, owner)
			case outcomeDone:
				if isCancelRequested() {
					return cancelledFinish()
				}
				return u.succeedRun(ctx, owner, run, outcome.usage)
			case outcomeCancelled:
				return cancelledFinish()
			case outcomeLost:
				return nil
			case outcomeShutdown:
				return releaseLease()
			case outcomeRetryable:
				invalidateOnSilentFailure(outcome)
				if execAttempt >= maxProviderExecutions {
					goto accountFailed
				}
				wait := retryBackoff(execAttempt, outcome.retryAfter, rand.Float64())
				select {
				case <-attemptCtx.Done():
					if isCancelRequested() {
						return cancelledFinish()
					}
					if ctx.Err() != nil {
						return releaseLease()
					}
					return fail("run_timeout", "")
				case <-time.After(wait):
				}
			default:
				invalidateOnSilentFailure(outcome)
				goto accountFailed
			}
		}
	accountFailed:
		lastFailCode, lastFailDetail = outcome.code, outcome.detail
		reason := failoverReason(outcome)
		// Hard boundary: never fail over after text reached the user.
		if reason == "" || outcome.sawText || accountsTried >= maxAccounts {
			return fail(outcome.code, outcome.detail)
		}
		u.markAccountAfterFailover(ctx, acc, reason, outcome.code+" "+outcome.detail)
		_, next, nerr := u.agents.ResolveBindingExcluding(ctx, run.WorkspaceID, run.AgentID, tried)
		if nerr != nil || !next.UsableForRun(time.Now()) || next.QuotaExhausted() {
			return fail(outcome.code, outcome.detail)
		}
		u.appendFailoverEvent(ctx, run, acc, next, reason, outcome.code)
		// Loop: re-resolve (exclusion set guarantees a different account).
	}
}

func truncateDetail(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

type streamOutcomeKind string

const (
	outcomeDone      streamOutcomeKind = "done"
	outcomeFailed    streamOutcomeKind = "failed"
	outcomeRetryable streamOutcomeKind = "retryable"
	outcomeCancelled streamOutcomeKind = "cancelled"
	outcomeLost      streamOutcomeKind = "lost"
	outcomeShutdown  streamOutcomeKind = "shutdown"
	outcomeParked    streamOutcomeKind = "parked"
)

type streamOutcome struct {
	kind       streamOutcomeKind
	usage      map[string]any
	code       string
	detail     string
	retryAfter *time.Duration
	// sawText reports whether this attempt produced any token text
	// (live or replayed from a dead worker's persisted events).
	sawText bool
}

// classifyStop maps a stopped execution to an outcome without touching
// run state; the caller applies the transition. Lease loss abandons,
// parent shutdown releases for reclaim, a persisted cancel request
// cancels, run deadline fails, and other errors classify by retry policy.
func (u *RuntimeUseCase) classifyStop(ctx, execCtx context.Context, run *domain.TaskRun, leaseLost *atomic.Bool, err error) streamOutcome {
	if leaseLost.Load() {
		return streamOutcome{kind: outcomeLost}
	}
	if ctx.Err() != nil {
		return streamOutcome{kind: outcomeShutdown}
	}
	if cur, gerr := u.runtime.GetRun(ctx, run.WorkspaceID, run.ID); gerr == nil && cur.CancelRequestedAt != nil {
		return streamOutcome{kind: outcomeCancelled}
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		return streamOutcome{kind: outcomeFailed, code: "run_timeout"}
	}
	detail := ""
	if err != nil {
		detail = truncateDetail(err.Error())
	}
	if classifyProviderError("", err) == errorTransient {
		return streamOutcome{kind: outcomeRetryable, code: "provider_error", detail: detail}
	}
	return streamOutcome{kind: outcomeFailed, code: "provider_error", detail: detail}
}

// consumeStream drains one provider stream into run_events. Events already
// persisted by a dead worker keep their sequence numbers: the replayed
// stream prefix is skipped so no event is duplicated after recovery.
// Persisted error events do not count toward the skip prefix: a retry
// execution starts a fresh provider stream whose first events are not a
// replay of the previous failure. Synthetic tool_result events also do
// not count: they are produced by the gateway, not the provider stream.
// A skipped done event (persisted by a worker that died before
// finalizing) completes the run immediately. Tool calls are evaluated by
// the gateway in both the replayed prefix and the live stream (S502).
func (u *RuntimeUseCase) consumeStream(ctx, execCtx context.Context, owner string, run *domain.TaskRun, version *domain.AgentVersion, stream ports.ExecutionStream, leaseLost *atomic.Bool) streamOutcome {
	existing, err := u.runtime.ListRunEvents(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return streamOutcome{kind: outcomeFailed, code: "internal_error"}
	}
	seq := int64(len(existing))
	var skipLeft int64
	for _, e := range existing {
		if e.EventType != "error" && e.EventType != "tool_result" && e.EventType != "account_failover" {
			skipLeft++
		}
	}
	streaming := false
	sawText := false
	for {
		ev, nerr := stream.Next(execCtx)
		if nerr != nil {
			outcome := u.classifyStop(ctx, execCtx, run, leaseLost, nerr)
			outcome.sawText = sawText
			return outcome
		}
		if skipLeft > 0 {
			skipLeft--
			if ev.Kind == "token" && ev.Text != "" {
				sawText = true
			}
			if ev.Kind == "done" {
				return streamOutcome{kind: outcomeDone, usage: ev.Usage, sawText: sawText}
			}
			if ev.Kind == "tool_call_req" && ev.ToolCall != nil {
				res := u.handleToolCall(ctx, run, version, *ev.ToolCall)
				if res.failInternal {
					return streamOutcome{kind: outcomeFailed, code: "internal_error"}
				}
				if res.park {
					return streamOutcome{kind: outcomeParked}
				}
				if res.payload != nil {
					seq++
					if _, aerr := u.runtime.AppendRunEvent(ctx, run.WorkspaceID, run.ID, seq, "tool_result", res.payload); aerr != nil {
						return streamOutcome{kind: outcomeFailed, code: "internal_error"}
					}
				}
			}
			continue
		}
		seq++
		payload := map[string]any{"kind": ev.Kind}
		if ev.Text != "" {
			payload["text"] = ev.Text
		}
		if ev.Code != "" {
			payload["code"] = ev.Code
		}
		if ev.Usage != nil {
			payload["usage"] = ev.Usage
		}
		if ev.RetryAfterSeconds != nil {
			payload["retry_after_seconds"] = *ev.RetryAfterSeconds
		}
		if ev.ToolCall != nil {
			payload["tool"] = ev.ToolCall.Name
			payload["tool_call_id"] = ev.ToolCall.ID
			if redacted := redactMap(ev.ToolCall.Arguments); redacted != nil {
				payload["arguments"] = redacted
			}
		}
		if _, aerr := u.runtime.AppendRunEvent(ctx, run.WorkspaceID, run.ID, seq, ev.Kind, payload); aerr != nil {
			return streamOutcome{kind: outcomeFailed, code: "internal_error"}
		}
		if ev.Kind == "tool_call_req" && ev.ToolCall != nil {
			res := u.handleToolCall(ctx, run, version, *ev.ToolCall)
			if res.failInternal {
				return streamOutcome{kind: outcomeFailed, code: "internal_error"}
			}
			if res.park {
				return streamOutcome{kind: outcomeParked}
			}
			if res.payload != nil {
				seq++
				if _, aerr := u.runtime.AppendRunEvent(ctx, run.WorkspaceID, run.ID, seq, "tool_result", res.payload); aerr != nil {
					return streamOutcome{kind: outcomeFailed, code: "internal_error"}
				}
			}
			continue
		}
		if ev.Kind == "token" && ev.Text != "" {
			sawText = true
		}
		if ev.Kind == "token" && !streaming {
			streaming = true
			if terr := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
				Status: domain.RunStreaming,
			}); terr != nil {
				if errors.Is(terr, domain.ErrConflict) {
					return streamOutcome{kind: outcomeLost}
				}
				return streamOutcome{kind: outcomeFailed, code: "internal_error"}
			}
		}
		switch ev.Kind {
		case "done":
			return streamOutcome{kind: outcomeDone, usage: ev.Usage, sawText: sawText}
		case "error":
			outcome := streamOutcome{
				code: "provider_error", detail: truncateDetail(ev.Code),
				retryAfter: retryAfterDuration(ev.RetryAfterSeconds),
				sawText:    sawText,
			}
			if classifyProviderError(ev.Code, nil) == errorTransient {
				outcome.kind = outcomeRetryable
			} else {
				outcome.kind = outcomeFailed
			}
			return outcome
		}
	}
}

func (u *RuntimeUseCase) succeedRun(ctx context.Context, owner string, run *domain.TaskRun, usage map[string]any) error {
	events, err := u.runtime.ListRunEvents(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, ev := range events {
		if ev.EventType == "token" {
			if text, ok := ev.Payload["text"].(string); ok {
				b.WriteString(text)
			}
		}
	}
	result := b.String()
	if runes := []rune(result); len(runes) > runResultMaxRunes {
		result = string(runes[:runResultMaxRunes])
	}
	if err := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
		Status: domain.RunSucceeded, Usage: usage, ResultSummary: &result,
	}); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &run.WorkspaceID,
		ActorType:   "service", ActorID: owner, Action: "run.succeeded",
		ResourceType: "task_run", ResourceID: run.ID.String(), Result: "success",
		TraceID: run.TraceID.String(), Metadata: map[string]any{"events": len(events)},
	})
	if u.notifier != nil {
		u.notifier.NotifyRunTerminal(ctx, run, domain.RunSucceeded, "")
	}
	u.afterRunSucceeded(ctx, run)
	return nil
}
