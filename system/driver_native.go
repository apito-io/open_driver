//go:build !cloudflare

package system

import (
	"fmt"
	"log"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/open_driver/system/bbolt"
	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
)

// CreateOpenCoreSystemDriver opens the default open-core system driver without consulting DriverFactory.
func CreateOpenCoreSystemDriver(conf *models.Config, engineConfig *models.DriverCredentials) (interfaces.ApitoSystemDB, error) {
	log.Printf("Getting system driver: %s", engineConfig.Engine)

	var db interfaces.ApitoSystemDB
	var err error
	switch engineConfig.Engine {
	case _const.CoreDB, "coreDB":
		db, err = bbolt.GetSystemBBoltDriver(conf, engineConfig, nil)
	case _const.SQLiteDriver:
		db, err = GetSQLSystemDriver(conf, engineConfig)
	case _const.MongoDBDriver, _const.PostgreSQLDriver, _const.MySQLDriver, _const.MariaDBDriver:
		// Removed: the system database is SQLite (archived on branch
		// archive/non-sqlite-system-drivers). Fail clearly instead of
		// silently falling back to the embedded store.
		return nil, fmt.Errorf("SYSTEM_DB_ENGINE=%s is not supported: the system database must be sqlite (project databases can use %s)", engineConfig.Engine, engineConfig.Engine)
	default:
		db, err = bbolt.GetSystemBBoltDriver(conf, engineConfig, nil)
	}
	if err != nil {
		return nil, err
	}
	return db, nil
}
