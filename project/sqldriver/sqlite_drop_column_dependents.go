package sqldriver

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"

	"github.com/uptrace/bun"
)

// SQLite (and libsql/Turso) refuse ALTER TABLE ... DROP COLUMN while any schema object still
// names the column:
//
//	error in index idx_vendor_profile_payment_reference after drop column: no such column: payment_reference
//	error in trigger tr_x after drop column: no such column: some_column
//
// The driver itself creates several such objects:
//   - idx_<table>_<field>                    field "enable indexing" (field_column_ddl.go, buildCreateIndexSQL)
//   - idx_<table>_<peer>_id_unique           dual has_one relations (AddRelationFields)
//   - composite unique keys                  sqlquery.ApplyUniqueKeyDDL (may include scope columns)
//   - tr_rc_<table>_ai / _ad                 row-count triggers (sqlite_rowcount.go)
//
// Callers may also add their own indexes/triggers; the cleanup is generic and keys only on the column.
//
// The rebuild fallback (sqliteRebuildTableWithoutColumnTx) also DROPs the table, which removes every
// trigger on it. sqliteLikeExecDropColumnTx therefore detaches dependents first, drops the column, then
// recreates every saved trigger that does not name the dropped column. On failure everything detached
// is put back, so a failed publish step leaves the table exactly as it was and Resume can retry it.

type sqliteSchemaObject struct {
	Name string `bun:"name"`
	SQL  string `bun:"sql"`
}

// sqliteColumnDependents is what detachSQLiteColumnDependents removed or saved for one DROP COLUMN.
type sqliteColumnDependents struct {
	table  string
	column string
	// droppedIndexes are explicit indexes that covered the column (restored only on failure).
	droppedIndexes []sqliteSchemaObject
	// triggers is every trigger on the table before the drop.
	triggers []sqliteSchemaObject
}

// sqlReferencesIdentifier reports whether sqlText names ident as a whole identifier (case-insensitive),
// whether bare or quoted with backticks, double quotes or brackets. It is deliberately conservative: a
// false positive only means a trigger/index is treated as depending on the column.
func sqlReferencesIdentifier(sqlText, ident string) bool {
	ident = strings.TrimSpace(ident)
	if ident == "" || strings.TrimSpace(sqlText) == "" {
		return false
	}
	re := regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(ident) + `($|[^A-Za-z0-9_$])`)
	return re.MatchString(sqlText)
}

func listSQLiteTableObjects(ctx context.Context, db bun.IDB, objType, table string) ([]sqliteSchemaObject, error) {
	var rows []sqliteSchemaObject
	if err := db.NewRaw(
		`SELECT name, sql FROM sqlite_master WHERE type = ? AND tbl_name = ? AND sql IS NOT NULL`,
		objType, table,
	).Scan(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// sqliteIndexCoversColumn is true when the index has the column as a key column (single or composite)
// or names it in an expression / partial-index WHERE clause.
func sqliteIndexCoversColumn(ctx context.Context, db bun.IDB, idx sqliteSchemaObject, column string) (bool, error) {
	var cols []struct {
		Name *string `bun:"name"`
	}
	if err := db.NewRaw(`SELECT name FROM pragma_index_info(?)`, idx.Name).Scan(ctx, &cols); err != nil {
		return false, err
	}
	for _, c := range cols {
		if c.Name != nil && strings.EqualFold(strings.TrimSpace(*c.Name), column) {
			return true, nil
		}
	}
	return sqlReferencesIdentifier(idx.SQL, column), nil
}

// sqliteTableColumnExists reports (tableExists, columnExists).
func sqliteTableColumnExists(ctx context.Context, db bun.IDB, table, column string) (bool, bool, error) {
	var tables int
	if err := db.NewRaw(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(ctx, &tables); err != nil {
		return false, false, err
	}
	if tables == 0 {
		return false, false, nil
	}
	var cols int
	if err := db.NewRaw(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ? COLLATE NOCASE`, table, column).Scan(ctx, &cols); err != nil {
		return true, false, err
	}
	return true, cols > 0, nil
}

func execDropSQLiteObject(ctx context.Context, db bun.IDB, objType, name string) error {
	q := fmt.Sprintf("DROP %s IF EXISTS `%s`", strings.ToUpper(objType), strings.ReplaceAll(name, "`", "``"))
	_, err := db.NewRaw(q).Exec(ctx)
	return err
}

func sqliteObjectExists(ctx context.Context, db bun.IDB, objType, name string) (bool, error) {
	var n int
	if err := db.NewRaw(`SELECT COUNT(*) FROM sqlite_master WHERE type = ? AND name = ?`, objType, name).Scan(ctx, &n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// detachSQLiteColumnDependents drops every index and trigger on table that names column, and saves
// all triggers on the table so they can be recreated after the drop (or rollback).
func detachSQLiteColumnDependents(ctx context.Context, db bun.IDB, table, column string) (*sqliteColumnDependents, error) {
	deps := &sqliteColumnDependents{table: table, column: column}

	indexes, err := listSQLiteTableObjects(ctx, db, "index", table)
	if err != nil {
		return nil, fmt.Errorf("list indexes: %w", err)
	}
	triggers, err := listSQLiteTableObjects(ctx, db, "trigger", table)
	if err != nil {
		return nil, fmt.Errorf("list triggers: %w", err)
	}
	deps.triggers = triggers

	for _, idx := range indexes {
		covers, err := sqliteIndexCoversColumn(ctx, db, idx, column)
		if err != nil {
			return deps, fmt.Errorf("inspect index %s: %w", idx.Name, err)
		}
		if !covers {
			continue
		}
		if err := execDropSQLiteObject(ctx, db, "index", idx.Name); err != nil {
			return deps, fmt.Errorf("drop index %s: %w", idx.Name, err)
		}
		deps.droppedIndexes = append(deps.droppedIndexes, idx)
	}

	for _, tr := range triggers {
		if !sqlReferencesIdentifier(tr.SQL, column) {
			continue
		}
		if err := execDropSQLiteObject(ctx, db, "trigger", tr.Name); err != nil {
			return deps, fmt.Errorf("drop trigger %s: %w", tr.Name, err)
		}
	}
	return deps, nil
}

// restoreTriggersAfterDrop recreates saved triggers that are missing after a successful drop (the
// rebuild fallback removes them all) and that do not name the dropped column. Triggers that named
// the column cannot be valid any more; they are logged so the loss is visible.
func (deps *sqliteColumnDependents) restoreTriggersAfterDrop(ctx context.Context, db bun.IDB) error {
	if deps == nil {
		return nil
	}
	var errs []error
	for _, tr := range deps.triggers {
		if sqlReferencesIdentifier(tr.SQL, deps.column) {
			log.Printf("sqlite drop column %s.%s: trigger %s referenced the dropped column and was removed",
				deps.table, deps.column, tr.Name)
			continue
		}
		exists, err := sqliteObjectExists(ctx, db, "trigger", tr.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if exists {
			continue
		}
		if _, err := db.NewRaw(tr.SQL).Exec(ctx); err != nil {
			errs = append(errs, fmt.Errorf("recreate trigger %s: %w", tr.Name, err))
		}
	}
	return errors.Join(errs...)
}

// rollback recreates everything detached when the drop failed (the column is still present).
func (deps *sqliteColumnDependents) rollback(ctx context.Context, db bun.IDB) error {
	if deps == nil {
		return nil
	}
	var errs []error
	for _, idx := range deps.droppedIndexes {
		exists, err := sqliteObjectExists(ctx, db, "index", idx.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if exists {
			continue
		}
		if _, err := db.NewRaw(idx.SQL).Exec(ctx); err != nil {
			errs = append(errs, fmt.Errorf("restore index %s: %w", idx.Name, err))
		}
	}
	for _, tr := range deps.triggers {
		exists, err := sqliteObjectExists(ctx, db, "trigger", tr.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if exists {
			continue
		}
		if _, err := db.NewRaw(tr.SQL).Exec(ctx); err != nil {
			errs = append(errs, fmt.Errorf("restore trigger %s: %w", tr.Name, err))
		}
	}
	return errors.Join(errs...)
}
