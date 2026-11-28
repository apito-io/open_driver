package mongo

// Project auth users for MongoDB projects, stored in p_<projectID>_users with
// the same semantics as the SQL store (projectauthusers.SQLStore): an empty
// tenant id means "no tenant filter", lookups of a missing user return nil
// without an error, email is matched case-insensitively, phone also matches a
// legacy username, and username is unique per tenant.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/apito-io/engine/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// authUserDoc is the stored shape (ProjectAuthUser carries bun tags only).
type authUserDoc struct {
	ID        string    `bson:"_id"`
	TenantID  string    `bson:"tenant_id,omitempty"`
	Username  string    `bson:"username"`
	Email     string    `bson:"email,omitempty"`
	Phone     string    `bson:"phone,omitempty"`
	Secret    string    `bson:"secret,omitempty"`
	Role      string    `bson:"role"`
	Provider  string    `bson:"provider"`
	GoogleSub string    `bson:"google_sub,omitempty"`
	OAuthSub  string    `bson:"oauth_sub,omitempty"`
	Status    string    `bson:"status"`
	CreatedAt time.Time `bson:"created_at"`
	UpdatedAt time.Time `bson:"updated_at"`
}

func toAuthUserDoc(u *models.ProjectAuthUser) authUserDoc {
	return authUserDoc{ID: u.ID, TenantID: strings.TrimSpace(u.TenantID), Username: u.Username, Email: u.Email, Phone: u.Phone,
		Secret: u.Secret, Role: u.Role, Provider: u.Provider, GoogleSub: u.GoogleSub, OAuthSub: u.OAuthSub,
		Status: u.Status, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
}

func (d authUserDoc) toModel() *models.ProjectAuthUser {
	return &models.ProjectAuthUser{ID: d.ID, TenantID: d.TenantID, Username: d.Username, Email: d.Email, Phone: d.Phone,
		Secret: d.Secret, Role: d.Role, Provider: d.Provider, GoogleSub: d.GoogleSub, OAuthSub: d.OAuthSub,
		Status: d.Status, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

func (m *MongoDriver) usersColl(ctx context.Context) (*mongo.Collection, error) {
	pid := projectIDFromContext(ctx)
	if pid == "" {
		if m.DriverCredential != nil {
			pid = strings.TrimSpace(m.DriverCredential.ProjectID)
		}
	}
	if pid == "" {
		return nil, fmt.Errorf("project id is required in context")
	}
	return m.Database.Collection(fmt.Sprintf("p_%s_users", pid)), nil
}

func tenantScope(filter bson.M, tenantID string) bson.M {
	if tid := strings.TrimSpace(tenantID); tid != "" {
		filter["tenant_id"] = tid
	}
	return filter
}

func (m *MongoDriver) EnsureUsersTable(ctx context.Context) error {
	coll, err := m.usersColl(ctx)
	if err != nil {
		return err
	}
	_, err = coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "username", Value: 1}}, Options: options.Index().SetName("users_tenant_username").SetUnique(true)},
		{Keys: bson.D{{Key: "email", Value: 1}}, Options: options.Index().SetName("users_email")},
		{Keys: bson.D{{Key: "phone", Value: 1}}, Options: options.Index().SetName("users_phone")},
		{Keys: bson.D{{Key: "google_sub", Value: 1}}, Options: options.Index().SetName("users_google_sub")},
	})
	return err
}

func prepareAuthUser(u *models.ProjectAuthUser) {
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	if strings.TrimSpace(u.Status) == "" {
		u.Status = models.UserStatusActive
	}
	if strings.TrimSpace(u.Provider) == "" {
		u.Provider = models.UserProviderLocal
	}
	if e := strings.TrimSpace(u.Email); e != "" {
		u.Email = strings.ToLower(e)
	}
	if p := strings.TrimSpace(u.Phone); p != "" {
		u.Phone = models.NormalizeUserPhoneKey(p)
	}
	u.GoogleSub = strings.TrimSpace(u.GoogleSub)
}

func mapUserDup(err error) error {
	if mongo.IsDuplicateKeyError(err) {
		return errors.New("username already exists for this project")
	}
	return err
}

func (m *MongoDriver) CreateProjectAuthUser(ctx context.Context, user *models.ProjectAuthUser) (*models.ProjectAuthUser, error) {
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return nil, errors.New("projectauthusers: user id is required")
	}
	if err := m.EnsureUsersTable(ctx); err != nil {
		return nil, err
	}
	coll, _ := m.usersColl(ctx)
	prepareAuthUser(user)
	if _, err := coll.InsertOne(ctx, toAuthUserDoc(user)); err != nil {
		return nil, mapUserDup(err)
	}
	return user, nil
}

func (m *MongoDriver) findOneUser(ctx context.Context, filter bson.M) (*models.ProjectAuthUser, error) {
	coll, err := m.usersColl(ctx)
	if err != nil {
		return nil, err
	}
	var d authUserDoc
	if err := coll.FindOne(ctx, filter).Decode(&d); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return d.toModel(), nil
}

func (m *MongoDriver) findUsers(ctx context.Context, filter bson.M, opts ...options.Lister[options.FindOptions]) ([]*models.ProjectAuthUser, error) {
	coll, err := m.usersColl(ctx)
	if err != nil {
		return nil, err
	}
	if len(opts) == 0 {
		opts = append(opts, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	}
	cur, err := coll.Find(ctx, filter, opts...)
	if err != nil {
		return nil, err
	}
	var docs []authUserDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	out := make([]*models.ProjectAuthUser, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toModel())
	}
	return out, nil
}

func (m *MongoDriver) GetProjectAuthUser(ctx context.Context, userID string) (*models.ProjectAuthUser, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	return m.findOneUser(ctx, bson.M{"_id": userID})
}

func (m *MongoDriver) GetProjectAuthUserByUsername(ctx context.Context, username string) (*models.ProjectAuthUser, error) {
	if strings.TrimSpace(username) == "" {
		return nil, nil
	}
	return m.findOneUser(ctx, bson.M{"username": strings.TrimSpace(username)})
}

func (m *MongoDriver) ListProjectAuthUsersByEmail(ctx context.Context, tenantID, email string) ([]*models.ProjectAuthUser, error) {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return nil, nil
	}
	return m.findUsers(ctx, tenantScope(bson.M{"email": e}, tenantID))
}

func (m *MongoDriver) ListProjectAuthUsersByPhone(ctx context.Context, tenantID, phone string) ([]*models.ProjectAuthUser, error) {
	norm := models.NormalizeUserPhoneKey(phone)
	if norm == "" {
		return nil, nil
	}
	f := bson.M{"$or": bson.A{
		bson.M{"phone": norm},
		bson.M{"phone": bson.M{"$in": bson.A{"", nil}}, "username": norm},
	}}
	return m.findUsers(ctx, tenantScope(f, tenantID))
}

func (m *MongoDriver) ListProjectAuthUsersByGoogleSub(ctx context.Context, tenantID, googleSub string) ([]*models.ProjectAuthUser, error) {
	g := strings.TrimSpace(googleSub)
	if g == "" {
		return nil, nil
	}
	return m.findUsers(ctx, tenantScope(bson.M{"google_sub": g}, tenantID))
}

func (m *MongoDriver) ListProjectAuthUsersByOAuthSub(ctx context.Context, tenantID, provider, oauthSub string) ([]*models.ProjectAuthUser, error) {
	prov := strings.ToLower(strings.TrimSpace(provider))
	sub := strings.TrimSpace(oauthSub)
	if prov == "" || sub == "" {
		return nil, nil
	}
	return m.findUsers(ctx, tenantScope(bson.M{"provider": prov, "oauth_sub": sub}, tenantID))
}

func (m *MongoDriver) SearchProjectAuthUsers(ctx context.Context, tenantID, q string, limit, offset int) ([]*models.ProjectAuthUser, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	filter := tenantScope(bson.M{}, tenantID)
	if needle := strings.TrimSpace(q); needle != "" {
		re := bson.M{"$regex": regexp.QuoteMeta(needle), "$options": "i"}
		filter["$or"] = bson.A{bson.M{"email": re}, bson.M{"username": re}, bson.M{"phone": re}, bson.M{"_id": re}}
	}
	coll, err := m.usersColl(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := coll.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	rows, err := m.findUsers(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(int64(limit)).SetSkip(int64(offset)))
	return rows, int(total), err
}

func (m *MongoDriver) CountProjectAuthUsersByRole(ctx context.Context, tenantID string) (map[string]int, error) {
	coll, err := m.usersColl(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: tenantScope(bson.M{}, tenantID)}},
		{{Key: "$group", Value: bson.M{"_id": "$role", "count": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Role  string `bson:"_id"`
		Count int    `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.Role] = r.Count
	}
	return out, nil
}

func (m *MongoDriver) UpdateProjectAuthUser(ctx context.Context, user *models.ProjectAuthUser) error {
	if user == nil || user.ID == "" {
		return errors.New("projectauthusers: UpdateProjectAuthUser invalid input")
	}
	coll, err := m.usersColl(ctx)
	if err != nil {
		return err
	}
	user.UpdatedAt = time.Now().UTC()
	set := bson.M{"username": user.Username, "email": user.Email, "phone": user.Phone, "secret": user.Secret,
		"role": user.Role, "provider": user.Provider, "google_sub": user.GoogleSub, "oauth_sub": user.OAuthSub,
		"status": user.Status, "updated_at": user.UpdatedAt}
	if tid := strings.TrimSpace(user.TenantID); tid != "" {
		set["tenant_id"] = tid
	}
	_, err = coll.UpdateOne(ctx, bson.M{"_id": user.ID}, bson.M{"$set": set})
	return mapUserDup(err)
}

func (m *MongoDriver) DeleteProjectAuthUser(ctx context.Context, userID string) error {
	coll, err := m.usersColl(ctx)
	if err != nil {
		return err
	}
	_, err = coll.DeleteOne(ctx, bson.M{"_id": userID})
	return err
}
