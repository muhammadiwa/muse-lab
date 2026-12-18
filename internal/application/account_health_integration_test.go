package application

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M8-B integration: health state machine, sweep claim/dedupe, selector
// cooldown in both strategies, and mid-run failover boundaries.

func setupHealth(t *testing.T) *opsHarness {
	t.Helper()
	h := setupOps(t)
	h.agents.SetSettingsReader(h.store)
	h.accounts.SetSettingsReader(h.store)
	h.runtime.SetSettingsReader(h.store)
	h.runtime.SetAccountRepository(h.store)
	return h
}

func (h *opsHarness) connectMarker(t *testing.T, marker string) *domain.MuseAccount {
	t.Helper()
	acc, err := h.accounts.Connect(h.ctx, ConnectAccountInput{
		WorkspaceID: h.wsID, UserID: h.userID, ProviderKey: "mock",
		Credential: marker + "-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect %s: %v", marker, err)
	}
	return acc
}

// makeAgentWithAccounts creates a published agent bound primary+fallback.
func (h *opsHarness) makeAgentWithAccounts(t *testing.T, slug string, primary, fallback *domain.MuseAccount) *domain.Agent {
	t.Helper()
	agent, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: slug, DisplayName: "Agent " + slug,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		PersonaName: "Persona " + slug, SystemInstruction: "Kamu agent uji.",
		ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	bindings := []BindingInput{{AccountID: primary.ID, Role: domain.BindingPrimary}}
	if fallback != nil {
		bindings = append(bindings, BindingInput{AccountID: fallback.ID, Role: domain.BindingFallback, Priority: 1})
	}
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, bindings); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := h.agents.Publish(h.ctx, h.wsID, h.userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	fresh, err := h.agents.Get(h.ctx, h.wsID, agent.ID)
	if err != nil {
		t.Fatalf("reload agent: %v", err)
	}
	return fresh
}

func (h *opsHarness) driveRun(t *testing.T, runID uuid.UUID) *domain.TaskRun {
	t.Helper()
	for i := 0; i < 60; i++ {
		run, err := h.store.GetRun(h.ctx, h.wsID, runID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		if run.Status.IsTerminal() {
			return run
		}
		processed, perr := h.runtime.ProcessNext(h.ctx, "health-test-worker")
		if perr != nil {
			t.Fatalf("process next: %v", perr)
		}
		if !processed {
			time.Sleep(50 * time.Millisecond)
		}
	}
	run, _ := h.store.GetRun(h.ctx, h.wsID, runID)
	t.Fatalf("run not terminal: %+v", run)
	return run
}

func (h *opsHarness) submitAndDrive(t *testing.T, agent *domain.Agent, prompt string) *domain.TaskRun {
	t.Helper()
	_, run, _, err := h.runtime.SubmitTask(h.ctx, SubmitTaskInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		Title: "Uji " + prompt, Input: map[string]any{"prompt": prompt},
	})
	if err != nil {
		t.Fatalf("submit task: %v", err)
	}
	return h.driveRun(t, run.ID)
}

func TestAccountHealthTransitionsIntegration(t *testing.T) {
	h := setupHealth(t)

	// Transient failure -> degraded + cooldown + counters.
	transient := h.connectMarker(t, "health-transient")
	if transient.ConnectionStatus != domain.ConnDegraded {
		t.Fatalf("transient status = %s, want degraded", transient.ConnectionStatus)
	}
	if transient.CooldownUntil == nil || !transient.CooldownUntil.After(time.Now()) {
		t.Fatalf("transient cooldown = %v, want future", transient.CooldownUntil)
	}
	if transient.ConsecutiveFailures != 1 || transient.NextCheckAt == nil {
		t.Fatalf("transient failures/next = %d/%v", transient.ConsecutiveFailures, transient.NextCheckAt)
	}
	if transient.UsableForRun(time.Now()) {
		t.Fatalf("degraded in cooldown must not be usable")
	}

	// Auth failure -> reconnect_required, no cooldown.
	expired := h.connectMarker(t, "session-expired")
	if expired.ConnectionStatus != domain.ConnReconnectReq {
		t.Fatalf("expired status = %s, want reconnect_required", expired.ConnectionStatus)
	}
	if expired.CooldownUntil != nil {
		t.Fatalf("expired cooldown = %v, want nil", expired.CooldownUntil)
	}

	// Flaky: connect fails (1), sweep fails (2), sweep succeeds.
	flaky := h.connectMarker(t, "flaky-health-2")
	if flaky.ConnectionStatus != domain.ConnDegraded {
		t.Fatalf("flaky initial = %s, want degraded", flaky.ConnectionStatus)
	}
	for i := 0; i < 2; i++ {
		if _, err := h.pool.Exec(h.ctx,
			`UPDATE muse_accounts SET next_check_at = now() - interval '1 minute' WHERE id = $1`, flaky.ID); err != nil {
			t.Fatalf("force due: %v", err)
		}
		if _, err := h.accounts.SweepHealthChecksOnce(h.ctx); err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
	recovered, err := h.accounts.Get(h.ctx, h.wsID, flaky.ID)
	if err != nil {
		t.Fatalf("reload flaky: %v", err)
	}
	if recovered.ConnectionStatus != domain.ConnConnected {
		t.Fatalf("flaky recovered = %s, want connected (failures=%d err=%v)",
			recovered.ConnectionStatus, recovered.ConsecutiveFailures, recovered.LastHealthError)
	}
	if recovered.ConsecutiveFailures != 0 || recovered.CooldownUntil != nil {
		t.Fatalf("recovered counters = %d cooldown=%v, want reset", recovered.ConsecutiveFailures, recovered.CooldownUntil)
	}

	// Claim prevents double-check (restart/concurrent sweep safety).
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE muse_accounts SET next_check_at = now() - interval '1 minute' WHERE id = $1`, recovered.ID); err != nil {
		t.Fatalf("force due 2: %v", err)
	}
	claimed, err := h.store.ClaimAccountHealthCheck(h.ctx, h.wsID, recovered.ID, time.Now().Add(2*time.Minute))
	if err != nil || !claimed {
		t.Fatalf("first claim = %v err=%v", claimed, err)
	}
	claimed2, err := h.store.ClaimAccountHealthCheck(h.ctx, h.wsID, recovered.ID, time.Now().Add(2*time.Minute))
	if err != nil || claimed2 {
		t.Fatalf("second claim = %v err=%v, want false", claimed2, err)
	}

	// Notification dedupe: repeated sweeps of a dead session notify once.
	for i := 0; i < 2; i++ {
		if _, err := h.pool.Exec(h.ctx,
			`UPDATE muse_accounts SET next_check_at = now() - interval '1 minute' WHERE id = $1`, expired.ID); err != nil {
			t.Fatalf("force due expired: %v", err)
		}
		if _, err := h.accounts.SweepHealthChecksOnce(h.ctx); err != nil {
			t.Fatalf("sweep expired: %v", err)
		}
	}
	var notifCount int
	if err := h.pool.QueryRow(h.ctx, `
		SELECT count(*) FROM notifications
		WHERE workspace_id = $1 AND resource_id = $2 AND type = 'account_attention'`,
		h.wsID, expired.ID.String()).Scan(&notifCount); err != nil {
		t.Fatalf("notification count: %v", err)
	}
	if notifCount != 1 {
		t.Fatalf("account_attention notifications = %d, want exactly 1 (deduped)", notifCount)
	}

	// Manual health check success clears cooldown.
	manual := h.connectMarker(t, "flaky-health-1")
	if manual.ConnectionStatus != domain.ConnDegraded || manual.CooldownUntil == nil {
		t.Fatalf("manual pre = %s cooldown=%v", manual.ConnectionStatus, manual.CooldownUntil)
	}
	checked, err := h.accounts.HealthCheck(h.ctx, h.wsID, manual.ID)
	if err != nil {
		t.Fatalf("manual health check: %v", err)
	}
	if checked.ConnectionStatus != domain.ConnConnected || checked.CooldownUntil != nil {
		t.Fatalf("manual post = %s cooldown=%v, want connected/no cooldown",
			checked.ConnectionStatus, checked.CooldownUntil)
	}
}

func TestSelectorCooldownBothStrategiesIntegration(t *testing.T) {
	h := setupHealth(t)
	primary := h.connectMarker(t, "health-transient") // degraded + cooldown
	fallback := h.connectMarker(t, "good")
	agent := h.makeAgentWithAccounts(t, "sel-"+h.suffix, primary, fallback)

	// Manual: cooldown primary skipped while alternative exists.
	_, acc, err := h.agents.ResolveBinding(h.ctx, h.wsID, agent.ID)
	if err != nil || acc.ID != fallback.ID {
		t.Fatalf("manual resolve = %v err=%v, want fallback", acc, err)
	}
	// Quota priority: same.
	strategy := "quota_priority"
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{MultiAccountStrategy: &strategy}); err != nil {
		t.Fatalf("set strategy: %v", err)
	}
	_, acc, err = h.agents.ResolveBinding(h.ctx, h.wsID, agent.ID)
	if err != nil || acc.ID != fallback.ID {
		t.Fatalf("quota resolve = %v err=%v, want fallback", acc, err)
	}
	// Exclusion: excluding fallback returns the degraded primary (worker
	// gate then fails honestly), excluding both is not-found.
	_, acc, err = h.agents.ResolveBindingExcluding(h.ctx, h.wsID, agent.ID, map[uuid.UUID]bool{fallback.ID: true})
	if err != nil || acc.ID != primary.ID {
		t.Fatalf("excluding resolve = %v err=%v, want primary", acc, err)
	}
	if _, _, err = h.agents.ResolveBindingExcluding(h.ctx, h.wsID, agent.ID,
		map[uuid.UUID]bool{fallback.ID: true, primary.ID: true}); err == nil {
		t.Fatalf("excluding all must error")
	}
	// Degraded past cooldown is usable again (single definition).
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE muse_accounts SET cooldown_until = now() - interval '1 minute' WHERE id = $1`, primary.ID); err != nil {
		t.Fatalf("expire cooldown: %v", err)
	}
	reloaded, _ := h.accounts.Get(h.ctx, h.wsID, primary.ID)
	if !reloaded.UsableForRun(time.Now()) {
		t.Fatalf("degraded past cooldown must be usable")
	}
}

func TestFailoverAuthBeforeTextIntegration(t *testing.T) {
	h := setupHealth(t)
	primary := h.connectMarker(t, "exec-fail-auth")
	fallback := h.connectMarker(t, "good")
	agent := h.makeAgentWithAccounts(t, "fo-auth-"+h.suffix, primary, fallback)

	run := h.submitAndDrive(t, agent, "halo failover auth")
	if run.Status != domain.RunSucceeded {
		t.Fatalf("run = %s code=%v, want succeeded via failover", run.Status, run.ErrorCode)
	}
	if run.AccountID == nil || *run.AccountID != fallback.ID {
		t.Fatalf("run account = %v, want fallback %s", run.AccountID, fallback.ID)
	}
	events, err := h.store.ListRunEvents(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	var failovers int
	for _, ev := range events {
		if ev.EventType == "account_failover" {
			failovers++
			if ev.Payload["from_account_id"] != primary.ID.String() ||
				ev.Payload["to_account_id"] != fallback.ID.String() ||
				ev.Payload["reason"] != "auth" {
				t.Fatalf("failover payload = %+v", ev.Payload)
			}
		}
	}
	if failovers != 1 {
		t.Fatalf("account_failover events = %d, want 1", failovers)
	}
	// Failed account marked reconnect_required.
	marked, _ := h.accounts.Get(h.ctx, h.wsID, primary.ID)
	if marked.ConnectionStatus != domain.ConnReconnectReq {
		t.Fatalf("primary after failover = %s, want reconnect_required", marked.ConnectionStatus)
	}
}

func TestFailoverQuotaAndTransientIntegration(t *testing.T) {
	h := setupHealth(t)

	// Quota exhausted at validation -> failover before execution.
	quotaPrimary := h.connectMarker(t, "quota-full")
	fallback := h.connectMarker(t, "good")
	agent := h.makeAgentWithAccounts(t, "fo-quota-"+h.suffix, quotaPrimary, fallback)
	run := h.submitAndDrive(t, agent, "halo failover kuota")
	if run.Status != domain.RunSucceeded || run.AccountID == nil || *run.AccountID != fallback.ID {
		t.Fatalf("quota run = %s account=%v, want succeeded on fallback", run.Status, run.AccountID)
	}

	// Transient retries exhausted on primary -> failover.
	transPrimary := h.connectMarker(t, "exec-fail-transient")
	agent2 := h.makeAgentWithAccounts(t, "fo-trans-"+h.suffix, transPrimary, fallback)
	run2 := h.submitAndDrive(t, agent2, "halo failover transient")
	if run2.Status != domain.RunSucceeded || run2.AccountID == nil || *run2.AccountID != fallback.ID {
		t.Fatalf("transient run = %s account=%v, want succeeded on fallback", run2.Status, run2.AccountID)
	}
	marked, _ := h.accounts.Get(h.ctx, h.wsID, transPrimary.ID)
	if marked.ConnectionStatus != domain.ConnDegraded || marked.CooldownUntil == nil {
		t.Fatalf("transient primary = %s cooldown=%v, want degraded+cooldown",
			marked.ConnectionStatus, marked.CooldownUntil)
	}
}

func TestNoFailoverAfterTextIntegration(t *testing.T) {
	h := setupHealth(t)
	primary := h.connectMarker(t, "exec-fail-after-text")
	fallback := h.connectMarker(t, "good")
	agent := h.makeAgentWithAccounts(t, "fo-text-"+h.suffix, primary, fallback)

	run := h.submitAndDrive(t, agent, "halo jangan failover")
	if run.Status != domain.RunFailed {
		t.Fatalf("run = %s, want failed (no failover after text)", run.Status)
	}
	if run.AccountID == nil || *run.AccountID != primary.ID {
		t.Fatalf("run account = %v, want primary only", run.AccountID)
	}
	events, err := h.store.ListRunEvents(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	for _, ev := range events {
		if ev.EventType == "account_failover" {
			t.Fatalf("failover event after text must not exist: %+v", ev.Payload)
		}
	}
}

func TestFailoverCapIntegration(t *testing.T) {
	h := setupHealth(t)
	one := 1
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{FailoverMaxAccounts: &one}); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	primary := h.connectMarker(t, "exec-fail-auth")
	fallback := h.connectMarker(t, "good")
	agent := h.makeAgentWithAccounts(t, "fo-cap-"+h.suffix, primary, fallback)
	run := h.submitAndDrive(t, agent, "halo cap satu akun")
	if run.Status != domain.RunFailed {
		t.Fatalf("run = %s, want failed with failover cap 1", run.Status)
	}
}
