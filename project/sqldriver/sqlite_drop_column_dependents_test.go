package sqldriver

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/sqliteshim"
)

func openDropColumnTestDB(t *testing.T) *bun.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	sqldb, err := sql.Open(sqliteshim.ShimName, "file:"+name+"?mode=memory&cache=shared")
	require.NoError(t, err)
	sqldb.SetMaxOpenConns(1) // matches SQLite-like project handles
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, sqlitedialect.New())
}

func execAll(t *testing.T, db *bun.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		_, err := db.NewRaw(s).Exec(context.Background())
		require.NoError(t, err, s)
	}
}

func columnExists(t *testing.T, db *bun.DB, table, column string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(context.Background(), &n))
	return n > 0
}

func schemaObjectExists(t *testing.T, db *bun.DB, objType, name string) bool {
	t.Helper()
	ok, err := sqliteObjectExists(context.Background(), db, objType, name)
	require.NoError(t, err)
	return ok
}

func dropFieldParam(model, field string) *models.CommonSystemParams {
	return &models.CommonSystemParams{
		ProjectID: "p1",
		Model:     &models.ModelType{Name: model},
		FieldInfo: &models.FieldInfo{Identifier: field},
	}
}

// Production incident (Kisti publish step 64): field created with indexing on, then removed.
// SQLite: "error in index idx_vendor_profile_payment_reference after drop column".
func TestDropField_dropsEnableIndexingIndex(t *testing.T) {
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, name TEXT, payment_reference TEXT)",
		"CREATE INDEX `idx_vendor_profile_payment_reference` ON `vendor_profile` (`payment_reference`)",
		"CREATE INDEX `idx_vendor_profile_name` ON `vendor_profile` (`name`)",
		"INSERT INTO vendor_profile (id, name, payment_reference) VALUES ('a', 'n', 'ref')",
	)
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})

	require.NoError(t, drv.DropField(context.Background(), dropFieldParam("vendor_profile", "payment_reference")))

	require.False(t, columnExists(t, db, "vendor_profile", "payment_reference"))
	require.False(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_payment_reference"))
	require.True(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_name"), "unrelated index must survive")
	var name string
	require.NoError(t, db.NewRaw(`SELECT name FROM vendor_profile WHERE id = 'a'`).Scan(context.Background(), &name))
	require.Equal(t, "n", name, "row data must survive")
}

// Composite unique keys (scope column + field) and partial indexes naming the field must be dropped
// while an index on the scope column alone survives.
func TestDropField_dropsCompositeAndPartialIndexes(t *testing.T) {
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, group_id VARCHAR(36), code TEXT, status TEXT)",
		"CREATE UNIQUE INDEX `uq_vendor_profile_group_code` ON `vendor_profile` (`group_id`, `code`)",
		"CREATE INDEX `idx_vendor_profile_status_where_code` ON `vendor_profile` (`status`) WHERE code IS NOT NULL",
		"CREATE INDEX `idx_vendor_profile_group_id` ON `vendor_profile` (`group_id`)",
	)
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})

	require.NoError(t, drv.DropField(context.Background(), dropFieldParam("vendor_profile", "code")))

	require.False(t, columnExists(t, db, "vendor_profile", "code"))
	require.False(t, schemaObjectExists(t, db, "index", "uq_vendor_profile_group_code"))
	require.False(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_status_where_code"))
	require.True(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_group_id"))
}

// A trigger naming the column blocks DROP COLUMN ("error in trigger ... after drop column"); it must be
// removed while unrelated triggers survive.
func TestDropField_handlesTriggersReferencingColumn(t *testing.T) {
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE audit (msg TEXT)",
		"CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, name TEXT, pro_switched_at DATE)",
		"CREATE TRIGGER tr_uses_col AFTER UPDATE ON vendor_profile BEGIN INSERT INTO audit VALUES (NEW.pro_switched_at); END",
		"CREATE TRIGGER tr_unrelated AFTER INSERT ON vendor_profile BEGIN INSERT INTO audit VALUES (NEW.name); END",
	)
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})

	require.NoError(t, drv.DropField(context.Background(), dropFieldParam("vendor_profile", "pro_switched_at")))

	require.False(t, columnExists(t, db, "vendor_profile", "pro_switched_at"))
	require.False(t, schemaObjectExists(t, db, "trigger", "tr_uses_col"))
	require.True(t, schemaObjectExists(t, db, "trigger", "tr_unrelated"))
}

// Row-count triggers reference only their scope column; dropping another column keeps them (and the stored count).
func TestDropField_keepsRowCountTriggers(t *testing.T) {
	t.Setenv(envTursoCounterTriggers, "true")
	ctx := context.Background()
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, tenant_id VARCHAR(36), payment_reference TEXT)",
		"CREATE INDEX `idx_vendor_profile_payment_reference` ON `vendor_profile` (`payment_reference`)",
	)
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})
	model := &models.ModelType{Name: "vendor_profile"}
	require.NoError(t, drv.installRowCountTriggersForModel(ctx, model))
	execAll(t, db,
		"INSERT INTO vendor_profile (id, tenant_id) VALUES ('a', 't1')",
		"INSERT INTO vendor_profile (id, tenant_id) VALUES ('b', 't1')",
	)

	require.NoError(t, drv.DropField(ctx, dropFieldParam("vendor_profile", "payment_reference")))

	trAI, trAD := rowCountTriggerNamesForPhysicalTable("vendor_profile")
	require.True(t, schemaObjectExists(t, db, "trigger", trAI))
	require.True(t, schemaObjectExists(t, db, "trigger", trAD))
	var n int64
	require.NoError(t, db.NewRaw(`SELECT row_count FROM _apito_row_counts WHERE table_name = 'vendor_profile' AND tenant_id = 't1'`).Scan(ctx, &n))
	require.Equal(t, int64(2), n)
}

// Dropping the row-count scope column removes those triggers (they reference it); they are reinstalled.
func TestDropField_reinstallsRowCountTriggersWhenTheyReferencedColumn(t *testing.T) {
	t.Setenv(envTursoCounterTriggers, "true")
	ctx := context.Background()
	db := openDropColumnTestDB(t)
	execAll(t, db, "CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, tenant_id VARCHAR(36))")
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})
	require.NoError(t, drv.installRowCountTriggersForModel(ctx, &models.ModelType{Name: "vendor_profile"}))

	require.NoError(t, drv.DropField(ctx, dropFieldParam("vendor_profile", "tenant_id")))

	require.False(t, columnExists(t, db, "vendor_profile", "tenant_id"))
	trAI, trAD := rowCountTriggerNamesForPhysicalTable("vendor_profile")
	require.True(t, schemaObjectExists(t, db, "trigger", trAI))
	require.True(t, schemaObjectExists(t, db, "trigger", trAD))
	execAll(t, db, "INSERT INTO vendor_profile (id) VALUES ('a')") // reinstalled trigger must be valid
}

// A retried schema change re-runs the drop on databases that already dropped the column, or whose
// table never had it. Both must be a no-op, but a missing table is an error.
func TestDropField_idempotentWhenColumnAlreadyGone(t *testing.T) {
	ctx := context.Background()
	db := openDropColumnTestDB(t)
	execAll(t, db, "CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY)")
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})

	require.NoError(t, drv.DropField(ctx, dropFieldParam("vendor_profile", "payment_reference")))
	require.Error(t, drv.DropField(ctx, dropFieldParam("no_such_table", "payment_reference")))
}

// If the column drop fails after dependents were detached, rollback must put every index and trigger back.
func TestDetachSQLiteColumnDependents_rollbackRestoresEverything(t *testing.T) {
	ctx := context.Background()
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE audit (msg TEXT)",
		"CREATE TABLE vendor_profile (id VARCHAR(36) PRIMARY KEY, payment_reference TEXT)",
		"CREATE INDEX `idx_vendor_profile_payment_reference` ON `vendor_profile` (`payment_reference`)",
		"CREATE TRIGGER tr_uses_col AFTER UPDATE ON vendor_profile BEGIN INSERT INTO audit VALUES (NEW.payment_reference); END",
	)

	deps, err := detachSQLiteColumnDependents(ctx, db, "vendor_profile", "payment_reference")
	require.NoError(t, err)
	require.False(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_payment_reference"))
	require.False(t, schemaObjectExists(t, db, "trigger", "tr_uses_col"))

	require.NoError(t, deps.rollback(ctx, db))
	require.True(t, schemaObjectExists(t, db, "index", "idx_vendor_profile_payment_reference"))
	require.True(t, schemaObjectExists(t, db, "trigger", "tr_uses_col"))
	require.True(t, columnExists(t, db, "vendor_profile", "payment_reference"))
}

// Relation delete used to drop only idx_<table>_<col>_unique; an extra index on the FK column failed the
// same way. Unrelated triggers must now survive (previously every trigger on the table was dropped).
func TestDeleteRelationDocuments_extraIndexOnFKColumnAndUnrelatedTrigger(t *testing.T) {
	ctx := context.Background()
	db := openDropColumnTestDB(t)
	execAll(t, db,
		"CREATE TABLE audit (msg TEXT)",
		"CREATE TABLE team (id VARCHAR(36) NOT NULL PRIMARY KEY)",
		"CREATE TABLE employee (id VARCHAR(36) NOT NULL PRIMARY KEY, name TEXT)",
	)
	drv := testDriver(db, &models.DriverCredentials{Engine: _const.SQLiteDriver})
	from := &models.ConnectionType{Model: "employee", Relation: "has_many", Type: "forward"}
	to := &models.ConnectionType{Model: "team", Relation: "has_one", Type: "backward"}
	require.NoError(t, drv.AddRelationFields(ctx, from, to))
	require.True(t, columnExists(t, db, "employee", "team_id"))

	execAll(t, db,
		"CREATE INDEX `idx_employee_team_name` ON `employee` (`team_id`, `name`)",
		"CREATE TRIGGER tr_employee_unrelated AFTER INSERT ON employee BEGIN INSERT INTO audit VALUES (NEW.name); END",
	)

	require.NoError(t, drv.DeleteRelationDocuments(ctx, "p1", from, to))

	require.False(t, columnExists(t, db, "employee", "team_id"))
	require.False(t, schemaObjectExists(t, db, "index", "idx_employee_team_name"))
	require.True(t, schemaObjectExists(t, db, "trigger", "tr_employee_unrelated"))
}

func TestSQLReferencesIdentifier(t *testing.T) {
	require.True(t, sqlReferencesIdentifier("INSERT INTO a VALUES (NEW.payment_reference)", "payment_reference"))
	require.True(t, sqlReferencesIdentifier("CREATE INDEX x ON t (`payment_reference`)", "PAYMENT_REFERENCE"))
	require.True(t, sqlReferencesIdentifier(`WHERE "code" IS NOT NULL`, "code"))
	require.False(t, sqlReferencesIdentifier("INSERT INTO a VALUES (NEW.payment_reference_v2)", "payment_reference"))
	require.False(t, sqlReferencesIdentifier("INSERT INTO a VALUES (NEW.my_code)", "code"))
}
