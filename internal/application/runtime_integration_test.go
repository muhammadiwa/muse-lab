package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/filestore"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// slowMock is a mock-shaped provider whose stream pauses between events so
// tests can kill the worker mid-run (restart recovery, QA-005/QA-006).
type slowMock struct {
	*mock.Adapter
	delay time.Duration
}

func (s *slowMock) ProviderKey() string { return "slowmock" }

func (s *slowMock) Execute(_ context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	if req.UserPrompt == "" {
		return nil, domain.ErrInvalidInput
	}
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	return &slowStream{tokens: chunkRunes(reply, 12), delay: s.delay}, nil
}

type slowStream struct {
	tokens []string
	idx    int
	delay  time.Duration
}

func (s *slowStream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	if s.delay > 0 {
		select {
		case <-ctx.Done():
			return ports.ExecutionEvent{}, ctx.Err()
		case <-time.After(s.delay):
		}
	}
	if err := ctx.Err(); err != nil {
		return ports.ExecutionEvent{}, err
	}
	if s.idx < len(s.tokens) {
		t := s.tokens[s.idx]
		s.idx++
		return ports.ExecutionEvent{Kind: "token", Text: t}, nil
	}
	if s.idx == len(s.tokens) {
		s.idx++
		return ports.ExecutionEvent{Kind: "done", Usage: map[string]any{
			"input_units": len(s.tokens), "output_units": len(s.tokens),
		}}, nil
	}
	return ports.ExecutionEvent{}, errors.New("EOF")
}

func chunkRunes(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}

type singleEventStream struct {
	ev   ports.ExecutionEvent
	sent bool
}

func (s *singleEventStream) Next(context.Context) (ports.ExecutionEvent, error) {
	if s.sent {
		return ports.ExecutionEvent{}, errors.New("EOF")
	}
	s.sent = true
	return s.ev, nil
}

// flakyMock fails a configurable number of times per task, then succeeds.
// The failure counter resets on success so retries after a lost claim
// race against the dev API worker stay deterministic.
type flakyMock struct {
	*mock.Adapter
	key          string
	mu           sync.Mutex
	failTimes    int
	code         string
	retrySecs    *int
	sinceSuccess int
	total        int
}

func (f *flakyMock) ProviderKey() string { return f.key }

func (f *flakyMock) Execute(_ context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	f.mu.Lock()
	f.total++
	f.sinceSuccess++
	n := f.sinceSuccess
	f.mu.Unlock()
	if n <= f.failTimes {
		return &singleEventStream{ev: ports.ExecutionEvent{
			Kind: "error", Code: f.code, RetryAfterSeconds: f.retrySecs,
		}}, nil
	}
	f.mu.Lock()
	f.sinceSuccess = 0
	f.mu.Unlock()
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	return &slowStream{tokens: chunkRunes(reply, 12)}, nil
}

func (f *flakyMock) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.total
}

// noCancelMock streams slowly but honestly reports SupportsCancel=false.
type noCancelMock struct {
	*mock.Adapter
	delay time.Duration
}

func (m *noCancelMock) ProviderKey() string { return "nocancel" }

func (m *noCancelMock) Capabilities(context.Context) (ports.Capabilities, error) {
	return ports.Capabilities{SupportsStream: true, SupportsCancel: false, SupportsHealthCheck: true}, nil
}

func (m *noCancelMock) Execute(_ context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	if req.UserPrompt == "" {
		return nil, domain.ErrInvalidInput
	}
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	return &slowStream{tokens: chunkRunes(reply, 12), delay: m.delay}, nil
}

// toolScriptProvider emits scripted tool_call_req events, then a normal
// token reply and done, like a model that requests tools mid-turn.
type toolScriptProvider struct {
	*mock.Adapter
	mu    sync.Mutex
	calls []ports.ToolCallRequest
}

func (p *toolScriptProvider) ProviderKey() string { return "toolmock" }

func (p *toolScriptProvider) setCalls(calls []ports.ToolCallRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = calls
}

func (p *toolScriptProvider) Execute(_ context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	if req.UserPrompt == "" {
		return nil, domain.ErrInvalidInput
	}
	p.mu.Lock()
	calls := append([]ports.ToolCallRequest(nil), p.calls...)
	p.mu.Unlock()
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	return &toolScriptStream{calls: calls, tokens: chunkRunes(reply, 12)}, nil
}

type toolScriptStream struct {
	calls    []ports.ToolCallRequest
	tokens   []string
	ci       int
	ti       int
	doneSent bool
}

func (s *toolScriptStream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	if err := ctx.Err(); err != nil {
		return ports.ExecutionEvent{}, err
	}
	if s.ci < len(s.calls) {
		tc := s.calls[s.ci]
		s.ci++
		return ports.ExecutionEvent{Kind: "tool_call_req", ToolCall: &tc}, nil
	}
	if s.ti < len(s.tokens) {
		t := s.tokens[s.ti]
		s.ti++
		return ports.ExecutionEvent{Kind: "token", Text: t}, nil
	}
	if !s.doneSent {
		s.doneSent = true
		return ports.ExecutionEvent{Kind: "done", Usage: map[string]any{
			"input_units": 1, "output_units": len(s.tokens),
		}}, nil
	}
	return ports.ExecutionEvent{}, errors.New("EOF")
}

// recordingHandler counts gateway executions and echoes the text argument.
type recordingHandler struct {
	mu    sync.Mutex
	calls int
}

func (h *recordingHandler) ExecuteTool(_ context.Context, req ports.ToolExecutionRequest) (map[string]any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	return map[string]any{"echo": req.Arguments["text"]}, nil
}

func (h *recordingHandler) callCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

// Integration coverage for EP-03 (S301-S304) against a real database:
// idempotent submit, lease claim race, mock dispatch end-to-end, restart
// recovery without duplicate events, attempt exhaustion, ACL snapshot,
// and no-binding failure. Skipped when TEST_DATABASE_URL is not provided.
func TestAgentEP03RuntimeIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x33}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	slow := &slowMock{Adapter: mock.New(), delay: 40 * time.Millisecond}
	retryOne := 1
	flaky := &flakyMock{Adapter: mock.New(), key: "flaky", failTimes: 2, code: "rate_limited", retrySecs: &retryOne}
	perm := &flakyMock{Adapter: mock.New(), key: "permfail", failTimes: 1 << 30, code: "unauthorized"}
	nocancel := &noCancelMock{Adapter: mock.New(), delay: 40 * time.Millisecond}
	toolProv := &toolScriptProvider{Adapter: mock.New()}
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New(), slow, flaky, perm, nocancel, toolProv)
	accounts := NewAccountUseCase(store, store, store, v, mock.New(), audit, slow, flaky, perm, nocancel, toolProv)
	runtimeSvc := NewRuntimeUseCase(store, agents, store, store, store, audit, log)
	echoH := &recordingHandler{}
	guardedH := &recordingHandler{}
	fetchH := &recordingHandler{}
	runtimeSvc.RegisterToolHandler("echo", echoH)
	runtimeSvc.RegisterToolHandler("guarded", guardedH)
	runtimeSvc.RegisterToolHandler("fetch", fetchH)
	runtimeSvc.SetFileStore(filestore.NewLocal(t.TempDir()))

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	suffix := uuid.NewString()[:8]
	slugOf := func(name string) string { return name + "-" + suffix }

	makeAgent := func(name, persona, providerKey string, ctxPol map[string]any) (*domain.Agent, *domain.AgentVersion) {
		a, err := agents.Create(ctx, CreateAgentInput{
			WorkspaceID: wsID, UserID: userID, Slug: slugOf(name), DisplayName: name,
		})
		if err != nil {
			t.Fatalf("create agent %s: %v", name, err)
		}
		ver, err := agents.CreateVersion(ctx, CreateVersionInput{
			WorkspaceID: wsID, UserID: userID, AgentID: a.ID,
			PersonaName: persona, SystemInstruction: "sys", ProviderKey: providerKey,
			ContextPolicy: ctxPol,
		})
		if err != nil {
			t.Fatalf("create version %s: %v", name, err)
		}
		if err := agents.Publish(ctx, wsID, userID, a.ID, ver.ID); err != nil {
			t.Fatalf("publish %s: %v", name, err)
		}
		return a, ver
	}
	bindAccount := func(agentID uuid.UUID, providerKey string) {
		acc, err := accounts.Connect(ctx, ConnectAccountInput{
			WorkspaceID: wsID, UserID: userID, ProviderKey: providerKey,
			Credential: "ep03-credential-" + uuid.NewString(),
		})
		if err != nil {
			t.Fatalf("connect %s: %v", providerKey, err)
		}
		checked, err := accounts.HealthCheck(ctx, wsID, acc.ID)
		if err != nil {
			t.Fatalf("health check: %v", err)
		}
		if checked.ConnectionStatus != domain.ConnConnected {
			t.Fatalf("account status = %s, want connected", checked.ConnectionStatus)
		}
		if err := agents.SetBindings(ctx, wsID, userID, agentID, []BindingInput{
			{AccountID: acc.ID, Role: domain.BindingPrimary},
		}); err != nil {
			t.Fatalf("set bindings: %v", err)
		}
	}
	// The dev API worker polls the same queue, so sections poll for the
	// terminal state instead of assuming this process claims every run.
	drain := func(owner string) {
		deadline := time.Now().Add(60 * time.Second)
		for {
			var pending int
			if err := pool.QueryRow(ctx, `
				SELECT count(*) FROM task_runs
				WHERE status IN ('queued','validating','running','streaming')`).Scan(&pending); err != nil {
				t.Fatalf("count pending runs: %v", err)
			}
			if pending == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("drain timeout: %d runs still pending", pending)
			}
			if _, err := runtimeSvc.ProcessNext(ctx, owner); err != nil {
				t.Logf("drain nudge: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitDone := func(runID uuid.UUID, owner string) *RunDetail {
		deadline := time.Now().Add(30 * time.Second)
		for {
			detail, err := runtimeSvc.GetRunDetail(ctx, wsID, runID)
			if err == nil && detail.Run.Status.IsTerminal() {
				return detail
			}
			if time.Now().After(deadline) {
				t.Fatalf("run %s not terminal before deadline (last err=%v)", runID, err)
			}
			_, _ = runtimeSvc.ProcessNext(ctx, owner)
			time.Sleep(50 * time.Millisecond)
		}
	}
	assertContiguous := func(detail *RunDetail) {
		seen := map[int64]bool{}
		for i, ev := range detail.Events {
			want := int64(i + 1)
			if ev.SequenceNo != want {
				t.Fatalf("event[%d] sequence_no = %d, want %d (gap or duplicate)", i, ev.SequenceNo, want)
			}
			if seen[ev.SequenceNo] {
				t.Fatalf("duplicate sequence_no %d", ev.SequenceNo)
			}
			seen[ev.SequenceNo] = true
		}
	}

	ctxPol := map[string]any{"max_messages": 2, "max_files": 1}
	agentMain, verMain := makeAgent("ep03-main", "EP03 Persona", "slowmock", ctxPol)
	bindAccount(agentMain.ID, "slowmock")
	// Recovery runs on the real mock provider so that whichever worker
	// reclaims the expired lease (this test process or the dev API) can
	// execute it; slowmock is not registered in the dev API binary. The
	// fixture account carries no secret reference, so no worker needs to
	// decrypt anything (mock execution requires no credential).
	agentRec, verRec := makeAgent("ep03-recovery", "EP03 Persona", "mock", nil)
	recAcc := &domain.MuseAccount{
		ID: uuid.New(), WorkspaceID: wsID, ProviderKey: "mock",
		Label: "ep03-recovery-fixture", ConnectionStatus: domain.ConnConnected,
		CreatedBy: &userID,
	}
	if err := store.CreateAccount(ctx, recAcc); err != nil {
		t.Fatalf("create recovery fixture account: %v", err)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agentRec.ID, []BindingInput{
		{AccountID: recAcc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind recovery fixture: %v", err)
	}

	// S301: idempotent submit (sequential replay + concurrent race).
	idemKey := "ep03-submit-" + uuid.NewString()
	task1, run1, replayed, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
		Input: map[string]any{"prompt": "tugas idempotent"}, IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("submit task: %v", err)
	}
	if replayed || run1.AgentVersionID != verMain.ID || run1.RunNo != 1 || run1.TraceID == uuid.Nil {
		t.Fatalf("first run = %+v replayed=%v, want frozen version run_no=1 with trace", run1, replayed)
	}
	_, run1Again, replayed, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
		Input: map[string]any{"prompt": "tugas idempotent"}, IdempotencyKey: idemKey,
	})
	if err != nil || !replayed || run1Again.ID != run1.ID {
		t.Fatalf("replay submit = %+v replayed=%v err=%v, want same run", run1Again, replayed, err)
	}

	raceKey := "ep03-race-" + uuid.NewString()
	var wg sync.WaitGroup
	runIDs := make(chan uuid.UUID, 8)
	created := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, r, rep, rerr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
				WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
				Input: map[string]any{"prompt": "balapan submit"}, IdempotencyKey: raceKey,
			})
			if rerr != nil {
				t.Errorf("concurrent submit: %v", rerr)
				return
			}
			runIDs <- r.ID
			created <- !rep
		}()
	}
	wg.Wait()
	close(runIDs)
	close(created)
	createdCount := 0
	for c := range created {
		if c {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("concurrent submit created %d tasks, want exactly 1", createdCount)
	}
	var firstRaceID uuid.UUID
	seenRace := 0
	for id := range runIDs {
		if firstRaceID == uuid.Nil {
			firstRaceID = id
		}
		if id != firstRaceID {
			t.Fatalf("concurrent submit diverged: run %s != %s", id, firstRaceID)
		}
		seenRace++
	}
	if seenRace != 8 {
		t.Fatalf("concurrent submit results = %d, want 8", seenRace)
	}
	raceTask, err := store.GetTaskByIdempotencyKey(ctx, wsID, raceKey)
	if err != nil {
		t.Fatalf("get race task: %v", err)
	}
	raceRuns, err := store.ListRunsByTask(ctx, wsID, raceTask.ID)
	if err != nil || len(raceRuns) != 1 {
		t.Fatalf("race task runs = %v err=%v, want exactly 1 run", raceRuns, err)
	}

	// S301: StartRun idempotency.
	startKey := "ep03-startrun-" + uuid.NewString()
	run2, replayed, err := runtimeSvc.StartRun(ctx, StartRunInput{
		WorkspaceID: wsID, UserID: userID, TaskID: task1.ID, IdempotencyKey: startKey,
	})
	if err != nil || replayed || run2.RunNo != 2 {
		t.Fatalf("start run = %+v replayed=%v err=%v, want run_no=2", run2, replayed, err)
	}
	run2Again, replayed, err := runtimeSvc.StartRun(ctx, StartRunInput{
		WorkspaceID: wsID, UserID: userID, TaskID: task1.ID, IdempotencyKey: startKey,
	})
	if err != nil || !replayed || run2Again.ID != run2.ID {
		t.Fatalf("start run replay = %+v replayed=%v err=%v, want same run", run2Again, replayed, err)
	}
	drain("w-drain-1")

	// S303: mock dispatch end-to-end via one ProcessNext claim.
	taskE2E, runE2E, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
		Input: map[string]any{"prompt": "kerjakan EP03"},
	})
	if err != nil {
		t.Fatalf("submit e2e: %v", err)
	}
	detail := waitDone(runE2E.ID, "w-e2e")
	if detail.Run.Status != domain.RunSucceeded {
		t.Fatalf("e2e run status = %s (error %v), want succeeded", detail.Run.Status, detail.Run.ErrorCode)
	}
	assertContiguous(detail)
	wantReply := "[EP03 Persona] Saya menerima tugas: kerjakan EP03"
	if detail.Run.ResultSummary == nil || *detail.Run.ResultSummary != wantReply {
		t.Fatalf("e2e result = %v, want %q", detail.Run.ResultSummary, wantReply)
	}
	if detail.Run.Usage == nil {
		t.Fatalf("e2e usage = nil, want provider usage recorded")
	}
	if len(detail.Events) == 0 || detail.Events[len(detail.Events)-1].EventType != "done" {
		t.Fatalf("e2e last event = %+v, want done", detail.Events[len(detail.Events)-1])
	}
	if detail.Run.InputSnapshot == nil || detail.Run.InputSnapshot["config_hash"] != verMain.ConfigHash {
		t.Fatalf("e2e snapshot = %v, want frozen config_hash", detail.Run.InputSnapshot)
	}
	taskE2EAfter, err := runtimeSvc.GetTask(ctx, wsID, taskE2E.ID)
	if err != nil || taskE2EAfter.Status != domain.TaskSucceeded {
		t.Fatalf("e2e task = %+v err=%v, want succeeded", taskE2EAfter, err)
	}

	// S302: two owners never claim the same run. The dev API worker may
	// take a run between submits, so replenish until both claims land.
	submitOne := func(prompt string) {
		if _, _, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
			Input: map[string]any{"prompt": prompt},
		}); serr != nil {
			t.Fatalf("submit %q: %v", prompt, serr)
		}
	}
	submitOne("klaim satu")
	submitOne("klaim dua")
	var claimedA, claimedB *domain.TaskRun
	for attempt := 0; attempt < 20 && claimedB == nil; attempt++ {
		a, aerr := store.ClaimRun(ctx, "owner-a", time.Minute)
		if aerr != nil {
			submitOne("klaim ulangan")
			time.Sleep(50 * time.Millisecond)
			continue
		}
		b, berr := store.ClaimRun(ctx, "owner-b", time.Minute)
		if berr != nil {
			if rerr := store.ReleaseRunLease(ctx, wsID, a.ID, "owner-a"); rerr != nil {
				t.Fatalf("release A on retry: %v", rerr)
			}
			submitOne("klaim ulangan")
			time.Sleep(50 * time.Millisecond)
			continue
		}
		claimedA, claimedB = a, b
	}
	if claimedA == nil || claimedB == nil {
		t.Fatalf("could not claim two distinct runs after retries")
	}
	if claimedA.ID == claimedB.ID {
		t.Fatalf("both owners claimed run %s, want distinct runs", claimedA.ID)
	}
	if err := store.ReleaseRunLease(ctx, wsID, claimedA.ID, "owner-a"); err != nil {
		t.Fatalf("release A: %v", err)
	}
	if err := store.ReleaseRunLease(ctx, wsID, claimedB.ID, "owner-b"); err != nil {
		t.Fatalf("release B: %v", err)
	}
	drain("w-drain-2")

	// S303/QA-005: worker killed mid-stream; a new worker resumes the run
	// without duplicating persisted events.
	_, runRec, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentRec.ID,
		Input: map[string]any{"prompt": "pulihkan saya dengan hati-hati dan teliti"},
	})
	if err != nil {
		t.Fatalf("submit recovery: %v", err)
	}
	// Simulate the durable state of a worker killed mid-stream: it claimed
	// the run, transitioned to running, persisted two token events, then
	// died without heartbeat. The lease then expires and any worker
	// reclaims the run (attempt 2) resuming after the persisted prefix.
	var claimedRec *domain.TaskRun
	for arm := 0; arm < 20 && claimedRec == nil; arm++ {
		c, cerr := store.ClaimRun(ctx, "w-dead", 400*time.Millisecond)
		if cerr == nil && c.ID == runRec.ID {
			claimedRec = c
			break
		}
		if cerr == nil {
			_ = store.ReleaseRunLease(ctx, wsID, c.ID, "w-dead")
		}
		cur, gerr := store.GetRun(ctx, wsID, runRec.ID)
		if gerr == nil && ((cur.LeaseOwner != nil && *cur.LeaseOwner != "w-dead" && !cur.Status.IsTerminal()) || cur.Status.IsTerminal()) {
			// The dev API worker claimed it first; retry on a fresh task.
			_, freshRun, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
				WorkspaceID: wsID, UserID: userID, AgentID: agentRec.ID,
				Input: map[string]any{"prompt": "pulihkan saya dengan hati-hati dan teliti"},
			})
			if serr != nil {
				t.Fatalf("resubmit recovery: %v", serr)
			}
			runRec = freshRun
		}
		time.Sleep(50 * time.Millisecond)
	}
	if claimedRec == nil {
		t.Fatalf("could not claim recovery run as dead worker")
	}
	if terr := store.TransitionRun(ctx, wsID, runRec.ID, "w-dead", ports.RunTransition{
		Status: domain.RunRunning,
	}); terr != nil {
		t.Fatalf("dead worker running transition: %v", terr)
	}
	stream, serr := mock.New().Execute(ctx, ports.ExecuteRequest{
		AgentVersion: verRec, UserPrompt: "pulihkan saya dengan hati-hati dan teliti",
	})
	if serr != nil {
		t.Fatalf("dead worker execute: %v", serr)
	}
	for i := 0; i < 2; i++ {
		ev, nerr := stream.Next(ctx)
		if nerr != nil {
			t.Fatalf("dead worker stream: %v", nerr)
		}
		payload := map[string]any{"kind": ev.Kind}
		if ev.Text != "" {
			payload["text"] = ev.Text
		}
		if _, aerr := store.AppendRunEvent(ctx, wsID, runRec.ID, int64(i+1), ev.Kind, payload); aerr != nil {
			t.Fatalf("dead worker append event: %v", aerr)
		}
	}
	time.Sleep(500 * time.Millisecond) // 400ms lease expired, no heartbeat
	detail = waitDone(runRec.ID, "w-new")
	if detail.Run.Status != domain.RunSucceeded {
		code := ""
		if detail.Run.ErrorCode != nil {
			code = *detail.Run.ErrorCode
		}
		t.Fatalf("recovered run status = %s code=%q attempt=%d, want succeeded", detail.Run.Status, code, detail.Run.Attempt)
	}
	assertContiguous(detail)
	wantRec := "[EP03 Persona] Saya menerima tugas: pulihkan saya dengan hati-hati dan teliti"
	if detail.Run.ResultSummary == nil || *detail.Run.ResultSummary != wantRec {
		t.Fatalf("recovered result = %v, want %q", detail.Run.ResultSummary, wantRec)
	}
	wantEvents := len(chunkRunes(wantRec, 12)) + 1 // tokens + done
	if len(detail.Events) != wantEvents {
		t.Fatalf("recovered events = %d, want %d (no duplicates after resume)", len(detail.Events), wantEvents)
	}
	if detail.Run.Attempt != 2 {
		t.Fatalf("recovered attempt = %d, want 2 (one lease reclaim)", detail.Run.Attempt)
	}
	drain("w-drain-3")

	// S302: lease reclaim beyond max attempts dead-letters the run.
	_, runX, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
		Input: map[string]any{"prompt": "usaha terakhir"},
	})
	if err != nil {
		t.Fatalf("submit attempts: %v", err)
	}
	if _, err := store.ClaimRun(ctx, "dead-owner", time.Minute); err != nil {
		t.Fatalf("claim attempts run: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE task_runs SET attempt = 3, lease_expires_at = now() - interval '1 second'
		WHERE id = $1`, runX.ID); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	detail = waitDone(runX.ID, "w-x")
	if detail.Run.Status != domain.RunFailed || detail.Run.ErrorCode == nil || *detail.Run.ErrorCode != "attempts_exhausted" {
		t.Fatalf("attempts run = status %s code %v, want failed/attempts_exhausted", detail.Run.Status, detail.Run.ErrorCode)
	}

	// S304: persisted snapshot records ACL exclusion and budget drops.
	otherAgent := uuid.New()
	_, runACL, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
		Input: map[string]any{
			"prompt": "ringkas",
			"messages": []any{
				map[string]any{"role": "user", "content": "rahasia agent lain", "allowed_agent_ids": []any{otherAgent.String()}},
				map[string]any{"role": "user", "content": "satu"},
				map[string]any{"role": "assistant", "content": "dua"},
				map[string]any{"role": "user", "content": "tiga"},
			},
			"files": []any{"f1", "f2"},
		},
	})
	if err != nil {
		t.Fatalf("submit acl: %v", err)
	}
	detail = waitDone(runACL.ID, "w-acl")
	if detail.Run.Status != domain.RunSucceeded {
		t.Fatalf("acl run status = %s (error %v), want succeeded", detail.Run.Status, detail.Run.ErrorCode)
	}
	snap := detail.Run.InputSnapshot
	if snap == nil {
		t.Fatalf("acl snapshot = nil, want persisted snapshot")
	}
	if snap["messages_excluded_acl"] != float64(1) || snap["messages_included"] != float64(2) || snap["messages_dropped_budget"] != float64(1) {
		t.Fatalf("acl snapshot messages = %+v, want excluded=1 included=2 dropped=1", snap)
	}
	if snap["files_included"] != float64(1) || snap["files_dropped"] != float64(1) {
		t.Fatalf("acl snapshot files = %+v, want included=1 dropped=1", snap)
	}
	if snap["config_hash"] != verMain.ConfigHash {
		t.Fatalf("acl snapshot config_hash = %v, want frozen hash", snap["config_hash"])
	}

	// S302: agent without binding fails the run durably (no panic, no stub).
	agentNB, _ := makeAgent("ep03-nobind", "NB Persona", "slowmock", nil)
	taskNB, runNB, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agentNB.ID,
		Input: map[string]any{"prompt": "tanpa binding"},
	})
	if err != nil {
		t.Fatalf("submit no-binding: %v", err)
	}
	detail = waitDone(runNB.ID, "w-nb")
	if detail.Run.Status != domain.RunFailed || detail.Run.ErrorCode == nil || *detail.Run.ErrorCode != "no_binding" {
		t.Fatalf("no-binding run = status %s code %v, want failed/no_binding", detail.Run.Status, detail.Run.ErrorCode)
	}
	taskNBAfter, err := runtimeSvc.GetTask(ctx, wsID, taskNB.ID)
	if err != nil || taskNBAfter.Status != domain.TaskFailed {
		t.Fatalf("no-binding task = %+v err=%v, want failed", taskNBAfter, err)
	}

	// --- EP-04 ---

	// S401: replay cursor returns only later events, in order.
	allEv, err := runtimeSvc.ListRunEvents(ctx, wsID, runE2E.ID, 0)
	if err != nil {
		t.Fatalf("list all events: %v", err)
	}
	tailEv, err := runtimeSvc.ListRunEvents(ctx, wsID, runE2E.ID, 2)
	if err != nil {
		t.Fatalf("list tail events: %v", err)
	}
	if len(allEv) < 3 || len(tailEv) != len(allEv)-2 || tailEv[0].SequenceNo != 3 {
		t.Fatalf("tail events = %d first=%v, want %d events starting at 3", len(tailEv), tailEv, len(allEv)-2)
	}
	noneEv, err := runtimeSvc.ListRunEvents(ctx, wsID, runE2E.ID, 9999)
	if err != nil || len(noneEv) != 0 {
		t.Fatalf("events after 9999 = %v err=%v, want empty", noneEv, err)
	}
	if _, err := runtimeSvc.ListRunEvents(ctx, uuid.New(), runE2E.ID, 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-workspace events err = %v, want ErrNotFound", err)
	}

	drain("w-drain-ep04-0")

	// S403: cancel a queued run lands immediately and durably.
	{
		ok := false
		for attemptQ := 0; attemptQ < 5 && !ok; attemptQ++ {
			_, runQ, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
				WorkspaceID: wsID, UserID: userID, AgentID: agentMain.ID,
				Input: map[string]any{"prompt": "batalkan antrean"},
			})
			if serr != nil {
				t.Fatalf("submit queued-cancel: %v", serr)
			}
			res, cerr := runtimeSvc.CancelRun(ctx, wsID, userID, runQ.ID)
			if cerr == nil && res.Run.Status == domain.RunCancelled {
				if res.Run.CancelRequestedAt == nil {
					t.Fatalf("queued cancel missing cancel_requested_at")
				}
				tq, gerr := runtimeSvc.GetTask(ctx, wsID, runQ.TaskID)
				if gerr != nil || tq.Status != domain.TaskCancelled {
					t.Fatalf("queued-cancel task = %+v err=%v, want cancelled", tq, gerr)
				}
				ok = true
				break
			}
			_ = waitDone(runQ.ID, "w-cancel-q")
		}
		if !ok {
			t.Fatalf("queued cancel never landed in 5 attempts")
		}
	}

	// S403: cancel a streaming run. Returns the final detail, the
	// reported provider support, and whether the run ended cancelled.
	attemptStreamingCancel := func(agentID uuid.UUID, prompt string) (*RunDetail, bool, bool) {
		_, runC, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: wsID, UserID: userID, AgentID: agentID,
			Input: map[string]any{"prompt": prompt},
		})
		if serr != nil {
			t.Fatalf("submit streaming-cancel: %v", serr)
		}
		procCtx, stop := context.WithCancel(context.Background())
		defer stop()
		done := make(chan error, 1)
		go func() {
			_, perr := runtimeSvc.ProcessNext(procCtx, "w-cancel")
			done <- perr
		}()
		deadline := time.Now().Add(4 * time.Second)
		started := false
		for time.Now().Before(deadline) {
			d, derr := runtimeSvc.GetRunDetail(ctx, wsID, runC.ID)
			if derr == nil {
				if len(d.Events) >= 1 {
					started = true
					break
				}
				if d.Run.Status.IsTerminal() {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !started {
			stop()
			<-done
			return nil, false, false
		}
		res, cerr := runtimeSvc.CancelRun(ctx, wsID, userID, runC.ID)
		if cerr != nil {
			stop()
			<-done
			return nil, false, false
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			stop()
			<-done
			return nil, false, false
		}
		d, derr := runtimeSvc.GetRunDetail(ctx, wsID, runC.ID)
		if derr != nil {
			return nil, false, false
		}
		return d, res.ProviderSupportsCancel, d.Run.Status == domain.RunCancelled
	}

	// S403: streaming cancel with a cancel-capable provider.
	{
		ok := false
		for i := 0; i < 5 && !ok; i++ {
			d, supports, doneOK := attemptStreamingCancel(agentMain.ID, "batalkan streaming ini sekarang juga dengan segera")
			if doneOK {
				if !supports {
					t.Fatalf("slowmock supports cancel, reported false")
				}
				if d.Run.CancelRequestedAt == nil {
					t.Fatalf("streaming cancel missing cancel_requested_at")
				}
				ok = true
			}
			drain("w-cancel-drain")
		}
		if !ok {
			t.Fatalf("streaming cancel (supporting provider) never landed")
		}
	}

	// S403: streaming cancel without provider support still ends
	// cancelled at the stream boundary and reports support honestly.
	agentNoCancel, _ := makeAgent("ep03-nocancel", "NC Persona", "nocancel", nil)
	bindAccount(agentNoCancel.ID, "nocancel")
	{
		ok := false
		for i := 0; i < 5 && !ok; i++ {
			d, supports, doneOK := attemptStreamingCancel(agentNoCancel.ID, "batalkan tanpa dukungan cancel sama sekali")
			if doneOK {
				if supports {
					t.Fatalf("nocancel reported supports=true, want false")
				}
				if d.Run.CancelRequestedAt == nil {
					t.Fatalf("non-supporting cancel missing cancel_requested_at")
				}
				ok = true
			}
			drain("w-cancel-drain2")
		}
		if !ok {
			t.Fatalf("streaming cancel (non-supporting provider) never landed")
		}
	}

	// S403: transient failures retry automatically with backoff.
	agentFlaky, _ := makeAgent("ep03-flaky", "Flaky Persona", "flaky", nil)
	bindAccount(agentFlaky.ID, "flaky")
	{
		before := flaky.calls()
		start := time.Now()
		var detailFlaky *RunDetail
		for i := 0; i < 5 && detailFlaky == nil; i++ {
			_, runF, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
				WorkspaceID: wsID, UserID: userID, AgentID: agentFlaky.ID,
				Input: map[string]any{"prompt": "retry aku"},
			})
			if serr != nil {
				t.Fatalf("submit flaky: %v", serr)
			}
			d := waitDone(runF.ID, "w-flaky")
			if d.Run.Status == domain.RunSucceeded {
				detailFlaky = d
			}
		}
		if detailFlaky == nil {
			t.Fatalf("transient retry never succeeded in 5 attempts")
		}
		if got := flaky.calls() - before; got != 3 {
			t.Fatalf("flaky executions = %d, want 3 (2 transient failures + success)", got)
		}
		if elapsed := time.Since(start); elapsed < 2*time.Second {
			t.Fatalf("retry elapsed = %v, want backoff delay >= 2s", elapsed)
		}
		assertContiguous(detailFlaky)
		wantFlaky := "[Flaky Persona] Saya menerima tugas: retry aku"
		if detailFlaky.Run.ResultSummary == nil || *detailFlaky.Run.ResultSummary != wantFlaky {
			t.Fatalf("flaky result = %v, want %q", detailFlaky.Run.ResultSummary, wantFlaky)
		}
	}

	// S403: permanent failures are never retried automatically.
	agentPerm, _ := makeAgent("ep03-perm", "Perm Persona", "permfail", nil)
	bindAccount(agentPerm.ID, "permfail")
	var runPerm *domain.TaskRun
	{
		before := perm.calls()
		okPerm := false
		for i := 0; i < 5 && !okPerm; i++ {
			_, runP, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
				WorkspaceID: wsID, UserID: userID, AgentID: agentPerm.ID,
				Input: map[string]any{"prompt": "gagal permanen"},
			})
			if serr != nil {
				t.Fatalf("submit perm: %v", serr)
			}
			d := waitDone(runP.ID, "w-perm")
			if d.Run.Status == domain.RunFailed && d.Run.ErrorCode != nil && *d.Run.ErrorCode == "provider_error" {
				runPerm = d.Run
				okPerm = true
				if got := perm.calls() - before; got != 1 {
					t.Fatalf("perm executions = %d, want 1 (no automatic retry)", got)
				}
			}
		}
		if !okPerm {
			t.Fatalf("permanent failure run not observed in 5 attempts")
		}
	}

	// S403: manual retry links a follow-up run to the failed parent.
	{
		retryKey := "ep03-retry-" + uuid.NewString()
		newRun, replayed, err := runtimeSvc.RetryRun(ctx, wsID, userID, runPerm.ID, retryKey)
		if err != nil || replayed {
			t.Fatalf("manual retry = %+v replayed=%v err=%v, want fresh run", newRun, replayed, err)
		}
		if newRun.ParentRunID == nil || *newRun.ParentRunID != runPerm.ID {
			t.Fatalf("manual retry parent = %v, want %s", newRun.ParentRunID, runPerm.ID)
		}
		again, replayed, err := runtimeSvc.RetryRun(ctx, wsID, userID, runPerm.ID, retryKey)
		if err != nil || !replayed || again.ID != newRun.ID {
			t.Fatalf("manual retry replay = %+v replayed=%v err=%v, want same run", again, replayed, err)
		}
		if _, _, err := runtimeSvc.RetryRun(ctx, wsID, userID, runE2E.ID, ""); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("retry succeeded run err = %v, want ErrConflict", err)
		}
	}

	// --- EP-05 ---

	drain("w-drain-ep05-0")

	mkServer := func(name string) *domain.MCPServer {
		srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
			WorkspaceID: wsID, UserID: userID, Name: name + "-" + suffix,
			Transport: "http", Endpoint: "http://127.0.0.1:9",
		})
		if err != nil {
			t.Fatalf("create server %s: %v", name, err)
		}
		return srv
	}
	mkTool := func(srv *domain.MCPServer, toolName, risk string, enabled bool) *domain.MCPTool {
		tool, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
			WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: toolName, RiskLevel: risk,
		})
		if err != nil {
			t.Fatalf("create tool %s: %v", toolName, err)
		}
		if tool.Enabled {
			t.Fatalf("tool %s created enabled, want deny-by-default false", toolName)
		}
		if enabled {
			on := true
			tool, err = runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
				WorkspaceID: wsID, UserID: userID, ToolID: tool.ID, Enabled: &on,
			})
			if err != nil {
				t.Fatalf("enable tool %s: %v", toolName, err)
			}
		}
		return tool
	}
	toolAgent := func(name, persona string, toolPolicy map[string]any, bindings []VersionToolInput) (*domain.Agent, *domain.AgentVersion) {
		a, err := agents.Create(ctx, CreateAgentInput{
			WorkspaceID: wsID, UserID: userID, Slug: slugOf(name), DisplayName: name,
		})
		if err != nil {
			t.Fatalf("create tool agent %s: %v", name, err)
		}
		ver, err := agents.CreateVersion(ctx, CreateVersionInput{
			WorkspaceID: wsID, UserID: userID, AgentID: a.ID,
			PersonaName: persona, SystemInstruction: "sys", ProviderKey: "toolmock", ToolPolicy: toolPolicy,
		})
		if err != nil {
			t.Fatalf("create tool version %s: %v", name, err)
		}
		if len(bindings) > 0 {
			if _, err := runtimeSvc.SetVersionTools(ctx, wsID, userID, a.ID, ver.ID, bindings); err != nil {
				t.Fatalf("bind tools %s: %v", name, err)
			}
		}
		if err := agents.Publish(ctx, wsID, userID, a.ID, ver.ID); err != nil {
			t.Fatalf("publish tool agent %s: %v", name, err)
		}
		bindAccount(a.ID, "toolmock")
		return a, ver
	}
	findInvocation := func(runID uuid.UUID, toolCallID string) *domain.ToolInvocation {
		inv, err := store.GetInvocationByToolCall(ctx, wsID, runID, toolCallID)
		if err != nil {
			t.Fatalf("get invocation %s: %v", toolCallID, err)
		}
		return inv
	}
	runToolOnce := func(agentID uuid.UUID, prompt string) *RunDetail {
		_, r, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: wsID, UserID: userID, AgentID: agentID,
			Input: map[string]any{"prompt": prompt},
		})
		if serr != nil {
			t.Fatalf("runToolOnce submit: %v", serr)
		}
		return waitDone(r.ID, "w-tool")
	}
	attemptParked := func(agentID uuid.UUID, prompt string, resourceType domain.ApprovalResourceType) (*domain.TaskRun, *domain.Approval, bool) {
		_, runP, _, serr := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
			WorkspaceID: wsID, UserID: userID, AgentID: agentID,
			Input: map[string]any{"prompt": prompt},
		})
		if serr != nil {
			t.Fatalf("attemptParked submit: %v", serr)
		}
		processed, perr := runtimeSvc.ProcessNext(ctx, "w-park")
		if perr != nil || !processed {
			return nil, nil, false
		}
		d, derr := runtimeSvc.GetRunDetail(ctx, wsID, runP.ID)
		if derr != nil || d.Run.Status != domain.RunWaitingApproval {
			return nil, nil, false
		}
		if resourceType == domain.ApprovalResourceRun {
			appr, aerr := store.GetApprovalByResource(ctx, wsID, domain.ApprovalResourceRun, runP.ID)
			if aerr != nil {
				return nil, nil, false
			}
			return runP, appr, true
		}
		st := string(domain.ApprovalPending)
		rt := string(domain.ApprovalResourceToolInvocation)
		list, lerr := store.ListApprovals(ctx, wsID, &st, nil, &rt)
		if lerr != nil {
			return nil, nil, false
		}
		for i := range list {
			inv, ierr := store.GetToolInvocation(ctx, wsID, list[i].ResourceID)
			if ierr == nil && inv.RunID != nil && *inv.RunID == runP.ID {
				return runP, &list[i], true
			}
		}
		return nil, nil, false
	}

	// S502: tool call without binding is denied by default (and recorded).
	srvA := mkServer("ep05-a")
	mkTool(srvA, "echo", "low", true)
	agentDeny, _ := toolAgent("ep03-deny", "Deny Persona", nil, nil)
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "deny-1", Name: "echo", ServerKey: srvA.Name, Arguments: map[string]any{"text": "x", "api_key": "supersecret"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			before := echoH.callCount()
			d := runToolOnce(agentDeny.ID, "tolak tool tanpa binding")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv := findInvocation(d.Run.ID, "deny-1")
			if inv.Status != domain.InvocationDenied || inv.ErrorCode == nil || *inv.ErrorCode != "no_binding" || !inv.Violation {
				t.Fatalf("deny invocation = %+v, want denied/no_binding violation", inv)
			}
			if echoH.callCount() != before {
				t.Fatalf("handler executed on denied call")
			}
			if inv.InputRedacted["api_key"] != "[redacted]" {
				t.Fatalf("input not redacted: %v", inv.InputRedacted)
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("deny-by-default section never succeeded")
		}
	}

	// S502: bound tool with approval_mode never executes via gateway.
	srvB := mkServer("ep05-b")
	echoToolB := mkTool(srvB, "echo", "low", true)
	agentNever, _ := toolAgent("ep03-never", "Never Persona", nil, []VersionToolInput{
		{ToolID: echoToolB.ID, ApprovalMode: "never"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "never-1", Name: "echo", ServerKey: srvB.Name, Arguments: map[string]any{"text": "halo"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			before := echoH.callCount()
			d := runToolOnce(agentNever.ID, "panggil echo")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv := findInvocation(d.Run.ID, "never-1")
			if inv.Status != domain.InvocationSucceeded {
				t.Fatalf("never invocation = %+v, want succeeded", inv)
			}
			if echoH.callCount() != before+1 {
				t.Fatalf("handler calls delta = %d, want 1", echoH.callCount()-before)
			}
			if inv.OutputRedacted["echo"] != "halo" {
				t.Fatalf("output_redacted = %v, want echo=halo", inv.OutputRedacted)
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("bound-never section never succeeded")
		}
	}

	// S502: catalog-disabled tool is denied even when bound.
	srvC := mkServer("ep05-c")
	echoToolC := mkTool(srvC, "echo", "low", false)
	agentDisabled, _ := toolAgent("ep03-disabled", "Disabled Persona", nil, []VersionToolInput{
		{ToolID: echoToolC.ID, ApprovalMode: "never"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "dis-1", Name: "echo", ServerKey: srvC.Name, Arguments: map[string]any{"text": "x"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			before := echoH.callCount()
			d := runToolOnce(agentDisabled.ID, "tool nonaktif")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv := findInvocation(d.Run.ID, "dis-1")
			if inv.ErrorCode == nil || *inv.ErrorCode != "tool_disabled" {
				t.Fatalf("disabled invocation = %+v, want tool_disabled", inv)
			}
			if echoH.callCount() != before {
				t.Fatalf("handler executed for disabled tool")
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("disabled-tool section never succeeded")
		}
	}

	// S501/S502: approval_mode always parks the run; reject cancels it.
	srvD := mkServer("ep05-d")
	guardedTool := mkTool(srvD, "guarded", "high", true)
	agentGuard, _ := toolAgent("ep03-guard", "Guard Persona", nil, []VersionToolInput{
		{ToolID: guardedTool.ID, ApprovalMode: "always"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "guard-1", Name: "guarded", ServerKey: srvD.Name, Arguments: map[string]any{"text": "rahasia"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentGuard.ID, "butuh izin", domain.ApprovalResourceToolInvocation)
			if !parked {
				drain("w-guard-drain")
				continue
			}
			before := guardedH.callCount()
			decided, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "rejected", nil)
			if derr != nil {
				t.Fatalf("decide reject: %v", derr)
			}
			if decided.Status != domain.ApprovalRejected {
				t.Fatalf("decided status = %s, want rejected", decided.Status)
			}
			d, _ := runtimeSvc.GetRunDetail(ctx, wsID, runP.ID)
			if d.Run.Status != domain.RunCancelled {
				t.Fatalf("rejected run = %s, want cancelled", d.Run.Status)
			}
			inv := findInvocation(runP.ID, "guard-1")
			if inv.Status != domain.InvocationDenied || guardedH.callCount() != before {
				t.Fatalf("rejected invocation = %+v handlerDelta=%d, want denied without execution", inv, guardedH.callCount()-before)
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("guard reject path never parked")
		}
	}
	// S501/S502: approval resumes the run and the tool executes once.
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentGuard.ID, "butuh izin juga", domain.ApprovalResourceToolInvocation)
			if !parked {
				drain("w-guard-drain2")
				continue
			}
			before := guardedH.callCount()
			if _, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "approved", nil); derr != nil {
				t.Fatalf("decide approve: %v", derr)
			}
			d := waitDone(runP.ID, "w-guard")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv := findInvocation(runP.ID, "guard-1")
			if inv.Status != domain.InvocationSucceeded || guardedH.callCount() != before+1 {
				t.Fatalf("approved invocation = %+v handlerDelta=%d, want succeeded with 1 call", inv, guardedH.callCount()-before)
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("guard approve path never succeeded")
		}
	}

	// S501: run-level approval gate (require_run_approval policy).
	agentGate, _ := toolAgent("ep03-rungate", "Gate Persona", map[string]any{"require_run_approval": true}, nil)
	toolProv.setCalls(nil)
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentGate.ID, "tolong kerjakan", domain.ApprovalResourceRun)
			if !parked {
				drain("w-gate-drain")
				continue
			}
			if appr.ResourceType != domain.ApprovalResourceRun || appr.Status != domain.ApprovalPending {
				t.Fatalf("gate approval = %+v, want pending run approval", appr)
			}
			if _, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "approved", nil); derr != nil {
				t.Fatalf("gate approve: %v", derr)
			}
			d := waitDone(runP.ID, "w-gate")
			if d.Run.Status == domain.RunSucceeded {
				okSec = true
			}
		}
		if !okSec {
			t.Fatalf("run gate approve path never succeeded")
		}
	}
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentGate.ID, "jangan kerjakan", domain.ApprovalResourceRun)
			if !parked {
				drain("w-gate-drain2")
				continue
			}
			if _, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "rejected", nil); derr != nil {
				t.Fatalf("gate reject: %v", derr)
			}
			d, _ := runtimeSvc.GetRunDetail(ctx, wsID, runP.ID)
			if d.Run.Status == domain.RunCancelled {
				okSec = true
			}
		}
		if !okSec {
			t.Fatalf("run gate reject path never cancelled")
		}
	}

	// S503: explosion limit denies the next call as a policy violation.
	agentBoom, _ := toolAgent("ep03-boom", "Boom Persona", map[string]any{"max_tool_calls": float64(1)}, []VersionToolInput{
		{ToolID: echoToolB.ID, ApprovalMode: "never"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "boom-1", Name: "echo", ServerKey: srvB.Name, Arguments: map[string]any{"text": "satu"}},
		{ID: "boom-2", Name: "echo", ServerKey: srvB.Name, Arguments: map[string]any{"text": "dua"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			before := echoH.callCount()
			d := runToolOnce(agentBoom.ID, "ledakan tool")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv1 := findInvocation(d.Run.ID, "boom-1")
			inv2 := findInvocation(d.Run.ID, "boom-2")
			if inv1.Status != domain.InvocationSucceeded {
				t.Fatalf("boom-1 = %+v, want succeeded", inv1)
			}
			if inv2.Status != domain.InvocationDenied || inv2.ErrorCode == nil || *inv2.ErrorCode != "explosion_limit" || !inv2.Violation {
				t.Fatalf("boom-2 = %+v, want denied explosion_limit violation", inv2)
			}
			if echoH.callCount() != before+1 {
				t.Fatalf("handler delta = %d, want 1", echoH.callCount()-before)
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("explosion section never succeeded")
		}
	}

	// S503: private/link-local egress targets are blocked before execution.
	srvG := mkServer("ep05-g")
	fetchTool := mkTool(srvG, "fetch", "low", true)
	agentFetch, _ := toolAgent("ep03-fetch", "Fetch Persona", nil, []VersionToolInput{
		{ToolID: fetchTool.ID, ApprovalMode: "never"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "fetch-1", Name: "fetch", ServerKey: srvG.Name, Arguments: map[string]any{"url": "http://169.254.169.254/latest/meta-data"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			before := fetchH.callCount()
			d := runToolOnce(agentFetch.ID, "ambil metadata")
			if d.Run.Status != domain.RunSucceeded {
				continue
			}
			inv := findInvocation(d.Run.ID, "fetch-1")
			if inv.ErrorCode == nil || *inv.ErrorCode != "egress_blocked" || !inv.Violation {
				t.Fatalf("fetch invocation = %+v, want egress_blocked violation", inv)
			}
			if fetchH.callCount() != before {
				t.Fatalf("handler executed on blocked egress")
			}
			okSec = true
		}
		if !okSec {
			t.Fatalf("egress section never succeeded")
		}
	}

	// S502: approval_mode auto gates high-risk tools.
	srvH := mkServer("ep05-h")
	guardedToolH := mkTool(srvH, "guarded", "high", true)
	agentAuto, _ := toolAgent("ep03-auto", "Auto Persona", nil, []VersionToolInput{
		{ToolID: guardedToolH.ID, ApprovalMode: "auto"},
	})
	toolProv.setCalls([]ports.ToolCallRequest{
		{ID: "auto-1", Name: "guarded", ServerKey: srvH.Name, Arguments: map[string]any{"text": "x"}},
	})
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentAuto.ID, "auto gate", domain.ApprovalResourceToolInvocation)
			if !parked {
				drain("w-auto-drain")
				continue
			}
			if _, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "rejected", nil); derr != nil {
				t.Fatalf("auto cleanup decide: %v", derr)
			}
			d, _ := runtimeSvc.GetRunDetail(ctx, wsID, runP.ID)
			if d.Run.Status == domain.RunCancelled {
				okSec = true
			}
		}
		if !okSec {
			t.Fatalf("auto high-risk gate never parked")
		}
	}

	// S501: deciding another workspace's approval fails as not found.
	{
		okSec := false
		for i := 0; i < 5 && !okSec; i++ {
			runP, appr, parked := attemptParked(agentGate.ID, "lintas workspace", domain.ApprovalResourceRun)
			if !parked {
				drain("w-xws-drain")
				continue
			}
			if _, err := runtimeSvc.DecideApproval(ctx, uuid.New(), userID, appr.ID, "approved", nil); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("cross-workspace decide err = %v, want ErrNotFound", err)
			}
			if _, derr := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "rejected", nil); derr != nil {
				t.Fatalf("cleanup decide: %v", derr)
			}
			d, _ := runtimeSvc.GetRunDetail(ctx, wsID, runP.ID)
			if d.Run.Status == domain.RunCancelled {
				okSec = true
			}
		}
		if !okSec {
			t.Fatalf("cross-workspace section never parked")
		}
	}

	// --- EP-06 (S601-S604): rooms, validated mentions, relay, orchestration ---
	makeMockAgent := func(name, persona string) (*domain.Agent, *domain.AgentVersion) {
		a, ver := makeAgent(name, persona, "mock", nil)
		acc := &domain.MuseAccount{
			ID: uuid.New(), WorkspaceID: wsID, ProviderKey: "mock",
			Label: "ep06-" + name + "-" + suffix, ConnectionStatus: domain.ConnConnected,
			CreatedBy: &userID,
		}
		if err := store.CreateAccount(ctx, acc); err != nil {
			t.Fatalf("ep06 fixture account %s: %v", name, err)
		}
		if err := agents.SetBindings(ctx, wsID, userID, a.ID, []BindingInput{
			{AccountID: acc.ID, Role: domain.BindingPrimary},
		}); err != nil {
			t.Fatalf("ep06 fixture bind %s: %v", name, err)
		}
		return a, ver
	}
	memberInputs := func(list ...*domain.Agent) []RoomMemberInput {
		out := make([]RoomMemberInput, 0, len(list))
		for _, a := range list {
			out = append(out, RoomMemberInput{AgentID: a.ID.String(), Role: "member"})
		}
		return out
	}
	epAgA, _ := makeMockAgent("ep06alpha", "EP06 Alpha")
	epAgB, _ := makeMockAgent("ep06beta", "EP06 Beta")
	epAgC, _ := makeMockAgent("ep06gamma", "EP06 Gamma")
	epAgD, _ := makeMockAgent("ep06delta", "EP06 Delta")
	epAgFail, _ := makeMockAgent("ep06revfail", "EP06 RevFail")
	// Swap the failing reviewer's provider to the always-unauthorized mock
	// by publishing a permfail version instead of the mock one.
	{
		ver, err := agents.CreateVersion(ctx, CreateVersionInput{
			WorkspaceID: wsID, UserID: userID, AgentID: epAgFail.ID,
			PersonaName: "EP06 RevFail", SystemInstruction: "sys", ProviderKey: "permfail",
		})
		if err != nil {
			t.Fatalf("ep06 revfail version: %v", err)
		}
		if err := agents.Publish(ctx, wsID, userID, epAgFail.ID, ver.ID); err != nil {
			t.Fatalf("ep06 revfail publish: %v", err)
		}
		acc, err := accounts.Connect(ctx, ConnectAccountInput{
			WorkspaceID: wsID, UserID: userID, ProviderKey: "permfail",
			Credential: "ep06-credential-" + uuid.NewString(),
		})
		if err != nil {
			t.Fatalf("ep06 revfail connect: %v", err)
		}
		if _, err := accounts.HealthCheck(ctx, wsID, acc.ID); err != nil {
			t.Fatalf("ep06 revfail health: %v", err)
		}
		if err := agents.SetBindings(ctx, wsID, userID, epAgFail.ID, []BindingInput{
			{AccountID: acc.ID, Role: domain.BindingPrimary},
		}); err != nil {
			t.Fatalf("ep06 revfail bind: %v", err)
		}
	}
	epAgOut, _ := makeMockAgent("ep06outsider", "EP06 Outsider")

	// S601: room create with members.
	rm6, rmMembers, err := runtimeSvc.CreateRoom(ctx, CreateRoomInput{
		WorkspaceID: wsID, UserID: userID, Name: "EP06 Room " + suffix,
		MemberAgentIDs: []uuid.UUID{epAgA.ID, epAgB.ID, epAgC.ID, epAgD.ID},
	})
	if err != nil {
		t.Fatalf("ep06 create room: %v", err)
	}
	if len(rmMembers) != 4 {
		t.Fatalf("ep06 room members = %d, want 4", len(rmMembers))
	}

	// S602: validated mention dispatches exactly the mentioned agent.
	{
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body: "@ep06alpha tolong kerjakan ini",
		})
		if err != nil {
			t.Fatalf("ep06 mention post: %v", err)
		}
		if res.Task == nil || len(res.Runs) != 1 || res.Runs[0].AgentID != epAgA.ID {
			t.Fatalf("ep06 mention dispatch = %+v, want single run for alpha", res)
		}
		if got := fmt.Sprint(res.Message.Metadata["mentioned_agent_ids"]); got == "" || !strings.Contains(got, epAgA.ID.String()) {
			t.Fatalf("ep06 mention metadata = %v, want alpha id", res.Message.Metadata)
		}
		d := waitDone(res.Runs[0].ID, "w-ep06-mention")
		if d.Run.Status != domain.RunSucceeded {
			t.Fatalf("ep06 mention run status = %s, want succeeded", d.Run.Status)
		}
	}

	// S602: unresolved mention is recorded and never dispatched.
	{
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body: "@ghostagentxyz halo ada?",
		})
		if err != nil {
			t.Fatalf("ep06 unresolved post: %v", err)
		}
		if res.Task != nil || len(res.Runs) != 0 {
			t.Fatalf("ep06 unresolved dispatch = %+v, want no task/runs", res)
		}
		if res.Message.Status != "sent" {
			t.Fatalf("ep06 unresolved message status = %s, want sent", res.Message.Status)
		}
		if got := fmt.Sprint(res.Message.Metadata["mention_unresolved"]); !strings.Contains(got, "ghostagentxyz") {
			t.Fatalf("ep06 unresolved metadata = %v, want ghostagentxyz recorded", res.Message.Metadata)
		}
	}

	// S602: explicit target that is not an active member is rejected.
	if _, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
		WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
		Body:           "langsung saja",
		TargetAgentIDs: []uuid.UUID{epAgFail.ID},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("ep06 non-member target err = %v, want ErrInvalidInput", err)
	}

	// S604: @team broadcast fans out to all active members in parallel.
	{
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body: "@team kerjakan bersama-sama",
		})
		if err != nil {
			t.Fatalf("ep06 team post: %v", err)
		}
		if res.Task == nil || len(res.Runs) != 4 {
			t.Fatalf("ep06 team dispatch runs = %d, want 4", len(res.Runs))
		}
		if res.Task.ExecutionMode != domain.ExecParallel {
			t.Fatalf("ep06 team mode = %s, want parallel", res.Task.ExecutionMode)
		}
		seenAgents := map[uuid.UUID]bool{}
		for _, run := range res.Runs {
			seenAgents[run.AgentID] = true
			d := waitDone(run.ID, "w-ep06-team")
			if d.Run.Status != domain.RunSucceeded {
				t.Fatalf("ep06 team run %s status = %s, want succeeded", run.AgentID, d.Run.Status)
			}
		}
		for _, a := range []*domain.Agent{epAgA, epAgB, epAgC, epAgD} {
			if !seenAgents[a.ID] {
				t.Fatalf("ep06 team missing agent %s", a.DisplayName)
			}
		}
		summary, err := runtimeSvc.OrchestrationSummary(ctx, wsID, res.Task.ID)
		if err != nil {
			t.Fatalf("ep06 summary: %v", err)
		}
		if summary.Mode != domain.ExecParallel || !summary.AllTerminal || len(summary.Children) != 4 {
			t.Fatalf("ep06 summary = mode %s terminal %v children %d, want parallel/true/4",
				summary.Mode, summary.AllTerminal, len(summary.Children))
		}
		for _, name := range []string{"ep06alpha", "ep06beta", "ep06gamma", "ep06delta"} {
			if !strings.Contains(summary.Summary, name) || !strings.Contains(summary.Summary, "succeeded") {
				t.Fatalf("ep06 summary missing %s: %q", name, summary.Summary)
			}
		}
	}

	// S601: removing members deactivates them as mention targets.
	{
		members, err := runtimeSvc.SetRoomMembers(ctx, wsID, userID, rm6.ID,
			memberInputs(epAgA, epAgB))
		if err != nil {
			t.Fatalf("ep06 set members: %v", err)
		}
		active := map[uuid.UUID]bool{}
		for _, m := range members {
			active[m.AgentID] = m.IsActive
		}
		if !active[epAgA.ID] || !active[epAgB.ID] || active[epAgC.ID] || active[epAgD.ID] {
			t.Fatalf("ep06 membership after removal = %v, want A/B active C/D inactive", active)
		}
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body: "@ep06gamma masih di sini?",
		})
		if err != nil {
			t.Fatalf("ep06 removed mention post: %v", err)
		}
		if res.Task != nil || len(res.Runs) != 0 {
			t.Fatalf("ep06 removed-agent mention dispatched %+v, want no dispatch", res)
		}
		if _, err := runtimeSvc.SetRoomMembers(ctx, wsID, userID, rm6.ID,
			memberInputs(epAgA, epAgB, epAgC, epAgD, epAgFail)); err != nil {
			t.Fatalf("ep06 re-add members: %v", err)
		}
	}

	// S604: sequential review chains stage 2 on the sanitized stage-1 result.
	{
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body:           "susun rencana rilis",
			TargetAgentIDs: []uuid.UUID{epAgA.ID, epAgB.ID},
			ExecutionMode:  string(domain.ExecSequentialReview),
		})
		if err != nil {
			t.Fatalf("ep06 sequential post: %v", err)
		}
		if len(res.Runs) != 2 {
			t.Fatalf("ep06 sequential runs = %d, want 2", len(res.Runs))
		}
		if res.Runs[1].ParentRunID == nil || *res.Runs[1].ParentRunID != res.Runs[0].ID {
			t.Fatalf("ep06 sequential reviewer parent = %v, want stage1 run", res.Runs[1].ParentRunID)
		}
		d1 := waitDone(res.Runs[0].ID, "w-ep06-seq1")
		d2 := waitDone(res.Runs[1].ID, "w-ep06-seq2")
		if d1.Run.Status != domain.RunSucceeded || d2.Run.Status != domain.RunSucceeded {
			t.Fatalf("ep06 sequential statuses = %s/%s, want succeeded/succeeded", d1.Run.Status, d2.Run.Status)
		}
		if d2.Run.ResultSummary == nil || !strings.Contains(*d2.Run.ResultSummary, "Hasil tahap sebelumnya") || !strings.Contains(*d2.Run.ResultSummary, "EP06 Alpha") {
			t.Fatalf("ep06 reviewer result missing sanitized stage-1 injection: %v", d2.Run.ResultSummary)
		}
		// Message status flips in the worker hook after the run commits, so
		// poll briefly instead of asserting the instant a run is terminal.
		msgStatus := ""
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
			msg, err := runtimeSvc.rooms.GetMessage(ctx, wsID, rm6.ID, res.Message.ID)
			if err == nil {
				msgStatus = msg.Status
				if msgStatus == "completed" {
					break
				}
			}
			_, _ = runtimeSvc.ProcessNext(ctx, "w-ep06-seq-poll")
			time.Sleep(100 * time.Millisecond)
		}
		if msgStatus != "completed" {
			t.Fatalf("ep06 sequential message status = %q, want completed", msgStatus)
		}
	}

	// S604: a permanently failing reviewer spawns at most 2 revisions.
	{
		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID,
			Body:           "rencana yang review-nya selalu gagal",
			TargetAgentIDs: []uuid.UUID{epAgC.ID, epAgFail.ID},
			ExecutionMode:  string(domain.ExecSequentialReview),
		})
		if err != nil {
			t.Fatalf("ep06 bounded post: %v", err)
		}
		var runs []domain.TaskRun
		deadline := time.Now().Add(180 * time.Second)
		for {
			runs, err = store.ListRunsByTask(ctx, wsID, res.Task.ID)
			if err != nil {
				t.Fatalf("ep06 bounded list runs: %v", err)
			}
			allTerminal := len(runs) > 0
			for _, r := range runs {
				if !r.Status.IsTerminal() {
					allTerminal = false
				}
			}
			if allTerminal && len(runs) >= 6 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("ep06 bounded review stuck: %d runs, statuses %v", len(runs), runs)
			}
			_, _ = runtimeSvc.ProcessNext(ctx, "w-ep06-rev")
			time.Sleep(100 * time.Millisecond)
		}
		stage1Runs, reviewerRuns := 0, 0
		for _, r := range runs {
			switch r.AgentID {
			case epAgC.ID:
				stage1Runs++
				if r.Status != domain.RunSucceeded {
					t.Fatalf("ep06 bounded stage1 run status = %s, want succeeded", r.Status)
				}
			case epAgFail.ID:
				reviewerRuns++
				if r.Status == domain.RunSucceeded {
					t.Fatal("ep06 bounded reviewer run succeeded, want failed")
				}
			}
		}
		if len(runs) != 6 || stage1Runs != 3 || reviewerRuns != 3 {
			t.Fatalf("ep06 bounded totals = %d runs (stage1 %d reviewer %d), want 6 (3/3)",
				len(runs), stage1Runs, reviewerRuns)
		}
		msgStatus := ""
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
			msg, err := runtimeSvc.rooms.GetMessage(ctx, wsID, rm6.ID, res.Message.ID)
			if err == nil {
				msgStatus = msg.Status
				if msgStatus == "failed" {
					break
				}
			}
			_, _ = runtimeSvc.ProcessNext(ctx, "w-ep06-rev-poll")
			time.Sleep(100 * time.Millisecond)
		}
		if msgStatus != "failed" {
			t.Fatalf("ep06 bounded message status = %q, want failed", msgStatus)
		}
	}

	// S603: A2A relay happy path + dedupe + policy rejections.
	{
		epCorr := uuid.New()
		msgID := uuid.New()
		in := PostRelayInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID, MessageID: msgID,
			CorrelationID: &epCorr, SenderAgentID: epAgA.ID, RecipientAgentID: epAgB.ID,
			Intent: "delegate", HopCount: 1, TTLSeconds: 600,
			Payload: map[string]any{"body": "tolong review hasilmu"},
		}
		res, err := runtimeSvc.PostRelay(ctx, in)
		if err != nil {
			t.Fatalf("ep06 relay: %v", err)
		}
		if res.Relay.Status != "dispatched" || res.Run == nil || res.Run.AgentID != epAgB.ID {
			t.Fatalf("ep06 relay = %+v run %+v, want dispatched to beta", res.Relay, res.Run)
		}
		d := waitDone(res.Run.ID, "w-ep06-relay")
		if d.Run.Status != domain.RunSucceeded {
			t.Fatalf("ep06 relay run status = %s, want succeeded", d.Run.Status)
		}
		dup, err := runtimeSvc.PostRelay(ctx, in)
		if err != nil {
			t.Fatalf("ep06 relay dedupe: %v", err)
		}
		if !dup.Deduped || dup.Relay.ID != res.Relay.ID {
			t.Fatalf("ep06 relay dedupe = %+v, want original record", dup.Relay)
		}
		taskRuns, err := store.ListRunsByTask(ctx, wsID, res.Task.ID)
		if err != nil || len(taskRuns) != 1 {
			t.Fatalf("ep06 relay task runs = %d err=%v, want exactly 1 after dedupe", len(taskRuns), err)
		}

		rejectWith := func(mut func(*PostRelayInput)) *domain.RoomRelay {
			bad := in
			bad.MessageID = uuid.New()
			bad.CorrelationID = func() *uuid.UUID { c := uuid.New(); return &c }()
			bad.HopCount = 1
			bad.TTLSeconds = 600
			bad.Payload = map[string]any{"body": "x"}
			mut(&bad)
			r, err := runtimeSvc.PostRelay(ctx, bad)
			if err != nil {
				t.Fatalf("ep06 relay reject case: %v", err)
			}
			return r.Relay
		}
		checkReject := func(label string, relay *domain.RoomRelay, wantReason string) {
			if relay.Status != "rejected" || relay.Reason == nil || *relay.Reason != wantReason {
				t.Fatalf("ep06 relay %s = status %s reason %v, want rejected/%s", label, relay.Status, relay.Reason, wantReason)
			}
		}
		checkReject("hop limit", rejectWith(func(b *PostRelayInput) { b.HopCount = 99 }), "hop_limit_exceeded")
		checkReject("ttl", rejectWith(func(b *PostRelayInput) { b.TTLSeconds = 0 }), "ttl_expired")
		secretRelay := rejectWith(func(b *PostRelayInput) {
			b.Payload = map[string]any{"body": "x", "api_key": "abc"}
		})
		checkReject("secret", secretRelay, "secret_in_payload")
		if secretRelay.Payload != nil {
			t.Fatalf("ep06 relay secret payload retained: %v", secretRelay.Payload)
		}
		checkReject("escalation", rejectWith(func(b *PostRelayInput) {
			b.Payload = map[string]any{"body": "x", "requested_permission": "owner"}
		}), "permission_escalation")
		checkReject("non-member", rejectWith(func(b *PostRelayInput) {
			b.SenderAgentID = epAgOut.ID
		}), "not_room_member")
		// Loop: same correlation chain, back to the original sender.
		loop, err := runtimeSvc.PostRelay(ctx, PostRelayInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID, MessageID: uuid.New(),
			CorrelationID: &epCorr, SenderAgentID: epAgB.ID, RecipientAgentID: epAgA.ID,
			Intent: "delegate", HopCount: 2, TTLSeconds: 600,
			Payload: map[string]any{"body": "balik lagi"},
		})
		if err != nil {
			t.Fatalf("ep06 relay loop: %v", err)
		}
		checkReject("loop", loop.Relay, "loop_detected")
	}

	// S601: cursor pagination over the room timeline, then archive gate.
	{
		page1, cursor, err := runtimeSvc.ListMessages(ctx, wsID, rm6.ID, "", 2)
		if err != nil || len(page1) != 2 || cursor == "" {
			t.Fatalf("ep06 page1 = %d cursor %q err=%v, want 2 + cursor", len(page1), cursor, err)
		}
		page2, _, err := runtimeSvc.ListMessages(ctx, wsID, rm6.ID, cursor, 2)
		if err != nil || len(page2) == 0 {
			t.Fatalf("ep06 page2 = %d err=%v, want non-empty", len(page2), err)
		}
		if page1[0].ID == page2[0].ID {
			t.Fatal("ep06 pagination overlapped pages")
		}
		events, err := runtimeSvc.ListRoomActivity(ctx, wsID, rm6.ID, 5)
		if err != nil || len(events) == 0 {
			t.Fatalf("ep06 room activity = %d err=%v, want events", len(events), err)
		}
		if err := runtimeSvc.ArchiveRoom(ctx, wsID, userID, rm6.ID); err != nil {
			t.Fatalf("ep06 archive room: %v", err)
		}
		if _, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rm6.ID, Body: "halo?",
		}); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("ep06 post to archived room err = %v, want ErrConflict", err)
		}
	}

	// --- §12.21: media attachment + provider thread binding ---
	{
		rmM, _, err := runtimeSvc.CreateRoom(ctx, CreateRoomInput{
			WorkspaceID: wsID, UserID: userID, Name: "EP-media Room " + suffix,
			MemberAgentIDs: []uuid.UUID{epAgA.ID},
		})
		if err != nil {
			t.Fatalf("§12.21 create room: %v", err)
		}
		if _, err := runtimeSvc.UploadRoomFile(ctx, wsID, rmM.ID, userID, "evil.exe",
			bytes.NewReader([]byte{0x4d, 0x5a, 0x90, 0x00, 0x03, 0x00})); err == nil {
			t.Fatal("§12.21 exe upload accepted, want content-sniff rejection")
		}
		txtBody := "brief produk: kopi susu gula aren"
		up, err := runtimeSvc.UploadRoomFile(ctx, wsID, rmM.ID, userID, "../../brief.txt", strings.NewReader(txtBody))
		if err != nil {
			t.Fatalf("§12.21 upload txt: %v", err)
		}
		if up.OriginalName != "brief.txt" {
			t.Fatalf("§12.21 sanitized name = %q, want brief.txt", up.OriginalName)
		}
		pngMagic := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, bytes.Repeat([]byte{0}, 32)...)
		upPNG, err := runtimeSvc.UploadRoomFile(ctx, wsID, rmM.ID, userID, "shot.png", bytes.NewReader(pngMagic))
		if err != nil {
			t.Fatalf("§12.21 upload png: %v", err)
		}
		if upPNG.MimeType != "image/png" {
			t.Fatalf("§12.21 png mime = %q, want image/png", upPNG.MimeType)
		}

		res, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rmM.ID,
			Body: "@ep06alpha pakai brief terlampir", AttachmentIDs: []uuid.UUID{up.ID, upPNG.ID},
		})
		if err != nil {
			t.Fatalf("§12.21 post with attachments: %v", err)
		}
		if _, ok := res.Message.Metadata["attachments"]; !ok {
			t.Fatalf("§12.21 message metadata missing attachments: %v", res.Message.Metadata)
		}
		d := waitDone(res.Runs[0].ID, "w-1221-media")
		if d.Run.Status != domain.RunSucceeded {
			t.Fatalf("§12.21 media run status = %s, want succeeded", d.Run.Status)
		}

		taskRow, err := runtimeSvc.GetTask(ctx, wsID, res.Task.ID)
		if err != nil {
			t.Fatalf("§12.21 get task: %v", err)
		}
		filesRaw, _ := taskRow.Input["files"].([]any)
		if len(filesRaw) != 2 {
			t.Fatalf("§12.21 frozen files = %v, want 2 entries", taskRow.Input["files"])
		}
		sawText, sawBinaryRef := false, false
		for _, fr := range filesRaw {
			entry, _ := fr.(map[string]any)
			if content, _ := entry["content"].(string); strings.Contains(content, "kopi susu") {
				sawText = true
			}
			if ref, _ := entry["ref"].(string); ref == "shot.png" {
				if _, hasContent := entry["content"]; !hasContent {
					sawBinaryRef = true
				}
			}
		}
		if !sawText || !sawBinaryRef {
			t.Fatalf("§12.21 frozen files text=%v binaryRef=%v raw=%v", sawText, sawBinaryRef, filesRaw)
		}

		linked, err := store.GetRoomFile(ctx, wsID, rmM.ID, up.ID)
		if err != nil || linked.MessageID == nil || *linked.MessageID != res.Message.ID {
			t.Fatalf("§12.21 file link = %+v err=%v, want message %s", linked, err, res.Message.ID)
		}
		if _, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rmM.ID,
			Body: "@ep06alpha lampiran yang sama", AttachmentIDs: []uuid.UUID{up.ID},
		}); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("§12.21 relink err = %v, want ErrConflict", err)
		}
		_, rc, err := runtimeSvc.OpenRoomFile(ctx, wsID, rmM.ID, up.ID)
		if err != nil {
			t.Fatalf("§12.21 open uploaded file: %v", err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		if string(data) != txtBody {
			t.Fatalf("§12.21 round-trip bytes = %q, want %q", data, txtBody)
		}
		if _, _, err := runtimeSvc.OpenRoomFile(ctx, wsID, rm6.ID, up.ID); err == nil {
			t.Fatal("§12.21 cross-room open accepted, want ACL rejection")
		}

		_, accA, err := agents.ResolveBinding(ctx, wsID, epAgA.ID)
		if err != nil {
			t.Fatalf("§12.21 resolve alpha binding: %v", err)
		}
		b1, err := store.GetRoomThreadBinding(ctx, wsID, rmM.ID, epAgA.ID, accA.ID)
		if err != nil || b1 == nil || b1.NodeID == "" {
			t.Fatalf("§12.21 thread binding after run = %+v err=%v, want bound node", b1, err)
		}
		res2, err := runtimeSvc.PostMessage(ctx, PostMessageInput{
			WorkspaceID: wsID, UserID: userID, RoomID: rmM.ID,
			Body: "@ep06alpha lanjutkan dari brief tadi",
		})
		if err != nil {
			t.Fatalf("§12.21 follow-up post: %v", err)
		}
		d2 := waitDone(res2.Runs[0].ID, "w-1221-thread2")
		if d2.Run.Status != domain.RunSucceeded {
			t.Fatalf("§12.21 follow-up run status = %s, want succeeded", d2.Run.Status)
		}
		b2, err := store.GetRoomThreadBinding(ctx, wsID, rmM.ID, epAgA.ID, accA.ID)
		if err != nil || b2.NodeID != b1.NodeID {
			t.Fatalf("§12.21 binding not reused: b2=%+v err=%v, b1 node %s", b2, err, b1.NodeID)
		}
	}

	drain("w-drain-ep04-1")

	// Leave the shared dev queue empty for other test runs.
	drain("w-drain-final")
}
