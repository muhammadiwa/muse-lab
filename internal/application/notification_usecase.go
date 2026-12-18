package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// EventNotifier receives real workspace events worth notifying members
// about. OpsUseCase implements it; runtime/account use cases call it
// through this seam so notification policy stays in one place. All
// methods are best-effort: failures are logged, never fail the caller.
type EventNotifier interface {
	NotifyApprovalPending(ctx context.Context, appr *domain.Approval)
	NotifyRunTerminal(ctx context.Context, run *domain.TaskRun, status domain.RunStatus, code string)
	NotifyAccountAttention(ctx context.Context, acc *domain.MuseAccount, status domain.ConnectionStatus)
	NotifyQuotaAlert(ctx context.Context, acc *domain.MuseAccount, percent, threshold int)
}

// notifyWorkspace inserts one notification per workspace member. The
// dedupe key makes hook/reconciler retries idempotent.
func (u *OpsUseCase) notifyWorkspace(ctx context.Context, workspaceID uuid.UUID, ntype, title, body, resourceType, resourceID, link, dedupe string) {
	members, err := u.store.ListWorkspaceMemberIDs(ctx, workspaceID)
	if err != nil {
		if u.log != nil {
			u.log.Error("notification members lookup failed", "err", err)
		}
		return
	}
	rows := make([]domain.Notification, 0, len(members))
	for _, member := range members {
		row := domain.Notification{
			ID: uuid.New(), WorkspaceID: workspaceID, UserID: member,
			Type: ntype, Title: title, Body: body,
		}
		if resourceType != "" {
			row.ResourceType = &resourceType
		}
		if resourceID != "" {
			row.ResourceID = &resourceID
		}
		if link != "" {
			row.Link = &link
		}
		if dedupe != "" {
			row.DedupeKey = &dedupe
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return
	}
	if _, err := u.store.InsertNotifications(ctx, rows); err != nil && u.log != nil {
		u.log.Error("notification insert failed", "type", ntype, "err", err)
	}
}

func (u *OpsUseCase) NotifyApprovalPending(ctx context.Context, appr *domain.Approval) {
	if appr == nil {
		return
	}
	u.notifyWorkspace(ctx, appr.WorkspaceID, domain.NotifyApprovalPending,
		"Persetujuan menunggu keputusan",
		appr.ActionSummary,
		"approval", appr.ID.String(), "/approvals",
		"approval:"+appr.ID.String())
}

func (u *OpsUseCase) NotifyRunTerminal(ctx context.Context, run *domain.TaskRun, status domain.RunStatus, code string) {
	if run == nil {
		return
	}
	var ntype, title string
	switch status {
	case domain.RunSucceeded:
		ntype, title = domain.NotifyRunSucceeded, "Run agent selesai"
	case domain.RunFailed:
		ntype, title = domain.NotifyRunFailed, "Run agent gagal"
	case domain.RunCancelled:
		ntype, title = domain.NotifyRunCancelled, "Run agent dibatalkan"
	default:
		return
	}
	body := ""
	if code != "" {
		body = "Kode error: " + code
	}
	u.notifyWorkspace(ctx, run.WorkspaceID, ntype, title, body,
		"task_run", run.ID.String(), "/tasks",
		"run:"+run.ID.String()+":"+string(status))
}

// notifyWorkflowRun replaces the workflow-slice seam with real delivery.
func (u *OpsUseCase) notifyWorkflowRun(ctx context.Context, run *domain.WorkflowRun, status domain.WorkflowRunStatus, code string) {
	var ntype, title string
	switch status {
	case domain.WorkflowRunSucceeded:
		ntype, title = domain.NotifyWorkflowSucceeded, "Workflow selesai"
	case domain.WorkflowRunFailed:
		ntype, title = domain.NotifyWorkflowFailed, "Workflow gagal"
	case domain.WorkflowRunCancelled:
		ntype, title = domain.NotifyWorkflowCancelled, "Workflow dibatalkan"
	default:
		return
	}
	name := run.WorkflowName
	if name == "" {
		if wf, err := u.store.GetWorkflow(ctx, run.WorkspaceID, run.WorkflowID); err == nil {
			name = wf.Name
		}
	}
	body := name
	if code != "" {
		body = fmt.Sprintf("%s · %s", name, code)
	}
	u.notifyWorkspace(ctx, run.WorkspaceID, ntype, title, body,
		"workflow_run", run.ID.String(), "/workflows/"+run.WorkflowID.String(),
		"workflow_run:"+run.ID.String()+":"+string(status))
}

func (u *OpsUseCase) NotifyAccountAttention(ctx context.Context, acc *domain.MuseAccount, status domain.ConnectionStatus) {
	if acc == nil {
		return
	}
	day := time.Now().Format("2006-01-02")
	u.notifyWorkspace(ctx, acc.WorkspaceID, domain.NotifyAccountAttention,
		"Sesi akun perlu perhatian",
		fmt.Sprintf("Akun %s berstatus %s. Periksa koneksi akun.", acc.Label, strings.ReplaceAll(string(status), "_", " ")),
		"account", acc.ID.String(), "/accounts",
		"account:"+acc.ID.String()+":"+string(status)+":"+day)
}

// NotifyQuotaAlert fires when an account's measured quota crosses the
// workspace threshold (Settings). Deduped per account+threshold+day so
// repeated health checks do not spam.
func (u *OpsUseCase) NotifyQuotaAlert(ctx context.Context, acc *domain.MuseAccount, percent, threshold int) {
	if acc == nil {
		return
	}
	day := time.Now().Format("2006-01-02")
	u.notifyWorkspace(ctx, acc.WorkspaceID, domain.NotifyQuotaAlert,
		"Kuota akun Muse menipis",
		fmt.Sprintf("Kuota akun %s terpakai %d%%, melewati ambang alert %d%%.", acc.Label, percent, threshold),
		"account", acc.ID.String(), "/accounts",
		fmt.Sprintf("quota:%s:%d:%s", acc.ID.String(), threshold, day))
}

// --- Notification read/write API ---

func (u *OpsUseCase) ListNotifications(ctx context.Context, workspaceID, userID uuid.UUID, unreadOnly bool, page domain.PageRequest) (domain.PageResult[domain.Notification], error) {
	return u.store.ListNotificationsPaged(ctx, workspaceID, userID, unreadOnly, page)
}

func (u *OpsUseCase) UnreadNotifications(ctx context.Context, workspaceID, userID uuid.UUID) (int, error) {
	return u.store.UnreadNotificationCount(ctx, workspaceID, userID)
}

func (u *OpsUseCase) MarkNotificationRead(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	return u.store.MarkNotificationRead(ctx, workspaceID, userID, id)
}

func (u *OpsUseCase) MarkAllNotificationsRead(ctx context.Context, workspaceID, userID uuid.UUID) (int, error) {
	return u.store.MarkAllNotificationsRead(ctx, workspaceID, userID)
}

// PurgeReadNotifications is the retention action: read notifications older
// than `days` (min 7) are deleted for the requesting user.
func (u *OpsUseCase) PurgeReadNotifications(ctx context.Context, workspaceID, userID uuid.UUID, days int) (int, error) {
	if days == 0 {
		// Default comes from workspace settings (retention preference).
		if st, err := u.store.GetWorkspaceSettings(ctx, workspaceID); err == nil {
			days = st.NotificationRetentionDays
		}
	}
	if days < 7 {
		return 0, domain.ErrInvalidInput
	}
	deleted, err := u.store.DeleteReadNotificationsOlderThan(ctx, workspaceID, userID, days)
	if err != nil {
		return 0, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "notification.retention_purged", ResourceType: "notification",
		ResourceID: userID.String(), Result: "success", TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{"days": days, "deleted": deleted},
	})
	return deleted, nil
}

// --- Web Push foundation ---

// PushStatus reports Web Push readiness honestly. There is no push
// sender implemented yet, so Configured/SendingActive are always false
// even when VAPID keys are set: subscriptions can be stored, but nothing
// is ever sent. VAPIDConfigured only reports that keys are present.
type PushStatus struct {
	Configured      bool
	VAPIDConfigured bool
	SendingActive   bool
	PublicKey       string
	SubscriptionCnt int
}

func (u *OpsUseCase) PushStatus(ctx context.Context, workspaceID, userID uuid.UUID) (PushStatus, error) {
	subs, err := u.store.ListPushSubscriptions(ctx, workspaceID, userID)
	if err != nil {
		return PushStatus{}, err
	}
	return PushStatus{
		// No sender exists yet; never claim push is ready to send.
		Configured:      false,
		VAPIDConfigured: u.vapidPub != "" && u.vapidPriv != "",
		SendingActive:   false,
		PublicKey:       u.vapidPub,
		SubscriptionCnt: len(subs),
	}, nil
}

func (u *OpsUseCase) SubscribePush(ctx context.Context, workspaceID, userID uuid.UUID, endpoint, p256dh, auth, userAgent string) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" || len(endpoint) > 2048 || strings.TrimSpace(p256dh) == "" || strings.TrimSpace(auth) == "" {
		return domain.ErrInvalidInput
	}
	if !strings.HasPrefix(endpoint, "https://") {
		return domain.ErrInvalidInput
	}
	sub := &domain.PushSubscription{
		WorkspaceID: workspaceID, UserID: userID, Endpoint: endpoint,
		P256dh: p256dh, Auth: auth, UserAgent: nilIfEmpty(userAgent),
	}
	return u.store.UpsertPushSubscription(ctx, sub)
}

func (u *OpsUseCase) UnsubscribePush(ctx context.Context, workspaceID, userID uuid.UUID, endpoint string) error {
	if strings.TrimSpace(endpoint) == "" {
		return domain.ErrInvalidInput
	}
	return u.store.DeletePushSubscription(ctx, workspaceID, userID, endpoint)
}
