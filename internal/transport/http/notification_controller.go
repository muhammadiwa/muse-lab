package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type notificationResponse struct {
	ID           string     `json:"id"`
	Type         string     `json:"type"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	ResourceType *string    `json:"resource_type,omitempty"`
	ResourceID   *string    `json:"resource_id,omitempty"`
	Link         *string    `json:"link,omitempty"`
	ReadAt       *time.Time `json:"read_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

func toNotificationResponse(n *domain.Notification) notificationResponse {
	return notificationResponse{
		ID: n.ID.String(), Type: n.Type, Title: n.Title, Body: n.Body,
		ResourceType: n.ResourceType, ResourceID: n.ResourceID, Link: n.Link,
		ReadAt: n.ReadAt, CreatedAt: n.CreatedAt,
	}
}

func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	unreadOnly := r.URL.Query().Get("unread") == "1" || r.URL.Query().Get("unread") == "true"
	res, err := s.ops.ListNotifications(r.Context(), ws, uid, unreadOnly, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	unread, err := s.ops.UnreadNotifications(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]notificationResponse, 0, len(res.Items))
	for i := range res.Items {
		out = append(out, toNotificationResponse(&res.Items[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": out, "unread_count": unread,
		"pagination": toPaginationResponse(res.Meta),
	})
}

func (s *Server) handleUnreadNotifications(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	unread, err := s.ops.UnreadNotifications(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unread_count": unread})
}

func (s *Server) handleMarkNotificationRead(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "notificationId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.ops.MarkNotificationRead(r.Context(), ws, uid, id); err != nil {
		writeError(w, r, err)
		return
	}
	unread, _ := s.ops.UnreadNotifications(r.Context(), ws, uid)
	writeJSON(w, http.StatusOK, map[string]any{"read": true, "unread_count": unread})
}

func (s *Server) handleMarkAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	updated, err := s.ops.MarkAllNotificationsRead(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "unread_count": 0})
}

// handlePurgeNotifications is the retention action for read notifications.
func (s *Server) handlePurgeNotifications(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Days int `json:"days"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	// Days 0 = use the workspace retention setting.
	uid, _ := UserID(r.Context())
	deleted, err := s.ops.PurgeReadNotifications(r.Context(), ws, uid, req.Days)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "days": req.Days})
}

func (s *Server) handlePushStatus(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	status, err := s.ops.PushStatus(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":         status.Configured,
		"vapid_configured":   status.VAPIDConfigured,
		"sending_active":     status.SendingActive,
		"vapid_public_key":   status.PublicKey,
		"subscription_count": status.SubscriptionCnt,
	})
}

type pushSubscriptionRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func (s *Server) handleSubscribePush(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req pushSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.ops.SubscribePush(r.Context(), ws, uid, req.Endpoint, req.Keys.P256dh, req.Keys.Auth, r.UserAgent()); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"subscribed": true})
}

func (s *Server) handleUnsubscribePush(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.ops.UnsubscribePush(r.Context(), ws, uid, req.Endpoint); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscribed": false})
}
