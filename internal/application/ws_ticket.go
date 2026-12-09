package application

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/google/uuid"
)

// WSTicketService issues single-use, short-lived WebSocket tickets (S402).
// The ticket replaces the long-lived access token in the ws URL query; it
// is consumed on first use and expires after the TTL. Tickets live in
// memory only: a server restart invalidates outstanding tickets, which is
// acceptable for a ~30 second credential.
type WSTicketService struct {
	mu      sync.Mutex
	ttl     time.Duration
	tickets map[string]wsTicket
}

type wsTicket struct {
	userID      uuid.UUID
	workspaceID uuid.UUID
	expiresAt   time.Time
}

func NewWSTicketService(ttl time.Duration) *WSTicketService {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &WSTicketService{ttl: ttl, tickets: make(map[string]wsTicket)}
}

func (s *WSTicketService) Issue(userID, workspaceID uuid.UUID) (string, time.Time) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand failure is effectively impossible; fall back to a
		// uuid pair so issuance never blocks on entropy errors.
		raw = []byte(uuid.NewString() + uuid.NewString())
	}
	ticket := hex.EncodeToString(raw)
	expiresAt := time.Now().Add(s.ttl)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, t := range s.tickets {
		if now.After(t.expiresAt) {
			delete(s.tickets, k)
		}
	}
	s.tickets[ticket] = wsTicket{userID: userID, workspaceID: workspaceID, expiresAt: expiresAt}
	return ticket, expiresAt
}

// Consume validates and burns a ticket. Reuse, unknown tickets, and
// expired tickets all fail.
func (s *WSTicketService) Consume(ticket string) (uuid.UUID, uuid.UUID, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tickets[ticket]
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	delete(s.tickets, ticket)
	if time.Now().After(t.expiresAt) {
		return uuid.Nil, uuid.Nil, false
	}
	return t.userID, t.workspaceID, true
}

// IssueWSTicket mints a ticket bound to the caller's workspace (S402).
func (u *RuntimeUseCase) IssueWSTicket(userID, workspaceID uuid.UUID) (string, time.Time) {
	return u.tickets.Issue(userID, workspaceID)
}

// ConsumeWSTicket validates and burns a ticket presented at ws connect.
func (u *RuntimeUseCase) ConsumeWSTicket(ticket string) (uuid.UUID, uuid.UUID, bool) {
	return u.tickets.Consume(ticket)
}
