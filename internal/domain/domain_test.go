package domain

import "testing"

func TestConnectionStatusTransitions(t *testing.T) {
	cases := []struct {
		from, to ConnectionStatus
		ok       bool
	}{
		{ConnPendingAuth, ConnConnected, true},
		{ConnConnected, ConnDegraded, true},
		{ConnConnected, ConnReconnectReq, true},
		{ConnDegraded, ConnConnected, true},
		{ConnReconnectReq, ConnConnected, true},
		{ConnDisconnected, ConnPendingAuth, true},
		{ConnArchived, ConnConnected, false},
		// M8-B: a first connect/reconnect health check that fails
		// transiently lands in degraded (+cooldown), and an auth
		// failure lands in reconnect_required.
		{ConnPendingAuth, ConnDegraded, true},
		{ConnPendingAuth, ConnReconnectReq, true},
		{ConnDisconnected, ConnDegraded, true},
		{ConnDegraded, ConnReconnectReq, true},
	}
	for _, c := range cases {
		if got := c.from.CanTransition(c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestAgentVersionConfigHashStable(t *testing.T) {
	temp := 0.7
	v1 := AgentVersion{PersonaName: "Manager", SystemInstruction: "sys", ProviderKey: "mock", ModelKey: "m", Temperature: &temp, TimeoutSeconds: 900, MaxConcurrency: 1, ToolPolicy: map[string]any{"mode": "deny-all"}}
	v2 := v1
	if v1.ComputeConfigHash() != v2.ComputeConfigHash() {
		t.Fatal("identical configs must hash identically")
	}
	v2.SystemInstruction = "sys changed"
	if v1.ComputeConfigHash() == v2.ComputeConfigHash() {
		t.Fatal("changed config must change hash")
	}
	// S102: temperature and policy changes must change the hash too.
	v3 := v1
	temp2 := 0.2
	v3.Temperature = &temp2
	if v1.ComputeConfigHash() == v3.ComputeConfigHash() {
		t.Fatal("changed temperature must change hash")
	}
	v4 := v1
	v4.ToolPolicy = map[string]any{"mode": "allow-list"}
	if v1.ComputeConfigHash() == v4.ComputeConfigHash() {
		t.Fatal("changed tool policy must change hash")
	}
	v5 := v1
	v5.ContextPolicy = map[string]any{"max_messages": 99}
	if v1.ComputeConfigHash() == v5.ComputeConfigHash() {
		t.Fatal("changed context policy must change hash")
	}
}

func TestAgentStatusTransitions(t *testing.T) {
	cases := []struct {
		from, to AgentStatus
		ok       bool
	}{
		{AgentDraft, AgentReady, true},
		{AgentDraft, AgentArchived, true},
		{AgentDraft, AgentBusy, false},
		{AgentReady, AgentIdle, true},
		{AgentReady, AgentBusy, false},
		{AgentIdle, AgentBusy, true},
		{AgentBusy, AgentIdle, true},
		{AgentBusy, AgentArchived, false},
		{AgentDegraded, AgentIdle, true},
		{AgentError, AgentIdle, true},
		{AgentDisabled, AgentReady, true},
		{AgentDisabled, AgentIdle, true},
		{AgentArchived, AgentIdle, false},
		{AgentReady, AgentReady, true},
	}
	for _, c := range cases {
		if got := c.from.CanTransition(c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v want %v", c.from, c.to, got, c.ok)
		}
	}
}
