package application

import (
	"context"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// M8-B: periodic account health-check + cooldown.
//
// State machine (through domain CanTransition):
//   - success            -> connected, failures reset, cooldown cleared
//   - transient failure  -> degraded + cooldown (exponential, capped);
//     the selector skips the account while an alternative exists
//   - auth failure       -> reconnect_required + attention notification
//     (deduped per account+status+day in the notifier)
//
// Two cadences: light (auth-only, frequent) and full (quota+profile,
// rare). Intervals are workspace settings; the sweep state lives in
// Postgres (next_check_at) so restarts resume instead of re-checking all.

type healthClass int

const (
	healthOK healthClass = iota
	healthTransient
	healthAuth
)

var authHealthMarkers = []string{
	"session_expired", "missing_credential", "credential_unreadable",
	"needs_auth", "unauthorized", "forbidden", "401", "403",
}

// classifyHealthFailure decides degraded-vs-reconnect for a failed check.
func classifyHealthFailure(code string, err error) healthClass {
	// M8-C: a dead/wrong proxy is not a dead session. It must never
	// land in reconnect_required (auth) even when the proxy answered
	// 407/403 — degraded + cooldown, status text names the proxy.
	if isProxyFailure(code, err) {
		return healthTransient
	}
	text := strings.ToLower(code)
	if err != nil {
		text += " " + strings.ToLower(err.Error())
	}
	for _, m := range authHealthMarkers {
		if strings.Contains(text, m) {
			return healthAuth
		}
	}
	if classifyProviderError(code, err) == errorTransient {
		return healthTransient
	}
	// Permanent non-auth failures (invalid, denied, 4xx) need a human too.
	return healthAuth
}

// cooldownFor is the degraded cooldown after n consecutive failures:
// 60s doubling, capped at 30 minutes.
func cooldownFor(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	d := time.Minute << (failures - 1)
	if d > 30*time.Minute || d <= 0 {
		d = 30 * time.Minute
	}
	return d
}

// healthSettings resolves the workspace cadence knobs with defaults.
func (u *AccountUseCase) healthSettings(ctx context.Context, workspaceID uuid.UUID) (light, full time.Duration) {
	light, full = 300*time.Second, 3600*time.Second
	if u.settings != nil {
		if st, err := u.settings.GetWorkspaceSettings(ctx, workspaceID); err == nil {
			if st.HealthCheckLightSeconds > 0 {
				light = time.Duration(st.HealthCheckLightSeconds) * time.Second
			}
			if st.HealthCheckFullSeconds > 0 {
				full = time.Duration(st.HealthCheckFullSeconds) * time.Second
			}
		}
	}
	return light, full
}

// jittered adds up to +10% jitter so accounts do not align into a herd.
func jittered(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	return d + time.Duration(rand.Float64()*0.1*float64(d))
}

// runProviderHealthCheck executes one check (light or full) and classifies
// the outcome. It does not persist anything.
func (u *AccountUseCase) runProviderHealthCheck(ctx context.Context, provider ports.ProviderAdapter, acc *domain.MuseAccount, plain string, light bool) (ports.HealthResult, healthClass, string) {
	// M8-C: health checks exit through the account's own egress — a
	// check that passes direct but would fail via the proxy is a lie.
	ctx = providerCallContext(ctx, u.secrets, u.vault, acc)
	if plain != "" {
		ctx = ports.WithProviderCredential(ctx, plain)
	}
	var health ports.HealthResult
	var herr error
	if light {
		if lc, ok := provider.(ports.LightHealthChecker); ok {
			health, herr = lc.HealthCheckLight(ctx, acc)
		} else {
			health, herr = provider.HealthCheck(ctx, acc)
		}
	} else {
		health, herr = provider.HealthCheck(ctx, acc)
	}
	if herr != nil || !health.Healthy {
		code := health.ErrorCode
		if code == "" && herr != nil {
			code = herr.Error()
		}
		if code == "" {
			code = "unhealthy"
		}
		return health, classifyHealthFailure(code, herr), truncateDetail(code)
	}
	return health, healthOK, ""
}

func quotaFromHealth(health *ports.HealthResult) map[string]any {
	if health == nil || (health.QuotaPercent == nil && health.QuotaText == nil && len(health.Detail) == 0) {
		return nil
	}
	quota := map[string]any{}
	if health.QuotaPercent != nil {
		quota["percent_used"] = *health.QuotaPercent
	}
	if health.QuotaText != nil {
		quota["text"] = *health.QuotaText
	}
	for k, v := range health.Detail {
		quota[k] = v
	}
	return quota
}

// applyHealthOutcome persists one check outcome through the state machine
// and returns the updated account view. fullDue marks that this check also
// refreshed quota/profile, so the next sweep can stay light for a while.
func (u *AccountUseCase) applyHealthOutcome(ctx context.Context, acc *domain.MuseAccount, health ports.HealthResult, class healthClass, code string, light bool) (*domain.MuseAccount, error) {
	now := time.Now()
	lightEvery, fullEvery := u.healthSettings(ctx, acc.WorkspaceID)
	previous := acc.ConnectionStatus

	up := ports.AccountHealthUpdate{ConsecutiveFailures: acc.ConsecutiveFailures}
	switch class {
	case healthOK:
		up.Status = domain.ConnConnected
		up.ConsecutiveFailures = 0
		up.CooldownUntil = nil
		up.LastHealthError = nil
		up.ErrorCode = nil
		if !light {
			q := quotaFromHealth(&health)
			if q == nil {
				q = map[string]any{}
				for k, v := range acc.QuotaSnapshot {
					q[k] = v
				}
			}
			// Stamp the full-check time so the sweep knows when the
			// next full (quota+profile) check is due.
			q["checked_at_unix"] = now.Unix()
			up.Quota = q
		}
		next := now.Add(jittered(lightEvery))
		up.NextCheckAt = &next
	case healthTransient:
		up.Status = domain.ConnDegraded
		up.ConsecutiveFailures = acc.ConsecutiveFailures + 1
		cooldown := now.Add(cooldownFor(up.ConsecutiveFailures))
		up.CooldownUntil = &cooldown
		up.LastHealthError = &code
		up.ErrorCode = &code
		next := now.Add(jittered(lightEvery))
		up.NextCheckAt = &next
	case healthAuth:
		up.Status = domain.ConnReconnectReq
		up.ConsecutiveFailures = acc.ConsecutiveFailures + 1
		up.CooldownUntil = nil
		up.LastHealthError = &code
		up.ErrorCode = &code
		// Keep sweeping at the full cadence: a human may reconnect
		// out-of-band and the status should recover on its own.
		next := now.Add(jittered(fullEvery))
		up.NextCheckAt = &next
	}
	if !previous.CanTransition(up.Status) {
		up.Status = previous
	}
	if err := u.accounts.UpdateAccountHealth(ctx, acc.WorkspaceID, acc.ID, up); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = up.Status
	acc.ConsecutiveFailures = up.ConsecutiveFailures
	acc.CooldownUntil = up.CooldownUntil
	acc.NextCheckAt = up.NextCheckAt
	acc.LastHealthError = up.LastHealthError
	acc.LastErrorCode = up.ErrorCode
	acc.HealthCheckedAt = &now
	if up.Quota != nil {
		acc.QuotaSnapshot = up.Quota
	}
	if class == healthOK {
		u.maybeQuotaAlert(ctx, acc)
		if health.DisplayIdentity != nil {
			_ = u.accounts.UpdateAccountConnection(ctx, acc.WorkspaceID, acc.ID, nil, health.DisplayIdentity, nil)
			acc.DisplayIdentity = health.DisplayIdentity
		}
		u.applyFetchedProfile(ctx, acc.WorkspaceID, acc, &health)
	}
	if u.notifier != nil && up.Status != previous &&
		(up.Status == domain.ConnReconnectReq || up.Status == domain.ConnDegraded) {
		u.notifier.NotifyAccountAttention(ctx, acc, up.Status)
	}
	return acc, nil
}

// checkAccountHealth runs one check for an account (decrypting its
// credential) and persists the outcome. Used by the manual endpoint, the
// periodic sweep, connect, and reconnect.
func (u *AccountUseCase) checkAccountHealth(ctx context.Context, acc *domain.MuseAccount, plain string, light bool) (*domain.MuseAccount, error) {
	provider, err := u.providerFor(acc.ProviderKey)
	if err != nil {
		return nil, err
	}
	if plain == "" && acc.SecretRefID != nil {
		secret, serr := u.secrets.GetSecretRef(ctx, *acc.SecretRefID)
		if serr == nil {
			dec, derr := u.vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
			if derr != nil {
				return u.applyHealthOutcome(ctx, acc, ports.HealthResult{}, healthAuth, "credential_unreadable", light)
			}
			plain = string(dec)
		}
	}
	health, class, code := u.runProviderHealthCheck(ctx, provider, acc, plain, light)
	return u.applyHealthOutcome(ctx, acc, health, class, code, light)
}

// fullCheckDue reports whether the next sweep for this account should be
// a full (quota+profile) check: when no quota snapshot exists or the last
// check is older than the full interval. The light cadence keeps
// health_checked_at fresh, so full-ness is tracked by quota age via the
// snapshot's own checked marker when present.
func (u *AccountUseCase) fullCheckDue(ctx context.Context, acc *domain.MuseAccount) bool {
	if acc.QuotaSnapshot == nil {
		return true
	}
	_, fullEvery := u.healthSettings(ctx, acc.WorkspaceID)
	if raw, ok := acc.QuotaSnapshot["checked_at_unix"].(float64); ok {
		return time.Since(time.Unix(int64(raw), 0)) >= fullEvery
	}
	// Legacy snapshots without a marker: treat as due once, the full
	// check stamps the marker.
	return true
}

// SweepHealthChecksOnce checks every due account once, with bounded
// concurrency. Claiming via next_check_at makes concurrent sweeps and
// restarts safe: an account is checked by exactly one sweep.
func (u *AccountUseCase) SweepHealthChecksOnce(ctx context.Context) (checked int, err error) {
	due, err := u.accounts.ListAccountsDueForHealthCheck(ctx, time.Now(), 50)
	if err != nil {
		return 0, err
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := range due {
		acc := due[i]
		// Claim first: push next_check_at out so another sweep (or a
		// restart mid-check) does not double-check. The real next time
		// is written by applyHealthOutcome.
		claimed, cerr := u.accounts.ClaimAccountHealthCheck(ctx, acc.WorkspaceID, acc.ID,
			time.Now().Add(2*time.Minute))
		if cerr != nil || !claimed {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(acc domain.MuseAccount) {
			defer wg.Done()
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			light := !u.fullCheckDue(cctx, &acc)
			if _, herr := u.checkAccountHealth(cctx, &acc, "", light); herr == nil {
				mu.Lock()
				checked++
				mu.Unlock()
			}
		}(acc)
	}
	wg.Wait()
	return checked, nil
}

// RunHealthChecker is the periodic sweep loop (started in main). It ticks
// frequently and lets next_check_at decide what is actually due, so
// interval setting changes take effect without a restart.
func (u *AccountUseCase) RunHealthChecker(ctx context.Context, tick time.Duration) {
	if tick <= 0 {
		tick = 15 * time.Second
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = u.SweepHealthChecksOnce(ctx)
		}
	}
}
