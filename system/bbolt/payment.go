package bbolt

import (
	"context"
	"sort"
	"strings"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
)

func (d *BBoltSystemDriver) UpsertPaymentTransaction(ctx context.Context, row *models.PaymentTransaction) error {
	if d == nil || d.DB == nil || row == nil || row.ID == "" {
		return errPaymentInvalid
	}
	_, err := d.DB.Collection("payment_transactions").Save(row)
	return err
}

func (d *BBoltSystemDriver) GetPaymentTransaction(ctx context.Context, projectID, id string) (*models.PaymentTransaction, error) {
	var row models.PaymentTransaction
	if err := d.DB.Collection("payment_transactions").FindByID(id, &row); err != nil || row.ID == "" || row.ProjectID != projectID {
		return nil, nil
	}
	return &row, nil
}

func (d *BBoltSystemDriver) FindPaymentTransactionByClientRef(ctx context.Context, projectID, provider, clientRef string) (*models.PaymentTransaction, error) {
	rows, err := d.allTransactions()
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ProjectID == projectID && row.Provider == provider && row.ClientReference == clientRef {
			return row, nil
		}
	}
	return nil, nil
}

func (d *BBoltSystemDriver) FindPaymentTransactionByIdempotency(ctx context.Context, projectID, key string) (*models.PaymentTransaction, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	rows, err := d.allTransactions()
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ProjectID == projectID && row.IdempotencyKey == key {
			return row, nil
		}
	}
	return nil, nil
}

func (d *BBoltSystemDriver) ListPaymentTransactions(ctx context.Context, filter interfaces.PaymentListFilter) ([]*models.PaymentTransaction, error) {
	rows, err := d.allTransactions()
	if err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []*models.PaymentTransaction
	for _, row := range rows {
		if row.ProjectID != filter.ProjectID {
			continue
		}
		if filter.Provider != "" && row.Provider != filter.Provider {
			continue
		}
		if filter.Status != "" && row.Status != filter.Status {
			continue
		}
		if filter.UserID != "" && row.UserID != filter.UserID {
			continue
		}
		if q := strings.ToLower(strings.TrimSpace(filter.Query)); q != "" {
			blob := strings.ToLower(row.ClientReference + " " + row.ProviderPaymentID + " " + row.ProviderSessionID + " " + row.ProductKey)
			if !strings.Contains(blob, q) {
				continue
			}
		}
		out = append(out, row)
	}
	if filter.Offset >= len(out) {
		return []*models.PaymentTransaction{}, nil
	}
	out = out[filter.Offset:]
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (d *BBoltSystemDriver) UpsertPaymentSubscription(ctx context.Context, row *models.PaymentSubscription) error {
	_, err := d.DB.Collection("payment_subscriptions").Save(row)
	return err
}

func (d *BBoltSystemDriver) GetPaymentSubscription(ctx context.Context, projectID, id string) (*models.PaymentSubscription, error) {
	var row models.PaymentSubscription
	if err := d.DB.Collection("payment_subscriptions").FindByID(id, &row); err != nil || row.ProjectID != projectID {
		return nil, nil
	}
	return &row, nil
}

func (d *BBoltSystemDriver) FindPaymentSubscriptionByProviderRef(ctx context.Context, projectID, provider, providerSubscriptionID string) (*models.PaymentSubscription, error) {
	var rows []models.PaymentSubscription
	if err := d.DB.Collection("payment_subscriptions").All(&rows); err != nil {
		return nil, err
	}
	for i := range rows {
		row := rows[i]
		if row.ProjectID == projectID && row.Provider == provider && row.ProviderSubscriptionID == providerSubscriptionID {
			return &row, nil
		}
	}
	return nil, nil
}

func (d *BBoltSystemDriver) InsertPaymentProviderEvent(ctx context.Context, row *models.PaymentProviderEvent) (bool, error) {
	var existing models.PaymentProviderEvent
	if err := d.DB.Collection("payment_provider_events").FindByID(row.ID, &existing); err == nil && existing.ID != "" {
		return false, nil
	}
	_, err := d.DB.Collection("payment_provider_events").Save(row)
	return err == nil, err
}

func (d *BBoltSystemDriver) DeletePaymentProviderEvent(ctx context.Context, projectID, provider, eventID string) error {
	return d.DB.Collection("payment_provider_events").Delete(projectID + "|" + provider + "|" + eventID)
}

// ListPaymentsToConfirm reads unsettled rows across all projects, oldest updated first.
func (d *BBoltSystemDriver) ListPaymentsToConfirm(ctx context.Context, filter interfaces.PaymentConfirmFilter) ([]*models.PaymentTransaction, error) {
	if len(filter.Statuses) == 0 {
		return nil, nil
	}
	rows, err := d.allTransactions()
	if err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	statuses := make(map[string]struct{}, len(filter.Statuses))
	for _, s := range filter.Statuses {
		statuses[s] = struct{}{}
	}
	after := filter.AfterUpdatedAt != "" || filter.AfterID != ""
	var out []*models.PaymentTransaction
	for _, row := range rows {
		if _, ok := statuses[row.Status]; !ok {
			continue
		}
		if filter.CreatedAfter != "" && row.CreatedAt <= filter.CreatedAfter {
			continue
		}
		if filter.UpdatedBefore != "" && row.UpdatedAt > filter.UpdatedBefore {
			continue
		}
		if after && (row.UpdatedAt < filter.AfterUpdatedAt || (row.UpdatedAt == filter.AfterUpdatedAt && row.ID <= filter.AfterID)) {
			continue
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt < out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (d *BBoltSystemDriver) allTransactions() ([]*models.PaymentTransaction, error) {
	var rows []models.PaymentTransaction
	if err := d.DB.Collection("payment_transactions").All(&rows); err != nil {
		return nil, err
	}
	out := make([]*models.PaymentTransaction, 0, len(rows))
	for i := range rows {
		out = append(out, &rows[i])
	}
	return out, nil
}

var errPaymentInvalid = errString("payment transaction is invalid")

type errString string

func (e errString) Error() string { return string(e) }
