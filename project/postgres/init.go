// Package postgres opens PostgreSQL project databases with the shared SQL driver
// (project/sqldriver) and the PostgreSQL dialect.
package postgres

import (
	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/apito-io/open_driver/project/sqldriver"
)

// Driver is the shared SQL project driver.
type Driver = sqldriver.Driver

// GetDriver opens a PostgreSQL project driver.
func GetDriver(cfg *models.Config, cred *models.DriverCredentials) (*Driver, error) {
	if cred == nil {
		return nil, sqlcommon.ErrCredentialsRequired()
	}
	ec := *cred
	ec.Engine = _const.PostgreSQLDriver
	base, err := sqlcommon.OpenDriver(cfg, &ec, postgresDialect{})
	if err != nil {
		return nil, err
	}
	return sqldriver.NewDriver(base), nil
}

// Dialect returns the PostgreSQL dialect (for callers that build a driver by hand).
func Dialect() sqlcommon.Dialect { return postgresDialect{} }
