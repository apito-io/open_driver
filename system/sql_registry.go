//go:build !cloudflare

package system

import (
	"fmt"
	"strings"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/open_driver/system/sqlite"
	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
)

// GetSQLSystemDriver opens the SQL system driver. The system (control-plane)
// database is SQLite; other SQL engines were removed (archived on branch
// archive/non-sqlite-system-drivers).
func GetSQLSystemDriver(cfg *models.Config, cred *models.DriverCredentials) (interfaces.ApitoSystemDB, error) {
	if cred == nil {
		return nil, fmt.Errorf("driver credentials are required")
	}
	engine := strings.ToLower(strings.TrimSpace(cred.Engine))
	switch engine {
	case strings.ToLower(_const.SQLiteDriver):
		return sqlite.GetSQLiteSystemDriver(cfg, cred)
	default:
		return nil, fmt.Errorf("unsupported system database engine %q: the system database must be SQLite", cred.Engine)
	}
}
