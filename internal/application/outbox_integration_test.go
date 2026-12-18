package application

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
)

// The outbox is a transactional audit log, not the work queue (that is
// the task_runs claim lease). Drain must publish pending rows and purge
// terminal rows past retention, leaving recent rows alone.
func TestOutboxDrainAndPurgeIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	store := postgres.NewStore(pool)

	agg := uuid.New()
	insert := func(status string, ageDays int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload, status, created_at)
			VALUES ('task_run', $1, 'run.test', '{}'::jsonb, $2, now() - ($3 * interval '1 day'))`,
			agg, status, ageDays); err != nil {
			t.Fatalf("insert %s: %v", status, err)
		}
	}
	insert("pending", 0)    // due -> published
	insert("published", 30) // past retention -> purged
	insert("failed", 30)    // past retention -> purged
	insert("published", 1)  // recent -> kept
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM outbox_events WHERE aggregate_id = $1`, agg)
	}()

	published, purged, err := store.DrainOutbox(ctx, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("DrainOutbox: %v", err)
	}
	if published < 1 || purged < 2 {
		t.Fatalf("published=%d purged=%d, want >=1 and >=2", published, purged)
	}
	var pending, total int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status='pending'), count(*)
		FROM outbox_events WHERE aggregate_id = $1`, agg).Scan(&pending, &total); err != nil {
		t.Fatalf("count: %v", err)
	}
	if pending != 0 || total != 2 {
		t.Fatalf("pending=%d total=%d, want 0 pending and 2 kept rows", pending, total)
	}
}
