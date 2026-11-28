//go:build !cloudflare

package sqlcommon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/go-sql-driver/mysql"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"
)

// CheckConnection opens the same Bun handle the project driver would open,
// pings it, reads the server version and closes it. It never creates a
// database, schema or table.
func CheckConnection(ctx context.Context, cfg *models.Config, cred *models.DriverCredentials) (string, error) {
	if cred == nil {
		return "", errors.New("credentials are required")
	}
	switch cred.Engine {
	case _const.PostgreSQLDriver, _const.MySQLDriver, _const.MariaDBDriver:
	default:
		return "", fmt.Errorf("unsupported engine %q", cred.Engine)
	}
	if strings.TrimSpace(cred.Host) == "" {
		return "", errors.New("host is required")
	}
	if strings.TrimSpace(cred.Database) == "" {
		return "", errors.New("database name is required")
	}
	if cfg == nil {
		cfg = &models.Config{}
	}
	db, err := openBun(cfg, cred)
	if err != nil {
		return "", ExplainConnectionError(cred, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		return "", ExplainConnectionError(cred, err)
	}
	query := "SELECT VERSION()"
	if cred.Engine == _const.PostgreSQLDriver {
		query = "SHOW server_version"
	}
	var version string
	if err := db.QueryRowContext(ctx, query).Scan(&version); err != nil {
		return "", ExplainConnectionError(cred, err)
	}
	if err := checkIsolationPrivilege(ctx, db, cred); err != nil {
		return "", err
	}
	return strings.TrimSpace(version), nil
}

// checkIsolationPrivilege verifies the user can give each project its own
// space: a schema per project on PostgreSQL (CREATE on the database), a
// database per project on MySQL/MariaDB (global CREATE).
func checkIsolationPrivilege(ctx context.Context, db *bun.DB, cred *models.DriverCredentials) error {
	switch cred.Engine {
	case _const.PostgreSQLDriver:
		var ok bool
		if err := db.QueryRowContext(ctx, "SELECT has_database_privilege(current_database(), 'CREATE')").Scan(&ok); err != nil {
			return ExplainConnectionError(cred, err)
		}
		if !ok {
			return fmt.Errorf("user %q cannot create schemas in database %q; grant CREATE on the database so each project gets its own schema", cred.User, cred.Database)
		}
	case _const.MySQLDriver, _const.MariaDBDriver:
		var n int
		q := `SELECT COUNT(*) FROM information_schema.USER_PRIVILEGES
WHERE PRIVILEGE_TYPE = 'CREATE'
  AND GRANTEE = CONCAT("'", SUBSTRING_INDEX(CURRENT_USER(), '@', 1), "'@'", SUBSTRING_INDEX(CURRENT_USER(), '@', -1), "'")`
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return ExplainConnectionError(cred, err)
		}
		if n == 0 {
			return fmt.Errorf("user %q cannot create databases; grant CREATE (e.g. GRANT CREATE ON *.* TO the user) so each project gets its own database", cred.User)
		}
	}
	return nil
}

// ExplainConnectionError turns driver errors into operator text. The result
// never contains the password.
func ExplainConnectionError(cred *models.DriverCredentials, err error) error {
	if err == nil {
		return nil
	}
	target := cred.Host
	if cred.Port != "" {
		target = net.JoinHostPort(cred.Host, cred.Port)
	}
	var pgErr pgdriver.Error
	if errors.As(err, &pgErr) {
		switch pgErr.Field('C') {
		case "28P01", "28000":
			return fmt.Errorf("authentication failed for user %q", cred.User)
		case "3D000":
			return fmt.Errorf("database %q does not exist on %s", cred.Database, target)
		}
		return redact(cred, fmt.Errorf("postgres: %s", pgErr.Field('M')))
	}
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		switch myErr.Number {
		case 1045:
			return fmt.Errorf("authentication failed for user %q", cred.User)
		case 1049:
			return fmt.Errorf("database %q does not exist on %s", cred.Database, target)
		}
		return redact(cred, fmt.Errorf("mysql: %s", myErr.Message))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timed out connecting to %s", target)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("timed out connecting to %s", target)
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("nothing is listening on %s (connection refused)", target)
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("host %q could not be resolved", cred.Host)
	case strings.Contains(strings.ToLower(msg), "ssl") || strings.Contains(strings.ToLower(msg), "tls"):
		return redact(cred, fmt.Errorf("TLS/SSL problem: %s", msg))
	}
	return redact(cred, err)
}

func redact(cred *models.DriverCredentials, err error) error {
	if cred == nil || cred.Password == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), cred.Password, "****"))
}

// checkTimeout bounds a connection check when the caller gave no deadline.
const checkTimeout = 8 * time.Second

// WithCheckTimeout returns ctx with the default check deadline when it has none.
func WithCheckTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, checkTimeout)
}
