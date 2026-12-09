package domain

import (
	"testing"
	"time"
)

func TestAgentPresenceHeartbeatFreshness(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-10 * time.Second)
	stale := now.Add(-HeartbeatFreshWindow - time.Second)
	edge := now.Add(-HeartbeatFreshWindow)

	cases := []struct {
		name string
		a    Agent
		want AgentStatus
	}{
		{"busy fresh heartbeat", Agent{Status: AgentBusy, LastHeartbeatAt: &fresh}, AgentBusy},
		{"busy at freshness edge", Agent{Status: AgentBusy, LastHeartbeatAt: &edge}, AgentBusy},
		{"busy stale heartbeat", Agent{Status: AgentBusy, LastHeartbeatAt: &stale}, AgentIdle},
		{"busy never heartbeated", Agent{Status: AgentBusy}, AgentIdle},
		{"ready stale heartbeat stays ready", Agent{Status: AgentReady, LastHeartbeatAt: &stale}, AgentReady},
		{"disabled fresh heartbeat stays disabled", Agent{Status: AgentDisabled, LastHeartbeatAt: &fresh}, AgentDisabled},
		{"draft passes through", Agent{Status: AgentDraft}, AgentDraft},
		{"error passes through", Agent{Status: AgentError, LastHeartbeatAt: &stale}, AgentError},
	}
	for _, tc := range cases {
		if got := tc.a.Presence(now); got != tc.want {
			t.Errorf("%s: Presence = %s, want %s", tc.name, got, tc.want)
		}
	}
}
