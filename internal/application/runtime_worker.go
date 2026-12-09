package application

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const (
	runLeaseTTL       = 30 * time.Second
	runHeartbeatEvery = 10 * time.Second
	// runMaxAttempts bounds lease-reclaim executions per run (S302);
	// exceeding it dead-letters the run as failed.
	runMaxAttempts = 3
	// runResultMaxRunes caps the stored result summary.
	runResultMaxRunes = 20000
)

// RunWorker polls for claimable runs until ctx is cancelled. A cancelled
// worker stops claiming; an in-flight run releases its lease so another
// worker can reclaim it (restart recovery, QA-005/QA-006).
func (u *RuntimeUseCase) RunWorker(ctx context.Context, owner string, poll time.Duration) {
	for {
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
		return nil
	}

	if run.Attempt > runMaxAttempts {
		return fail("attempts_exhausted", "")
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

	// Validation (S302): binding, account health/quota, concurrency cap.
	_, acc, err := u.agents.ResolveBinding(ctx, run.WorkspaceID, run.AgentID)
	if errors.Is(err, domain.ErrNotFound) {
		return fail("no_binding", "")
	}
	if err != nil {
		return fail("binding_error", "")
	}
	if acc.ConnectionStatus != domain.ConnConnected {
		return fail("account_not_connected", "")
	}
	if p, ok := acc.QuotaSnapshot["percent_used"].(float64); ok && p >= 100 {
		return fail("quota_exhausted", "")
	}
	running, err := u.runtime.CountRunningRunsForAgent(ctx, run.WorkspaceID, run.AgentID, run.ID)
	if err != nil {
		return fail("validation_error", "")
	}
	if running >= orInt(version.MaxConcurrency, 1) {
		// Cap reached: hand the run back to the queue untouched.
		return u.runtime.RequeueRun(ctx, run.WorkspaceID, run.ID, owner)
	}
	provider, err := u.agents.providerFor(acc.ProviderKey)
	if err != nil {
		return fail("provider_unsupported", "")
	}
	plain, err := u.agents.credentialForAccount(ctx, acc)
	if err != nil {
		return fail("credential_error", "")
	}

	skillRefs := []string{}
	if skills, serr := u.agents.ListVersionSkills(ctx, run.WorkspaceID, version.ID); serr == nil {
		for _, sk := range skills {
			if sk.Enabled {
				skillRefs = append(skillRefs, sk.SkillSlug)
			}
		}
	}
	built := buildContext(version, run.AgentID, task.Input, skillRefs)
	if strings.TrimSpace(built.UserPrompt) == "" {
		return fail("empty_input", "")
	}
	if err := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
		Status: domain.RunRunning, InputSnapshot: built.Snapshot,
	}); err != nil {
		return err
	}
	if plain != "" {
		execCtx = ports.WithProviderCredential(execCtx, plain)
	}
	stream, err := provider.Execute(execCtx, ports.ExecuteRequest{
		AgentVersion:   version,
		SystemPrompt:   built.SystemPrompt,
		UserPrompt:     built.UserPrompt,
		TimeoutSeconds: timeout,
	})
	if err != nil {
		return u.handleStreamStop(ctx, owner, run, execCtx, &leaseLost, fail)
	}

	// Resume (S303): events persisted by a dead worker keep their sequence
	// numbers; the re-executed stream skips the already-persisted prefix so
	// no event is duplicated after recovery.
	existing, err := u.runtime.ListRunEvents(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	seq := int64(len(existing))
	skipLeft := seq
	streaming := false
	var usage map[string]any
	for {
		ev, nerr := stream.Next(execCtx)
		if nerr != nil {
			return u.handleStreamStop(ctx, owner, run, execCtx, &leaseLost, fail)
		}
		if skipLeft > 0 {
			skipLeft--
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
		if _, aerr := u.runtime.AppendRunEvent(ctx, run.WorkspaceID, run.ID, seq, ev.Kind, payload); aerr != nil {
			return aerr
		}
		if ev.Kind == "token" && !streaming {
			streaming = true
			if terr := u.runtime.TransitionRun(ctx, run.WorkspaceID, run.ID, owner, ports.RunTransition{
				Status: domain.RunStreaming,
			}); terr != nil {
				return terr
			}
		}
		switch ev.Kind {
		case "done":
			usage = ev.Usage
			if err := u.succeedRun(ctx, owner, run, usage); err != nil {
				return err
			}
			return nil
		case "error":
			return fail("provider_error", truncateDetail(ev.Code))
		}
	}
}

func truncateDetail(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

// handleStreamStop maps a stopped stream to its durable outcome: lease
// loss abandons quietly, worker shutdown releases the lease for reclaim,
// run timeout fails the run, anything else is a provider error.
func (u *RuntimeUseCase) handleStreamStop(
	ctx context.Context, owner string, run *domain.TaskRun,
	execCtx context.Context, leaseLost *atomic.Bool,
	fail func(code, detail string) error,
) error {
	if leaseLost.Load() {
		return nil
	}
	if ctx.Err() != nil {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = u.runtime.ReleaseRunLease(releaseCtx, run.WorkspaceID, run.ID, owner)
		return nil
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		return fail("run_timeout", "")
	}
	return fail("provider_error", "")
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
	return nil
}
