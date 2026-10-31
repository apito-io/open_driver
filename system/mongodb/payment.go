package mongodb

import (
	"context"
	"errors"
	"strings"

	"github.com/apito-io/engine/interfaces"
	"github.com/apito-io/engine/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (m *SystemMongoDriver) UpsertPaymentTransaction(ctx context.Context, row *models.PaymentTransaction) error {
	if m == nil || m.Database == nil || row == nil || row.ID == "" {
		return errors.New("payment transaction is invalid")
	}
	_, err := m.Database.Collection("payment_transactions").ReplaceOne(ctx, bson.M{"_id": row.ID}, row, options.Replace().SetUpsert(true))
	return err
}

func (m *SystemMongoDriver) GetPaymentTransaction(ctx context.Context, projectID, id string) (*models.PaymentTransaction, error) {
	return m.oneTransaction(ctx, bson.M{"_id": id, "project_id": projectID})
}

func (m *SystemMongoDriver) FindPaymentTransactionByClientRef(ctx context.Context, projectID, provider, clientRef string) (*models.PaymentTransaction, error) {
	return m.oneTransaction(ctx, bson.M{"project_id": projectID, "provider": provider, "client_reference": clientRef})
}

func (m *SystemMongoDriver) FindPaymentTransactionByIdempotency(ctx context.Context, projectID, key string) (*models.PaymentTransaction, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	return m.oneTransaction(ctx, bson.M{"project_id": projectID, "idempotency_key": key})
}

func (m *SystemMongoDriver) ListPaymentTransactions(ctx context.Context, filter interfaces.PaymentListFilter) ([]*models.PaymentTransaction, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := bson.M{"project_id": filter.ProjectID}
	if filter.Provider != "" {
		q["provider"] = filter.Provider
	}
	if filter.Status != "" {
		q["status"] = filter.Status
	}
	if filter.UserID != "" {
		q["user_id"] = filter.UserID
	}
	if text := strings.TrimSpace(filter.Query); text != "" {
		q["$or"] = []bson.M{
			{"client_reference": bson.M{"$regex": text}},
			{"provider_payment_id": bson.M{"$regex": text}},
			{"provider_session_id": bson.M{"$regex": text}},
			{"product_key": bson.M{"$regex": text}},
		}
	}
	cur, err := m.Database.Collection("payment_transactions").Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(int64(limit)).SetSkip(int64(filter.Offset)))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []*models.PaymentTransaction
	for cur.Next(ctx) {
		var row models.PaymentTransaction
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		rows = append(rows, &row)
	}
	return rows, cur.Err()
}

func (m *SystemMongoDriver) UpsertPaymentSubscription(ctx context.Context, row *models.PaymentSubscription) error {
	_, err := m.Database.Collection("payment_subscriptions").ReplaceOne(ctx, bson.M{"_id": row.ID}, row, options.Replace().SetUpsert(true))
	return err
}

func (m *SystemMongoDriver) GetPaymentSubscription(ctx context.Context, projectID, id string) (*models.PaymentSubscription, error) {
	var row models.PaymentSubscription
	err := m.Database.Collection("payment_subscriptions").FindOne(ctx, bson.M{"_id": id, "project_id": projectID}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &row, err
}

func (m *SystemMongoDriver) FindPaymentSubscriptionByProviderRef(ctx context.Context, projectID, provider, providerSubscriptionID string) (*models.PaymentSubscription, error) {
	var row models.PaymentSubscription
	err := m.Database.Collection("payment_subscriptions").FindOne(ctx, bson.M{"project_id": projectID, "provider": provider, "provider_subscription_id": providerSubscriptionID}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &row, err
}

func (m *SystemMongoDriver) InsertPaymentProviderEvent(ctx context.Context, row *models.PaymentProviderEvent) (bool, error) {
	_, err := m.Database.Collection("payment_provider_events").InsertOne(ctx, row)
	if err == nil {
		return true, nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	return false, err
}

func (m *SystemMongoDriver) DeletePaymentProviderEvent(ctx context.Context, projectID, provider, eventID string) error {
	_, err := m.Database.Collection("payment_provider_events").DeleteOne(ctx, bson.M{"project_id": projectID, "provider": provider, "event_id": eventID})
	return err
}

func (m *SystemMongoDriver) oneTransaction(ctx context.Context, q bson.M) (*models.PaymentTransaction, error) {
	var row models.PaymentTransaction
	err := m.Database.Collection("payment_transactions").FindOne(ctx, q).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &row, err
}
