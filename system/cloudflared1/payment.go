package cloudflared1

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
)

func (d *Driver) UpsertPaymentTransaction(ctx context.Context, row *models.PaymentTransaction) error {
	if d == nil || d.DB == nil || row == nil || row.ID == "" {
		return cfd1Err("payment transaction is invalid")
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = d.DB.Exec(ctx, `INSERT INTO payment_transactions (id, project_id, provider, client_reference, idempotency_key, user_id, status, payload)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id, provider=excluded.provider, client_reference=excluded.client_reference,
		idempotency_key=excluded.idempotency_key, user_id=excluded.user_id, status=excluded.status, payload=excluded.payload`,
		row.ID, row.ProjectID, row.Provider, row.ClientReference, row.IdempotencyKey, row.UserID, row.Status, string(raw))
	return err
}

func (d *Driver) GetPaymentTransaction(ctx context.Context, projectID, id string) (*models.PaymentTransaction, error) {
	return d.oneTransaction(ctx, `SELECT payload FROM payment_transactions WHERE id = ? AND project_id = ?`, id, projectID)
}

func (d *Driver) FindPaymentTransactionByClientRef(ctx context.Context, projectID, provider, clientRef string) (*models.PaymentTransaction, error) {
	return d.oneTransaction(ctx, `SELECT payload FROM payment_transactions WHERE project_id = ? AND provider = ? AND client_reference = ? LIMIT 1`, projectID, provider, clientRef)
}

func (d *Driver) FindPaymentTransactionByIdempotency(ctx context.Context, projectID, key string) (*models.PaymentTransaction, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	return d.oneTransaction(ctx, `SELECT payload FROM payment_transactions WHERE project_id = ? AND idempotency_key = ? LIMIT 1`, projectID, key)
}

func (d *Driver) ListPaymentTransactions(ctx context.Context, filter interfaces.PaymentListFilter) ([]*models.PaymentTransaction, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.DB.Query(ctx, `SELECT payload FROM payment_transactions WHERE project_id = ? ORDER BY id DESC LIMIT ? OFFSET ?`, filter.ProjectID, limit, filter.Offset)
	if err != nil {
		return nil, err
	}
	out := make([]*models.PaymentTransaction, 0, len(rows))
	for _, row := range rows {
		tx, err := decodeTransaction(asString(row["payload"]))
		if err != nil || tx == nil {
			continue
		}
		if filter.Provider != "" && tx.Provider != filter.Provider {
			continue
		}
		if filter.Status != "" && tx.Status != filter.Status {
			continue
		}
		if filter.UserID != "" && tx.UserID != filter.UserID {
			continue
		}
		if q := strings.ToLower(strings.TrimSpace(filter.Query)); q != "" {
			blob := strings.ToLower(tx.ClientReference + " " + tx.ProviderPaymentID + " " + tx.ProviderSessionID + " " + tx.ProductKey)
			if !strings.Contains(blob, q) {
				continue
			}
		}
		out = append(out, tx)
	}
	return out, nil
}

func (d *Driver) UpsertPaymentSubscription(ctx context.Context, row *models.PaymentSubscription) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = d.DB.Exec(ctx, `INSERT INTO payment_subscriptions (id, project_id, provider, provider_subscription_id, payload)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id, provider=excluded.provider, provider_subscription_id=excluded.provider_subscription_id, payload=excluded.payload`,
		row.ID, row.ProjectID, row.Provider, row.ProviderSubscriptionID, string(raw))
	return err
}

func (d *Driver) GetPaymentSubscription(ctx context.Context, projectID, id string) (*models.PaymentSubscription, error) {
	row, err := d.DB.QueryRow(ctx, `SELECT payload FROM payment_subscriptions WHERE id = ? AND project_id = ?`, id, projectID)
	if err != nil || row == nil {
		return nil, err
	}
	return decodeSubscription(asString(row["payload"]))
}

func (d *Driver) FindPaymentSubscriptionByProviderRef(ctx context.Context, projectID, provider, providerSubscriptionID string) (*models.PaymentSubscription, error) {
	row, err := d.DB.QueryRow(ctx, `SELECT payload FROM payment_subscriptions WHERE project_id = ? AND provider = ? AND provider_subscription_id = ? LIMIT 1`, projectID, provider, providerSubscriptionID)
	if err != nil || row == nil {
		return nil, err
	}
	return decodeSubscription(asString(row["payload"]))
}

func (d *Driver) InsertPaymentProviderEvent(ctx context.Context, row *models.PaymentProviderEvent) (bool, error) {
	raw, _ := json.Marshal(row)
	_, err := d.DB.Exec(ctx, `INSERT INTO payment_provider_events (id, project_id, provider, event_id, payload) VALUES (?, ?, ?, ?, ?)`,
		row.ID, row.ProjectID, row.Provider, row.EventID, string(raw))
	if err == nil {
		return true, nil
	}
	if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "constraint") {
		return false, nil
	}
	return false, err
}

func (d *Driver) DeletePaymentProviderEvent(ctx context.Context, projectID, provider, eventID string) error {
	_, err := d.DB.Exec(ctx, `DELETE FROM payment_provider_events WHERE project_id = ? AND provider = ? AND event_id = ?`, projectID, provider, eventID)
	return err
}

func (d *Driver) oneTransaction(ctx context.Context, sql string, args ...any) (*models.PaymentTransaction, error) {
	row, err := d.DB.QueryRow(ctx, sql, args...)
	if err != nil || row == nil {
		return nil, err
	}
	return decodeTransaction(asString(row["payload"]))
}

func decodeTransaction(raw string) (*models.PaymentTransaction, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var row models.PaymentTransaction
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		return nil, err
	}
	return &row, nil
}

func decodeSubscription(raw string) (*models.PaymentSubscription, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var row models.PaymentSubscription
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		return nil, err
	}
	return &row, nil
}
