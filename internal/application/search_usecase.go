package application

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// SearchUseCase implements conversation search + Markdown export (M8-A).
// Agent replies live in task_runs.result_summary (capped at 20.000 runes
// when stored); search and export inherit that cap and say so honestly.
type SearchUseCase struct {
	repo  ports.SearchRepository
	audit *AuditService
}

func NewSearchUseCase(repo ports.SearchRepository, audit *AuditService) *SearchUseCase {
	return &SearchUseCase{repo: repo, audit: audit}
}

type SearchInput struct {
	WorkspaceID uuid.UUID
	Query       string
	Type        string // "" | message | run | task | workflow
	RoomID      *uuid.UUID
	Cursor      string // opaque offset cursor from a previous page
	Limit       int
}

type SearchResult struct {
	Hits       []domain.SearchHit
	NextCursor string // "" when no further page is expected
}

// Search runs one full-text page. An empty/unsearchable query is invalid
// input, never a silent empty result set pretending to have searched.
func (u *SearchUseCase) Search(ctx context.Context, in SearchInput) (*SearchResult, error) {
	if !domain.SearchTypeValid(in.Type) {
		return nil, domain.ErrInvalidInput
	}
	tsq := BuildTSQuery(in.Query)
	if tsq == "" {
		return nil, domain.ErrInvalidInput
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset := 0
	if in.Cursor != "" {
		v, err := strconv.Atoi(in.Cursor)
		if err != nil || v < 0 {
			return nil, domain.ErrInvalidInput
		}
		offset = v
	}
	// Fetch one extra row to know whether a next page exists.
	hits, err := u.repo.SearchConversations(ctx, in.WorkspaceID, tsq, in.Type, in.RoomID, limit+1, offset)
	if err != nil {
		return nil, err
	}
	out := &SearchResult{Hits: hits}
	if len(hits) > limit {
		out.Hits = hits[:limit]
		out.NextCursor = strconv.Itoa(offset + limit)
	}
	if out.Hits == nil {
		out.Hits = []domain.SearchHit{}
	}
	return out, nil
}

// --- Markdown export ---

// ExportResult is one rendered Markdown file.
type ExportResult struct {
	Filename string
	Markdown string
}

func (u *SearchUseCase) ExportRoom(ctx context.Context, workspaceID, userID, roomID uuid.UUID) (*ExportResult, error) {
	snap, err := u.repo.RoomExportSnapshot(ctx, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	md := renderRoomExport(snap, time.Now())
	u.recordExport(ctx, workspaceID, userID, "room", roomID, len(snap.Messages))
	return &ExportResult{
		Filename: "room-" + exportSlug(snap.Room.Name) + "-" + roomID.String()[:8] + ".md",
		Markdown: md,
	}, nil
}

func (u *SearchUseCase) ExportTask(ctx context.Context, workspaceID, userID, taskID uuid.UUID) (*ExportResult, error) {
	snap, err := u.repo.TaskExportSnapshot(ctx, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	md := renderTaskExport(snap, time.Now())
	u.recordExport(ctx, workspaceID, userID, "task", taskID, len(snap.Runs))
	return &ExportResult{
		Filename: "task-" + exportSlug(snap.Task.Title) + "-" + taskID.String()[:8] + ".md",
		Markdown: md,
	}, nil
}

func (u *SearchUseCase) ExportWorkflowRun(ctx context.Context, workspaceID, userID, runID uuid.UUID) (*ExportResult, error) {
	snap, err := u.repo.WorkflowRunExportSnapshot(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	md := renderWorkflowRunExport(snap, time.Now())
	u.recordExport(ctx, workspaceID, userID, "workflow_run", runID, len(snap.Steps))
	return &ExportResult{
		Filename: "workflow-run-" + exportSlug(snap.WorkflowName) + "-" + runID.String()[:8] + ".md",
		Markdown: md,
	}, nil
}

func (u *SearchUseCase) recordExport(ctx context.Context, workspaceID, userID uuid.UUID, resourceType string, id uuid.UUID, items int) {
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "conversation.exported",
		ResourceType: resourceType, ResourceID: id.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"format": "md", "items": items},
	})
}

// redactSecretLines replaces secret-bearing lines (same markers as
// sanitizeResultText) without truncating: exports carry the full stored
// text, minus anything that looks like a credential.
func redactSecretLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lower := strings.ToLower(line)
		for _, marker := range secretKeyMarkers {
			if strings.Contains(lower, marker) {
				lines[i] = "[baris diredaksi]"
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

func exportSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "percakapan"
	}
	return out
}

func exportTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

func humanBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
	}
}

const exportCapNote = "> Catatan: jawaban agent disimpan terpotong maks 20.000 karakter; ekspor ini memuat teks tersimpan apa adanya. Baris berbau secret diredaksi."

func renderRunSection(b *strings.Builder, er domain.ExportRun) {
	name := er.AgentName
	if name == "" {
		name = "Agent"
	}
	run := er.Run
	fmt.Fprintf(b, "#### %s — run #%d (%s)\n\n", name, run.RunNo, run.Status)
	switch run.Status {
	case domain.RunSucceeded:
		if run.ResultSummary != nil && strings.TrimSpace(*run.ResultSummary) != "" {
			b.WriteString(redactSecretLines(strings.TrimSpace(*run.ResultSummary)))
			b.WriteString("\n\n")
		} else {
			b.WriteString("_(tanpa teks hasil)_\n\n")
		}
	case domain.RunFailed:
		code := ""
		if run.ErrorCode != nil {
			code = *run.ErrorCode
		}
		fmt.Fprintf(b, "_Run gagal (error_code: %s)._\n\n", code)
		if run.ResultSummary != nil && strings.TrimSpace(*run.ResultSummary) != "" {
			b.WriteString(redactSecretLines(strings.TrimSpace(*run.ResultSummary)))
			b.WriteString("\n\n")
		}
	case domain.RunWaitingApproval:
		b.WriteString("_Menunggu persetujuan._\n\n")
	case domain.RunCancelled:
		b.WriteString("_Run dibatalkan._\n\n")
	default:
		fmt.Fprintf(b, "_Run berstatus %s._\n\n", run.Status)
	}
}

func renderRoomExport(snap *domain.RoomExport, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Room: %s\n\n", snap.Room.Name)
	fmt.Fprintf(&b, "- Diekspor: %s\n- Status room: %s\n- Jumlah pesan: %d\n\n%s\n\n",
		exportTime(now), snap.Room.Status, len(snap.Messages), exportCapNote)

	// Merge relays into the timeline by creation time.
	type entry struct {
		at    time.Time
		msg   *domain.ExportMessage
		relay *domain.RoomRelay
	}
	entries := make([]entry, 0, len(snap.Messages)+len(snap.Relays))
	for i := range snap.Messages {
		entries = append(entries, entry{at: snap.Messages[i].Message.CreatedAt, msg: &snap.Messages[i]})
	}
	for i := range snap.Relays {
		entries = append(entries, entry{at: snap.Relays[i].CreatedAt, relay: &snap.Relays[i]})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].at.Before(entries[j].at) })

	for _, e := range entries {
		if e.relay != nil {
			r := e.relay
			from := snap.RelayNames[r.SenderAgentID]
			if from == "" {
				from = r.SenderAgentID.String()[:8]
			}
			to := snap.RelayNames[r.RecipientAgentID]
			if to == "" {
				to = r.RecipientAgentID.String()[:8]
			}
			fmt.Fprintf(&b, "### Relay A2A — %s → %s (%s)\n\n", from, to, exportTime(r.CreatedAt))
			fmt.Fprintf(&b, "- Intent: %s\n- Status: %s\n- Hop: %d/%d\n", r.Intent, r.Status, r.HopCount, r.MaxHops)
			if r.Reason != nil && *r.Reason != "" {
				fmt.Fprintf(&b, "- Alasan: %s\n", redactSecretLines(*r.Reason))
			}
			if prompt, ok := r.Payload["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
				fmt.Fprintf(&b, "\n%s\n", redactSecretLines(strings.TrimSpace(prompt)))
			}
			b.WriteString("\n")
			continue
		}
		em := e.msg
		m := em.Message
		sender := em.SenderName
		if sender == "" {
			switch m.SenderType {
			case "user":
				sender = "Pengguna"
			case "agent":
				sender = "Agent"
			case "system":
				sender = "Sistem"
			default:
				sender = m.SenderType
			}
		}
		fmt.Fprintf(&b, "### %s — %s\n\n", sender, exportTime(m.CreatedAt))
		if strings.TrimSpace(m.Content) != "" {
			b.WriteString(redactSecretLines(strings.TrimSpace(m.Content)))
			b.WriteString("\n\n")
		}
		if m.Status == "failed" {
			b.WriteString("_Pesan berstatus gagal._\n\n")
		}
		for _, f := range em.Attachments {
			fmt.Fprintf(&b, "- Lampiran: %s (%s, %s)\n", f.OriginalName, f.MimeType, humanBytes(f.SizeBytes))
		}
		if len(em.Attachments) > 0 {
			b.WriteString("\n")
		}
		for _, er := range em.Runs {
			renderRunSection(&b, er)
		}
	}
	return b.String()
}

func renderTaskExport(snap *domain.TaskExport, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: %s\n\n", snap.Task.Title)
	fmt.Fprintf(&b, "- Diekspor: %s\n- Status: %s\n- Mode eksekusi: %s\n- Dibuat: %s\n",
		exportTime(now), snap.Task.Status, snap.Task.ExecutionMode, exportTime(snap.Task.CreatedAt))
	if snap.RoomName != "" {
		fmt.Fprintf(&b, "- Room: %s\n", snap.RoomName)
	}
	b.WriteString("\n" + exportCapNote + "\n\n")
	if snap.Task.Description != nil && strings.TrimSpace(*snap.Task.Description) != "" {
		b.WriteString("## Deskripsi\n\n" + redactSecretLines(strings.TrimSpace(*snap.Task.Description)) + "\n\n")
	}
	if prompt, ok := snap.Task.Input["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
		b.WriteString("## Prompt\n\n" + redactSecretLines(strings.TrimSpace(prompt)) + "\n\n")
	}
	b.WriteString("## Run\n\n")
	if len(snap.Runs) == 0 {
		b.WriteString("_(belum ada run)_\n")
	}
	for _, er := range snap.Runs {
		renderRunSection(&b, er)
	}
	return b.String()
}

func renderWorkflowRunExport(snap *domain.WorkflowRunExport, now time.Time) string {
	var b strings.Builder
	name := snap.WorkflowName
	if name == "" {
		name = "Workflow"
	}
	fmt.Fprintf(&b, "# Workflow run: %s\n\n", name)
	fmt.Fprintf(&b, "- Diekspor: %s\n- Status: %s\n- Trigger: %s\n- Dibuat: %s\n",
		exportTime(now), snap.Run.Status, snap.Run.TriggerSource, exportTime(snap.Run.CreatedAt))
	if snap.Run.ErrorCode != nil && *snap.Run.ErrorCode != "" {
		fmt.Fprintf(&b, "- Error: %s\n", *snap.Run.ErrorCode)
	}
	b.WriteString("\n" + exportCapNote + "\n\n## Langkah\n\n")
	steps := make([]domain.WorkflowRunStep, len(snap.Steps))
	copy(steps, snap.Steps)
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })
	for _, st := range steps {
		fmt.Fprintf(&b, "### %d. %s (%s, %s)\n\n", st.Position+1, st.Name, st.Kind, st.Status)
		if st.AgentName != "" {
			fmt.Fprintf(&b, "- Agent: %s\n", st.AgentName)
		}
		if strings.TrimSpace(st.PromptTemplate) != "" {
			b.WriteString("\n**Prompt:**\n\n" + redactSecretLines(strings.TrimSpace(st.PromptTemplate)) + "\n\n")
		}
		switch {
		case st.ResultSummary != nil && strings.TrimSpace(*st.ResultSummary) != "":
			b.WriteString("**Hasil:**\n\n" + redactSecretLines(strings.TrimSpace(*st.ResultSummary)) + "\n\n")
		case st.Status == domain.WorkflowStepFailed:
			code := ""
			if st.ErrorCode != nil {
				code = *st.ErrorCode
			}
			fmt.Fprintf(&b, "_Langkah gagal (error_code: %s)._\n\n", code)
		default:
			fmt.Fprintf(&b, "_Belum ada hasil (status %s)._\n\n", st.Status)
		}
	}
	return b.String()
}
