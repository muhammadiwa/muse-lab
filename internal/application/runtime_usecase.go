package application

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// RuntimeUseCase submits tasks/runs durably and executes them via the
// worker (EP-03). Execution is asynchronous: submit freezes the active
// agent version, the worker claims the run under a lease, validates,
// builds the context snapshot, and streams the provider events into
// run_events with per-run sequence numbers.
type RuntimeUseCase struct {
	runtime ports.RuntimeRepository
	agents  *AgentUseCase
	audit   *AuditService
	log     *slog.Logger
	tickets *WSTicketService

	approvals ports.ApprovalRepository
	tools     ports.ToolPolicyRepository
	rooms     ports.RoomRepository
	files     ports.FileStore
	secrets   ports.SecretRepository
	vault     ports.Vault
	mcpClient ports.MCPClient

	threadBindingOff bool
	notifier         EventNotifier
	settings         WorkspaceSettingsReader
	knowledge        KnowledgeRetriever
	accounts         ports.AccountRepository

	toolMu       sync.RWMutex
	toolHandlers map[string]ports.ToolHandler
}

func NewRuntimeUseCase(
	runtime ports.RuntimeRepository,
	agents *AgentUseCase,
	approvals ports.ApprovalRepository,
	tools ports.ToolPolicyRepository,
	rooms ports.RoomRepository,
	audit *AuditService,
	log *slog.Logger,
) *RuntimeUseCase {
	return &RuntimeUseCase{
		runtime: runtime, agents: agents, audit: audit, log: log,
		approvals: approvals, tools: tools, rooms: rooms,
		tickets:      NewWSTicketService(30 * time.Second),
		toolHandlers: make(map[string]ports.ToolHandler),
	}
}

// SetFileStore wires the room attachment byte store (nil disables uploads).
func (u *RuntimeUseCase) SetFileStore(fs ports.FileStore) { u.files = fs }

// SetSecretVault wires MCP server secret encryption (nil keeps server
// secrets unavailable; servers then cannot store credentials).
func (u *RuntimeUseCase) SetSecretVault(vault ports.Vault, secrets ports.SecretRepository) {
	u.vault = vault
	u.secrets = secrets
}

// SetMCPClient wires the external MCP server client used for probe,
// discovery, test calls, and gateway execution (nil keeps execution
// honest handler_unavailable).
func (u *RuntimeUseCase) SetMCPClient(c ports.MCPClient) { u.mcpClient = c }

// SetSettingsReader wires workspace settings (destructive-tool approval).
func (u *RuntimeUseCase) SetSettingsReader(r WorkspaceSettingsReader) { u.settings = r }

// SetKnowledgeRetriever wires assigned-knowledge retrieval into agent runs.
func (u *RuntimeUseCase) SetKnowledgeRetriever(k KnowledgeRetriever) { u.knowledge = k }

// SetNotifier wires M6 event notifications (approval pending, run
// terminal). Nil disables notifications.
func (u *RuntimeUseCase) SetNotifier(n EventNotifier) { u.notifier = n }

// SetAccountRepository wires account health writes for M8-B failover
// marking. Nil disables marking (failover itself still works).
func (u *RuntimeUseCase) SetAccountRepository(r ports.AccountRepository) { u.accounts = r }

// SetThreadBindingDisabled turns off provider node-lane reuse
// (kill switch MUSE_THREAD_BINDING=0); every run then gets a fresh node.
func (u *RuntimeUseCase) SetThreadBindingDisabled(off bool) { u.threadBindingOff = off }

// Version returns one immutable agent version (executor load path).
func (u *AgentUseCase) Version(ctx context.Context, workspaceID, versionID uuid.UUID) (*domain.AgentVersion, error) {
	return u.agents.GetAgentVersion(ctx, workspaceID, versionID)
}

// credentialForAccount decrypts the account secret for one provider call.
// An account without a secret reference yields an empty credential, which
// providers that need none (mock) accept.
func (u *AgentUseCase) credentialForAccount(ctx context.Context, acc *domain.MuseAccount) (string, error) {
	if acc.SecretRefID == nil || u.secrets == nil || u.vault == nil {
		return "", nil
	}
	secret, err := u.secrets.GetSecretRef(ctx, *acc.SecretRefID)
	if err != nil {
		return "", err
	}
	dec, err := u.vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
	if err != nil {
		return "", domain.ErrUnauthenticated
	}
	return string(dec), nil
}

func traceUUIDFrom(ctx context.Context) uuid.UUID {
	if id, err := uuid.Parse(TraceIDFrom(ctx)); err == nil && id != uuid.Nil {
		return id
	}
	return uuid.New()
}

func keyPtr(key string) *string {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	return &key
}

func validateTaskInput(input map[string]any) error {
	if s, ok := input["prompt"].(string); ok && strings.TrimSpace(s) != "" {
		return nil
	}
	for _, m := range parseContextMessages(input) {
		if strings.TrimSpace(m.Content) != "" {
			return nil
		}
	}
	return domain.ErrInvalidInput
}

type SubmitTaskInput struct {
	WorkspaceID    uuid.UUID
	UserID         uuid.UUID
	AgentID        uuid.UUID
	RoomID         *uuid.UUID
	Title          string
	Description    string
	Input          map[string]any
	ExecutionMode  string
	Priority       int
	IdempotencyKey string
}

// SubmitTask creates a task plus its first queued run with the agent's
// active version frozen (S301). A repeated idempotency key returns the
// existing task and run with replayed=true instead of duplicating.
func (u *RuntimeUseCase) SubmitTask(ctx context.Context, in SubmitTaskInput) (*domain.Task, *domain.TaskRun, bool, error) {
	if in.Input == nil {
		in.Input = map[string]any{}
	}
	if err := validateTaskInput(in.Input); err != nil {
		return nil, nil, false, err
	}
	mode := domain.ExecutionMode(strings.TrimSpace(in.ExecutionMode))
	if mode == "" {
		mode = domain.ExecSingle
	}
	if !mode.IsValid() {
		return nil, nil, false, domain.ErrInvalidInput
	}
	key := keyPtr(in.IdempotencyKey)
	if key != nil {
		if existing, err := u.runtime.GetTaskByIdempotencyKey(ctx, in.WorkspaceID, *key); err == nil {
			runs, lerr := u.runtime.ListRunsByTask(ctx, in.WorkspaceID, existing.ID)
			if lerr != nil {
				return nil, nil, false, lerr
			}
			if len(runs) == 0 {
				return nil, nil, false, domain.ErrConflict
			}
			return existing, &runs[0], true, nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, nil, false, err
		}
	}

	agent, err := u.agents.Get(ctx, in.WorkspaceID, in.AgentID)
	if err != nil {
		return nil, nil, false, err
	}
	if agent.ArchivedAt != nil || agent.ActiveVersionID == nil {
		return nil, nil, false, domain.ErrConflict
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defaultTaskTitle(agent.DisplayName, in.Input)
	}
	taskID := uuid.New()
	task := &domain.Task{
		ID:              taskID,
		WorkspaceID:     in.WorkspaceID,
		RoomID:          in.RoomID,
		Title:           title,
		Description:     nilIfEmpty(in.Description),
		Input:           in.Input,
		CreatedBy:       &in.UserID,
		AssignedAgentID: &in.AgentID,
		Priority:        in.Priority,
		Status:          domain.TaskQueued,
		ExecutionMode:   mode,
		IdempotencyKey:  key,
	}
	run := &domain.TaskRun{
		ID:             uuid.New(),
		WorkspaceID:    in.WorkspaceID,
		TaskID:         taskID,
		AgentID:        in.AgentID,
		AgentVersionID: *agent.ActiveVersionID,
		RunNo:          1,
		Status:         domain.RunQueued,
		TraceID:        traceUUIDFrom(ctx),
		IdempotencyKey: key,
	}
	if err := u.runtime.CreateTaskWithRun(ctx, task, run); err != nil {
		if errors.Is(err, domain.ErrConflict) && key != nil {
			// Lost an idempotent-submit race: return the winner.
			if existing, gerr := u.runtime.GetTaskByIdempotencyKey(ctx, in.WorkspaceID, *key); gerr == nil {
				runs, lerr := u.runtime.ListRunsByTask(ctx, in.WorkspaceID, existing.ID)
				if lerr == nil && len(runs) > 0 {
					return existing, &runs[0], true, nil
				}
			}
		}
		return nil, nil, false, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "task.created",
		ResourceType: "task", ResourceID: task.ID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"agent_id": in.AgentID.String(), "run_id": run.ID.String()},
	})
	return task, run, false, nil
}

func defaultTaskTitle(agentName string, input map[string]any) string {
	if s, ok := input["prompt"].(string); ok {
		if p := strings.TrimSpace(s); p != "" {
			if len(p) > 80 {
				p = p[:80]
			}
			return agentName + ": " + p
		}
	}
	return agentName + " task"
}

type StartRunInput struct {
	WorkspaceID    uuid.UUID
	UserID         uuid.UUID
	TaskID         uuid.UUID
	IdempotencyKey string
	// ParentRunID links a manual retry run to the failed run it follows.
	ParentRunID *uuid.UUID
}

// StartRun queues the next run of a task, freezing the agent's currently
// active version (S301). Repeating the idempotency key returns the same run.
func (u *RuntimeUseCase) StartRun(ctx context.Context, in StartRunInput) (*domain.TaskRun, bool, error) {
	task, err := u.runtime.GetTask(ctx, in.WorkspaceID, in.TaskID)
	if err != nil {
		return nil, false, err
	}
	key := keyPtr(in.IdempotencyKey)
	if key != nil {
		if existing, err := u.runtime.GetRunByIdempotencyKey(ctx, in.WorkspaceID, *key); err == nil {
			if existing.TaskID != in.TaskID {
				return nil, false, domain.ErrConflict
			}
			return existing, true, nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, false, err
		}
	}
	agent, err := u.agentForTask(ctx, task)
	if err != nil {
		return nil, false, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		runs, err := u.runtime.ListRunsByTask(ctx, in.WorkspaceID, in.TaskID)
		if err != nil {
			return nil, false, err
		}
		maxNo := 0
		for _, r := range runs {
			if r.RunNo > maxNo {
				maxNo = r.RunNo
			}
		}
		run := &domain.TaskRun{
			ID:             uuid.New(),
			WorkspaceID:    in.WorkspaceID,
			TaskID:         in.TaskID,
			AgentID:        agent.ID,
			AgentVersionID: *agent.ActiveVersionID,
			ParentRunID:    in.ParentRunID,
			RunNo:          maxNo + 1,
			Status:         domain.RunQueued,
			TraceID:        traceUUIDFrom(ctx),
			IdempotencyKey: key,
		}
		if err := u.runtime.CreateRun(ctx, run); err != nil {
			lastErr = err
			if key != nil {
				if existing, gerr := u.runtime.GetRunByIdempotencyKey(ctx, in.WorkspaceID, *key); gerr == nil && existing.TaskID == in.TaskID {
					return existing, true, nil
				}
			}
			if errors.Is(err, domain.ErrConflict) {
				continue
			}
			return nil, false, err
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &in.WorkspaceID,
			ActorType:   "user", ActorID: in.UserID.String(), Action: "run.created",
			ResourceType: "task_run", ResourceID: run.ID.String(), Result: "success",
			TraceID:  TraceIDFrom(ctx),
			Metadata: map[string]any{"task_id": in.TaskID.String(), "run_no": run.RunNo},
		})
		return run, false, nil
	}
	return nil, false, lastErr
}

func (u *RuntimeUseCase) agentForTask(ctx context.Context, task *domain.Task) (*domain.Agent, error) {
	if task.AssignedAgentID == nil {
		return nil, domain.ErrInvalidInput
	}
	agent, err := u.agents.Get(ctx, task.WorkspaceID, *task.AssignedAgentID)
	if err != nil {
		return nil, err
	}
	if agent.ArchivedAt != nil || agent.ActiveVersionID == nil {
		return nil, domain.ErrConflict
	}
	return agent, nil
}

func (u *RuntimeUseCase) GetTask(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Task, error) {
	return u.runtime.GetTask(ctx, workspaceID, id)
}

// GetRun returns one run in the workspace.
func (u *RuntimeUseCase) GetRun(ctx context.Context, workspaceID, runID uuid.UUID) (*domain.TaskRun, error) {
	return u.runtime.GetRun(ctx, workspaceID, runID)
}

func (u *RuntimeUseCase) ListRuns(ctx context.Context, workspaceID, taskID uuid.UUID) ([]domain.TaskRun, error) {
	return u.runtime.ListRunsByTask(ctx, workspaceID, taskID)
}

func (u *RuntimeUseCase) ListRunsPaged(ctx context.Context, workspaceID, taskID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.TaskRun], error) {
	return u.runtime.ListRunsByTaskPaged(ctx, workspaceID, taskID, page)
}

// RunDetail is a run plus its persisted events in sequence order.
type RunDetail struct {
	Run    *domain.TaskRun
	Events []domain.RunEvent
}

func (u *RuntimeUseCase) GetRunDetail(ctx context.Context, workspaceID, runID uuid.UUID) (*RunDetail, error) {
	run, err := u.runtime.GetRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	events, err := u.runtime.ListRunEvents(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return &RunDetail{Run: run, Events: events}, nil
}

// ListRunEvents returns events after the given sequence cursor in order
// (S401 replay). The run must exist in the workspace.
func (u *RuntimeUseCase) ListRunEvents(ctx context.Context, workspaceID, runID uuid.UUID, after int64) ([]domain.RunEvent, error) {
	if _, err := u.runtime.GetRun(ctx, workspaceID, runID); err != nil {
		return nil, err
	}
	return u.runtime.ListRunEventsAfter(ctx, workspaceID, runID, after)
}

// CancelRunResult reports the persisted cancel state of a run.
type CancelRunResult struct {
	Run                    *domain.TaskRun
	ProviderSupportsCancel bool
}

// CancelRun persists a cancellation request for a non-terminal run (S403).
// A queued run is cancelled immediately; a claimed run is cancelled
// cooperatively by its worker, which observes the persisted flag. When
// the provider does not support cooperative cancel, the flag still takes
// effect at the next stream boundary — success is never faked.
func (u *RuntimeUseCase) CancelRun(ctx context.Context, workspaceID, userID, runID uuid.UUID) (*CancelRunResult, error) {
	run, err := u.runtime.GetRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run.Status.IsTerminal() {
		return nil, domain.ErrConflict
	}
	updated, err := u.runtime.RequestCancel(ctx, workspaceID, runID, userID)
	if err != nil {
		return nil, err
	}
	if updated.Status == domain.RunQueued {
		if cerr := u.runtime.CancelQueuedRun(ctx, workspaceID, runID); cerr == nil {
			fresh, gerr := u.runtime.GetRun(ctx, workspaceID, runID)
			if gerr != nil {
				return nil, gerr
			}
			u.audit.Record(ctx, &ports.AuditEvent{
				WorkspaceID: &workspaceID,
				ActorType:   "user", ActorID: userID.String(), Action: "run.cancelled",
				ResourceType: "task_run", ResourceID: runID.String(), Result: "success",
				TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"via": "queued"},
			})
			if u.notifier != nil {
				u.notifier.NotifyRunTerminal(ctx, fresh, domain.RunCancelled, "")
			}
			return &CancelRunResult{Run: fresh, ProviderSupportsCancel: false}, nil
		} else if !errors.Is(cerr, domain.ErrConflict) {
			return nil, cerr
		}
		// Lost the race to claim: fall through to the cooperative path.
	}
	supports := u.providerSupportsCancel(ctx, workspaceID, updated.AgentID)
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "run.cancel_requested",
		ResourceType: "task_run", ResourceID: runID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"provider_supports_cancel": supports},
	})
	return &CancelRunResult{Run: updated, ProviderSupportsCancel: supports}, nil
}

func (u *RuntimeUseCase) providerSupportsCancel(ctx context.Context, workspaceID, agentID uuid.UUID) bool {
	_, acc, err := u.agents.ResolveBinding(ctx, workspaceID, agentID)
	if err != nil {
		return false
	}
	provider, err := u.agents.providerFor(acc.ProviderKey)
	if err != nil {
		return false
	}
	caps, err := provider.Capabilities(ctx)
	return err == nil && caps.SupportsCancel
}

// RetryRun queues a manual follow-up run for a failed run, linked through
// parent_run_id (S403). Automatic retries are limited to transient
// failures inside the executor; this is the operator-driven path.
func (u *RuntimeUseCase) RetryRun(ctx context.Context, workspaceID, userID, runID uuid.UUID, idempotencyKey string) (*domain.TaskRun, bool, error) {
	failed, err := u.runtime.GetRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, false, err
	}
	if failed.Status != domain.RunFailed {
		return nil, false, domain.ErrConflict
	}
	return u.StartRun(ctx, StartRunInput{
		WorkspaceID:    workspaceID,
		UserID:         userID,
		TaskID:         failed.TaskID,
		IdempotencyKey: idempotencyKey,
		ParentRunID:    &failed.ID,
	})
}
