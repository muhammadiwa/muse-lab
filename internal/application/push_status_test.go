package application

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

type fakePushStore struct {
	ports.OpsStore
	subs []domain.PushSubscription
}

func (f fakePushStore) ListPushSubscriptions(context.Context, uuid.UUID, uuid.UUID) ([]domain.PushSubscription, error) {
	return f.subs, nil
}

// Even with VAPID keys set there is no sender, so status must never claim
// push is configured/active; subscriptions are only stored.
func TestPushStatusHonestWithoutSender(t *testing.T) {
	ops := NewOpsUseCase(fakePushStore{subs: []domain.PushSubscription{{}}}, nil, nil, nil, nil, nil)
	ops.SetVAPIDKeys("pub", "priv")
	st, err := ops.PushStatus(context.Background(), uuid.New(), uuid.New())
	if err != nil {
		t.Fatalf("PushStatus: %v", err)
	}
	if st.Configured || st.SendingActive {
		t.Fatalf("status claims sending ready without a sender: %+v", st)
	}
	if !st.VAPIDConfigured || st.PublicKey != "pub" || st.SubscriptionCnt != 1 {
		t.Fatalf("status = %+v, want vapid_configured with 1 subscription", st)
	}
}
