package application

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// Without the mock adapter registered (production wiring), connecting an
// account with provider_key=mock must be rejected before any persistence.
func TestConnectMockRejectedWhenNotRegistered(t *testing.T) {
	svc := NewAccountUseCase(nil, nil, nil, nil, nil, nil)
	_, err := svc.Connect(context.Background(), ConnectAccountInput{
		WorkspaceID: uuid.New(), UserID: uuid.New(),
		ProviderKey: "mock", Credential: "anything",
	})
	if err == nil {
		t.Fatal("connect provider_key=mock succeeded without mock registered")
	}
}
