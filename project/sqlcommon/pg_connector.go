//go:build !cloudflare

package sqlcommon

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/url"
	"strings"

	"github.com/apito-io/engine/models"
	"github.com/uptrace/bun/driver/pgdriver"
)

// OpenPostgresSQLDB opens a database/sql handle through bun's pgdriver.
//
// BuildPostgresDSN emits a libpq-style DSN where schema isolation is
// `options=-csearch_path=<schema>,public` (what psql/pg_dump understand).
// pgdriver instead turns every unknown DSN parameter into `SET <name> TO $1`
// after connecting, and "options" is not a settable parameter, so the server
// rejects it. Here the options parameter is dropped and the search path is set
// on each new connection with properly quoted identifiers.
func OpenPostgresSQLDB(cred *models.DriverCredentials) (*sql.DB, error) {
	dsn, err := BuildPostgresDSN(cred)
	if err != nil {
		return nil, err
	}
	dsn, err = stripPGOptions(dsn)
	if err != nil {
		return nil, err
	}
	connector := &pgCompatConnector{
		Connector:     pgdriver.NewConnector(pgdriver.WithDSN(dsn)),
		searchPathSQL: PostgresSearchPathSQL(cred.Schema),
	}
	return sql.OpenDB(connector), nil
}

// PostgresSearchPathSQL returns the SET statement for a schema-isolated
// project ("" when no schema is configured).
func PostgresSearchPathSQL(schema string) string {
	sch := strings.TrimSpace(schema)
	if sch == "" {
		return ""
	}
	return fmt.Sprintf("SET search_path TO %s, public", QuotePGIdent(sch))
}

func stripPGOptions(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("postgres: invalid DSN: %w", err)
	}
	q := u.Query()
	if q.Has("options") {
		q.Del("options")
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// pgCompatConnector applies the project search_path on every new connection
// and rebinds backtick identifier quotes (see RebindIdentQuotesPG) on every
// statement, so the shared SQL driver's SQL runs on PostgreSQL unchanged.
type pgCompatConnector struct {
	driver.Connector
	searchPathSQL string
}

func (c *pgCompatConnector) Connect(ctx context.Context) (driver.Conn, error) {
	cn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if c.searchPathSQL != "" {
		execer, ok := cn.(driver.ExecerContext)
		if !ok {
			_ = cn.Close()
			return nil, fmt.Errorf("postgres: connection cannot set search_path")
		}
		if _, err := execer.ExecContext(ctx, c.searchPathSQL, nil); err != nil {
			_ = cn.Close()
			return nil, fmt.Errorf("postgres: set search_path: %w", err)
		}
	}
	return &pgCompatConn{Conn: cn}, nil
}

// pgCompatConn forwards pgdriver's optional interfaces, rebinding SQL text.
type pgCompatConn struct{ driver.Conn }

func (c *pgCompatConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ex, ok := c.Conn.(driver.ExecerContext); ok {
		return ex.ExecContext(ctx, RebindIdentQuotesPG(query), args)
	}
	return nil, driver.ErrSkip
}

func (c *pgCompatConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if q, ok := c.Conn.(driver.QueryerContext); ok {
		return q.QueryContext(ctx, RebindIdentQuotesPG(query), args)
	}
	return nil, driver.ErrSkip
}

func (c *pgCompatConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(RebindIdentQuotesPG(query))
}

func (c *pgCompatConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, RebindIdentQuotesPG(query))
	}
	return c.Conn.Prepare(RebindIdentQuotesPG(query))
}

func (c *pgCompatConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		return b.BeginTx(ctx, opts)
	}
	return c.Conn.Begin() //nolint:staticcheck // fallback for drivers without BeginTx
}

func (c *pgCompatConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *pgCompatConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *pgCompatConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}
