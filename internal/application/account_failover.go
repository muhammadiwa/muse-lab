package application

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// M8-B mid-run account failover. This supersedes the old retry stance
// ("without any account or IP rotation", retry_policy.go): a run whose
// account fails permanently (auth), exhausts quota, or exhausts transient
// retries may move to another bound account — but ONLY before any text
// was emitted to the user. After text, the run fails honestly; there is
// no silently spliced double answer. See ADR-010.

var failoverAuthMarkers = []string{
	"needs_auth", "session_expired", "missing_credential",
	"unauthorized", "forbidden", "401", "403",
}

// failoverReason classifies a failed outcome for failover eligibility.
// "" means the failure is not account-attributable (policy, invalid
// input, unsupported transport) and must fail the run as-is.
func failoverReason(outcome streamOutcome) string {
	text := strings.ToLower(outcome.code + " " + outcome.detail)
	// M8-C: dead proxy fails over to another account (its own egress),
	// and is checked before auth markers a proxy 403 would trip.
	if strings.Contains(text, "proxy_unavailable") {
		return "proxy"
	}
	if strings.Contains(text, "quota_exhausted") {
		return "quota"
	}
	for _, m := range failoverAuthMarkers {
		if strings.Contains(text, m) {
			return "auth"
		}
	}
	if strings.Contains(text, "concurrency_limited") {
		return "concurrency"
	}
	if outcome.kind == outcomeRetryable {
		return "transient"
	}
	return ""
}

func (u *RuntimeUseCase) failoverMaxAccounts(ctx context.Context, workspaceID uuid.UUID) int {
	max := 2
	if u.settings != nil {
		if st, err := u.settings.GetWorkspaceSettings(ctx, workspaceID); err == nil && st.FailoverMaxAccounts > 0 {
			max = st.FailoverMaxAccounts
		}
	}
	return max
}

// markAccountAfterFailover records the failed account's new health state
// so the selector and the periodic sweep agree with what the run learned.
func (u *RuntimeUseCase) markAccountAfterFailover(ctx context.Context, acc *domain.MuseAccount, reason, code string) {
	if u.accounts == nil || acc == nil {
		return
	}
	now := time.Now()
	failures := acc.ConsecutiveFailures + 1
	codePtr := truncateDetail(code)
	up := ports.AccountHealthUpdate{
		Status:              acc.ConnectionStatus,
		ErrorCode:           &codePtr,
		LastHealthError:     &codePtr,
		ConsecutiveFailures: failures,
	}
	lightEvery, fullEvery := 300*time.Second, 3600*time.Second
	if u.settings != nil {
		if st, err := u.settings.GetWorkspaceSettings(ctx, acc.WorkspaceID); err == nil {
			if st.HealthCheckLightSeconds > 0 {
				lightEvery = time.Duration(st.HealthCheckLightSeconds) * time.Second
			}
			if st.HealthCheckFullSeconds > 0 {
				fullEvery = time.Duration(st.HealthCheckFullSeconds) * time.Second
			}
		}
	}
	switch reason {
	case "auth":
		up.Status = domain.ConnReconnectReq
		next := now.Add(fullEvery)
		up.NextCheckAt = &next
	case "quota":
		// Status stays; cooldown + a full quota snapshot keep the
		// selector away until the next full check re-measures.
		cooldown := now.Add(15 * time.Minute)
		up.CooldownUntil = &cooldown
		next := now.Add(lightEvery)
		up.NextCheckAt = &next
		quota := map[string]any{}
		for k, v := range acc.QuotaSnapshot {
			quota[k] = v
		}
		quota["percent_used"] = 100
		up.Quota = quota
	default: // transient / concurrency / proxy (M8-C: degraded+cooldown, never reconnect_required)
		up.Status = domain.ConnDegraded
		cooldown := now.Add(cooldownFor(failures))
		up.CooldownUntil = &cooldown
		next := now.Add(lightEvery)
		up.NextCheckAt = &next
	}
	if !acc.ConnectionStatus.CanTransition(up.Status) {
		up.Status = acc.ConnectionStatus
	}
	_ = u.accounts.UpdateAccountHealth(ctx, acc.WorkspaceID, acc.ID, up)
	acc.ConnectionStatus = up.Status
	acc.CooldownUntil = up.CooldownUntil
	acc.ConsecutiveFailures = failures
	if u.notifier != nil && up.Status == domain.ConnReconnectReq {
		u.notifier.NotifyAccountAttention(ctx, acc, up.Status)
	}
}

// appendFailoverEvent records the account switch in run_events + audit so
// it is visible in the run UI, never silent.
func (u *RuntimeUseCase) appendFailoverEvent(ctx context.Context, run *domain.TaskRun, from, to *domain.MuseAccount, reason, code string) {
	events, err := u.runtime.ListRunEvents(ctx, run.WorkspaceID, run.ID)
	if err == nil {
		seq := int64(len(events)) + 1
		_, _ = u.runtime.AppendRunEvent(ctx, run.WorkspaceID, run.ID, seq, "account_failover", map[string]any{
			"kind":            "account_failover",
			"from_account_id": from.ID.String(),
			"from_label":      from.Label,
			"to_account_id":   to.ID.String(),
			"to_label":        to.Label,
			"reason":          reason,
			"code":            truncateDetail(code),
		})
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &run.WorkspaceID,
		ActorType:   "service", ActorID: "worker", Action: "run.account_failover",
		ResourceType: "task_run", ResourceID: run.ID.String(), Result: "success",
		TraceID: run.TraceID.String(),
		Metadata: map[string]any{
			"from_account_id": from.ID.String(), "to_account_id": to.ID.String(),
			"reason": reason, "code": truncateDetail(code),
		},
	})
}
