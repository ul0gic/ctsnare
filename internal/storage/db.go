// Does:  Opens the SQLite database with its connection pragmas and brings its schema to the current version.
// Holds: Every pooled connection gets its pragmas through the DSN, and each numbered schema step commits only together with its version.

package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domainutil"

	// Why: The blank import registers the pure-Go "sqlite" driver that sql.Open names, with no cgo.
	_ "modernc.org/sqlite"
)

type DB struct {
	db *sql.DB
}

// Why: busy_timeout and foreign_keys hold per connection, so they go in the DSN the driver applies to every pooled connection.
const connPragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"

// Why: A SQLite URI path takes ? as %3f and # as %23 and reads %HH escapes, so % is escaped too (https://www.sqlite.org/uri.html, sections 3 and 3.1).
var uriPathEscaper = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

// Why: The driver cuts a plain filename at its first ?, so a path holding one is given as a file: URI.
func dsn(dbPath string) string {
	if !strings.Contains(dbPath, "?") {
		return dbPath + "?" + connPragmas
	}
	path := uriPathEscaper.Replace(dbPath)
	// Why: After file: a // starts an authority, and SQLite refuses any but empty or localhost (https://www.sqlite.org/uri.html, section 3).
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	return "file:" + path + "?" + connPragmas
}

func NewDB(dbPath string) (_ *DB, err error) {
	ctx := context.Background()

	dir := filepath.Dir(dbPath)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating database directory %s: %w", dir, err)
	}

	sqlDB, err := sql.Open("sqlite", dsn(dbPath))
	if err != nil {
		return nil, fmt.Errorf("opening database %s: %w", dbPath, err)
	}
	// Why: The caller never receives this handle, so a failure to close it is not one the caller can act on.
	defer func() {
		if err != nil {
			_ = sqlDB.Close()
		}
	}()

	if err = sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("opening database %s: %w", dbPath, err)
	}

	if _, err = sqlDB.ExecContext(ctx, schemaSQL); err != nil {
		return nil, fmt.Errorf("creating schema: %w", err)
	}

	if err = runMigrations(ctx, sqlDB); err != nil {
		return nil, err
	}

	return &DB{db: sqlDB}, nil
}

func runMigrations(ctx context.Context, sqlDB *sql.DB) error {
	if err := runMigrationV2(ctx, sqlDB); err != nil {
		return fmt.Errorf("running V2 migration: %w", err)
	}
	if err := runMigrationV3(ctx, sqlDB); err != nil {
		return fmt.Errorf("running V3 migration: %w", err)
	}
	if err := runMigrationV4(ctx, sqlDB); err != nil {
		return fmt.Errorf("running V4 migration: %w", err)
	}
	if err := backfillBaseDomain(ctx, sqlDB); err != nil {
		return fmt.Errorf("backfilling base_domain: %w", err)
	}
	var version int
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("reading schema version: %w", err)
	}
	// Why: An open of a database already at the current step only reads, so it never waits on the write lock a running watch holds.
	if version >= schemaVersion {
		return nil
	}
	for _, step := range schemaSteps {
		if step.version <= version {
			continue
		}
		if err := immediate(ctx, sqlDB, func(conn *sql.Conn) error {
			return applySchemaStep(ctx, conn, step.version, step.sql)
		}); err != nil {
			return fmt.Errorf("running V%d migration: %w", step.version, err)
		}
	}
	return nil
}

// Holds: fn runs inside one BEGIN IMMEDIATE transaction on one connection, which commits only when fn returns nil.
func immediate(ctx context.Context, sqlDB *sql.DB, fn func(conn *sql.Conn) error) (err error) {
	// Why: BEGIN, COMMIT and every statement between them must run on one connection, which the pool does not promise.
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserving a connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("releasing the connection: %w", closeErr))
		}
	}()

	// Why: IMMEDIATE takes the write lock before the first read, so a read never has to upgrade to a lock another writer holds (SQLITE_BUSY).
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer func() {
		if err == nil {
			return
		}
		// Why: A cancelled context must not stop the rollback, or the connection would go back to the pool inside a transaction.
		if _, rbErr := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); rbErr != nil {
			err = errors.Join(err, fmt.Errorf("rolling back: %w", rbErr))
		}
	}()

	if err = fn(conn); err != nil {
		return err
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}

// Does:  Applies one schema step and sets its version, unless another open applied it first.
func applySchemaStep(ctx context.Context, conn *sql.Conn, version int, stepSQL string) error {
	var current int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("reading schema version: %w", err)
	}
	if current >= version {
		return nil
	}
	if _, err := conn.ExecContext(ctx, stepSQL); err != nil {
		return fmt.Errorf("applying schema changes: %w", err)
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("setting schema version: %w", err)
	}
	return nil
}

func runMigrationV2(ctx context.Context, sqlDB *sql.DB) error {
	stmts := strings.Split(migrationV2SQL, ";")
	for _, stmt := range stmts {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			// Why: SQLite has no ADD COLUMN IF NOT EXISTS, so a duplicate column means the step already ran.
			if strings.Contains(err.Error(), "duplicate column name") {
				continue
			}
			return fmt.Errorf("executing migration statement: %w", err)
		}
	}

	if _, err := sqlDB.ExecContext(ctx, migrationV2IndexSQL); err != nil {
		return fmt.Errorf("creating V2 indexes: %w", err)
	}
	return nil
}

func runMigrationV3(ctx context.Context, sqlDB *sql.DB) error {
	return runColumnMigration(ctx, sqlDB, "V3", migrationV3SQL, migrationV3IndexSQL)
}

func runMigrationV4(ctx context.Context, sqlDB *sql.DB) error {
	return runColumnMigration(ctx, sqlDB, "V4", migrationV4SQL, migrationV4IndexSQL)
}

func runColumnMigration(ctx context.Context, sqlDB *sql.DB, label, columnSQL, indexSQL string) error {
	for _, stmt := range strings.Split(columnSQL, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			// Why: SQLite has no ADD COLUMN IF NOT EXISTS, so a duplicate column means the step already ran.
			if strings.Contains(err.Error(), "duplicate column name") {
				continue
			}
			return fmt.Errorf("executing %s migration statement: %w", label, err)
		}
	}
	if _, err := sqlDB.ExecContext(ctx, indexSQL); err != nil {
		return fmt.Errorf("creating %s indexes: %w", label, err)
	}
	return nil
}

type baseDomainUpdate struct {
	domain     string
	baseDomain string
}

func backfillBaseDomain(ctx context.Context, sqlDB *sql.DB) error {
	updates, err := collectBackfillUpdates(ctx, sqlDB)
	if err != nil {
		return err
	}
	if len(updates) == 0 {
		return nil
	}
	return applyBackfillUpdates(ctx, sqlDB, updates)
}

func collectBackfillUpdates(ctx context.Context, sqlDB *sql.DB) ([]baseDomainUpdate, error) {
	rows, err := sqlDB.QueryContext(ctx, "SELECT domain FROM hits WHERE base_domain = '' OR base_domain IS NULL")
	if err != nil {
		return nil, fmt.Errorf("querying rows for backfill: %w", err)
	}
	defer rows.Close()

	var updates []baseDomainUpdate
	for rows.Next() {
		var d string
		if err = rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("scanning domain for backfill: %w", err)
		}
		updates = append(updates, baseDomainUpdate{domain: d, baseDomain: domainutil.BaseDomain(d)})
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating backfill rows: %w", err)
	}
	return updates, nil
}

func applyBackfillUpdates(ctx context.Context, sqlDB *sql.DB, updates []baseDomainUpdate) error {
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning backfill transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	stmt, err := tx.PrepareContext(ctx, "UPDATE hits SET base_domain = ? WHERE domain = ?")
	if err != nil {
		return fmt.Errorf("preparing backfill statement: %w", err)
	}
	defer stmt.Close() //nolint:errcheck // closing prepared statement in deferred cleanup

	for _, u := range updates {
		if _, err := stmt.ExecContext(ctx, u.baseDomain, u.domain); err != nil {
			return fmt.Errorf("backfilling base_domain for %s: %w", u.domain, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing backfill transaction: %w", err)
	}
	return nil
}

func (d *DB) Close() error {
	return d.db.Close()
}
