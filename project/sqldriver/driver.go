// Package sqldriver is the single SQL project driver shared by SQLite, PostgreSQL,
// MySQL and MariaDB. Engine differences live in sqlcommon.Dialect
// implementations; the engine packages (project/sqlite, /postgres, /mysql,
// /mariadb) only choose a dialect and open the connection.
package sqldriver

import (
	"regexp"
	"time"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/utility"
	"sync"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/open_driver/project/sqlcommon"
)

// Driver is the SQL project driver for every SQL engine.
type Driver struct {
	sqlcommon.Driver
	// relationEnsure skips a full schema DDL walk after the first success for this signature.
	relationEnsure struct {
		mu  sync.Mutex
		sig string
	}
}

// ApplySQLiteConnectionPragmas re-exported for pro/libsql callers.
var ApplySQLiteConnectionPragmas = sqlcommon.ApplySQLiteConnectionPragmas

// BuildPostgresDSN re-export for cross-engine callers.
var BuildPostgresDSN = sqlcommon.BuildPostgresDSN

// QuotePGIdent re-export for DDL helpers.
var QuotePGIdent = sqlcommon.QuotePGIdent

// QuoteMySQLIdent re-export for DDL helpers.
var QuoteMySQLIdent = sqlcommon.QuoteMySQLIdent

var _ interfaces.ProjectDBInterface = (*Driver)(nil)
var _ sqlcommon.BunDriver = (*Driver)(nil)
var _ sqlcommon.SQLDriverCarrier = (*Driver)(nil)

func (d *Driver) SQLDriverShell() *sqlcommon.Driver {
	if d == nil {
		return nil
	}
	return &d.Driver
}

func (d *Driver) SQLEngineName() string {
	if d == nil || d.DriverCredential == nil {
		return ""
	}
	return d.DriverCredential.Engine
}

// NewDriver wraps an opened sqlcommon.Driver. Fields are copied one by one
// so the new driver gets its own (unlocked) SQLite write mutex.
func NewDriver(base *sqlcommon.Driver) *Driver {
	d := &Driver{}
	if base != nil {
		d.Conf = base.Conf
		d.ORM = base.ORM
		d.DriverCredential = base.DriverCredential
		d.SyncLock = base.SyncLock
		d.Dialect = base.Dialect
	}
	return d
}

// dialect returns the driver's dialect. Drivers built without one (pro
// SQLite/libsql construct the struct directly) are SQLite.
func (d *Driver) dialect() sqlcommon.Dialect {
	if d != nil && d.Dialect != nil {
		return d.Dialect
	}
	return SQLiteDialect{}
}

// q quotes an identifier for this driver's engine (backticks on SQLite and
// MySQL/MariaDB, double quotes on PostgreSQL).
func (d *Driver) q(name string) string { return d.dialect().QuoteIdent(name) }

// metaNow is the value written to meta.updated_at. The column is DATE; SQLite
// stores the RFC3339 string as given (existing data keeps that format) and
// PostgreSQL casts it, but MySQL/MariaDB in strict mode reject a timestamp
// string for a DATE column.
func (d *Driver) metaNow() interface{} {
	if d != nil && d.DriverCredential != nil {
		switch d.DriverCredential.Engine {
		case _const.MySQLDriver, _const.MariaDBDriver:
			return time.Now().UTC().Format("2006-01-02")
		}
	}
	return utility.GetCurrentTime()
}

// engine is the credential engine ("" when unknown).
func (d *Driver) engine() string {
	if d == nil || d.DriverCredential == nil {
		return ""
	}
	return d.DriverCredential.Engine
}

var alterAddColumnRe = regexp.MustCompile(`(?is)^(\s*ALTER\s+TABLE\s+\S+\s+ADD)(?:\s+COLUMN)?(?:\s+IF\s+NOT\s+EXISTS)?\s+`)

// addColumnIfMissingSQL rewrites "ALTER TABLE t ADD [COLUMN] c ..." to
// "ADD COLUMN IF NOT EXISTS" on engines that support it. A failed statement
// aborts the whole transaction on PostgreSQL, so an already-present column
// (the field pass may have created a relation's FK column first) must not
// raise an error there. MySQL gets the clause translated by the compat
// connector; SQLite has no such clause and keeps tolerating the duplicate.
func (d *Driver) addColumnIfMissingSQL(q string) string {
	switch d.engine() {
	case _const.PostgreSQLDriver, _const.MySQLDriver, _const.MariaDBDriver:
		return alterAddColumnRe.ReplaceAllString(q, "$1 COLUMN IF NOT EXISTS ")
	}
	return q
}

// dateCompare is how this project's engine compares DATE fields in filters and sorts:
// instants on SQLite-like engines, plain comparisons elsewhere (see sqlcommon.DateCompare).
func (d *Driver) dateCompare() sqlcommon.DateCompare {
	if d == nil {
		return sqlcommon.DateCompare{}
	}
	return sqlcommon.DateCompareFor(d.Engine())
}
