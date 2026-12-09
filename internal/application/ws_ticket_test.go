package application

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWSTicketSingleUseAndExpiry(t *testing.T) {
	svc := NewWSTicketService(30 * time.Second)
	userID := uuid.New()
	wsID := uuid.New()

	ticket, expiresAt := svc.Issue(userID, wsID)
	if ticket == "" {
		t.Fatalf("ticket empty")
	}
	if !expiresAt.After(time.Now()) {
		t.Fatalf("expiresAt = %v, want future", expiresAt)
	}
	gotUser, gotWS, ok := svc.Consume(ticket)
	if !ok || gotUser != userID || gotWS != wsID {
		t.Fatalf("consume = %v %v %v, want %v %v true", gotUser, gotWS, ok, userID, wsID)
	}
	if _, _, ok := svc.Consume(ticket); ok {
		t.Fatalf("second consume succeeded, want single-use rejection")
	}
	if _, _, ok := svc.Consume("no-such-ticket"); ok {
		t.Fatalf("unknown ticket consumed, want rejection")
	}
}

func TestWSTicketExpiry(t *testing.T) {
	svc := NewWSTicketService(15 * time.Millisecond)
	ticket, _ := svc.Issue(uuid.New(), uuid.New())
	time.Sleep(30 * time.Millisecond)
	if _, _, ok := svc.Consume(ticket); ok {
		t.Fatalf("expired ticket consumed, want rejection")
	}
}

func TestWSTicketDefaultTTL(t *testing.T) {
	svc := NewWSTicketService(0)
	if svc.ttl != 30*time.Second {
		t.Fatalf("ttl = %v, want default 30s", svc.ttl)
	}
}
