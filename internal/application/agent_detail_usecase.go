package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AgentTaskEntry enriches a task with this agent's run count and latest
// run status for the agent detail task history (S801).
type AgentTaskEntry struct {
	Task            domain.Task
	RunCount        int
	LatestRunStatus *domain.RunStatus
}

// ListAgentTasks returns tasks that have runs by this agent, newest first,
// enriched with per-agent run counts (S801).
func (u *RuntimeUseCase) ListAgentTasks(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]AgentTaskEntry, error) {
	if _, err := u.agents.Get(ctx, workspaceID, agentID); err != nil {
		return nil, err
	}
	tasks, err := u.runtime.ListTasksByAgent(ctx, workspaceID, agentID, limit)
	if err != nil {
		return nil, err
	}
	entries := make([]AgentTaskEntry, 0, len(tasks))
	for i := range tasks {
		entry := AgentTaskEntry{Task: tasks[i]}
		runs, err := u.runtime.ListRunsByTask(ctx, workspaceID, tasks[i].ID)
		if err != nil {
			return nil, err
		}
		latestNo := 0
		for _, r := range runs {
			if r.AgentID != agentID {
				continue
			}
			entry.RunCount++
			if r.RunNo >= latestNo {
				latestNo = r.RunNo
				status := r.Status
				entry.LatestRunStatus = &status
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// ListAgentTasksPaged returns one enriched page of agent tasks; run
// counts are computed only for the returned page.
func (u *RuntimeUseCase) ListAgentTasksPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[AgentTaskEntry], error) {
	if _, err := u.agents.Get(ctx, workspaceID, agentID); err != nil {
		return domain.PageResult[AgentTaskEntry]{}, err
	}
	tasks, err := u.runtime.ListTasksByAgentPaged(ctx, workspaceID, agentID, page)
	if err != nil {
		return domain.PageResult[AgentTaskEntry]{}, err
	}
	entries := make([]AgentTaskEntry, 0, len(tasks.Items))
	for i := range tasks.Items {
		entry := AgentTaskEntry{Task: tasks.Items[i]}
		runs, err := u.runtime.ListRunsByTask(ctx, workspaceID, tasks.Items[i].ID)
		if err != nil {
			return domain.PageResult[AgentTaskEntry]{}, err
		}
		latestNo := 0
		for _, r := range runs {
			if r.AgentID != agentID {
				continue
			}
			entry.RunCount++
			if r.RunNo >= latestNo {
				latestNo = r.RunNo
				status := r.Status
				entry.LatestRunStatus = &status
			}
		}
		entries = append(entries, entry)
	}
	return domain.PageResult[AgentTaskEntry]{Items: entries, Meta: tasks.Meta}, nil
}

// ListAgentLogsPaged returns one page of run events, newest first.
func (u *RuntimeUseCase) ListAgentLogsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error) {
	if _, err := u.agents.Get(ctx, workspaceID, agentID); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	return u.runtime.ListAgentRunEventsPaged(ctx, workspaceID, agentID, page)
}

// ListAgentLogs returns the newest run events across this agent's runs
// for the detail logs tab (S801).
func (u *RuntimeUseCase) ListAgentLogs(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]domain.RunEvent, error) {
	if _, err := u.agents.Get(ctx, workspaceID, agentID); err != nil {
		return nil, err
	}
	return u.runtime.ListAgentRunEvents(ctx, workspaceID, agentID, limit)
}

// AgentMetrics returns run outcome aggregates for the detail metrics tab
// (S801/S901 read model).
func (u *RuntimeUseCase) AgentMetrics(ctx context.Context, workspaceID, agentID uuid.UUID) (*domain.AgentRunMetrics, error) {
	if _, err := u.agents.Get(ctx, workspaceID, agentID); err != nil {
		return nil, err
	}
	return u.runtime.AgentRunMetrics(ctx, workspaceID, agentID)
}
