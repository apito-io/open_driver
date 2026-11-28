// Package conformance is the cross-engine behaviour suite for project
// drivers. Every case talks to a driver only through
// interfaces.ProjectDBInterface, and every engine runs the same cases against
// a real server. SQLite always runs; server engines run when their URL env var
// is set (see EngineFactories) and are skipped otherwise, so `go test ./...`
// stays offline.
package conformance

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/utility"
	"github.com/apito-io/open_driver/project/mariadb"
	"github.com/apito-io/open_driver/project/mongo"
	"github.com/apito-io/open_driver/project/mysql"
	"github.com/apito-io/open_driver/project/postgres"
	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/apito-io/open_driver/project/sqlite"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Env vars that enable server engines.
const (
	EnvPostgres = "CONFORMANCE_POSTGRES_URL" // postgres://user:pass@host:port/shared_db
	EnvMySQL    = "CONFORMANCE_MYSQL_URL"    // mysql://user:pass@host:port
	EnvMariaDB  = "CONFORMANCE_MARIADB_URL"  // mysql://user:pass@host:port
	EnvMongo    = "CONFORMANCE_MONGO_URL"    // mongodb://user:pass@host:port
)

// OpenFunc opens a project driver for credentials. The default uses the
// open_driver constructors; the engine passes its production driver factory
// so the same cases run through the exact boot path (Pro wrappers included).
type OpenFunc func(cfg *models.Config, cred *models.DriverCredentials) (interfaces.ProjectDBInterface, error)

// Opened is one fresh, isolated project database.
type Opened struct {
	Driver    interfaces.ProjectDBInterface
	ProjectID string
	Cred      *models.DriverCredentials
	// Raw is an admin handle on the same database for assertions that need
	// to look at physical state (SQL engines only; nil for Mongo).
	Raw *sql.DB
	// Dialect is "sqlite", "postgresql", "mysql", "mariadb" or "mongodb".
	Dialect string
	// Schema is set for the Postgres schema-isolation variant.
	Schema string
}

// Factory opens isolated project databases for one engine variant.
type Factory struct {
	Name string
	// Skip is non-empty when this engine is not configured.
	Skip string
	// KnownGaps lists cases the engine does not implement yet (case → reason).
	// They are reported as skips, which makes the list a checklist.
	KnownGaps map[string]string
	Open      func(t *testing.T) *Opened
}

func newProjectID() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	b := make([]byte, 8)
	for i := range b {
		b[i] = letters[r.Intn(len(letters))]
	}
	return "conf_" + string(b)
}

// EngineFactories returns every engine variant opened with the open_driver
// constructors; unconfigured ones carry Skip.
func EngineFactories() []Factory { return EngineFactoriesWith(nil) }

// EngineFactoriesWith is EngineFactories with a custom opener (nil = default).
func EngineFactoriesWith(open OpenFunc) []Factory {
	return []Factory{
		sqliteFactory(open),
		postgresFactory(false, open),
		postgresFactory(true, open),
		mysqlFactory("mysql", EnvMySQL, open),
		mysqlFactory("mariadb", EnvMariaDB, open),
		mongoFactory(open),
	}
}

func defaultOpen(cfg *models.Config, cred *models.DriverCredentials) (interfaces.ProjectDBInterface, error) {
	switch cred.Engine {
	case _const.SQLiteDriver:
		return sqlite.GetDriver(cfg, cred)
	case _const.PostgreSQLDriver:
		return postgres.GetDriver(cfg, cred)
	case _const.MySQLDriver:
		return mysql.GetDriver(cfg, cred)
	case _const.MariaDBDriver:
		return mariadb.GetDriver(cfg, cred)
	case _const.MongoDBDriver:
		return mongo.GetProjectMongoDriver(cfg, cred)
	}
	return nil, fmt.Errorf("conformance: no default opener for %q", cred.Engine)
}

func pick(open OpenFunc) OpenFunc {
	if open != nil {
		return open
	}
	return defaultOpen
}

func closeDriver(d interfaces.ProjectDBInterface) {
	if c, ok := d.(interface{ Close() error }); ok {
		_ = c.Close()
	}
}

func sqliteFactory(open OpenFunc) Factory {
	return Factory{
		Name: "sqlite",
		Open: func(t *testing.T) *Opened {
			dir := t.TempDir()
			pid := newProjectID()
			cred := &models.DriverCredentials{Engine: _const.SQLiteDriver, File: pid + ".sqlite", ProjectID: pid}
			cfg := &models.Config{DefaultDatabaseDir: dir, SQLiteDataDir: dir}
			drv, err := pick(open)(cfg, cred)
			if err != nil {
				t.Fatalf("sqlite open: %v", err)
			}
			t.Cleanup(func() { closeDriver(drv) })
			return &Opened{Driver: drv, ProjectID: pid, Cred: cred, Dialect: "sqlite"}
		},
	}
}

func credFromURL(raw, engine string) (*models.DriverCredentials, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	pass, _ := u.User.Password()
	return &models.DriverCredentials{
		Engine:   engine,
		Host:     u.Hostname(),
		Port:     u.Port(),
		User:     u.User.Username(),
		Password: pass,
		Database: strings.TrimPrefix(u.Path, "/"),
	}, nil
}

// postgresFactory: database isolation (driver CREATEs a database named after
// the project, like GENERAL_POSTGRES_ISOLATION=database) or schema isolation
// on the shared database from the URL (GENERAL_POSTGRES_ISOLATION=schema).
func postgresFactory(schema bool, open OpenFunc) Factory {
	name := "postgres"
	if schema {
		name = "postgres-schema"
	}
	raw := os.Getenv(EnvPostgres)
	f := Factory{Name: name}
	if raw == "" {
		f.Skip = EnvPostgres + " not set"
		return f
	}
	f.Open = func(t *testing.T) *Opened {
		base, err := credFromURL(raw, _const.PostgreSQLDriver)
		if err != nil {
			t.Fatalf("parse %s: %v", EnvPostgres, err)
		}
		pid := newProjectID()
		cfg := &models.Config{}
		cred := *base
		cred.ProjectID = pid
		if schema {
			cfg.GeneralPostgresIsolation = "schema"
		} else {
			cred.Database = "postgres" // driver creates and switches to a per-project database
		}
		drv, err := pick(open)(cfg, &cred)
		if err != nil {
			t.Fatalf("postgres open: %v", err)
		}
		adminCred := *base
		if !schema {
			adminCred.Database = "postgres"
		}
		admin, err := sqlcommon.OpenPostgresSQLDB(&adminCred)
		if err != nil {
			t.Fatalf("postgres admin: %v", err)
		}
		o := &Opened{Driver: drv, ProjectID: pid, Cred: &cred, Dialect: "postgresql"}
		if schema {
			o.Schema = utility.PostgresProjectSchemaName(pid)
		}
		t.Cleanup(func() {
			closeDriver(drv)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if schema {
				_, _ = admin.ExecContext(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", sqlcommon.QuotePGIdent(o.Schema)))
			} else {
				_, _ = admin.ExecContext(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", sqlcommon.QuotePGIdent(pid)))
			}
			_ = admin.Close()
		})
		o.Raw = admin
		return o
	}
	return f
}

func mysqlFactory(name, env string, open OpenFunc) Factory {
	raw := os.Getenv(env)
	f := Factory{Name: name}
	if raw == "" {
		f.Skip = env + " not set"
		return f
	}
	engine := _const.MySQLDriver
	if name == "mariadb" {
		engine = _const.MariaDBDriver
	}
	f.Open = func(t *testing.T) *Opened {
		base, err := credFromURL(raw, engine)
		if err != nil {
			t.Fatalf("parse %s: %v", env, err)
		}
		pid := newProjectID()
		cred := *base
		cred.ProjectID = pid
		cred.Database = "mysql" // driver creates and switches to a per-project database
		drv, err := pick(open)(&models.Config{}, &cred)
		if err != nil {
			t.Fatalf("%s open: %v", name, err)
		}
		dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/?parseTime=true&multiStatements=false", base.User, base.Password, base.Host, base.Port)
		admin, err := sql.Open("mysql", dsn)
		if err != nil {
			t.Fatalf("%s admin: %v", name, err)
		}
		t.Cleanup(func() {
			closeDriver(drv)
			_, _ = admin.Exec("DROP DATABASE IF EXISTS `" + pid + "`")
			_ = admin.Close()
		})
		return &Opened{Driver: drv, ProjectID: pid, Cred: &cred, Raw: admin, Dialect: name}
	}
	return f
}

func mongoFactory(open OpenFunc) Factory {
	raw := os.Getenv(EnvMongo)
	f := Factory{Name: "mongodb", KnownGaps: mongoKnownGaps}
	if raw == "" {
		f.Skip = EnvMongo + " not set"
		return f
	}
	f.Open = func(t *testing.T) *Opened {
		base, err := credFromURL(raw, _const.MongoDBDriver)
		if err != nil {
			t.Fatalf("parse %s: %v", EnvMongo, err)
		}
		pid := newProjectID()
		cred := *base
		cred.ProjectID = pid
		cred.Database = pid
		drv, err := pick(open)(&models.Config{}, &cred)
		if err != nil {
			t.Fatalf("mongo open: %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if c, err := mongodrv.Connect(options.Client().ApplyURI(raw)); err == nil {
				_ = c.Database(pid).Drop(ctx)
				_ = c.Disconnect(ctx)
			}
			closeDriver(drv)
		})
		return &Opened{Driver: drv, ProjectID: pid, Cred: &cred, Dialect: "mongodb"}
	}
	return f
}
