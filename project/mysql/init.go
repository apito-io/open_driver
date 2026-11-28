// Package mysql opens MySQL project databases with the shared SQL driver
// (project/sqldriver) and the MySQL dialect.
package mysql

import (
	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/apito-io/open_driver/project/sqldriver"
)

// Driver is the shared SQL project driver.
type Driver = sqldriver.Driver

// GetDriver opens a MySQL project driver.
func GetDriver(cfg *models.Config, cred *models.DriverCredentials) (*Driver, error) {
	if cred == nil {
		return nil, sqlcommon.ErrCredentialsRequired()
	}
	ec := *cred
	ec.Engine = _const.MySQLDriver
	base, err := sqlcommon.OpenDriver(cfg, &ec, mysqlDialect{})
	if err != nil {
		return nil, err
	}
	return sqldriver.NewDriver(base), nil
}

// Dialect returns the MySQL dialect (for callers that build a driver by hand).
func Dialect() sqlcommon.Dialect { return mysqlDialect{} }
