package application

import (
	"context"
	"log/slog"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// TraceIDKey is the context key for the correlation/trace id.
type traceIDKey struct{}

// WithTraceID attaches a trace id to the context.
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDKey{}, traceID)
}

// TraceIDFrom returns the trace id from context or an empty string.
func TraceIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(traceIDKey{}).(string); ok {
		return v
	}
	return ""
}

// AuditService records audit events. It never fails a request on audit
// failure, but logs the error loudly so operators can act on it.
type AuditService struct {
	store ports.Store
	log   *slog.Logger
}

func NewAuditService(store ports.Store, log *slog.Logger) *AuditService {
	return &AuditService{store: store, log: log}
}

// Record writes an audit event asynchronously-with-best-effort semantics.
// Signature is synchronous (simple) — if audit is critical, failures surface
// via logs and metrics rather than breaking the primary operation.
func (a *AuditService) Record(ctx context.Context, e *ports.AuditEvent) {
	if e == nil {
		return
	}
	if err := a.store.WriteAudit(ctx, *e); err != nil {
		a.log.Error("audit write failed", "action", e.Action, "err", err)
	}
}
