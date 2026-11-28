//go:build connection_integration

// Run with the local dev containers:
//   go test -tags connection_integration ./project -run TestCheckConnection -v
package project

import (
	"context"
	"os"
	"testing"

	"github.com/apito-io/engine/models"
	"github.com/stretchr/testify/require"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestCheckConnectionAgainstLocalServers(t *testing.T) {
	pass := env("CONNCHECK_PASSWORD", "apito_dev")
	cases := []struct {
		name string
		good models.DriverCredentials
	}{
		{"postgres", models.DriverCredentials{Engine: "postgresql", Host: "127.0.0.1", Port: env("CONNCHECK_PG_PORT", "55432"), User: "postgres", Password: pass, Database: "apito"}},
		{"mysql", models.DriverCredentials{Engine: "mysql", Host: "127.0.0.1", Port: env("CONNCHECK_MYSQL_PORT", "53306"), User: "root", Password: pass, Database: "apito"}},
		{"mongo", models.DriverCredentials{Engine: "mongodb", Host: "127.0.0.1", Port: env("CONNCHECK_MONGO_PORT", "57017"), User: "root", Password: pass, Database: "apito"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			res, err := CheckOpenCoreConnection(ctx, &models.Config{}, &tc.good)
			require.NoError(t, err)
			require.NotEmpty(t, res.ServerVersion)
			t.Logf("%s ok: %s in %dms", tc.name, res.ServerVersion, res.LatencyMs)

			bad := tc.good
			bad.Password = "wrong-password-xyz"
			_, err = CheckOpenCoreConnection(ctx, &models.Config{}, &bad)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "wrong-password-xyz")
			t.Logf("%s bad password: %v", tc.name, err)

			if tc.name != "mongo" {
				nodb := tc.good
				nodb.Database = "does_not_exist_db"
				_, err = CheckOpenCoreConnection(ctx, &models.Config{}, &nodb)
				require.ErrorContains(t, err, "does not exist")
			}

			closed := tc.good
			closed.Port = "1"
			_, err = CheckOpenCoreConnection(ctx, &models.Config{}, &closed)
			require.Error(t, err)
			t.Logf("%s closed port: %v", tc.name, err)
		})
	}
}

// A user limited to one database cannot give projects their own database.
// Setup: CREATE USER 'limited'@'%' IDENTIFIED BY 'apito_dev'; GRANT ALL ON apito.* TO 'limited'@'%';
func TestCheckConnectionRequiresIsolationPrivilege(t *testing.T) {
	c := models.DriverCredentials{Engine: "mysql", Host: "127.0.0.1", Port: env("CONNCHECK_MYSQL_PORT", "53306"), User: "limited", Password: env("CONNCHECK_PASSWORD", "apito_dev"), Database: "apito"}
	_, err := CheckOpenCoreConnection(context.Background(), &models.Config{}, &c)
	require.ErrorContains(t, err, "cannot create databases")
	t.Logf("limited user: %v", err)
}
