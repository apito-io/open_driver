package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/system/bootstrapmeta"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/sqliteshim"
)

// System scans (plugin activation, "is this database still in use") must see every project,
// not the first page of 100.
func TestSearchProjects_SkipPaginationReturnsEveryProject(t *testing.T) {
	sqldb, err := sql.Open(sqliteshim.ShimName, memDSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, sqlitedialect.New())
	drv := testSystemDriver(db, &models.Config{SystemDatabaseEngine: "coredb"}, nil)
	ctx := context.Background()
	require.NoError(t, drv.RunMigration(ctx))
	require.NoError(t, drv.EnsureSystemBootstrap(ctx))
	u, err := drv.GetSystemUserByEmail(ctx, bootstrapmeta.AdminEmail)
	require.NoError(t, err)

	before, err := drv.SearchProjects(ctx, &models.CommonSystemParams{SkipPagination: true})
	require.NoError(t, err)
	for i := 0; i < 105; i++ {
		pid := fmt.Sprintf("search-page-%03d", i)
		_, err := drv.CreateProject(ctx, u.ID, &models.Project{
			ID:     pid,
			Name:   pid,
			Driver: &models.DriverCredentials{ProjectID: pid, Engine: "coredb", File: pid + ".sqlite"},
		})
		require.NoError(t, err)
	}
	want := len(before.Results) + 105

	page, err := drv.SearchProjects(ctx, &models.CommonSystemParams{})
	require.NoError(t, err)
	require.Len(t, page.Results, 100, "a plain search is one page")

	all, err := drv.SearchProjects(ctx, &models.CommonSystemParams{SkipPagination: true})
	require.NoError(t, err)
	require.Len(t, all.Results, want)
}
