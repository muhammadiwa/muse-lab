package application

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// n8n-parity canvas data integration tests: sticky notes persistence,
// pin data (manual + from last run) honored by the engine, partial
// execution reusing upstream data, and expression validation at save.

func TestWorkflowStickyNotesIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "note-a-"+h.suffix)
	wf := h.makeWorkflow(t, "note-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerja {{input}}"},
	}, false)

	note1 := uuid.New()
	note2 := uuid.New()
	updated, err := h.ops.ReplaceWorkflowStickyNotes(h.ctx, h.wsID, h.userID, wf.ID, []StickyNoteInput{
		{ID: note1, Text: "Catatan riset", Color: "hijau", PosX: 100, PosY: 120, Width: 260, Height: 180},
		{ID: note2, Text: "Jangan lupa QA", Color: "pink", PosX: 500, PosY: 120, Width: 240, Height: 160},
	})
	if err != nil {
		t.Fatalf("replace notes: %v", err)
	}
	if len(updated.StickyNotes) != 2 {
		t.Fatalf("notes = %d, want 2", len(updated.StickyNotes))
	}
	reloaded, err := h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(reloaded.StickyNotes) != 2 || reloaded.StickyNotes[0].Text != "Catatan riset" ||
		reloaded.StickyNotes[0].Color != "hijau" || reloaded.StickyNotes[0].Width != 260 {
		t.Fatalf("persisted notes = %+v", reloaded.StickyNotes)
	}

	// Invalid color is rejected with a clear message.
	_, err = h.ops.ReplaceWorkflowStickyNotes(h.ctx, h.wsID, h.userID, wf.ID, []StickyNoteInput{
		{ID: uuid.New(), Text: "x", Color: "oranye", PosX: 0, PosY: 0, Width: 240, Height: 160},
	})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "Warna catatan") {
		t.Fatalf("invalid color err = %v", err)
	}

	// Replacing with a smaller set deletes the rest; empty clears all.
	updated, err = h.ops.ReplaceWorkflowStickyNotes(h.ctx, h.wsID, h.userID, wf.ID, []StickyNoteInput{
		{ID: note1, Text: "Catatan riset (edit)", Color: "biru", PosX: 110, PosY: 130, Width: 300, Height: 200},
	})
	if err != nil {
		t.Fatalf("replace smaller: %v", err)
	}
	if len(updated.StickyNotes) != 1 || updated.StickyNotes[0].Text != "Catatan riset (edit)" ||
		updated.StickyNotes[0].Color != "biru" || updated.StickyNotes[0].PosX != 110 {
		t.Fatalf("edited note = %+v", updated.StickyNotes)
	}
	updated, err = h.ops.ReplaceWorkflowStickyNotes(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil || len(updated.StickyNotes) != 0 {
		t.Fatalf("clear notes: %v %+v", err, updated.StickyNotes)
	}
}

func TestWorkflowPinDataIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "pin-a-"+h.suffix)
	wf := h.makeWorkflow(t, "pin-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "riset", Name: "Riset", AgentID: a.ID, PromptTemplate: "Riset {{input}}"},
		{StepKey: "ringkas", Name: "Ringkas", AgentID: a.ID,
			PromptTemplate: "Ringkas judul {{step.riset.result.judul}} skor {{step.riset.result.skor}}",
			DependsOn:      []string{"riset"}},
	}, true)

	// Pin from last run before any run: clear rejection.
	_, err := h.ops.PinWorkflowStepFromLastRun(h.ctx, h.wsID, h.userID, wf.ID, "riset")
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "belum punya output") {
		t.Fatalf("pin from last run without run err = %v", err)
	}

	// Manual JSON pin: engine substitutes it, step does not execute.
	pinned, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "riset",
		map[string]any{"judul": "Judul Pin", "skor": float64(9)})
	if err != nil {
		t.Fatalf("pin manual: %v", err)
	}
	if len(pinned.PinnedData) != 1 || pinned.PinnedData[0].Source != "manual" {
		t.Fatalf("pinned data = %+v", pinned.PinnedData)
	}
	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "topik pin"})
	if err != nil {
		t.Fatalf("start pinned run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("pinned run status = %s steps=%+v", final.Status, final.Steps)
	}
	riset := runStepByKey(final, "riset")
	if riset.DataSource != "pinned" || riset.Attempt != 0 || riset.TaskID != nil {
		t.Fatalf("pinned step executed anyway: %+v", riset)
	}
	if riset.ResultSummary == nil || !strings.Contains(*riset.ResultSummary, "Judul Pin") {
		t.Fatalf("pinned result = %v", riset.ResultSummary)
	}
	ringkas := runStepByKey(final, "ringkas")
	if ringkas.DataSource != "" || ringkas.Attempt < 1 || ringkas.TaskID == nil {
		t.Fatalf("downstream should execute: %+v", ringkas)
	}
	// Mock agent echoes its prompt, proving the expression resolved
	// against the pinned JSON fields.
	if ringkas.ResultSummary == nil ||
		!strings.Contains(*ringkas.ResultSummary, "Judul Pin") ||
		!strings.Contains(*ringkas.ResultSummary, "skor 9") {
		t.Fatalf("downstream prompt did not use pinned fields: %v", ringkas.ResultSummary)
	}

	// Pin ringkas from the last run, unpin riset: next run executes
	// riset for real and substitutes ringkas.
	pinned, err = h.ops.PinWorkflowStepFromLastRun(h.ctx, h.wsID, h.userID, wf.ID, "ringkas")
	if err != nil {
		t.Fatalf("pin from last run: %v", err)
	}
	found := false
	for _, pin := range pinned.PinnedData {
		if pin.StepKey == "ringkas" && pin.Source == "last_run" && pin.SourceRunID != nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("last_run pin missing: %+v", pinned.PinnedData)
	}
	if _, err := h.ops.UnpinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "riset"); err != nil {
		t.Fatalf("unpin riset: %v", err)
	}
	run2, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "topik kedua"})
	if err != nil {
		t.Fatalf("start second run: %v", err)
	}
	final2 := h.driveWorkflow(t, run2.ID)
	if final2.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("second run status = %s", final2.Status)
	}
	if st := runStepByKey(final2, "riset"); st.DataSource != "" || st.Attempt < 1 || st.TaskID == nil {
		t.Fatalf("unpinned riset should execute: %+v", st)
	}
	if st := runStepByKey(final2, "ringkas"); st.DataSource != "pinned" || st.Attempt != 0 || st.TaskID != nil {
		t.Fatalf("ringkas should stay pinned: %+v", st)
	}

	// Unpin everything; unknown step pin is rejected clearly.
	if _, err := h.ops.UnpinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "ringkas"); err != nil {
		t.Fatalf("unpin ringkas: %v", err)
	}
	if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "tidak-ada", "x"); err == nil {
		t.Fatalf("pin unknown step accepted")
	}
}

func TestWorkflowPartialExecutionIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "part-a-"+h.suffix)
	wf := h.makeWorkflow(t, "part-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "awal", Name: "Awal", AgentID: a.ID, PromptTemplate: "Awal {{input}}"},
		{StepKey: "tengah", Name: "Tengah", AgentID: a.ID,
			PromptTemplate: "Tengah dari {{step.awal.result}}", DependsOn: []string{"awal"}},
		{StepKey: "akhir", Name: "Akhir", AgentID: a.ID,
			PromptTemplate: "Akhir dari {{previous_result}}", DependsOn: []string{"tengah"}},
		{StepKey: "samping", Name: "Samping", AgentID: a.ID, PromptTemplate: "Jalur samping"},
	}, true)

	// No prior run and no pin: partial from tengah must reject clearly
	// and create no run.
	_, err := h.ops.StartWorkflowPartialRun(h.ctx, h.wsID, h.userID, wf.ID, "tengah",
		map[string]any{"prompt": "parsial"})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "awal") ||
		!strings.Contains(ve.Message, "pin data") {
		t.Fatalf("partial without upstream data err = %v", err)
	}
	runs, err := h.ops.ListWorkflowRuns(h.ctx, h.wsID, wf.ID, domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil || len(runs.Items) != 0 {
		t.Fatalf("rejected partial created runs: %v %+v", err, runs.Items)
	}

	// Full run first so upstream data exists.
	full, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "penuh"})
	if err != nil {
		t.Fatalf("full run: %v", err)
	}
	fullFinal := h.driveWorkflow(t, full.ID)
	if fullFinal.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("full run status = %s", fullFinal.Status)
	}
	awalResult := *runStepByKey(fullFinal, "awal").ResultSummary

	// Partial from tengah: awal reused (not re-executed), tengah+akhir
	// execute, unrelated samping skipped.
	partial, err := h.ops.StartWorkflowPartialRun(h.ctx, h.wsID, h.userID, wf.ID, "tengah",
		map[string]any{"prompt": "parsial"})
	if err != nil {
		t.Fatalf("partial run: %v", err)
	}
	if partial.TriggerSource != "partial" || partial.PartialFromStepKey == nil ||
		*partial.PartialFromStepKey != "tengah" {
		t.Fatalf("partial provenance = %s %v", partial.TriggerSource, partial.PartialFromStepKey)
	}
	final := h.driveWorkflow(t, partial.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("partial status = %s steps=%+v", final.Status, final.Steps)
	}
	awal := runStepByKey(final, "awal")
	if awal.DataSource != "reused" || awal.Attempt != 0 || awal.TaskID != nil ||
		awal.ResultSummary == nil || *awal.ResultSummary != awalResult {
		t.Fatalf("upstream should be reused verbatim: %+v", awal)
	}
	for _, key := range []string{"tengah", "akhir"} {
		st := runStepByKey(final, key)
		if st.Status != domain.WorkflowStepSucceeded || st.DataSource != "" ||
			st.Attempt < 1 || st.TaskID == nil {
			t.Fatalf("step %s should execute in partial run: %+v", key, st)
		}
	}
	if st := runStepByKey(final, "samping"); st.Status != domain.WorkflowStepSkipped {
		t.Fatalf("unrelated step should skip: %+v", st)
	}
	// Tengah prompt resolved against the reused upstream result.
	if tengah := runStepByKey(final, "tengah"); tengah.ResultSummary == nil ||
		!strings.Contains(*tengah.ResultSummary, "Awal penuh") {
		t.Fatalf("tengah did not consume reused data: %v", tengah.ResultSummary)
	}
}

func TestWorkflowPartialWithPinIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "ppin-a-"+h.suffix)
	// Draft workflow: partial execution is editor test execution.
	wf := h.makeWorkflow(t, "ppin-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "sumber", Name: "Sumber", AgentID: a.ID, PromptTemplate: "Sumber"},
		{StepKey: "olah", Name: "Olah", AgentID: a.ID,
			PromptTemplate: "Olah {{step.sumber.result.nilai}}", DependsOn: []string{"sumber"}},
	}, false)
	if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "sumber",
		map[string]any{"nilai": "dari-pin"}); err != nil {
		t.Fatalf("pin sumber: %v", err)
	}
	run, err := h.ops.StartWorkflowPartialRun(h.ctx, h.wsID, h.userID, wf.ID, "olah",
		map[string]any{"prompt": "uji"})
	if err != nil {
		t.Fatalf("partial with pin: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("partial-with-pin status = %s steps=%+v", final.Status, final.Steps)
	}
	if st := runStepByKey(final, "sumber"); st.DataSource != "pinned" || st.Attempt != 0 {
		t.Fatalf("upstream pin not honored: %+v", st)
	}
	if st := runStepByKey(final, "olah"); st.ResultSummary == nil ||
		!strings.Contains(*st.ResultSummary, "dari-pin") {
		t.Fatalf("olah did not consume pinned field: %v", st.ResultSummary)
	}
}

func TestWorkflowExpressionValidationIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "expr-a-"+h.suffix)
	_, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "expr-bad-" + h.suffix, Name: "Expr Bad",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "Halo {{foo}}"},
		},
	})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "{{foo}}") {
		t.Fatalf("unknown expression err = %v", err)
	}
	_, err = h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "expr-unclosed-" + h.suffix, Name: "Expr Unclosed",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "Halo {{input"},
		},
	})
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "tidak ditutup") {
		t.Fatalf("unclosed expression err = %v", err)
	}
	// Field-access expressions save fine.
	if _, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "expr-ok-" + h.suffix, Name: "Expr OK",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "Halo {{input.payload.judul}}"},
			{StepKey: "dua", Name: "Dua", AgentID: a.ID,
				PromptTemplate: "Lanjut {{step.satu.result.items[0].nama}}", DependsOn: []string{"satu"}},
		},
	}); err != nil {
		t.Fatalf("valid expressions rejected: %v", err)
	}
}
