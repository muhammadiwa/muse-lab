package application

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func strp(s string) *string { return &s }

// Renderer unit test (M8-A slice 3): order, relay, failed run, attachment
// name+size, and secret redaction — without a database.
func TestRenderRoomExport(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	agentID := uuid.New()
	otherID := uuid.New()
	snap := &domain.RoomExport{
		Room: domain.Room{Name: "Ruang Uji", Status: domain.RoomActive},
		Messages: []domain.ExportMessage{
			{
				Message: domain.Message{
					SenderType: "user", Content: "Tolong ringkas laporan zebraunik",
					Status: "sent", CreatedAt: now,
				},
				SenderName: "Juragan",
				Attachments: []domain.RoomFile{
					{OriginalName: "laporan.pdf", MimeType: "application/pdf", SizeBytes: 2048},
				},
				Runs: []domain.ExportRun{
					{
						AgentName: "Penulis",
						Run: domain.TaskRun{
							RunNo: 1, Status: domain.RunSucceeded,
							ResultSummary: strp("Ringkasan zebraunik selesai.\napi_key: rahasia123"),
						},
					},
					{
						AgentName: "Penulis",
						Run: domain.TaskRun{
							RunNo: 2, Status: domain.RunFailed, ErrorCode: strp("provider_error"),
						},
					},
				},
			},
		},
		Relays: []domain.RoomRelay{
			{
				SenderAgentID: agentID, RecipientAgentID: otherID,
				Intent: domain.RelayIntentDelegate, Status: "dispatched",
				HopCount: 1, MaxHops: 4, CreatedAt: now.Add(time.Minute),
				Payload: map[string]any{"prompt": "Lanjutkan analisis zebraunik"},
			},
		},
		RelayNames: map[uuid.UUID]string{agentID: "Penulis", otherID: "Editor"},
	}
	md := renderRoomExport(snap, now)
	for _, want := range []string{
		"# Room: Ruang Uji",
		"### Juragan",
		"Tolong ringkas laporan zebraunik",
		"Lampiran: laporan.pdf (application/pdf, 2.0 KiB)",
		"#### Penulis — run #1 (succeeded)",
		"Ringkasan zebraunik selesai.",
		"[baris diredaksi]",
		"#### Penulis — run #2 (failed)",
		"Run gagal (error_code: provider_error)",
		"### Relay A2A — Penulis → Editor",
		"Lanjutkan analisis zebraunik",
		"20.000 karakter",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("export missing %q\n---\n%s", want, md)
		}
	}
	if strings.Contains(md, "rahasia123") {
		t.Errorf("export leaked secret line:\n%s", md)
	}
	// Order: user message before relay.
	if strings.Index(md, "### Juragan") > strings.Index(md, "### Relay A2A") {
		t.Errorf("timeline order wrong:\n%s", md)
	}
}

func TestRenderTaskAndWorkflowExport(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	taskMD := renderTaskExport(&domain.TaskExport{
		Task: domain.Task{
			Title: "Analisis zebraunik", Status: domain.TaskSucceeded,
			ExecutionMode: domain.ExecSingle, CreatedAt: now,
			Input: map[string]any{"prompt": "Analisis zebraunik sekarang"},
		},
		Runs: []domain.ExportRun{{
			AgentName: "Analis",
			Run: domain.TaskRun{RunNo: 1, Status: domain.RunWaitingApproval},
		}},
	}, now)
	for _, want := range []string{"# Task: Analisis zebraunik", "## Prompt", "Menunggu persetujuan"} {
		if !strings.Contains(taskMD, want) {
			t.Errorf("task export missing %q\n%s", want, taskMD)
		}
	}

	wfMD := renderWorkflowRunExport(&domain.WorkflowRunExport{
		WorkflowName: "Konten",
		Run:          domain.WorkflowRun{Status: domain.WorkflowRunSucceeded, TriggerSource: "manual", CreatedAt: now},
		Steps: []domain.WorkflowRunStep{
			{Position: 1, Name: "Tulis", Kind: "agent", Status: domain.WorkflowStepSucceeded,
				PromptTemplate: "Tulis zebraunik", ResultSummary: strp("Hasil zebraunik")},
			{Position: 0, Name: "Ambil data", Kind: "mcp", Status: domain.WorkflowStepFailed,
				ErrorCode: strp("tool_error")},
		},
	}, now)
	for _, want := range []string{"# Workflow run: Konten", "### 1. Ambil data", "Langkah gagal (error_code: tool_error)", "### 2. Tulis", "Hasil zebraunik"} {
		if !strings.Contains(wfMD, want) {
			t.Errorf("workflow export missing %q\n%s", want, wfMD)
		}
	}
}
