//go:build !cloudflare

package project

import (
	"context"
	"fmt"
	"strings"
	"time"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/project/mongo"
	"github.com/apito-io/open_driver/project/sqlcommon"
)

// CheckOpenCoreConnection verifies credentials through the open-core project
// driver connection path for the given engine. Factories (open and pro) use it
// to implement interfaces.ConnectionChecker.
func CheckOpenCoreConnection(ctx context.Context, conf *models.Config, cred *models.DriverCredentials) (interfaces.ConnectionCheck, error) {
	if cred == nil {
		return interfaces.ConnectionCheck{}, fmt.Errorf("credentials are required")
	}
	engine := strings.ToLower(strings.TrimSpace(cred.Engine))
	ctx, cancel := sqlcommon.WithCheckTimeout(ctx)
	defer cancel()
	start := time.Now()
	var version string
	var err error
	switch engine {
	case _const.SQLiteDriver, _const.CoreDB:
		return interfaces.ConnectionCheck{Engine: engine, ServerVersion: "embedded"}, nil
	case _const.PostgreSQLDriver, _const.MySQLDriver, _const.MariaDBDriver:
		c := *cred
		c.Engine = engine
		version, err = sqlcommon.CheckConnection(ctx, conf, &c)
	case _const.MongoDBDriver:
		version, err = mongo.CheckConnection(ctx, cred)
	default:
		return interfaces.ConnectionCheck{}, fmt.Errorf("connection check is not available for %q", cred.Engine)
	}
	if err != nil {
		return interfaces.ConnectionCheck{}, err
	}
	return interfaces.ConnectionCheck{
		Engine:        engine,
		ServerVersion: version,
		LatencyMs:     time.Since(start).Milliseconds(),
	}, nil
}
