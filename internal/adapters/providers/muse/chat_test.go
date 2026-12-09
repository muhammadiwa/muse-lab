package muse

import (
	"context"
	"testing"
)

func TestChatStreamProcessLines(t *testing.T) {
	s := &museChatStream{}
	ctx := context.Background()

	s.processLine(ctx, `{"event":"delta.message_start","payload":{}}`)
	s.processLine(ctx, `{"event":"delta.text_append","payload":{"text":"EP07"}}`)
	s.processLine(ctx, `{"event":"delta.text_append","payload":{"text":"OK"}}`)
	if len(s.pending) != 2 || s.pending[0].Kind != "token" || s.pending[0].Text != "EP07" || s.pending[1].Text != "OK" {
		t.Fatalf("pending after appends = %+v", s.pending)
	}
	if !s.hasText() || s.replyText != "EP07OK" {
		t.Fatalf("replyText = %q, want EP07OK", s.replyText)
	}

	// approvals.snapshot is a state sync, not a gate: with no
	// connection to verify against it must be a no-op, not an error.
	s.processLine(ctx, `{"event":"approvals.snapshot","payload":{"pending_approvals":[]}}`)
	if s.finished {
		t.Fatal("snapshot finished the stream")
	}

	// message_done fallback: second message without text_append uses
	// transcript text with paragraph separator.
	s.processLine(ctx, `{"event":"delta.message_start","payload":{}}`)
	s.processLine(ctx, `{"event":"delta.message_done","payload":{"transcript":{"messages":[{"role":"assistant","content":[{"type":"text","text":"kedua"}]}]}}}`)
	found := false
	for _, ev := range s.pending {
		if ev.Kind == "token" && ev.Text == "\n\nkedua" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fallback token missing, pending = %+v", s.pending)
	}

	// Idle agent.status after message_done completes the stream.
	s.processLine(ctx, `{"event":"agent.status","payload":{"activity_code":"online"}}`)
	last := s.pending[len(s.pending)-1]
	if last.Kind != "done" {
		t.Fatalf("last pending = %+v, want done", last)
	}
}

func TestChatStreamVerifiedApprovalEmitsToolCall(t *testing.T) {
	s := &museChatStream{
		fetchPending: func() (string, string, bool) { return "appr-9", "akses jaringan uji", true },
	}
	s.processLine(context.Background(), `{"event":"approvals.snapshot","payload":{"pending_approvals":[]}}`)
	if len(s.pending) != 1 {
		t.Fatalf("pending = %+v, want one tool_call_req", s.pending)
	}
	ev := s.pending[0]
	if ev.Kind != "tool_call_req" || ev.ToolCall == nil {
		t.Fatalf("event = %+v, want tool_call_req", ev)
	}
	if ev.ToolCall.ID != "muse-appr:appr-9" || ev.ToolCall.Name != "muse.approval" {
		t.Fatalf("toolcall = %+v", ev.ToolCall)
	}
	if ev.ToolCall.Arguments["approval_id"] != "appr-9" || ev.ToolCall.Arguments["summary"] != "akses jaringan uji" {
		t.Fatalf("arguments = %+v", ev.ToolCall.Arguments)
	}
	// Same approval is not re-emitted.
	s.processLine(context.Background(), `{"event":"approvals.snapshot","payload":{"pending_approvals":[]}}`)
	if len(s.pending) != 1 {
		t.Fatalf("duplicate emission, pending = %+v", s.pending)
	}
}

func TestChatStreamApprovalKeywordWithoutPendingIsIgnored(t *testing.T) {
	s := &museChatStream{}
	s.processLine(context.Background(), `{"event":"agent.status","payload":{"activity_code":"working"}}`)
	if s.finished {
		t.Fatal("working status finished stream")
	}
	if s.lastActivity != "working" {
		t.Fatalf("lastActivity = %q", s.lastActivity)
	}
}
