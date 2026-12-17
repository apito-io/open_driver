package sqlcommon

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	"github.com/uptrace/bun"
)

// EnsurePaymentIndexes creates the ledger uniqueness and list indexes. Safe to repeat.
func EnsurePaymentIndexes(ctx context.Context, db *bun.DB) error {
	if db == nil {
		return fmt.Errorf("payment indexes: nil db")
	}
	stmts := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_payment_tx_client ON payment_transactions(project_id, provider, client_reference)`,
		`CREATE INDEX IF NOT EXISTS ix_payment_tx_idem ON payment_transactions(project_id, idempotency_key)`,
		`CREATE INDEX IF NOT EXISTS ix_payment_tx_list ON payment_transactions(project_id, provider, status, created_at)`,
		`CREATE INDEX IF NOT EXISTS ix_payment_tx_confirm ON payment_transactions(status, updated_at, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_payment_events ON payment_provider_events(project_id, provider, event_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_payment_sub_provider ON payment_subscriptions(project_id, provider, provider_subscription_id)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil && !duplicateIndex(err) {
			return err
		}
	}
	return nil
}

func duplicateIndex(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "already exists")
}

func (b *Base) UpsertPaymentTransaction(ctx context.Context, row *models.PaymentTransaction) error {
	if b == nil || b.ORM == nil || row == nil || row.ID == "" {
		return fmt.Errorf("payment transaction is invalid")
	}
	res, err := b.ORM.NewUpdate().Model(row).Where("id = ?", row.ID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = b.ORM.NewInsert().Model(row).Exec(ctx)
	return err
}

func (b *Base) GetPaymentTransaction(ctx context.Context, projectID, id string) (*models.PaymentTransaction, error) {
	row := new(models.PaymentTransaction)
	err := b.ORM.NewSelect().Model(row).Where("id = ? AND project_id = ?", id, projectID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (b *Base) FindPaymentTransactionByClientRef(ctx context.Context, projectID, provider, clientRef string) (*models.PaymentTransaction, error) {
	row := new(models.PaymentTransaction)
	err := b.ORM.NewSelect().Model(row).Where("project_id = ? AND provider = ? AND client_reference = ?", projectID, provider, clientRef).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (b *Base) FindPaymentTransactionByIdempotency(ctx context.Context, projectID, key string) (*models.PaymentTransaction, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	row := new(models.PaymentTransaction)
	err := b.ORM.NewSelect().Model(row).Where("project_id = ? AND idempotency_key = ?", projectID, key).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (b *Base) ListPaymentTransactions(ctx context.Context, filter interfaces.PaymentListFilter) ([]*models.PaymentTransaction, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	var rows []models.PaymentTransaction
	q := b.ORM.NewSelect().Model(&rows).Where("project_id = ?", filter.ProjectID)
	if filter.Provider != "" {
		q = q.Where("provider = ?", filter.Provider)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if filter.UserID != "" {
		q = q.Where("user_id = ?", filter.UserID)
	}
	if qtext := strings.TrimSpace(filter.Query); qtext != "" {
		like := "%" + qtext + "%"
		q = q.Where("(client_reference LIKE ? OR provider_payment_id LIKE ? OR provider_session_id LIKE ? OR product_key LIKE ?)", like, like, like, like)
	}
	err := q.Order("created_at DESC").Limit(limit).Offset(filter.Offset).Scan(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*models.PaymentTransaction, 0, len(rows))
	for i := range rows {
		out = append(out, &rows[i])
	}
	return out, nil
}

// ListPaymentsToConfirm reads unsettled rows across all projects, oldest updated first,
// for the background provider recheck. Uses ix_payment_tx_confirm.
func (b *Base) ListPaymentsToConfirm(ctx context.Context, filter interfaces.PaymentConfirmFilter) ([]*models.PaymentTransaction, error) {
	if b == nil || b.ORM == nil {
		return nil, fmt.Errorf("payment store is not configured")
	}
	if len(filter.Statuses) == 0 {
		return nil, nil
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var rows []models.PaymentTransaction
	q := b.ORM.NewSelect().Model(&rows).Where("status IN (?)", bun.In(filter.Statuses))
	if filter.CreatedAfter != "" {
		q = q.Where("created_at > ?", filter.CreatedAfter)
	}
	if filter.UpdatedBefore != "" {
		q = q.Where("updated_at <= ?", filter.UpdatedBefore)
	}
	if filter.AfterUpdatedAt != "" || filter.AfterID != "" {
		q = q.Where("(updated_at > ? OR (updated_at = ? AND id > ?))", filter.AfterUpdatedAt, filter.AfterUpdatedAt, filter.AfterID)
	}
	if err := q.Order("updated_at ASC", "id ASC").Limit(limit).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]*models.PaymentTransaction, 0, len(rows))
	for i := range rows {
		out = append(out, &rows[i])
	}
	return out, nil
}

func (b *Base) UpsertPaymentSubscription(ctx context.Context, row *models.PaymentSubscription) error {
	if b == nil || b.ORM == nil || row == nil || row.ID == "" {
		return fmt.Errorf("payment subscription is invalid")
	}
	res, err := b.ORM.NewUpdate().Model(row).Where("id = ?", row.ID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = b.ORM.NewInsert().Model(row).Exec(ctx)
	return err
}

func (b *Base) GetPaymentSubscription(ctx context.Context, projectID, id string) (*models.PaymentSubscription, error) {
	row := new(models.PaymentSubscription)
	err := b.ORM.NewSelect().Model(row).Where("id = ? AND project_id = ?", id, projectID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (b *Base) FindPaymentSubscriptionByProviderRef(ctx context.Context, projectID, provider, providerSubscriptionID string) (*models.PaymentSubscription, error) {
	row := new(models.PaymentSubscription)
	err := b.ORM.NewSelect().Model(row).Where("project_id = ? AND provider = ? AND provider_subscription_id = ?", projectID, provider, providerSubscriptionID).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (b *Base) InsertPaymentProviderEvent(ctx context.Context, row *models.PaymentProviderEvent) (bool, error) {
	if row == nil || row.EventID == "" {
		return false, fmt.Errorf("payment event is invalid")
	}
	_, err := b.ORM.NewInsert().Model(row).Exec(ctx)
	if err == nil {
		return true, nil
	}
	if uniqueViolation(err) {
		return false, nil
	}
	return false, err
}

func (b *Base) DeletePaymentProviderEvent(ctx context.Context, projectID, provider, eventID string) error {
	_, err := b.ORM.NewDelete().Model((*models.PaymentProviderEvent)(nil)).
		Where("project_id = ? AND provider = ? AND event_id = ?", projectID, provider, eventID).Exec(ctx)
	return err
}

func uniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}
