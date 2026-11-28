// Package sqlite opens SQLite project databases with the shared SQL driver.
package sqlite

import (
	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/apito-io/open_driver/project/sqldriver"
)

// Driver is the shared SQL project driver (kept as an alias so existing
// importers keep compiling).
type Driver = sqldriver.Driver

// GetDriver opens a SQLite project driver.
func GetDriver(cfg *models.Config, cred *models.DriverCredentials) (*Driver, error) {
	if cred == nil {
		return nil, sqlcommon.ErrCredentialsRequired()
	}
	ec := *cred
	ec.Engine = _const.SQLiteDriver
	base, err := sqlcommon.OpenDriver(cfg, &ec, sqldriver.SQLiteDialect{})
	if err != nil {
		return nil, err
	}
	return sqldriver.NewDriver(base), nil
}

// ApplySQLiteConnectionPragmas re-exported for pro/libsql callers.
var ApplySQLiteConnectionPragmas = sqlcommon.ApplySQLiteConnectionPragmas
