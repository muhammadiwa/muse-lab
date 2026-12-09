package domain

import "testing"

func TestRunStatusTransitions(t *testing.T) {
	cases := []struct {
		from, to RunStatus
		ok       bool
	}{
		{RunQueued, RunValidating, true},
		{RunQueued, RunRunning, false},
		{RunValidating, RunRunning, true},
		{RunValidating, RunQueued, true},
		{RunRunning, RunStreaming, true},
		{RunRunning, RunSucceeded, false},
		{RunStreaming, RunSucceeded, true},
		{RunStreaming, RunFailed, true},
		{RunStreaming, RunRunning, true},
		{RunSucceeded, RunFailed, false},
		{RunFailed, RunQueued, false},
		{RunCancelled, RunRunning, false},
		{RunQueued, RunQueued, true},
	}
	for _, c := range cases {
		if got := c.from.CanTransition(c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestRunStatusTerminal(t *testing.T) {
	for _, s := range []RunStatus{RunQueued, RunValidating, RunRunning, RunStreaming, RunWaitingApproval} {
		if s.IsTerminal() {
			t.Errorf("%s: got terminal, want non-terminal", s)
		}
	}
	for _, s := range []RunStatus{RunSucceeded, RunFailed, RunCancelled} {
		if !s.IsTerminal() {
			t.Errorf("%s: got non-terminal, want terminal", s)
		}
	}
}

func TestExecutionModeValidity(t *testing.T) {
	for _, m := range []ExecutionMode{ExecSingle, ExecParallel, ExecSequentialReview, ExecA2ARelay} {
		if !m.IsValid() {
			t.Errorf("%s: got invalid, want valid", m)
		}
	}
	if ExecutionMode("bogus").IsValid() {
		t.Errorf("bogus: got valid, want invalid")
	}
}

func TestTaskStatusTerminal(t *testing.T) {
	if !TaskSucceeded.IsTerminal() || !TaskFailed.IsTerminal() || !TaskCancelled.IsTerminal() {
		t.Errorf("succeeded/failed/cancelled must be terminal")
	}
	if TaskQueued.IsTerminal() || TaskRunning.IsTerminal() || TaskDraft.IsTerminal() {
		t.Errorf("queued/running/draft must be non-terminal")
	}
}
