//go:build !cloudflare

package sqlcommon

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/apito-io/engine/models"
	mysqldrv "github.com/go-sql-driver/mysql"
)

// EnsureMySQLDatabase creates database `name` on the MySQL/MariaDB server in
// cred when it does not exist yet. The connection is made without selecting a
// database, so it works before the project database exists.
func EnsureMySQLDatabase(ctx context.Context, cred *models.DriverCredentials, name string) error {
	name = strings.TrimSpace(name)
	if cred == nil || name == "" {
		return fmt.Errorf("mysql: credentials and database name are required")
	}
	cfg := mysqldrv.NewConfig()
	cfg.User = cred.User
	cfg.Passwd = cred.Password
	cfg.Net = "tcp"
	port := cred.Port
	if port == "" {
		port = "3306"
	}
	cfg.Addr = cred.Host + ":" + port
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS "+QuoteMySQLIdent(name)+" CHARACTER SET utf8mb4"); err != nil {
		return ExplainConnectionError(cred, err)
	}
	return nil
}
