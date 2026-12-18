package application

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// WorkspaceSettingsReader is the seam other use cases use to enforce
// workspace settings (account strategy, destructive approval, quota
// alert). The PostgreSQL Store implements it; nil means legacy defaults.
type WorkspaceSettingsReader interface {
	GetWorkspaceSettings(ctx context.Context, workspaceID uuid.UUID) (*domain.WorkspaceSettings, error)
}

// KnowledgeRetriever is the seam the runtime worker uses to pull assigned
// knowledge into an agent run. OpsUseCase implements it.
type KnowledgeRetriever interface {
	RetrieveForAgent(ctx context.Context, workspaceID, agentID uuid.UUID, query string, topK int) ([]domain.KnowledgeChunk, error)
}

// --- Settings ---

func (u *OpsUseCase) GetSettings(ctx context.Context, workspaceID uuid.UUID) (*domain.WorkspaceSettings, error) {
	return u.store.GetWorkspaceSettings(ctx, workspaceID)
}

type UpdateSettingsInput struct {
	Name                      *string
	Timezone                  *string
	Locale                    *string
	MultiAccountStrategy      *string
	MCPDestructiveApproval    *bool
	QuotaAlertEnabled         *bool
	QuotaAlertThreshold       *int
	NotificationRetentionDays *int
	HealthCheckLightSeconds   *int
	HealthCheckFullSeconds    *int
	FailoverMaxAccounts       *int
}

// UpdateSettings validates and persists workspace settings. A timezone
// change really reschedules published daily workflow triggers into the
// new zone (schedule_timezone + recomputed next_run_at).
func (u *OpsUseCase) UpdateSettings(ctx context.Context, workspaceID, userID uuid.UUID, in UpdateSettingsInput) (*domain.WorkspaceSettings, error) {
	cur, err := u.store.GetWorkspaceSettings(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	next := *cur
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 120 {
			return nil, domain.ErrInvalidInput
		}
		next.Name = name
	}
	tzChanged := false
	if in.Timezone != nil {
		tz := strings.TrimSpace(*in.Timezone)
		if _, err := time.LoadLocation(tz); err != nil {
			return nil, domain.ErrInvalidInput
		}
		tzChanged = tz != cur.Timezone
		next.Timezone = tz
	}
	if in.Locale != nil {
		loc := strings.TrimSpace(*in.Locale)
		if loc != "id-ID" && loc != "en-US" {
			return nil, domain.ErrInvalidInput
		}
		next.Locale = loc
	}
	if in.MultiAccountStrategy != nil {
		if *in.MultiAccountStrategy != "manual" && *in.MultiAccountStrategy != "quota_priority" {
			return nil, domain.ErrInvalidInput
		}
		next.MultiAccountStrategy = *in.MultiAccountStrategy
	}
	if in.MCPDestructiveApproval != nil {
		next.MCPDestructiveApproval = *in.MCPDestructiveApproval
	}
	if in.QuotaAlertEnabled != nil {
		next.QuotaAlertEnabled = *in.QuotaAlertEnabled
	}
	if in.QuotaAlertThreshold != nil {
		if *in.QuotaAlertThreshold < 1 || *in.QuotaAlertThreshold > 100 {
			return nil, domain.ErrInvalidInput
		}
		next.QuotaAlertThreshold = *in.QuotaAlertThreshold
	}
	if in.NotificationRetentionDays != nil {
		if *in.NotificationRetentionDays < 7 || *in.NotificationRetentionDays > 3650 {
			return nil, domain.ErrInvalidInput
		}
		next.NotificationRetentionDays = *in.NotificationRetentionDays
	}
	if in.HealthCheckLightSeconds != nil {
		if *in.HealthCheckLightSeconds < 10 || *in.HealthCheckLightSeconds > 86400 {
			return nil, domain.ErrInvalidInput
		}
		next.HealthCheckLightSeconds = *in.HealthCheckLightSeconds
	}
	if in.HealthCheckFullSeconds != nil {
		if *in.HealthCheckFullSeconds < 60 || *in.HealthCheckFullSeconds > 604800 {
			return nil, domain.ErrInvalidInput
		}
		next.HealthCheckFullSeconds = *in.HealthCheckFullSeconds
	}
	if in.FailoverMaxAccounts != nil {
		if *in.FailoverMaxAccounts < 1 || *in.FailoverMaxAccounts > 5 {
			return nil, domain.ErrInvalidInput
		}
		next.FailoverMaxAccounts = *in.FailoverMaxAccounts
	}
	if err := u.store.UpdateWorkspaceSettings(ctx, &next); err != nil {
		return nil, err
	}
	if tzChanged {
		if err := u.rescheduleDailyWorkflows(ctx, workspaceID, next.Timezone); err != nil {
			return nil, err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workspace.settings_updated", ResourceType: "workspace",
		ResourceID: workspaceID.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{
			"timezone": next.Timezone, "strategy": next.MultiAccountStrategy,
			"destructive_approval":  next.MCPDestructiveApproval,
			"quota_alert_threshold": next.QuotaAlertThreshold,
		},
	})
	return &next, nil
}

func (u *OpsUseCase) rescheduleDailyWorkflows(ctx context.Context, workspaceID uuid.UUID, timezone string) error {
	list, err := u.store.ListDailyScheduledWorkflows(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, w := range list {
		hhmm := "09:00"
		if w.ScheduleTime != nil && *w.ScheduleTime != "" {
			hhmm = *w.ScheduleTime
		}
		next, err := nextScheduleRun(time.Now(), "daily", hhmm, 0, timezone)
		if err != nil {
			return err
		}
		if err := u.store.UpdateWorkflowScheduleTimezone(ctx, workspaceID, w.ID, timezone, &next); err != nil {
			return err
		}
	}
	return nil
}

// RevokeSessions bumps token_version for all active members (every login
// session dies, including the caller's) and disconnects Muse accounts.
func (u *OpsUseCase) RevokeSessions(ctx context.Context, workspaceID, userID uuid.UUID) (members, accounts int, err error) {
	members, accounts, err = u.store.RevokeWorkspaceSessions(ctx, workspaceID)
	if err != nil {
		return 0, 0, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "workspace.sessions_revoked", ResourceType: "workspace",
		ResourceID: workspaceID.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"members": members, "accounts_disconnected": accounts},
	})
	return members, accounts, nil
}

// --- Gateway ---

func (u *OpsUseCase) GatewayOverview(ctx context.Context, workspaceID uuid.UUID) (*domain.GatewayOverview, error) {
	return u.store.GatewayOverview(ctx, workspaceID)
}

// --- Knowledge ---

const (
	maxKnowledgeContentBytes = 2 << 20 // 2 MiB of text per source
	knowledgeChunkRunes      = 1200
	knowledgeChunkOverlap    = 150
)

type CreateKnowledgeInput struct {
	Name        string
	SourceType  string
	Collection  string
	Description string
	Content     string
	AgentIDs    []uuid.UUID
}

func validateKnowledgeInput(name, sourceType, content string) error {
	if strings.TrimSpace(name) == "" || len(name) > 200 {
		return domain.ErrInvalidInput
	}
	if !domain.KnowledgeTypeValid(sourceType) {
		return domain.ErrInvalidInput
	}
	if strings.TrimSpace(content) == "" || len(content) > maxKnowledgeContentBytes {
		return domain.ErrInvalidInput
	}
	return nil
}

func (u *OpsUseCase) CreateKnowledgeSource(ctx context.Context, workspaceID, userID uuid.UUID, in CreateKnowledgeInput) (*domain.KnowledgeSource, error) {
	if err := validateKnowledgeInput(in.Name, in.SourceType, in.Content); err != nil {
		return nil, err
	}
	collection := strings.TrimSpace(in.Collection)
	if collection == "" {
		collection = defaultKnowledgeCollection(in.SourceType)
	}
	src := &domain.KnowledgeSource{
		ID: uuid.New(), WorkspaceID: workspaceID,
		Name: strings.TrimSpace(in.Name), SourceType: in.SourceType,
		Collection: collection, Description: strings.TrimSpace(in.Description),
		Content: in.Content, Status: "indexed", AgentIDs: dedupeUUIDs(in.AgentIDs),
	}
	chunks := ChunkKnowledge(in.Content)
	if len(chunks) == 0 {
		return nil, domain.ErrInvalidInput
	}
	if err := u.store.CreateKnowledgeSource(ctx, src, chunks); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "knowledge.source_created", ResourceType: "knowledge_source",
		ResourceID: src.ID.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"type": src.SourceType, "chunks": len(chunks)},
	})
	return u.store.GetKnowledgeSource(ctx, workspaceID, src.ID)
}

func defaultKnowledgeCollection(sourceType string) string {
	switch sourceType {
	case domain.KnowledgePlaybook, domain.KnowledgeSOP:
		return "Playbook & SOP"
	case domain.KnowledgeDataset:
		return "Dataset & Riset"
	default:
		return "Dokumen & Specs"
	}
}

func (u *OpsUseCase) ListKnowledgeSources(ctx context.Context, workspaceID uuid.UUID, sourceType, status string) ([]domain.KnowledgeSource, *domain.KnowledgeStats, error) {
	if sourceType != "" && !domain.KnowledgeTypeValid(sourceType) {
		return nil, nil, domain.ErrInvalidInput
	}
	list, err := u.store.ListKnowledgeSources(ctx, workspaceID, sourceType, status)
	if err != nil {
		return nil, nil, err
	}
	stats, err := u.store.KnowledgeStats(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	return list, stats, nil
}

func (u *OpsUseCase) GetKnowledgeSource(ctx context.Context, workspaceID, id uuid.UUID) (*domain.KnowledgeSource, []domain.KnowledgeChunk, error) {
	src, err := u.store.GetKnowledgeSource(ctx, workspaceID, id)
	if err != nil {
		return nil, nil, err
	}
	chunks, err := u.store.ListKnowledgeChunks(ctx, workspaceID, id, 200)
	if err != nil {
		return nil, nil, err
	}
	return src, chunks, nil
}

type UpdateKnowledgeInput struct {
	Name        *string
	SourceType  *string
	Collection  *string
	Description *string
	Status      *string // indexed | archived
	AgentIDs    *[]uuid.UUID
}

func (u *OpsUseCase) UpdateKnowledgeSource(ctx context.Context, workspaceID, userID, id uuid.UUID, in UpdateKnowledgeInput) (*domain.KnowledgeSource, error) {
	src, err := u.store.GetKnowledgeSource(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 200 {
			return nil, domain.ErrInvalidInput
		}
		src.Name = strings.TrimSpace(*in.Name)
	}
	if in.SourceType != nil {
		if !domain.KnowledgeTypeValid(*in.SourceType) {
			return nil, domain.ErrInvalidInput
		}
		src.SourceType = *in.SourceType
	}
	if in.Collection != nil {
		src.Collection = strings.TrimSpace(*in.Collection)
		if src.Collection == "" {
			src.Collection = defaultKnowledgeCollection(src.SourceType)
		}
	}
	if in.Description != nil {
		src.Description = strings.TrimSpace(*in.Description)
	}
	if in.Status != nil {
		if *in.Status != "indexed" && *in.Status != "archived" {
			return nil, domain.ErrInvalidInput
		}
		src.Status = *in.Status
	}
	if in.AgentIDs != nil {
		src.AgentIDs = dedupeUUIDs(*in.AgentIDs)
	}
	if err := u.store.UpdateKnowledgeSource(ctx, src); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "knowledge.source_updated", ResourceType: "knowledge_source",
		ResourceID: id.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"status": src.Status},
	})
	return u.store.GetKnowledgeSource(ctx, workspaceID, id)
}

// ReindexKnowledgeSource re-chunks the stored content and rebuilds the
// full-text index rows.
func (u *OpsUseCase) ReindexKnowledgeSource(ctx context.Context, workspaceID, userID, id uuid.UUID) (*domain.KnowledgeSource, error) {
	src, err := u.store.GetKnowledgeSource(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	chunks := ChunkKnowledge(src.Content)
	if len(chunks) == 0 {
		return nil, domain.ErrInvalidInput
	}
	if err := u.store.ReplaceKnowledgeChunks(ctx, workspaceID, id, chunks); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "knowledge.source_reindexed", ResourceType: "knowledge_source",
		ResourceID: id.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"chunks": len(chunks)},
	})
	return u.store.GetKnowledgeSource(ctx, workspaceID, id)
}

func (u *OpsUseCase) DeleteKnowledgeSource(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	if err := u.store.DeleteKnowledgeSource(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "knowledge.source_deleted", ResourceType: "knowledge_source",
		ResourceID: id.String(), Result: "success", TraceID: TraceIDFrom(ctx),
	})
	return nil
}

type KnowledgeSearchResult struct {
	Chunks     []domain.KnowledgeChunk
	DurationMs float64
}

// SearchKnowledge runs a measured full-text retrieval and records the
// query + per-source hits (test inspector and detail page).
func (u *OpsUseCase) SearchKnowledge(ctx context.Context, workspaceID uuid.UUID, query string, sourceID *uuid.UUID, topK int) (*KnowledgeSearchResult, error) {
	return u.searchKnowledge(ctx, workspaceID, query, sourceID, nil, topK, "test")
}

// RetrieveForAgent returns chunks from sources assigned to the agent,
// measured and recorded like any other retrieval (origin agent_run).
func (u *OpsUseCase) RetrieveForAgent(ctx context.Context, workspaceID, agentID uuid.UUID, query string, topK int) ([]domain.KnowledgeChunk, error) {
	has, err := u.store.AgentHasKnowledge(ctx, workspaceID, agentID)
	if err != nil || !has {
		return nil, err
	}
	res, err := u.searchKnowledge(ctx, workspaceID, query, nil, &agentID, topK, "agent_run")
	if err != nil {
		return nil, err
	}
	return res.Chunks, nil
}

func (u *OpsUseCase) searchKnowledge(ctx context.Context, workspaceID uuid.UUID, query string, sourceID, agentID *uuid.UUID, topK int, origin string) (*KnowledgeSearchResult, error) {
	tsq := BuildTSQuery(query)
	if tsq == "" {
		return nil, domain.ErrInvalidInput
	}
	start := time.Now()
	chunks, err := u.store.SearchKnowledge(ctx, workspaceID, tsq, sourceID, agentID, topK)
	duration := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return nil, err
	}
	hitSources := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, c := range chunks {
		if !seen[c.SourceID] {
			seen[c.SourceID] = true
			hitSources = append(hitSources, c.SourceID)
		}
	}
	// Recording is part of honest metrics; a failure is logged, not fatal.
	if rerr := u.store.RecordKnowledgeQuery(ctx, workspaceID, sourceID, agentID,
		strings.TrimSpace(query), hitSources, len(chunks), duration, origin); rerr != nil && u.log != nil {
		u.log.Error("record knowledge query failed", "err", rerr)
	}
	return &KnowledgeSearchResult{Chunks: chunks, DurationMs: duration}, nil
}

// --- Chunking + tsquery ---

var headingRe = regexp.MustCompile(`(?m)^(#{1,6})\s+(.+)$`)

// ChunkKnowledge splits text into ~1200-rune chunks on paragraph/heading
// boundaries with a small overlap, tracking the current markdown heading.
func ChunkKnowledge(content string) []domain.KnowledgeChunk {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	paragraphs := strings.Split(content, "\n\n")
	var chunks []domain.KnowledgeChunk
	heading := ""
	var buf strings.Builder
	bufRunes := 0
	flush := func() {
		text := strings.TrimSpace(buf.String())
		buf.Reset()
		bufRunes = 0
		if text == "" {
			return
		}
		chunks = append(chunks, domain.KnowledgeChunk{
			ChunkIndex:    len(chunks),
			Heading:       heading,
			Content:       text,
			TokenEstimate: (utf8.RuneCountInString(text) + 3) / 4,
		})
	}
	for _, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if m := headingRe.FindStringSubmatch(para); m != nil {
			// Heading starts a new chunk so the heading labels its body.
			if bufRunes > 0 {
				flush()
			}
			heading = strings.TrimSpace(m[2])
		}
		// Hard-split oversized paragraphs (e.g. one giant CSV block).
		for utf8.RuneCountInString(para) > knowledgeChunkRunes {
			runes := []rune(para)
			head := string(runes[:knowledgeChunkRunes])
			if bufRunes > 0 {
				flush()
			}
			buf.WriteString(head)
			bufRunes = knowledgeChunkRunes
			flush()
			para = strings.TrimSpace(string(runes[knowledgeChunkRunes-knowledgeChunkOverlap:]))
		}
		paraRunes := utf8.RuneCountInString(para)
		if bufRunes > 0 && bufRunes+paraRunes+2 > knowledgeChunkRunes {
			flush()
		}
		if bufRunes > 0 {
			buf.WriteString("\n\n")
			bufRunes += 2
		}
		buf.WriteString(para)
		bufRunes += paraRunes
	}
	flush()
	return chunks
}

var tsWordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// BuildTSQuery turns a natural-language query into an OR tsquery over
// distinct terms (ranking then separates strong from weak matches).
// Stopword-ish short terms are dropped; returns "" when nothing remains.
func BuildTSQuery(query string) string {
	words := tsWordRe.FindAllString(strings.ToLower(query), -1)
	seen := map[string]bool{}
	var terms []string
	for _, w := range words {
		if utf8.RuneCountInString(w) < 3 || seen[w] {
			continue
		}
		seen[w] = true
		terms = append(terms, w)
		if len(terms) >= 24 {
			break
		}
	}
	return strings.Join(terms, " | ")
}

func dedupeUUIDs(in []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, id := range in {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
