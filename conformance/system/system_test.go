// Package system is the behaviour suite for the system (control-plane)
// database. The system database is SQLite by decision (.knowledge/DECISIONS.md);
// the other engines were removed (archived on branch
// archive/non-sqlite-system-drivers) and must be refused clearly.
package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	systemdrv "github.com/apito-io/open_driver/system"
	"github.com/apito-io/open_driver/system/bootstrapmeta"
	"github.com/stretchr/testify/require"
)

func openSQLiteSystem(t *testing.T) interfaces.ApitoSystemDB {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sqlite", "system"), 0o755)) // engine boot creates this
	db, err := systemdrv.GetSystemDriver(&models.Config{SQLiteDataDir: dir, DefaultDatabaseDir: dir, SystemDatabaseEngine: _const.SQLiteDriver},
		&models.DriverCredentials{Engine: _const.SQLiteDriver})
	require.NoError(t, err)
	t.Cleanup(func() {
		if c, ok := db.(interface{ Close() error }); ok {
			_ = c.Close()
		}
	})
	return db
}

func TestSystemDriverConformance(t *testing.T) {
	t.Run("sqlite/migrate-and-bootstrap-idempotent", func(t *testing.T) {
		db := openSQLiteSystem(t)
		ctx := context.Background()
		require.NoError(t, db.RunMigration(ctx))
		require.NoError(t, db.EnsureSystemBootstrap(ctx))
		require.NoError(t, db.RunMigration(ctx), "second migration is a no-op")
		require.NoError(t, db.EnsureSystemBootstrap(ctx), "second bootstrap is a no-op")
		u, err := db.GetSystemUserByEmail(ctx, bootstrapmeta.AdminEmail)
		require.NoError(t, err)
		require.NotNil(t, u, "bootstrap admin exists")
		p, err := db.GetProject(ctx, bootstrapmeta.StarterProjectID)
		require.NoError(t, err)
		require.NotNil(t, p, "starter project exists")
	})
	t.Run("sqlite/project-schema-persists", func(t *testing.T) {
		db := openSQLiteSystem(t)
		ctx := context.Background()
		require.NoError(t, db.RunMigration(ctx))
		require.NoError(t, db.EnsureSystemBootstrap(ctx))
		p, err := db.GetProject(ctx, bootstrapmeta.StarterProjectID)
		require.NoError(t, err)
		p.Schema = &models.ProjectSchema{Models: []*models.ModelType{{Name: "author", Fields: []*models.FieldInfo{{Identifier: "name", FieldType: "text", InputType: "string"}}}}}
		require.NoError(t, db.UpdateProject(ctx, p, false))
		reloaded, err := db.GetProject(ctx, p.ID)
		require.NoError(t, err)
		require.NotNil(t, reloaded.Schema)
		names := []string{}
		for _, m := range reloaded.Schema.Models {
			names = append(names, m.Name)
		}
		require.Contains(t, names, "author")
	})
	t.Run("sqlite/project-user-roundtrip", func(t *testing.T) {
		db := openSQLiteSystem(t)
		ctx := context.Background()
		require.NoError(t, db.RunMigration(ctx))
		row := &models.User{ID: "u-conf-1", ProjectID: "proj-conf", Username: "u_conf_1", Email: "u@example.com",
			Secret: "hash", Role: "none", Provider: models.UserProviderLocal, Status: models.UserStatusActive}
		created, err := db.CreateUser(ctx, row)
		require.NoError(t, err)
		require.Equal(t, row.ID, created.ID)
	})
	t.Run("removed-engines-are-refused", func(t *testing.T) {
		for _, eng := range []string{_const.PostgreSQLDriver, _const.MySQLDriver, _const.MariaDBDriver, _const.MongoDBDriver} {
			_, err := systemdrv.GetSystemDriver(&models.Config{}, &models.DriverCredentials{Engine: eng, Host: "127.0.0.1"})
			require.ErrorContains(t, err, "must be sqlite", eng)
		}
	})
}
