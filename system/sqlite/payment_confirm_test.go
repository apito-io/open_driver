package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/sqliteshim"
)

func TestListPaymentsToConfirm_CrossProjectOldestFirstWithKeyset(t *testing.T) {
	sqldb, err := sql.Open(sqliteshim.ShimName, memDSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, sqlitedialect.New())
	drv := testSystemDriver(db, &models.Config{SystemDatabaseEngine: "coredb"}, nil)
	ctx := context.Background()
	require.NoError(t, drv.RunMigration(ctx))

	var lister interfaces.PaymentConfirmLister = drv
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	put := func(id, project, status, created, updated string) {
		require.NoError(t, drv.UpsertPaymentTransaction(ctx, &models.PaymentTransaction{
			ID: id, ProjectID: project, Provider: "eps", Flow: "one_time", Status: status,
			ClientReference: "ref-" + id, CreatedAt: created, UpdatedAt: updated,
		}))
	}
	put("b-old", "shop-b", "pending", ts(-3*time.Hour), ts(-2*time.Hour))
	put("a-mid", "shop-a", "created", ts(-time.Hour), ts(-time.Hour))
	put("a-mid2", "shop-a", "pending", ts(-time.Hour), ts(-time.Hour))
	put("a-new", "shop-a", "pending", ts(-time.Minute), ts(-30*time.Second))
	put("a-paid", "shop-a", "succeeded", ts(-time.Hour), ts(-time.Hour))
	put("c-stale", "shop-c", "pending", ts(-72*time.Hour), ts(-72*time.Hour))

	filter := interfaces.PaymentConfirmFilter{
		Statuses:      []string{"pending", "created"},
		CreatedAfter:  ts(-48 * time.Hour),
		UpdatedBefore: ts(-2 * time.Minute),
		Limit:         2,
	}
	page1, err := lister.ListPaymentsToConfirm(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, []string{"b-old", "a-mid"}, ids(page1))

	filter.AfterUpdatedAt, filter.AfterID = page1[1].UpdatedAt, page1[1].ID
	page2, err := lister.ListPaymentsToConfirm(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, []string{"a-mid2"}, ids(page2))

	none, err := lister.ListPaymentsToConfirm(ctx, interfaces.PaymentConfirmFilter{})
	require.NoError(t, err)
	require.Empty(t, none)

	var idx int
	require.NoError(t, db.NewRaw("SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'ix_payment_tx_confirm'").Scan(ctx, &idx))
	require.Equal(t, 1, idx)
}

func ids(rows []*models.PaymentTransaction) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}
