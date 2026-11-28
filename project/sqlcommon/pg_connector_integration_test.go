//go:build connection_integration

package sqlcommon

import (
	"context"
	"testing"

	"github.com/apito-io/engine/models"
	"github.com/stretchr/testify/require"
)

// go test -tags connection_integration ./project/sqlcommon -run TestOpenPostgresSQLDBSchema
func TestOpenPostgresSQLDBSchema(t *testing.T) {
	ctx := context.Background()
	base := models.DriverCredentials{Engine: "postgresql", Host: "127.0.0.1", Port: "55432", User: "postgres", Password: "apito_dev", Database: "apito"}
	admin, err := OpenPostgresSQLDB(&base)
	require.NoError(t, err)
	// Cleanup runs after the test body, so it owns closing admin.
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "p_Conn Test" CASCADE`)
		_ = admin.Close()
	})
	_, err = admin.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS "p_Conn Test"`)
	require.NoError(t, err)

	withSchema := base
	withSchema.Schema = "p_Conn Test"
	db, err := OpenPostgresSQLDB(&withSchema)
	require.NoError(t, err)
	defer db.Close()
	var sp string
	require.NoError(t, db.QueryRowContext(ctx, "SHOW search_path").Scan(&sp))
	require.Equal(t, `"p_Conn Test", public`, sp)

	_, err = db.ExecContext(ctx, "CREATE TABLE probe_t (id int)")
	require.NoError(t, err)
	var schema string
	require.NoError(t, admin.QueryRowContext(ctx, "SELECT table_schema FROM information_schema.tables WHERE table_name='probe_t'").Scan(&schema))
	require.Equal(t, "p_Conn Test", schema)
}

func TestStripPGOptions(t *testing.T) {
	out, err := stripPGOptions("postgres://u:p@h:5432/db?options=-csearch_path%3Dx%2Cpublic&sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "postgres://u:p@h:5432/db?sslmode=disable", out)
}
