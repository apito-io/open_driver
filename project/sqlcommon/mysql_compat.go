//go:build !cloudflare

package sqlcommon

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"

	mysqldrv "github.com/go-sql-driver/mysql"
)

// MySQL (unlike MariaDB) rejects the IF [NOT] EXISTS forms of index and column
// DDL that the shared SQL driver emits. Each of those clauses means "skip when
// already done", and MySQL reports exactly that case with a specific error, so
// the faithful translation is: drop the clause, run the statement, and treat
// that one error as success. Doing it on the connection covers every DDL path
// (driver, sqlquery helpers, future code) instead of each call site.

type mysqlDDLRule struct {
	re   *regexp.Regexp
	repl string
	errs []uint16
}

var mysqlDDLRules = []mysqlDDLRule{
	// CREATE [UNIQUE] INDEX IF NOT EXISTS → 1061 duplicate key name
	{regexp.MustCompile(`(?is)^(\s*CREATE\s+(?:UNIQUE\s+)?INDEX)\s+IF\s+NOT\s+EXISTS\b`), "$1", []uint16{1061}},
	// DROP INDEX IF EXISTS → 1091 can't drop; check that it exists
	{regexp.MustCompile(`(?is)^(\s*DROP\s+INDEX)\s+IF\s+EXISTS\b`), "$1", []uint16{1091}},
	// ALTER TABLE t ADD [COLUMN] IF NOT EXISTS → 1060 duplicate column
	{regexp.MustCompile(`(?is)^(\s*ALTER\s+TABLE\s+\S+\s+ADD(?:\s+COLUMN)?)\s+IF\s+NOT\s+EXISTS\b`), "$1", []uint16{1060}},
	// ALTER TABLE t DROP [COLUMN] IF EXISTS → 1091
	{regexp.MustCompile(`(?is)^(\s*ALTER\s+TABLE\s+\S+\s+DROP(?:\s+COLUMN)?)\s+IF\s+EXISTS\b`), "$1", []uint16{1091}},
}

// MySQLCompatDDL rewrites one statement for MySQL and returns the error numbers
// that mean "already done" for it (nil when the statement is unchanged).
func MySQLCompatDDL(query string) (string, []uint16) {
	for _, r := range mysqlDDLRules {
		if r.re.MatchString(query) {
			return r.re.ReplaceAllString(query, r.repl), r.errs
		}
	}
	return query, nil
}

func mysqlErrIn(err error, nums []uint16) bool {
	var me *mysqldrv.MySQLError
	if !errors.As(err, &me) {
		return false
	}
	for _, n := range nums {
		if me.Number == n {
			return true
		}
	}
	return false
}

// openMySQLCompatDB opens database/sql over go-sql-driver/mysql with the DDL
// translation above.
func openMySQLCompatDB(dsn string) (*sql.DB, error) {
	cfg, err := mysqldrv.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	base, err := mysqldrv.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(&mysqlCompatConnector{Connector: base}), nil
}

type mysqlCompatConnector struct{ driver.Connector }

func (c *mysqlCompatConnector) Connect(ctx context.Context) (driver.Conn, error) {
	cn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &mysqlCompatConn{Conn: cn}, nil
}

// mysqlCompatConn forwards every optional driver interface go-sql-driver
// implements, rewriting only ExecContext.
type mysqlCompatConn struct{ driver.Conn }

func (c *mysqlCompatConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ex, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	q, already := MySQLCompatDDL(query)
	res, err := ex.ExecContext(ctx, q, args)
	if err != nil && already != nil && mysqlErrIn(err, already) {
		return driver.RowsAffected(0), nil
	}
	return res, err
}

func (c *mysqlCompatConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if q, ok := c.Conn.(driver.QueryerContext); ok {
		return q.QueryContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *mysqlCompatConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, query)
	}
	return c.Conn.Prepare(query)
}

func (c *mysqlCompatConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		return b.BeginTx(ctx, opts)
	}
	return c.Conn.Begin() //nolint:staticcheck // fallback for drivers without BeginTx
}

func (c *mysqlCompatConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *mysqlCompatConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *mysqlCompatConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func (c *mysqlCompatConn) CheckNamedValue(nv *driver.NamedValue) error {
	if ch, ok := c.Conn.(driver.NamedValueChecker); ok {
		return ch.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}
