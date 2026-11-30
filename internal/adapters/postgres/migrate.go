package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrateLock names the advisory lock that serializes concurrent migrators.
const migrateLock = "pubcommittee/postgres/migrate"

// errBadMigration is a migration file that is misnamed or lacks its pair.
var errBadMigration = errors.New("bad migration")

// migration is one numbered step with its up and down SQL.
type migration struct {
	version int
	name    string
	up      string
	down    string
}

// loadMigrations reads the embedded files "<version>_<name>.up.sql" and
// ".down.sql", ordered by version. Every up needs a down.
func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	byVersion := map[int]*migration{}
	for _, e := range entries {
		if err := addMigrationFile(byVersion, e.Name()); err != nil {
			return nil, err
		}
	}
	out := make([]migration, 0, len(byVersion))
	for _, m := range byVersion {
		if m.up == "" || m.down == "" {
			return nil, fmt.Errorf("migration %d needs an up and a down file: %w", m.version, errBadMigration)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// splitMigrationName splits "0001_init.up.sql" into "0001_init" and "up".
func splitMigrationName(file string) (base, dir string, ok bool) {
	if base, ok = strings.CutSuffix(file, ".up.sql"); ok {
		return base, "up", true
	}
	if base, ok = strings.CutSuffix(file, ".down.sql"); ok {
		return base, "down", true
	}
	return "", "", false
}

// Migrate applies every pending migration in order, each in its own
// transaction, under an advisory lock so two starting instances cannot race.
// It is safe to call at every start and returns the version it ends on.
func (d *DB) Migrate(ctx context.Context) (int, error) {
	return d.migrate(ctx, func(applied map[int]bool, all []migration) []step {
		var steps []step
		for _, m := range all {
			if !applied[m.version] {
				steps = append(steps, step{m: m, up: true})
			}
		}
		return steps
	})
}

// MigrateDown reverts the newest n applied migrations, newest first, and
// returns the version it ends on (0 when none remain).
func (d *DB) MigrateDown(ctx context.Context, n int) (int, error) {
	return d.migrate(ctx, func(applied map[int]bool, all []migration) []step {
		var steps []step
		for i := len(all) - 1; i >= 0 && len(steps) < n; i-- {
			if applied[all[i].version] {
				steps = append(steps, step{m: all[i], up: false})
			}
		}
		return steps
	})
}

// step is one migration to run in one direction.
type step struct {
	m  migration
	up bool
}

// migrate runs the steps plan chooses, under the lock.
func (d *DB) migrate(ctx context.Context, plan func(map[int]bool, []migration) []step) (int, error) {
	all, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	var final int
	err = d.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockKey(ctx, tx, migrateLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY, name text NOT NULL)`); err != nil {
			return mapErr(err)
		}
		applied, err := appliedVersions(ctx, tx)
		if err != nil {
			return err
		}
		for _, s := range plan(applied, all) {
			if err := runStep(ctx, tx, s); err != nil {
				return err
			}
			applied[s.m.version] = s.up
		}
		final = 0
		for _, m := range all {
			if applied[m.version] {
				final = m.version
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("migrate: %w", err)
	}
	return final, nil
}

// appliedVersions returns the versions recorded as applied.
func appliedVersions(ctx context.Context, q querier) (map[int]bool, error) {
	rows, err := q.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	applied := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, mapErr(err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	return applied, nil
}

// runStep runs one migration and records it.
func runStep(ctx context.Context, tx pgx.Tx, s step) error {
	if s.up {
		if _, err := tx.Exec(ctx, s.m.up); err != nil {
			return fmt.Errorf("up %d %s: %w", s.m.version, s.m.name, mapErr(err))
		}
		const record = `INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`
		if _, err := tx.Exec(ctx, record, s.m.version, s.m.name); err != nil {
			return mapErr(err)
		}
		return nil
	}
	if _, err := tx.Exec(ctx, s.m.down); err != nil {
		return fmt.Errorf("down %d %s: %w", s.m.version, s.m.name, mapErr(err))
	}
	if _, err := tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version = $1`, s.m.version); err != nil {
		return mapErr(err)
	}
	return nil
}

// addMigrationFile reads one migration file into byVersion.
func addMigrationFile(byVersion map[int]*migration, file string) error {
	base, dir, ok := splitMigrationName(file)
	if !ok {
		return fmt.Errorf("migration file %q: %w", file, errBadMigration)
	}
	verStr, name, _ := strings.Cut(base, "_")
	ver, err := strconv.Atoi(verStr)
	if err != nil {
		return fmt.Errorf("migration file %q: %w: %w", file, errBadMigration, err)
	}
	body, err := fs.ReadFile(migrationFS, "migrations/"+file)
	if err != nil {
		return fmt.Errorf("read %q: %w", file, err)
	}
	m := byVersion[ver]
	if m == nil {
		m = &migration{version: ver, name: name}
		byVersion[ver] = m
	}
	if dir == "up" {
		m.up = string(body)
	} else {
		m.down = string(body)
	}
	return nil
}
