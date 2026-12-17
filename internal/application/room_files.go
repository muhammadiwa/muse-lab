package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Room file attachments: validated upload into the file store, workspace
// ACL reads, and freezing text-bearing files into the dispatch snapshot.

const (
	maxRoomFileBytes       = 10 << 20 // 10 MiB per file
	maxAttachmentsPerPost  = 3
	maxAttachmentTextRunes = 4000
)

var allowedRoomFileMimes = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/gif":       ".gif",
	"image/webp":      ".webp",
	"text/plain":      ".txt",
	"text/markdown":   ".md",
	"text/x-markdown": ".md",
	"application/pdf": ".pdf",
}

// classifyRoomFile sniffs the real content type from the leading bytes
// and returns it with the storage extension. The declared upload type
// and original name are never trusted for the stored type.
func classifyRoomFile(data []byte) (mime string, ext string, err error) {
	if len(data) == 0 {
		return "", "", domain.ErrInvalidInput
	}
	sniffed := http.DetectContentType(data)
	// DetectContentType appends "; charset=utf-8" to text types; the
	// allowlist keys on the bare type. Markdown/JSON/text all sniff as
	// text/plain; keep .txt storage.
	base := strings.TrimSpace(strings.SplitN(sniffed, ";", 2)[0])
	if e, ok := allowedRoomFileMimes[base]; ok {
		return base, e, nil
	}
	return "", "", domain.ErrInvalidInput
}

func sanitizeRoomFileName(name string) string {
	// filepath.Base only treats "\" as a separator on Windows, so a
	// Windows-style path ("..\..\evil.txt") would survive intact on
	// Linux. Normalize both separators, then take the base element.
	name = strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return "file"
	}
	r := []rune(name)
	if len(r) > 120 {
		return string(r[:120])
	}
	return name
}

// UploadRoomFile validates and stores one file in a room. The room must
// exist in the workspace; archived rooms reject uploads.
func (u *RuntimeUseCase) UploadRoomFile(ctx context.Context, workspaceID, roomID, userID uuid.UUID, originalName string, r io.Reader) (*domain.RoomFile, error) {
	if u.files == nil {
		return nil, errors.New("file storage is not configured")
	}
	room, err := u.rooms.GetRoom(ctx, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	if room.ArchivedAt != nil || room.Status == domain.RoomArchived {
		return nil, domain.ErrConflict
	}
	data, err := io.ReadAll(io.LimitReader(r, maxRoomFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRoomFileBytes {
		return nil, domain.ErrInvalidInput
	}
	mime, ext, err := classifyRoomFile(data)
	if err != nil {
		return nil, err
	}
	id := uuid.New()
	storedName := id.String() + ext
	if err := u.files.Save(ctx, workspaceID, storedName, bytes.NewReader(data)); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	f := &domain.RoomFile{
		ID: id, WorkspaceID: workspaceID, RoomID: roomID,
		UploaderUserID: &userID,
		OriginalName:   sanitizeRoomFileName(originalName),
		StoredName:     storedName,
		MimeType:       mime,
		SizeBytes:      int64(len(data)),
		ChecksumSHA256: hex.EncodeToString(sum[:]),
	}
	if err := u.rooms.CreateRoomFile(ctx, f); err != nil {
		_ = u.files.Delete(ctx, workspaceID, storedName)
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "room.file_uploaded",
		ResourceType: "room_file", ResourceID: f.ID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"room_id": roomID.String(), "mime_type": mime, "size_bytes": f.SizeBytes},
	})
	stored, err := u.rooms.GetRoomFile(ctx, workspaceID, roomID, id)
	if err != nil {
		return f, nil
	}
	return stored, nil
}

// OpenRoomFile returns a room file's metadata and bytes under workspace
// ACL (the row must belong to the workspace and room).
func (u *RuntimeUseCase) OpenRoomFile(ctx context.Context, workspaceID, roomID, fileID uuid.UUID) (*domain.RoomFile, io.ReadCloser, error) {
	if u.files == nil {
		return nil, nil, errors.New("file storage is not configured")
	}
	f, err := u.rooms.GetRoomFile(ctx, workspaceID, roomID, fileID)
	if err != nil {
		return nil, nil, err
	}
	rc, err := u.files.Open(ctx, workspaceID, f.StoredName)
	if err != nil {
		return nil, nil, err
	}
	return f, rc, nil
}

// validatePostAttachments loads pending files for a post, enforcing the
// per-message cap and one-message-per-file. Order follows the request.
func (u *RuntimeUseCase) validatePostAttachments(ctx context.Context, workspaceID, roomID uuid.UUID, ids []uuid.UUID) ([]domain.RoomFile, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > maxAttachmentsPerPost {
		return nil, domain.ErrInvalidInput
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil, domain.ErrInvalidInput
		}
		seen[id] = true
	}
	files, err := u.rooms.ListRoomFilesByIDs(ctx, workspaceID, roomID, ids)
	if err != nil {
		return nil, err
	}
	if len(files) != len(ids) {
		return nil, domain.ErrNotFound
	}
	byID := make(map[uuid.UUID]domain.RoomFile, len(files))
	for _, f := range files {
		if f.MessageID != nil {
			return nil, domain.ErrConflict
		}
		byID[f.ID] = f
	}
	out := make([]domain.RoomFile, 0, len(ids))
	for _, id := range ids {
		out = append(out, byID[id])
	}
	return out, nil
}

// freezeAttachmentRefs builds the dispatch Input["files"] entries:
// text-bearing files contribute extracted text (capped), binary files
// contribute their reference only (the provider protocol is text-only).
func (u *RuntimeUseCase) freezeAttachmentRefs(ctx context.Context, workspaceID uuid.UUID, files []domain.RoomFile) []any {
	if len(files) == 0 || u.files == nil {
		return nil
	}
	out := make([]any, 0, len(files))
	for _, f := range files {
		entry := map[string]any{"ref": f.OriginalName}
		if isTextMime(f.MimeType) {
			if rc, err := u.files.Open(ctx, workspaceID, f.StoredName); err == nil {
				data, rerr := io.ReadAll(io.LimitReader(rc, 64<<10))
				rc.Close()
				if rerr == nil {
					text := truncateRunes(strings.TrimSpace(string(data)), maxAttachmentTextRunes)
					if text != "" {
						entry["content"] = text
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

func isTextMime(m string) bool {
	return strings.HasPrefix(m, "text/")
}

func attachmentMetadata(files []domain.RoomFile) []any {
	out := make([]any, 0, len(files))
	for _, f := range files {
		out = append(out, map[string]any{
			"id": f.ID.String(), "name": f.OriginalName,
			"mime_type": f.MimeType, "size_bytes": f.SizeBytes,
		})
	}
	return out
}

// --- Thread bindings ---------------------------------------------------

// threadBindingEnabled honors MUSE_THREAD_BINDING=0 as the kill switch.
func (u *RuntimeUseCase) threadBindingEnabled() bool {
	return !u.threadBindingOff
}

// nodeIDForRun returns the bound gateway node for a room run, creating
// and storing a fresh lane when none exists (or bindings are disabled).
// The returned bool reports whether an existing binding was reused.
func (u *RuntimeUseCase) nodeIDForRun(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) (string, bool) {
	if roomID == uuid.Nil || accountID == uuid.Nil || !u.threadBindingEnabled() {
		return uuid.NewString(), false
	}
	b, err := u.rooms.GetRoomThreadBinding(ctx, workspaceID, roomID, agentID, accountID)
	if err == nil && b != nil && b.NodeID != "" {
		_ = b
		return b.NodeID, true
	}
	node := uuid.NewString()
	_ = u.rooms.PutRoomThreadBinding(ctx, &domain.RoomThreadBinding{
		WorkspaceID: workspaceID, RoomID: roomID, AgentID: agentID,
		AccountID: accountID, NodeID: node,
	})
	return node, true
}

func (u *RuntimeUseCase) invalidateThreadBinding(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) {
	if roomID == uuid.Nil || accountID == uuid.Nil {
		return
	}
	_ = u.rooms.DeleteRoomThreadBinding(ctx, workspaceID, roomID, agentID, accountID)
}
