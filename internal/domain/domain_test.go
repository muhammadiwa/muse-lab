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
		{ConnPendingAuth, ConnDegraded, false},
	}
	for _, c := range cases {
		if got := c.from.CanTransition(c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestAgentVersionConfigHashStable(t *testing.T) {
	desc := "persona desc"
	v1 := AgentVersion{PersonaName: "Manager", PersonaDescription: &desc, SystemInstruction: "sys", ProviderKey: "mock", ModelKey: "m", TimeoutSeconds: 900, MaxConcurrency: 1}
	v2 := v1
	if v1.ComputeConfigHash() != v2.ComputeConfigHash() {
		t.Fatal("identical configs must hash identically")
	}
	v2.SystemInstruction = "sys changed"
	if v1.ComputeConfigHash() == v2.ComputeConfigHash() {
		t.Fatal("changed config must change hash")
	}
}
