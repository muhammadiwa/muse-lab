package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// RunScheduledBackup exports every active workspace to dir as an
// encrypted backup file and prunes older files per workspace to keep.
// Failures per workspace are collected, never fatal to the caller.
func (u *OpsUseCase) RunScheduledBackup(ctx context.Context, dir, password string, keep int) (written []string, err error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	workspaces, err := u.store.ListActiveWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	var errs []string
	for _, ws := range workspaces {
		owner := ws.CreatedBy
		if owner == uuid.Nil {
			errs = append(errs, ws.Slug+": workspace tanpa owner, dilewati")
			continue
		}
		envelope, filename, _, err := u.ExportWorkspace(ctx, ws.ID, owner, password)
		if err != nil {
			errs = append(errs, ws.Slug+": "+err.Error())
			continue
		}
		path := filepath.Join(dir, filename)
		if err := os.WriteFile(path, envelope, 0o600); err != nil {
			errs = append(errs, ws.Slug+": "+err.Error())
			continue
		}
		written = append(written, path)
		if keep > 0 {
			pruneScheduledBackups(dir, ws.Slug, keep)
		}
	}
	if len(errs) > 0 {
		return written, fmt.Errorf("backup terjadwal gagal sebagian: %s", strings.Join(errs, "; "))
	}
	return written, nil
}

func pruneScheduledBackups(dir, slug string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := "muse-lab-backup-" + slug + "-"
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files) // timestamped names sort chronologically
	for len(files) > keep {
		_ = os.Remove(filepath.Join(dir, files[0]))
		files = files[1:]
	}
}

// StartScheduledBackup runs RunScheduledBackup on an interval until ctx
// is cancelled. The first run happens after firstDelay so boot is not
// blocked; failures are logged, never crash the server.
func (u *OpsUseCase) StartScheduledBackup(ctx context.Context, dir, password string, keep int, interval, firstDelay time.Duration) {
	go func() {
		timer := time.NewTimer(firstDelay)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			written, err := u.RunScheduledBackup(ctx, dir, password, keep)
			if err != nil {
				u.log.Error("scheduled backup failed", "error", err, "written", len(written))
			} else {
				u.log.Info("scheduled backup done", "files", written)
			}
			timer.Reset(interval)
		}
	}()
}
