package application

import (
	"context"
	"log/slog"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// AuditService records audit events. It never fails a request on audit
// failure, but logs the error loudly so operators can act on it.
type AuditService struct {
	writer ports.AuditWriter
	log    *slog.Logger
}

func NewAuditService(writer ports.AuditWriter, log *slog.Logger) *AuditService {
	return &AuditService{writer: writer, log: log}
}

// Record writes an audit event. Failures surface via logs rather than
// breaking the primary operation.
func (a *AuditService) Record(ctx context.Context, e *ports.AuditEvent) {
	if e == nil {
		return
	}
	if err := a.writer.WriteAudit(ctx, *e); err != nil {
		a.log.Error("audit write failed", "action", e.Action, "err", err)
	}
}
