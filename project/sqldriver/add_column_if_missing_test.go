package sqldriver

import (
	"testing"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/stretchr/testify/require"
)

func TestAddColumnIfMissingSQL(t *testing.T) {
	pg := &Driver{Driver: sqlcommon.Driver{Base: sqlcommon.Base{DriverCredential: &models.DriverCredentials{Engine: _const.PostgreSQLDriver}}}}
	require.Equal(t, `ALTER TABLE "book" ADD COLUMN IF NOT EXISTS "author_id" VARCHAR(36)`,
		pg.addColumnIfMissingSQL(`ALTER TABLE "book" ADD COLUMN "author_id" VARCHAR(36)`))
	require.Equal(t, "ALTER TABLE `book` ADD COLUMN IF NOT EXISTS author_id VARCHAR(36)",
		pg.addColumnIfMissingSQL("ALTER TABLE `book` ADD author_id VARCHAR(36)"))
	require.Equal(t, `ALTER TABLE "b" ADD COLUMN IF NOT EXISTS "c" INT`,
		pg.addColumnIfMissingSQL(`ALTER TABLE "b" ADD COLUMN IF NOT EXISTS "c" INT`), "idempotent")

	lite := &Driver{Driver: sqlcommon.Driver{Base: sqlcommon.Base{DriverCredential: &models.DriverCredentials{Engine: _const.SQLiteDriver}}}}
	require.Equal(t, "ALTER TABLE `book` ADD author_id VARCHAR(36)", lite.addColumnIfMissingSQL("ALTER TABLE `book` ADD author_id VARCHAR(36)"))
}
