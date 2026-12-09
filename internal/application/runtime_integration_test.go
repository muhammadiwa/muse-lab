package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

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
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New(), slow)
	accounts := NewAccountUseCase(store, store, store, v, mock.New(), audit, slow)
	runtimeSvc := NewRuntimeUseCase(store, agents, audit, log)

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
		if err := agents.SetBindings(ctx, wsID, agentID, []BindingInput{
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
	if err := agents.SetBindings(ctx, wsID, agentRec.ID, []BindingInput{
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

	// Leave the shared dev queue empty for other test runs.
	drain("w-drain-final")
}
