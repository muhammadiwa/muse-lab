package muse

import (
	"context"
	"sync"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// noiseLimiter bounds concurrent Noise executions (S705): a per-key
// limit (key = hash of the account credential, so one identity maps to
// one slot bucket without storing the secret) plus a global cap.
// Acquisition is non-blocking; callers fail honestly with
// concurrency_limited instead of queueing unboundedly.
type noiseLimiter struct {
	mu          sync.Mutex
	perKey      map[string]int
	perKeyLimit int
	slots       chan struct{}
}

func newNoiseLimiter(perKeyLimit, globalLimit int) *noiseLimiter {
	if perKeyLimit <= 0 {
		perKeyLimit = 1
	}
	if globalLimit <= 0 {
		globalLimit = 8
	}
	return &noiseLimiter{
		perKey:      make(map[string]int),
		perKeyLimit: perKeyLimit,
		slots:       make(chan struct{}, globalLimit),
	}
}

// tryAcquire takes one global slot and one per-key slot. The returned
// release func is idempotent.
func (l *noiseLimiter) tryAcquire(key string) (func(), bool) {
	l.mu.Lock()
	if l.perKey[key] >= l.perKeyLimit {
		l.mu.Unlock()
		return nil, false
	}
	select {
	case l.slots <- struct{}{}:
	default:
		l.mu.Unlock()
		return nil, false
	}
	l.perKey[key]++
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			<-l.slots
			l.mu.Lock()
			l.perKey[key]--
			if l.perKey[key] <= 0 {
				delete(l.perKey, key)
			}
			l.mu.Unlock()
		})
	}, true
}

// limitedStream releases its limiter slot when the inner stream ends
// or errors; the ctx watcher in Execute covers abandonment (approval
// parking drops the stream without another Next call).
type limitedStream struct {
	inner   ports.ExecutionStream
	release func()
}

func (s *limitedStream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	ev, err := s.inner.Next(ctx)
	if err != nil {
		s.release()
		return ev, err
	}
	return ev, nil
}
