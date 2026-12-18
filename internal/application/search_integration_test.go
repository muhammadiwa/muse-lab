package application

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M8-A slice 1+3 integration: agent reply text (task_runs.result_summary,
// not a messages row) is searchable, workspace isolation holds, snippets
// carry no raw HTML, and room export contains the agent reply + audit.
func TestSearchAndExportIntegration(t *testing.T) {
	h := setupOps(t)
	ctx := h.ctx
	phrase := "zebraunik" + h.suffix
	agent := h.makeMockAgent(t, "search-"+h.suffix)

	room, _, err := h.runtime.CreateRoom(ctx, CreateRoomInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "Room Search " + h.suffix,
		MemberAgentIDs: []uuid.UUID{agent.ID},
	})
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	// The user message contains an HTML payload: the snippet must escape it.
	res, err := h.runtime.PostMessage(ctx, PostMessageInput{
		WorkspaceID: h.wsID, UserID: h.userID, RoomID: room.ID,
		Body:           "Tolong bahas <script>alert(1)</script> " + phrase + " sekarang",
		TargetAgentIDs: []uuid.UUID{agent.ID},
	})
	if err != nil {
		t.Fatalf("post message: %v", err)
	}
	if res.Task == nil {
		t.Fatalf("no task dispatched: %+v", res)
	}
	// Drive the worker until the run is terminal.
	for i := 0; i < 20; i++ {
		processed, perr := h.runtime.ProcessNext(ctx, "search-test-worker")
		if perr != nil {
			t.Fatalf("process next: %v", perr)
		}
		if !processed {
			break
		}
	}
	summary, err := h.runtime.OrchestrationSummary(ctx, h.wsID, res.Task.ID)
	if err != nil {
		t.Fatalf("orchestration: %v", err)
	}
	if len(summary.Children) == 0 || summary.Children[0].Status != domain.RunSucceeded {
		t.Fatalf("run not succeeded: %+v", summary.Children)
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	search := NewSearchUseCase(h.store, NewAuditService(h.store, log))

	// Search finds the agent reply (run) and the user message.
	out, err := search.Search(ctx, SearchInput{WorkspaceID: h.wsID, Query: phrase})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	var sawRun, sawMessage bool
	for _, hit := range out.Hits {
		if strings.Contains(hit.Snippet, "StopSel") || strings.Contains(hit.Snippet, "</b>") {
			t.Errorf("snippet leaked ts_headline markup: %q", hit.Snippet)
		}
		switch hit.Type {
		case domain.SearchTypeRun:
			sawRun = true
			if hit.RoomID == nil || *hit.RoomID != room.ID {
				t.Errorf("run hit room = %v, want %s", hit.RoomID, room.ID)
			}
			if hit.MessageID == nil {
				t.Errorf("run hit missing parent message id")
			}
			if !strings.Contains(hit.Snippet, phrase) {
				t.Errorf("run snippet missing phrase: %q", hit.Snippet)
			}
		case domain.SearchTypeMessage:
			sawMessage = true
			if strings.Contains(hit.Snippet, "<script>") {
				t.Errorf("message snippet contains raw HTML: %q", hit.Snippet)
			}
		}
	}
	if !sawRun {
		t.Errorf("agent reply (result_summary) not found; hits=%+v", out.Hits)
	}
	if !sawMessage {
		t.Errorf("user message not found; hits=%+v", out.Hits)
	}

	// Type filter + room scope.
	runsOnly, err := search.Search(ctx, SearchInput{
		WorkspaceID: h.wsID, Query: phrase, Type: domain.SearchTypeRun, RoomID: &room.ID,
	})
	if err != nil {
		t.Fatalf("search runs only: %v", err)
	}
	for _, hit := range runsOnly.Hits {
		if hit.Type != domain.SearchTypeRun {
			t.Errorf("type filter leaked %s hit", hit.Type)
		}
	}
	if len(runsOnly.Hits) == 0 {
		t.Errorf("room-scoped run search empty")
	}

	// Workspace isolation: another workspace sees nothing.
	otherWS := uuid.New()
	var otherUser uuid.UUID
	if err := h.pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"search-other-"+h.suffix+"@test.local", "Other").Scan(&otherUser); err != nil {
		t.Fatalf("seed other user: %v", err)
	}
	if err := h.pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"Other WS "+h.suffix, "other-"+h.suffix, otherUser).Scan(&otherWS); err != nil {
		t.Fatalf("seed other workspace: %v", err)
	}
	isolated, err := search.Search(ctx, SearchInput{WorkspaceID: otherWS, Query: phrase})
	if err != nil {
		t.Fatalf("isolated search: %v", err)
	}
	if len(isolated.Hits) != 0 {
		t.Errorf("workspace isolation broken: %+v", isolated.Hits)
	}
	if _, err := search.ExportRoom(ctx, otherWS, otherUser, room.ID); err == nil {
		t.Errorf("cross-workspace export must fail")
	}

	// Invalid queries fail honestly.
	if _, err := search.Search(ctx, SearchInput{WorkspaceID: h.wsID, Query: "a b ?"}); err == nil {
		t.Errorf("unsearchable query must be invalid input")
	}
	if _, err := search.Search(ctx, SearchInput{WorkspaceID: h.wsID, Query: phrase, Type: "bogus"}); err == nil {
		t.Errorf("bogus type must be invalid input")
	}

	// Export contains user text + agent reply, and writes an audit event.
	exp, err := search.ExportRoom(ctx, h.wsID, h.userID, room.ID)
	if err != nil {
		t.Fatalf("export room: %v", err)
	}
	if !strings.HasSuffix(exp.Filename, ".md") {
		t.Errorf("filename = %q", exp.Filename)
	}
	if !strings.Contains(exp.Markdown, phrase) || !strings.Contains(exp.Markdown, "Saya menerima tugas") {
		t.Errorf("export missing conversation text:\n%s", exp.Markdown)
	}
	var auditCount int
	if err := h.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE workspace_id = $1 AND action = 'conversation.exported' AND resource_id = $2`,
		h.wsID, room.ID.String()).Scan(&auditCount); err != nil {
		t.Fatalf("audit query: %v", err)
	}
	if auditCount != 1 {
		t.Errorf("conversation.exported audit count = %d, want 1", auditCount)
	}

	// Task export works too.
	taskExp, err := search.ExportTask(ctx, h.wsID, h.userID, res.Task.ID)
	if err != nil {
		t.Fatalf("export task: %v", err)
	}
	if !strings.Contains(taskExp.Markdown, "Saya menerima tugas") {
		t.Errorf("task export missing agent reply:\n%s", taskExp.Markdown)
	}

	_ = context.Background
}
