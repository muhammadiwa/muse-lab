package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Rooms ---

func (s *Store) CreateRoom(ctx context.Context, r *domain.Room) error {
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	if r.Status == "" {
		r.Status = domain.RoomActive
	}
	if r.Visibility == "" {
		r.Visibility = "private"
	}
	settings, _ := json.Marshal(r.Settings)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO rooms (id, workspace_id, name, slug, description, room_type,
			visibility, status, settings, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		r.ID, r.WorkspaceID, r.Name, r.Slug, r.Description, r.RoomType,
		r.Visibility, string(r.Status), settings, r.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetRoom(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Room, error) {
	row := s.pool.QueryRow(ctx, roomSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanRoom(row)
}

func (s *Store) ListRooms(ctx context.Context, workspaceID uuid.UUID) ([]domain.Room, error) {
	rows, err := s.pool.Query(ctx, roomSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Room
	for rows.Next() {
		r, err := scanRoom(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) ListRoomsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Room], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM rooms WHERE workspace_id = $1 AND archived_at IS NULL`,
		workspaceID).Scan(&total); err != nil {
		return domain.PageResult[domain.Room]{}, err
	}
	rows, err := s.pool.Query(ctx, roomSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL ORDER BY created_at ASC LIMIT $2 OFFSET $3`,
		workspaceID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Room]{}, err
	}
	defer rows.Close()
	var out []domain.Room
	for rows.Next() {
		r, err := scanRoom(rows)
		if err != nil {
			return domain.PageResult[domain.Room]{}, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Room]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) UpdateRoom(ctx context.Context, workspaceID, id uuid.UUID, name, description, visibility, roomType *string, status *string, settings map[string]any) error {
	var settingsJSON []byte
	if settings != nil {
		settingsJSON, _ = json.Marshal(settings)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE rooms
		SET name = COALESCE($3, name),
		    description = COALESCE($4, description),
		    visibility = COALESCE($5, visibility),
		    room_type = COALESCE($6, room_type),
		    status = COALESCE($7, status),
		    settings = COALESCE($8, settings),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, name, description, visibility, roomType, status, settingsJSON)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveRoom(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE rooms
		SET archived_at = now(), status = 'archived', updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const roomSelect = `
	SELECT id, workspace_id, name, slug, description, room_type, visibility,
	       status, settings, created_by, created_at, updated_at, archived_at
	FROM rooms`

func scanRoom(row rowScanner) (*domain.Room, error) {
	var r domain.Room
	var status string
	var settings []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Slug, &r.Description, &r.RoomType,
		&r.Visibility, &status, &settings, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt, &r.ArchivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = domain.RoomStatus(status)
	_ = json.Unmarshal(settings, &r.Settings)
	if r.Settings == nil {
		r.Settings = map[string]any{}
	}
	return &r, nil
}

// --- Room members ---

func (s *Store) SetRoomMembers(ctx context.Context, workspaceID, roomID uuid.UUID, members []domain.RoomMember) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rooms WHERE workspace_id=$1 AND id=$2 AND archived_at IS NULL)`,
		workspaceID, roomID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	ids := make([]uuid.UUID, 0, len(members))
	for i := range members {
		m := &members[i]
		ids = append(ids, m.AgentID)
		tag, err := tx.Exec(ctx, `
			INSERT INTO room_members (workspace_id, room_id, agent_id, member_role, is_active)
			SELECT $1, $2, $3, $4, true
			WHERE EXISTS (SELECT 1 FROM agents WHERE workspace_id=$1 AND id=$3 AND archived_at IS NULL)
			ON CONFLICT (room_id, agent_id) DO UPDATE
			SET member_role = EXCLUDED.member_role, is_active = true`,
			workspaceID, roomID, m.AgentID, m.MemberRole)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrInvalidInput
		}
	}
	if len(ids) == 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE room_members SET is_active = false
			WHERE workspace_id=$1 AND room_id=$2`, workspaceID, roomID); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `
		UPDATE room_members SET is_active = false
		WHERE workspace_id=$1 AND room_id=$2 AND agent_id <> ALL($3)`, workspaceID, roomID, ids); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Messages ---

func (s *Store) CreateMessage(ctx context.Context, m *domain.Message) error {
	m.CreatedAt = time.Now()
	if m.Status == "" {
		m.Status = "sent"
	}
	if m.ContentFormat == "" {
		m.ContentFormat = "text"
	}
	metadata, _ := json.Marshal(m.Metadata)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO messages (id, workspace_id, room_id, thread_id, sender_type,
			sender_user_id, sender_agent_id, content, content_format, status,
			metadata, correlation_id, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		m.ID, m.WorkspaceID, m.RoomID, m.ThreadID, m.SenderType,
		m.SenderUserID, m.SenderAgentID, m.Content, m.ContentFormat, m.Status,
		metadata, m.CorrelationID, m.IdempotencyKey)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if isForeignKeyViolation(err) {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) GetMessage(ctx context.Context, workspaceID, roomID, id uuid.UUID) (*domain.Message, error) {
	row := s.pool.QueryRow(ctx, messageSelect+`
		WHERE workspace_id = $1 AND room_id = $2 AND id = $3`, workspaceID, roomID, id)
	return scanMessage(row)
}

func (s *Store) GetMessageByIdempotencyKey(ctx context.Context, workspaceID, roomID uuid.UUID, key string) (*domain.Message, error) {
	row := s.pool.QueryRow(ctx, messageSelect+`
		WHERE workspace_id = $1 AND room_id = $2 AND idempotency_key = $3`, workspaceID, roomID, key)
	return scanMessage(row)
}

func (s *Store) GetMessageByCorrelation(ctx context.Context, workspaceID, correlationID uuid.UUID) (*domain.Message, error) {
	row := s.pool.QueryRow(ctx, messageSelect+`
		WHERE workspace_id = $1 AND correlation_id = $2`, workspaceID, correlationID)
	return scanMessage(row)
}

func (s *Store) GetMessageByTaskID(ctx context.Context, workspaceID, taskID uuid.UUID) (*domain.Message, error) {
	row := s.pool.QueryRow(ctx, messageSelect+`
		WHERE workspace_id = $1 AND metadata->>'task_id' = $2
		ORDER BY created_at DESC LIMIT 1`, workspaceID, taskID.String())
	return scanMessage(row)
}

func (s *Store) LatestRoomMessage(ctx context.Context, workspaceID, roomID uuid.UUID) (*domain.Message, error) {
	row := s.pool.QueryRow(ctx, messageSelect+`
		WHERE workspace_id = $1 AND room_id = $2
		ORDER BY created_at DESC, id DESC LIMIT 1`, workspaceID, roomID)
	return scanMessage(row)
}

func (s *Store) ListMessagesBefore(ctx context.Context, workspaceID, roomID uuid.UUID, beforeCreatedAt *time.Time, beforeID *uuid.UUID, limit int) ([]domain.Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := messageSelect + ` WHERE workspace_id = $1 AND room_id = $2`
	args := []any{workspaceID, roomID}
	if beforeCreatedAt != nil && beforeID != nil {
		query += ` AND (created_at, id) < ($3, $4)`
		args = append(args, *beforeCreatedAt, *beforeID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (s *Store) ListMessages(ctx context.Context, workspaceID, roomID uuid.UUID, afterCreatedAt *time.Time, afterID *uuid.UUID, limit int) ([]domain.Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := messageSelect + ` WHERE workspace_id = $1 AND room_id = $2`
	args := []any{workspaceID, roomID}
	if afterCreatedAt != nil && afterID != nil {
		query += ` AND (created_at, id) > ($3, $4)`
		args = append(args, *afterCreatedAt, *afterID)
	}
	query += ` ORDER BY created_at ASC, id ASC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMessageMetadata(ctx context.Context, workspaceID, id uuid.UUID, metadata map[string]any) error {
	b, _ := json.Marshal(metadata)
	tag, err := s.pool.Exec(ctx, `
		UPDATE messages SET metadata = $3 WHERE workspace_id = $1 AND id = $2`,
		workspaceID, id, b)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMessageStatus(ctx context.Context, workspaceID, id uuid.UUID, status string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE messages SET status = $3 WHERE workspace_id = $1 AND id = $2`,
		workspaceID, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const messageSelect = `
	SELECT id, workspace_id, room_id, thread_id, sender_type, sender_user_id,
	       sender_agent_id, content, content_format, status, metadata,
	       correlation_id, idempotency_key, created_at
	FROM messages`

func scanMessage(row rowScanner) (*domain.Message, error) {
	var m domain.Message
	var metadata []byte
	err := row.Scan(&m.ID, &m.WorkspaceID, &m.RoomID, &m.ThreadID, &m.SenderType,
		&m.SenderUserID, &m.SenderAgentID, &m.Content, &m.ContentFormat, &m.Status,
		&metadata, &m.CorrelationID, &m.IdempotencyKey, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(metadata, &m.Metadata)
	if m.Metadata == nil {
		m.Metadata = map[string]any{}
	}
	return &m, nil
}

func (s *Store) ListRoomMembers(ctx context.Context, workspaceID, roomID uuid.UUID, activeOnly bool) ([]domain.RoomMember, error) {
	query := `
		SELECT workspace_id, room_id, agent_id, member_role, joined_at, is_active
		FROM room_members
		WHERE workspace_id=$1 AND room_id=$2`
	if activeOnly {
		query += ` AND is_active`
	}
	query += ` ORDER BY joined_at ASC`
	rows, err := s.pool.Query(ctx, query, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RoomMember
	for rows.Next() {
		var m domain.RoomMember
		if err := rows.Scan(&m.WorkspaceID, &m.RoomID, &m.AgentID, &m.MemberRole, &m.JoinedAt, &m.IsActive); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// --- A2A relays ---

func (s *Store) CreateRoomRelay(ctx context.Context, r *domain.RoomRelay) error {
	r.CreatedAt = time.Now()
	payload, _ := json.Marshal(r.Payload)
	chain, _ := json.Marshal(r.Chain)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO room_relays (id, workspace_id, room_id, message_id, correlation_id,
			task_id, room_message_id, run_id, sender_agent_id, recipient_agent_id,
			intent, hop_count, max_hops, expires_at, payload, chain, status, reason)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		r.ID, r.WorkspaceID, r.RoomID, r.MessageID, r.CorrelationID,
		r.TaskID, r.RoomMessageID, r.RunID, r.SenderAgentID, r.RecipientAgentID,
		string(r.Intent), r.HopCount, r.MaxHops, r.ExpiresAt, payload, chain, r.Status, r.Reason)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetRelayByMessageID(ctx context.Context, workspaceID, messageID uuid.UUID) (*domain.RoomRelay, error) {
	row := s.pool.QueryRow(ctx, relaySelect+`
		WHERE workspace_id = $1 AND message_id = $2`, workspaceID, messageID)
	return scanRelay(row)
}

func (s *Store) ListRelaysByCorrelation(ctx context.Context, workspaceID, correlationID uuid.UUID) ([]domain.RoomRelay, error) {
	rows, err := s.pool.Query(ctx, relaySelect+`
		WHERE workspace_id = $1 AND correlation_id = $2 ORDER BY created_at ASC`, workspaceID, correlationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RoomRelay
	for rows.Next() {
		r, err := scanRelay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

const relaySelect = `
	SELECT id, workspace_id, room_id, message_id, correlation_id, task_id,
	       room_message_id, run_id, sender_agent_id, recipient_agent_id,
	       intent, hop_count, max_hops, expires_at, payload, chain, status,
	       reason, created_at
	FROM room_relays`

func scanRelay(row rowScanner) (*domain.RoomRelay, error) {
	var r domain.RoomRelay
	var intent string
	var payload, chain []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.RoomID, &r.MessageID, &r.CorrelationID,
		&r.TaskID, &r.RoomMessageID, &r.RunID, &r.SenderAgentID, &r.RecipientAgentID,
		&intent, &r.HopCount, &r.MaxHops, &r.ExpiresAt, &payload, &chain, &r.Status, &r.Reason, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Intent = domain.RelayIntent(intent)
	_ = json.Unmarshal(payload, &r.Payload)
	_ = json.Unmarshal(chain, &r.Chain)
	return &r, nil
}

// --- Room tasks & activity ---

func (s *Store) ListTasksByRoom(ctx context.Context, workspaceID, roomID uuid.UUID) ([]domain.Task, error) {
	rows, err := s.pool.Query(ctx, taskSelect+`
		WHERE workspace_id = $1 AND room_id = $2 ORDER BY created_at ASC`, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListRoomActivity(ctx context.Context, workspaceID, roomID uuid.UUID, limit int) ([]domain.RunEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.workspace_id, e.run_id, e.sequence_no, e.event_type, e.payload, e.created_at
		FROM run_events e
		JOIN task_runs r ON r.id = e.run_id
		JOIN tasks t ON t.id = r.task_id
		WHERE e.workspace_id = $1 AND t.room_id = $2
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT `+strconv.Itoa(limit), workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.RunID, &ev.SequenceNo, &ev.EventType, &payload, &ev.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) ListTasksByRoomPaged(ctx context.Context, workspaceID, roomID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Task], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tasks WHERE workspace_id = $1 AND room_id = $2`,
		workspaceID, roomID).Scan(&total); err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	rows, err := s.pool.Query(ctx, taskSelect+`
		WHERE workspace_id = $1 AND room_id = $2 ORDER BY created_at ASC LIMIT $3 OFFSET $4`,
		workspaceID, roomID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	defer rows.Close()
	var out []domain.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return domain.PageResult[domain.Task]{}, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) ListRoomActivityPaged(ctx context.Context, workspaceID, roomID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error) {
	page = page.Normalized()
	const from = `
		FROM run_events e
		JOIN task_runs r ON r.id = e.run_id
		JOIN tasks t ON t.id = r.task_id
		WHERE e.workspace_id = $1 AND t.room_id = $2`
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) "+from, workspaceID, roomID).Scan(&total); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.workspace_id, e.run_id, e.sequence_no, e.event_type, e.payload, e.created_at`+from+`
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT $3 OFFSET $4`, workspaceID, roomID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.RunID, &ev.SequenceNo, &ev.EventType, &payload, &ev.CreatedAt); err != nil {
			return domain.PageResult[domain.RunEvent]{}, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

const roomFileColumns = `id, workspace_id, room_id, message_id, uploader_user_id,
	original_name, stored_name, mime_type, size_bytes, checksum_sha256, created_at`

func scanRoomFile(row interface{ Scan(...any) error }) (*domain.RoomFile, error) {
	var f domain.RoomFile
	if err := row.Scan(&f.ID, &f.WorkspaceID, &f.RoomID, &f.MessageID, &f.UploaderUserID,
		&f.OriginalName, &f.StoredName, &f.MimeType, &f.SizeBytes, &f.ChecksumSHA256, &f.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &f, nil
}

func (s *Store) CreateRoomFile(ctx context.Context, f *domain.RoomFile) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO room_files (id, workspace_id, room_id, message_id, uploader_user_id,
			original_name, stored_name, mime_type, size_bytes, checksum_sha256)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		f.ID, f.WorkspaceID, f.RoomID, f.MessageID, f.UploaderUserID,
		f.OriginalName, f.StoredName, f.MimeType, f.SizeBytes, f.ChecksumSHA256)
	return err
}

func (s *Store) GetRoomFile(ctx context.Context, workspaceID, roomID, fileID uuid.UUID) (*domain.RoomFile, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+roomFileColumns+`
		FROM room_files WHERE workspace_id=$1 AND room_id=$2 AND id=$3`, workspaceID, roomID, fileID)
	return scanRoomFile(row)
}

func (s *Store) ListRoomFilesByIDs(ctx context.Context, workspaceID, roomID uuid.UUID, ids []uuid.UUID) ([]domain.RoomFile, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+roomFileColumns+`
		FROM room_files WHERE workspace_id=$1 AND room_id=$2 AND id = ANY($3)`,
		workspaceID, roomID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RoomFile
	for rows.Next() {
		f, err := scanRoomFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

func (s *Store) LinkRoomFilesToMessage(ctx context.Context, workspaceID, roomID, messageID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE room_files SET message_id=$4
		WHERE workspace_id=$1 AND room_id=$2 AND id = ANY($3) AND message_id IS NULL`,
		workspaceID, roomID, ids, messageID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) GetRoomThreadBinding(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) (*domain.RoomThreadBinding, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT workspace_id, room_id, agent_id, account_id, node_id, created_at, updated_at
		FROM room_thread_bindings
		WHERE workspace_id=$1 AND room_id=$2 AND agent_id=$3 AND account_id=$4`,
		workspaceID, roomID, agentID, accountID)
	var b domain.RoomThreadBinding
	if err := row.Scan(&b.WorkspaceID, &b.RoomID, &b.AgentID, &b.AccountID, &b.NodeID, &b.CreatedAt, &b.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &b, nil
}

func (s *Store) PutRoomThreadBinding(ctx context.Context, b *domain.RoomThreadBinding) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO room_thread_bindings (workspace_id, room_id, agent_id, account_id, node_id)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (workspace_id, room_id, agent_id, account_id)
		DO UPDATE SET node_id=EXCLUDED.node_id, updated_at=now()`,
		b.WorkspaceID, b.RoomID, b.AgentID, b.AccountID, b.NodeID)
	return err
}

func (s *Store) DeleteRoomThreadBinding(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM room_thread_bindings
		WHERE workspace_id=$1 AND room_id=$2 AND agent_id=$3 AND account_id=$4`,
		workspaceID, roomID, agentID, accountID)
	return err
}

var _ ports.RoomRepository = (*Store)(nil)
