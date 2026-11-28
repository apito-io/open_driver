package mongo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/apito-io/engine/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// CheckConnection connects with the same URI rules as GetProjectMongoDriver,
// pings, reads the server version and disconnects. It creates nothing.
func CheckConnection(ctx context.Context, cred *models.DriverCredentials) (string, error) {
	if cred == nil {
		return "", errors.New("credentials are required")
	}
	uri, useSRV, err := buildProjectMongoURI(cred)
	if err != nil {
		return "", err
	}
	opts := options.Client().ApplyURI(uri)
	if useSRV {
		opts.SetServerAPIOptions(options.ServerAPI(options.ServerAPIVersion1))
	}
	if dl, ok := ctx.Deadline(); ok {
		opts.SetServerSelectionTimeout(timeUntil(dl))
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return "", explainMongo(cred, err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	if err := client.Ping(ctx, nil); err != nil {
		return "", explainMongo(cred, err)
	}
	var info struct {
		Version string `bson:"version"`
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&info); err != nil {
		return "", explainMongo(cred, err)
	}
	return info.Version, nil
}

func explainMongo(cred *models.DriverCredentials, err error) error {
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "authentication failed") || strings.Contains(lower, "auth error"):
		return fmt.Errorf("authentication failed for user %q", cred.User)
	case strings.Contains(lower, "connection refused"):
		return fmt.Errorf("nothing is listening on %s:%s (connection refused)", cred.Host, cred.Port)
	case strings.Contains(lower, "server selection") || errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("timed out reaching MongoDB at %s", cred.Host)
	case strings.Contains(lower, "no such host"):
		return fmt.Errorf("host %q could not be resolved", cred.Host)
	}
	if cred.Password != "" {
		msg = strings.ReplaceAll(msg, cred.Password, "****")
	}
	return errors.New("mongodb: " + msg)
}
