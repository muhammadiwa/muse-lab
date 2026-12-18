package muse

import (
	"context"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

func TestNoiseLimiterPerKeyAndGlobal(t *testing.T) {
	l := newNoiseLimiter(1, 2)
	r1, ok := l.tryAcquire("a")
	if !ok {
		t.Fatal("first acquire a failed")
	}
	if _, ok := l.tryAcquire("a"); ok {
		t.Fatal("second acquire same key succeeded, want per-key limit")
	}
	r2, ok := l.tryAcquire("b")
	if !ok {
		t.Fatal("acquire b failed")
	}
	if _, ok := l.tryAcquire("c"); ok {
		t.Fatal("third acquire succeeded, want global limit")
	}
	// Idempotent release frees exactly one slot.
	r1()
	r1()
	r3, ok := l.tryAcquire("a")
	if !ok {
		t.Fatal("re-acquire a after release failed")
	}
	r2()
	r3()
	if _, ok := l.tryAcquire("c"); !ok {
		t.Fatal("acquire c after releases failed")
	}
}

func TestExecuteConcurrencyLimited(t *testing.T) {
	f := &gatewayFake{notaryToken: "notary-ok"}
	a, _ := newGatewayAdapter(t, f)
	// Limiter identity is (account, egress) since M8-C.
	release, ok := a.limiter.tryAcquire(accountEgressKey(context.Background(), "cookie-x"))
	if !ok {
		t.Fatal("pre-acquire failed")
	}
	defer release()
	ctx := ports.WithProviderCredential(context.Background(), "cookie-x")
	stream, err := a.Execute(ctx, ports.ExecuteRequest{UserPrompt: "halo"})
	if err != nil {
		t.Fatalf("Execute err = %v", err)
	}
	ev, err := stream.Next(ctx)
	if err != nil {
		t.Fatalf("Next err = %v", err)
	}
	if ev.Kind != "error" || ev.Code != "concurrency_limited" {
		t.Fatalf("event = %+v, want error/concurrency_limited", ev)
	}
}
