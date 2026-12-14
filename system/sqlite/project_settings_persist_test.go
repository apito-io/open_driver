package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/apito-io/engine/models"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/sqliteshim"
)

func TestEnsureProjectSettingsSQLColumns(t *testing.T) {
	sqldb, err := sql.Open(sqliteshim.ShimName, memDSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, sqlitedialect.New())
	drv := testSystemDriver(db, &models.Config{SystemDatabaseEngine: "coredb"}, nil)
	ctx := context.Background()
	require.NoError(t, drv.RunMigration(ctx))
	require.NoError(t, ensureProjectSettingsSQLColumns(ctx, db))
}

func TestCreateProjectPersistsDefaultRegistrationRole(t *testing.T) {
	sqldb, err := sql.Open(sqliteshim.ShimName, memDSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, sqlitedialect.New())
	drv := testSystemDriver(db, &models.Config{SystemDatabaseEngine: "coredb"}, nil)
	ctx := context.Background()
	require.NoError(t, drv.RunMigration(ctx))

	user := &models.SystemUser{
		ID:        "u_1",
		Email:     "owner@example.com",
		FirstName: "Owner",
	}
	_, err = drv.CreateSystemUser(ctx, user)
	require.NoError(t, err)

	proj := &models.Project{
		ID:   "p_default_reg",
		Name: "Default Reg",
		Roles: map[string]*models.Role{
			"admin":  {SystemGenerated: true, IsAdmin: true},
			"api":    {IsAdmin: false},
			"member": {IsAdmin: false},
		},
		Settings: &models.ProjectSettings{Locals: []string{"en"}},
		AuthenticationSettings: &models.AuthenticationSettings{
			DefaultRegistrationRole: "member",
		},
		Driver: &models.DriverCredentials{
			ProjectID: "p_default_reg",
			Engine:    "sqlite",
			File:      ":memory:",
		},
	}
	_, err = drv.CreateProject(ctx, user.ID, proj)
	require.NoError(t, err)

	got, err := drv.GetProject(ctx, proj.ID)
	require.NoError(t, err)
	require.NotNil(t, got.AuthenticationSettings)
	require.Equal(t, "member", got.AuthenticationSettings.DefaultRegistrationRole)
}
