package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Canvas data use cases (n8n parity): sticky notes, pinned node data,
// and partial execution ("jalankan dari sini"). All state is persisted
// per workflow in Postgres; the engine honors pins and partial starts
// in startWorkflowRun (see workflow_usecase.go).

var stickyNoteColors = map[string]bool{
	"kuning": true, "hijau": true, "biru": true,
	"pink": true, "ungu": true, "abu": true,
}

const maxStickyNotes = 100

type StickyNoteInput struct {
	ID     uuid.UUID
	Text   string
	Color  string
	PosX   float64
	PosY   float64
	Width  float64
	Height float64
}

// ReplaceWorkflowStickyNotes validates and persists the full set of
// canvas sticky notes for one workflow (no version bump).
func (u *OpsUseCase) ReplaceWorkflowStickyNotes(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, inputs []StickyNoteInput) (*domain.Workflow, error) {
	if len(inputs) > maxStickyNotes {
		return nil, &domain.ValidationError{
			Message: fmt.Sprintf("Maksimal %d catatan tempel per workflow.", maxStickyNotes),
		}
	}
	notes := make([]domain.WorkflowStickyNote, 0, len(inputs))
	seen := map[uuid.UUID]bool{}
	for _, in := range inputs {
		color := strings.ToLower(strings.TrimSpace(in.Color))
		if color == "" {
			color = "kuning"
		}
		if !stickyNoteColors[color] {
			return nil, &domain.ValidationError{
				Message: fmt.Sprintf("Warna catatan %q tidak dikenal; pilih kuning, hijau, biru, pink, ungu, atau abu.", in.Color),
			}
		}
		if len(in.Text) > 4000 {
			return nil, &domain.ValidationError{Message: "Isi catatan tempel maksimal 4000 karakter."}
		}
		if in.PosX < 0 || in.PosX > 100000 || in.PosY < 0 || in.PosY > 100000 ||
			in.Width < 120 || in.Width > 2000 || in.Height < 80 || in.Height > 2000 {
			return nil, &domain.ValidationError{
				Message: "Posisi/ukuran catatan tempel di luar batas canvas (lebar 120–2000, tinggi 80–2000).",
			}
		}
		id := in.ID
		if id == uuid.Nil {
			id = uuid.New()
		}
		if seen[id] {
			return nil, &domain.ValidationError{Message: "Ada catatan tempel dengan ID duplikat."}
		}
		seen[id] = true
		notes = append(notes, domain.WorkflowStickyNote{
			ID: id, WorkspaceID: workspaceID, WorkflowID: workflowID,
			Text: in.Text, Color: color,
			PosX: in.PosX, PosY: in.PosY, Width: in.Width, Height: in.Height,
		})
	}
	if err := u.store.ReplaceWorkflowStickyNotes(ctx, workspaceID, workflowID, notes); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow.sticky_notes_updated", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"notes": len(notes)},
	})
	return u.store.GetWorkflow(ctx, workspaceID, workflowID)
}

// workflowStepExists checks a step key against the saved definition.
func workflowStepExists(w *domain.Workflow, stepKey string) bool {
	for _, st := range w.Steps {
		if st.StepKey == stepKey {
			return true
		}
	}
	return false
}

// PinWorkflowStepData pins manually edited JSON data for one step.
// While pinned, runs substitute this data instead of executing the step.
func (u *OpsUseCase) PinWorkflowStepData(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, stepKey string, data any) (*domain.Workflow, error) {
	stepKey = strings.ToLower(strings.TrimSpace(stepKey))
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	if w.Status == domain.WorkflowArchived {
		return nil, domain.ErrConflict
	}
	if !workflowStepExists(w, stepKey) {
		return nil, &domain.ValidationError{
			Message: fmt.Sprintf("Node %q tidak ada di workflow ini; pin data dibatalkan.", stepKey),
		}
	}
	if data == nil {
		return nil, &domain.ValidationError{
			Message: "Data pin kosong. Isi JSON (objek, array, teks, atau angka) lalu pin lagi.",
		}
	}
	if raw, err := json.Marshal(data); err != nil || len(raw) > 64<<10 {
		return nil, &domain.ValidationError{Message: "Data pin tidak valid atau lebih dari 64 KB."}
	}
	pin := &domain.WorkflowPinnedData{
		WorkspaceID: workspaceID, WorkflowID: workflowID, StepKey: stepKey,
		Data: data, Source: "manual", CreatedBy: &userID,
	}
	if err := u.store.UpsertWorkflowPinnedData(ctx, pin); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow.step_pinned", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"step_key": stepKey, "source": "manual"},
	})
	return u.store.GetWorkflow(ctx, workspaceID, workflowID)
}

// PinWorkflowStepFromLastRun pins the newest succeeded result of a step
// (parsed as JSON when the result itself is JSON) as its pinned data.
func (u *OpsUseCase) PinWorkflowStepFromLastRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, stepKey string) (*domain.Workflow, error) {
	stepKey = strings.ToLower(strings.TrimSpace(stepKey))
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	if w.Status == domain.WorkflowArchived {
		return nil, domain.ErrConflict
	}
	if !workflowStepExists(w, stepKey) {
		return nil, &domain.ValidationError{
			Message: fmt.Sprintf("Node %q tidak ada di workflow ini; pin data dibatalkan.", stepKey),
		}
	}
	latest, err := u.store.LatestWorkflowStepResults(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	result, ok := latest[stepKey]
	if !ok {
		return nil, &domain.ValidationError{
			Message: fmt.Sprintf("Node %q belum punya output dari run yang sukses, jadi belum bisa di-pin dari run terakhir. Jalankan workflow dulu, atau pin data JSON manual.", stepKey),
		}
	}
	var data any = result.Result
	if parsed, isJSON := parseResultJSON(result.Result); isJSON {
		data = parsed
	}
	sourceRunID := result.RunID
	pin := &domain.WorkflowPinnedData{
		WorkspaceID: workspaceID, WorkflowID: workflowID, StepKey: stepKey,
		Data: data, Source: "last_run", SourceRunID: &sourceRunID, CreatedBy: &userID,
	}
	if err := u.store.UpsertWorkflowPinnedData(ctx, pin); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow.step_pinned", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"step_key": stepKey, "source": "last_run", "source_run_id": sourceRunID.String()},
	})
	return u.store.GetWorkflow(ctx, workspaceID, workflowID)
}

// UnpinWorkflowStepData removes a step's pin so it executes again.
func (u *OpsUseCase) UnpinWorkflowStepData(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, stepKey string) (*domain.Workflow, error) {
	stepKey = strings.ToLower(strings.TrimSpace(stepKey))
	if err := u.store.DeleteWorkflowPinnedData(ctx, workspaceID, workflowID, stepKey); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workflow.step_unpinned", ResourceType: "workflow", ResourceID: workflowID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"step_key": stepKey},
	})
	return u.store.GetWorkflow(ctx, workspaceID, workflowID)
}

// StartWorkflowPartialRun executes only fromStepKey and its downstream.
// Upstream steps the execution depends on reuse pinned data first, then
// the latest succeeded run result; when neither exists the start is
// rejected with a message naming the missing nodes. Allowed on drafts
// (editor test execution, like Test Run); archived workflows reject.
func (u *OpsUseCase) StartWorkflowPartialRun(ctx context.Context, workspaceID, userID, workflowID uuid.UUID, fromStepKey string, input map[string]any) (*domain.WorkflowRun, error) {
	fromStepKey = strings.ToLower(strings.TrimSpace(fromStepKey))
	w, err := u.store.GetWorkflow(ctx, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	if !workflowStepExists(w, fromStepKey) {
		return nil, &domain.ValidationError{
			Message: fmt.Sprintf("Node %q tidak ada di workflow ini; partial execution dibatalkan.", fromStepKey),
		}
	}
	run, _, err := u.startWorkflowRun(ctx, w, userID, input, workflowRunOptions{
		source: "partial", partialFrom: fromStepKey,
	})
	return run, err
}
