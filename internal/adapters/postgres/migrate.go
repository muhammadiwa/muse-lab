package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/services/migrations"
)

const schemaVersionTable = "schema_migrations"

// RunMigrations applies pending embedded migrations in filename order. Each
// migration runs inside its own transaction so a failure leaves the DB at the
// previous consistent version.
//
// NOTE: M0 migrations are simple statements (CREATE TABLE/INDEX). Complex
// migrations containing dollar-quoted bodies should be migrated to
// golang-migrate/Atlas before adding such files.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS `+schemaVersionTable+` (
		version    text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	applied, err := appliedVersions(ctx, pool)
	if err != nil {
		return err
	}

	files, err := migrationFiles()
	if err != nil {
		return err
	}

	for _, f := range files {
		if _, ok := applied[f.version]; ok {
			continue
		}
		up, err := upStatements(f.name)
		if err != nil {
			return err
		}
		if err := applyMigration(ctx, pool, f.version, up); err != nil {
			return fmt.Errorf("apply %s: %w", f.name, err)
		}
	}

	return nil
}

type migrationFile struct {
	version string
	name    string
}

func migrationFiles() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}
	var out []migrationFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		version := strings.TrimSuffix(name, ".sql")
		out = append(out, migrationFile{version: version, name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

func appliedVersions(ctx context.Context, pool *pgxpool.Pool) (map[string]struct{}, error) {
	rows, err := pool.Query(ctx, `SELECT version FROM `+schemaVersionTable)
	if err != nil {
		return nil, fmt.Errorf("read applied migrations: %w", err)
	}
	defer rows.Close()

	out := map[string]struct{}{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = struct{}{}
	}
	return out, rows.Err()
}

func upStatements(name string) ([]string, error) {
	b, err := migrations.FS.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read migration %s: %w", name, err)
	}
	content := string(b)

	upIdx := strings.Index(content, "-- +migrate Up")
	downIdx := strings.Index(content, "-- +migrate Down")

	if upIdx < 0 {
		return nil, fmt.Errorf("%s: missing -- +migrate Up marker", name)
	}
	up := content[upIdx+len("-- +migrate Up"):]
	if downIdx >= 0 {
		up = up[:downIdx-upIdx-len("-- +migrate Up")]
	}

	return splitStatements(up), nil
}

// splitStatements drops SQL comment lines and splits on semicolon terminators.
// Adequate for the simple DDL used in M0/M1; complex migrations (functions,
// dollar-quoted bodies) should migrate to golang-migrate/Atlas.
func splitStatements(up string) []string {
	var cleaned []string
	for _, line := range strings.Split(up, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		cleaned = append(cleaned, line)
	}
	var stmts []string
	for _, s := range strings.Split(strings.Join(cleaned, "\n"), ";") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		stmts = append(stmts, s)
	}
	return stmts
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, version string, stmts []string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Advisory lock guards against two replicas applying concurrently.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "muse-migrations"); err != nil {
		return err
	}

	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+schemaVersionTable+` (version) VALUES ($1)`, version); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
