package mongo

// Document model for MongoDB projects.
//
// Layout (unchanged, so existing projects keep working): one collection per
// project, p_<projectID>; each document has `type` (the model name), `id`
// (its string identity), `data` (field values) and `meta`. `_id` is the
// MongoDB ObjectID and is never used as the identity — types.ID cannot decode
// a raw ObjectID, so documents are always read with `_id` projected out.
// Relation edges live in relation_<A>_<B> collections.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/utility"
	"github.com/apito-io/types"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"github.com/vektah/gqlparser/v2/ast"
)

func (m *MongoDriver) projectColl(projectID string) *mongo.Collection {
	return m.Database.Collection("p_" + projectID)
}

// docIDFilter matches a document by its identity. `_id` is accepted too for
// documents written by older code that stored the id there as a string.
func docIDFilter(id string) bson.M {
	return bson.M{"$or": bson.A{bson.M{"id": id}, bson.M{"_id": id}}}
}

// noObjectID projects `_id` out so documents decode into DefaultDocumentStructure.
var noObjectID = bson.M{"_id": 0}

func andFilters(parts ...bson.M) bson.M {
	var nonEmpty bson.A
	for _, p := range parts {
		if len(p) > 0 {
			nonEmpty = append(nonEmpty, p)
		}
	}
	switch len(nonEmpty) {
	case 0:
		return bson.M{}
	case 1:
		return nonEmpty[0].(bson.M)
	}
	return bson.M{"$and": nonEmpty}
}

// dataKey maps a field identifier to its stored path.
func dataKey(field string) string {
	switch field {
	case "id", "_id":
		return "id"
	}
	return "data." + field
}

// whereToBSON translates the GraphQL where argument (same operators as the
// SQL builder: eq, ne, lt, lte, gt, gte, in, not_in, contains, between).
// `ne` also matches documents where the field is missing or null, like SQL.
func whereToBSON(where map[string]interface{}) (bson.M, error) {
	out := bson.M{}
	for field, raw := range where {
		ops, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("invalid filter shape for field %s", field)
		}
		cond := bson.M{}
		for op, v := range ops {
			switch op {
			case "eq":
				cond["$eq"] = v
			case "ne":
				cond["$ne"] = v // $ne also matches missing/null fields
			case "lt":
				cond["$lt"] = v
			case "lte":
				cond["$lte"] = v
			case "gt":
				cond["$gt"] = v
			case "gte", "gtr":
				cond["$gte"] = v
			case "in":
				cond["$in"] = toArray(v)
			case "not_in":
				cond["$nin"] = toArray(v)
			case "contains":
				s, _ := v.(string)
				cond["$regex"] = regexp.QuoteMeta(s)
				cond["$options"] = "i"
			case "between":
				arr := toArray(v)
				if len(arr) != 2 {
					return nil, fmt.Errorf("%s: between needs two values", field)
				}
				cond["$gte"] = arr[0]
				cond["$lte"] = arr[1]
			default:
				return nil, fmt.Errorf("unsupported filter %q on %s", op, field)
			}
		}
		if len(cond) > 0 {
			out[dataKey(field)] = cond
		}
	}
	return out, nil
}

func toArray(v interface{}) bson.A {
	switch x := v.(type) {
	case []interface{}:
		return bson.A(x)
	case []string:
		out := make(bson.A, 0, len(x))
		for _, s := range x {
			out = append(out, s)
		}
		return out
	case nil:
		return bson.A{}
	}
	return bson.A{v}
}

// connectionForKey resolves a public relation key to a model connection (same
// rules as the SQL driver: known_as, GraphQL field name, singular model name).
func connectionForKey(model *models.ModelType, key string) *models.ConnectionType {
	if model == nil {
		return nil
	}
	key = strings.TrimSpace(key)
	for _, c := range model.Connections {
		if c == nil {
			continue
		}
		if strings.TrimSpace(c.KnownAs) == key || utility.ModelIDMatchesGraphQLField(c.Model, key) || utility.SingularResourceName(c.Model) == key {
			return c
		}
	}
	return nil
}

// relatedIDs returns ids of documents linked by an edge to any of targets,
// looking in both edge collections between the two models.
func (m *MongoDriver) relatedIDs(ctx context.Context, modelA, modelB string, targets []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(targets) == 0 {
		return out, nil
	}
	targetSet := map[string]bool{}
	tarr := bson.A{}
	for _, t := range targets {
		targetSet[t] = true
		tarr = append(tarr, t)
	}
	seen := map[string]bool{}
	for _, name := range []string{"relation_" + modelA + "_" + modelB, "relation_" + modelB + "_" + modelA} {
		if seen[name] {
			continue
		}
		seen[name] = true
		cur, err := m.Database.Collection(name).Find(ctx, bson.M{"$or": bson.A{
			bson.M{"from_id": bson.M{"$in": tarr}}, bson.M{"to_id": bson.M{"$in": tarr}},
		}})
		if err != nil {
			return nil, err
		}
		var edges []models.EdgeRelation
		if err := cur.All(ctx, &edges); err != nil {
			return nil, err
		}
		for _, e := range edges {
			if targetSet[e.FromID] && !targetSet[e.ToID] {
				out[e.ToID] = true
			} else if targetSet[e.ToID] && !targetSet[e.FromID] {
				out[e.FromID] = true
			}
		}
	}
	return out, nil
}

// relationFilter turns the relation argument into an `id $in` filter.
func (m *MongoDriver) relationFilter(ctx context.Context, param *models.CommonSystemParams) (bson.M, error) {
	if param == nil || param.ResolveParams == nil || param.Model == nil {
		return nil, nil
	}
	rel, ok := param.ResolveParams.Args["relation"].(map[string]interface{})
	if !ok || len(rel) == 0 {
		return nil, nil
	}
	var allowed map[string]bool
	for key, raw := range rel {
		conn := connectionForKey(param.Model, key)
		if conn == nil {
			return nil, fmt.Errorf("relation %q not found on model %q", key, param.Model.Name)
		}
		fm, _ := raw.(map[string]interface{})
		idOps, _ := fm["_id"].(map[string]interface{})
		var targets []string
		if v, ok := idOps["eq"]; ok {
			targets = append(targets, fmt.Sprint(v))
		}
		for _, v := range toArray(idOps["in"]) {
			targets = append(targets, fmt.Sprint(v))
		}
		ids, err := m.relatedIDs(ctx, param.Model.Name, conn.Model, targets)
		if err != nil {
			return nil, err
		}
		if allowed == nil {
			allowed = ids
			continue
		}
		for id := range allowed {
			if !ids[id] {
				delete(allowed, id)
			}
		}
	}
	list := bson.A{}
	for id := range allowed {
		list = append(list, id)
	}
	return bson.M{"id": bson.M{"$in": list}}, nil
}

// listFilter builds the filter for list/count/aggregate: model type, where,
// relation, configured query hooks and own-read scope.
func (m *MongoDriver) listFilter(ctx context.Context, param *models.CommonSystemParams) (bson.M, error) {
	base := bson.M{}
	if param.Model != nil && strings.TrimSpace(param.Model.Name) != "" {
		base["type"] = param.Model.Name
	}
	var where bson.M
	if param.ResolveParams != nil {
		if w, ok := param.ResolveParams.Args["where"].(map[string]interface{}); ok && len(w) > 0 {
			var err error
			if where, err = whereToBSON(w); err != nil {
				return nil, err
			}
		}
	}
	rel, err := m.relationFilter(ctx, param)
	if err != nil {
		return nil, err
	}
	hook := bson.M{}
	mergeQueryFilterBSON(m.Conf, param, hook)
	own := bson.M{}
	mergeOwnReadFilterBSON(param, own)
	return andFilters(base, where, rel, hook, own), nil
}

// ownMutationFilter restricts update/delete to the caller's own documents when
// the role grants only "own" for that action (mirrors sqlquery.OwnMutationConstraint).
func ownMutationFilter(param *models.CommonSystemParams, action string) bson.M {
	if param == nil || param.Model == nil || utility.RoleBypassesDataACL(param.Role) {
		return nil
	}
	perm := utility.EffectivePermission(param.Role, param.Model.Name)
	if perm == nil {
		return nil
	}
	scope := perm.Update
	if action == "delete" {
		scope = perm.Delete
	}
	if scope != "own" {
		return nil
	}
	uid := strings.TrimSpace(param.UserID)
	if uid == "" || param.Role == nil || !param.Role.IsProjectUser {
		return bson.M{"$expr": bson.M{"$eq": bson.A{1, 0}}} // nobody owns it
	}
	return bson.M{"$or": bson.A{
		bson.M{"data.owner_id": uid}, bson.M{"data.owner_uid": uid},
		bson.M{"meta.created_by.id": uid}, bson.M{"meta.created_by._id": uid},
	}}
}

func (m *MongoDriver) singleFilter(param *models.CommonSystemParams, id, action string) bson.M {
	hook := bson.M{}
	mergeQueryFilterBSON(m.Conf, param, hook)
	parts := []bson.M{docIDFilter(id), hook}
	if param.Model != nil && strings.TrimSpace(param.Model.Name) != "" {
		parts = append(parts, bson.M{"type": param.Model.Name})
	}
	if action != "" {
		parts = append(parts, ownMutationFilter(param, action))
	}
	return andFilters(parts...)
}

// GetSingleProjectDocument reads one document by id.
func (m *MongoDriver) GetSingleProjectDocument(ctx context.Context, param *models.CommonSystemParams) (*types.DefaultDocumentStructure, error) {
	if param.ResolveParams != nil {
		if val, ok := param.ResolveParams.Args["intersect"].(bool); ok {
			param.IsIntersectionResult = val
		}
	}
	var stored storedDoc
	err := m.projectColl(param.ProjectID).FindOne(ctx, m.singleFilter(param, param.DocumentID, ""),
		options.FindOne().SetProjection(noObjectID)).Decode(&stored)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, errors.New("no result found with this request id")
		}
		return nil, err
	}
	doc := stored.toDoc()
	if !mongoOwnReadAllowed(param, doc) {
		return nil, errors.New("no result found with this request id")
	}
	normalizeDocData(doc, param.Model)
	if !param.IsSystemRequest {
		utility.HandlePayload(param.Model, doc.Data)
	}
	return doc, nil
}

// DeleteDocumentFromProject deletes one document (and its edges are left to DeleteDocumentRelation).
func (m *MongoDriver) DeleteDocumentFromProject(ctx context.Context, param *models.CommonSystemParams) error {
	_, err := m.projectColl(param.ProjectID).DeleteOne(ctx, m.singleFilter(param, param.DocumentID, "delete"))
	return err
}

// DeleteDocumentsFromProject deletes several documents by id.
func (m *MongoDriver) DeleteDocumentsFromProject(ctx context.Context, param *models.CommonSystemParams) error {
	ids := bson.A{}
	for _, id := range param.DocumentIDs {
		ids = append(ids, id)
	}
	filter := andFilters(bson.M{"$or": bson.A{bson.M{"id": bson.M{"$in": ids}}, bson.M{"_id": bson.M{"$in": ids}}}},
		ownMutationFilter(param, "delete"))
	_, err := m.projectColl(param.ProjectID).DeleteMany(ctx, filter)
	return err
}

// QueryMultiDocumentOfProject lists documents of a model with filters, sort and paging.
func (m *MongoDriver) QueryMultiDocumentOfProject(ctx context.Context, param *models.CommonSystemParams) ([]*types.DefaultDocumentStructure, error) {
	filter, err := m.listFilter(ctx, param)
	if err != nil {
		return nil, err
	}
	findOpts := options.Find().SetProjection(noObjectID)
	_, ownRead := utility.OwnReadUserID(param)
	if param.ResolveParams != nil {
		if !ownRead {
			if skip, ok := asInt(param.ResolveParams.Args["skip"]); ok {
				findOpts.SetSkip(int64(skip))
			}
			if limit, ok := asInt(param.ResolveParams.Args["limit"]); ok && limit > 0 {
				findOpts.SetLimit(int64(limit))
			}
		}
		if sort, ok := param.ResolveParams.Args["sort"].(map[string]interface{}); ok {
			sortDoc := bson.D{}
			for field, direction := range sort {
				dir := 1
				if strings.EqualFold(fmt.Sprint(direction), "desc") {
					dir = -1
				}
				key := dataKey(field)
				if strings.HasPrefix(field, "meta.") || field == "created_at" || field == "updated_at" {
					key = "meta." + strings.TrimPrefix(field, "meta.")
				}
				sortDoc = append(sortDoc, bson.E{Key: key, Value: dir})
			}
			findOpts.SetSort(sortDoc)
		}
	}
	cur, err := m.projectColl(param.ProjectID).Find(ctx, filter, findOpts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var stored []*storedDoc
	if err := cur.All(ctx, &stored); err != nil {
		return nil, err
	}
	results := make([]*types.DefaultDocumentStructure, 0, len(stored))
	for _, sd := range stored {
		results = append(results, sd.toDoc())
	}
	if ownRead {
		kept := results[:0]
		for _, d := range results {
			if mongoOwnReadAllowed(param, d) {
				kept = append(kept, d)
			}
		}
		results = applyMongoOwnReadPagination(kept, param)
	}
	for _, d := range results {
		normalizeDocData(d, param.Model)
	}
	if !param.IsSystemRequest {
		for _, d := range results {
			utility.HandlePayload(param.Model, d.Data)
		}
	}
	return results, nil
}

func asInt(v interface{}) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int32:
		return int(x), true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	}
	return 0, false
}

// CountMultiDocumentOfProject counts documents matching the list filter.
func (m *MongoDriver) CountMultiDocumentOfProject(ctx context.Context, param *models.CommonSystemParams, previewModel bool) (int, error) {
	filter, err := m.listFilter(ctx, param)
	if err != nil {
		return 0, err
	}
	n, err := m.projectColl(param.ProjectID).CountDocuments(ctx, filter)
	return int(n), err
}

// aggregateFields lists the fields under `aggregate { ... }` in the selection.
func aggregateFields(param *models.CommonSystemParams) []string {
	if param == nil || param.QuerySelectionSets == nil {
		return nil
	}
	var out []string
	for _, sel := range *param.QuerySelectionSets {
		f, ok := sel.(*ast.Field)
		if !ok || f.Name != "aggregate" {
			continue
		}
		for _, inner := range f.SelectionSet {
			if g, ok := inner.(*ast.Field); ok {
				out = append(out, g.Name)
			}
		}
	}
	return out
}

// AggregateDocOfProject sums the selected numeric fields (or counts) over the list filter.
func (m *MongoDriver) AggregateDocOfProject(ctx context.Context, param *models.CommonSystemParams) (interface{}, error) {
	filter, err := m.listFilter(ctx, param)
	if err != nil {
		return nil, err
	}
	fields := aggregateFields(param)
	group := bson.D{{Key: "_id", Value: nil}, {Key: "count", Value: bson.M{"$sum": 1}}}
	for _, f := range fields {
		group = append(group, bson.E{Key: f, Value: bson.M{"$sum": "$" + dataKey(f)}})
	}
	cur, err := m.projectColl(param.ProjectID).Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$group", Value: group}},
	})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []bson.M
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string]interface{}{"count": 0}
	for _, f := range fields {
		out[f] = float64(0)
	}
	if len(rows) == 0 {
		return out, nil
	}
	for k, v := range rows[0] {
		if k == "_id" {
			continue
		}
		if k == "count" {
			out[k] = v
			continue
		}
		out[k] = toFloat64(v)
	}
	return out, nil
}

func toFloat64(v interface{}) float64 {
	switch x := v.(type) {
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case float64:
		return x
	case float32:
		return float64(x)
	}
	return 0
}

// AddDocumentToProject stores a document. Ids on MongoDB are ObjectID hex
// strings (types.ID — used for tenant_id references — only accepts those), so
// a caller id is kept only when it already is one; otherwise a new id is
// assigned. Callers read the stored id back from the returned document.
func (m *MongoDriver) AddDocumentToProject(ctx context.Context, param *models.CommonSystemParams, doc *types.DefaultDocumentStructure) (interface{}, error) {
	if _, err := bson.ObjectIDFromHex(strings.TrimSpace(doc.ID)); err != nil {
		doc.ID = bson.NewObjectID().Hex()
	}
	doc.Key = doc.ID
	if doc.Type == "" && param.Model != nil {
		doc.Type = param.Model.Name
	}
	row := map[string]interface{}{}
	if err := runDocumentPreInsertHook(m.Conf, ctx, param, row); err != nil {
		return nil, err
	}
	mergeHookRowIntoDocData(doc, row)
	if err := runDocumentPreInsertDocHook(m.Conf, ctx, param, doc); err != nil {
		return nil, err
	}
	if _, err := m.projectColl(param.ProjectID).InsertOne(ctx, toStored(doc)); err != nil {
		return nil, err
	}
	return doc, nil
}

// UpdateDocumentOfProject updates a document. Without replace only the given
// fields change (like the SQL drivers); with replace the document is rewritten.
func (m *MongoDriver) UpdateDocumentOfProject(ctx context.Context, param *models.CommonSystemParams, doc *types.DefaultDocumentStructure, replace bool) error {
	coll := m.projectColl(param.ProjectID)
	if doc.Meta == nil {
		doc.Meta = &types.MetaField{}
	}
	now := utility.GetCurrentTime()
	doc.Meta.UpdatedAt = now
	if doc.Meta.LastModifiedBy == nil {
		doc.Meta.LastModifiedBy = &types.SystemUser{}
	}
	doc.Meta.LastModifiedBy.ID = param.UserID

	keepRevision := param.Plan == "pro" || (doc.Meta.Status == "published" && param.DocPublishStatus == "draft")
	if keepRevision {
		raw, err := m.GetSingleRawDocumentFromProject(ctx, param)
		if err != nil {
			return err
		}
		old, ok := raw.(*types.DefaultDocumentStructure)
		if !ok || old == nil {
			return errors.New("no result found with this request id")
		}
		revID := utility.NewID()
		doc.ID, doc.Key = revID, revID
		if doc.Type == "" {
			doc.Type = old.Type
		}
		doc.Meta.Status = param.DocPublishStatus
		if _, err := coll.InsertOne(ctx, toStored(doc)); err != nil {
			return err
		}
		_, err = coll.UpdateOne(ctx, docIDFilter(old.ID), bson.M{"$set": bson.M{
			"meta.root_revision_id": revID, "meta.revision": true, "meta.revision_at": now,
		}})
		return err
	}

	if doc.Meta.Status == "" {
		doc.Meta.Status = param.DocPublishStatus
	}
	filter := m.singleFilter(param, doc.ID, "update")

	if param.SinglePageData {
		n, err := coll.CountDocuments(ctx, docIDFilter(doc.ID))
		if err != nil {
			return err
		}
		if n == 0 {
			if doc.Type == "" && param.Model != nil {
				doc.Type = param.Model.Name
			}
			doc.Key = doc.ID
			_, err = coll.InsertOne(ctx, toStored(doc))
			return err
		}
	}

	if replace {
		doc.Key = doc.ID
		_, err := coll.ReplaceOne(ctx, filter, toStored(doc))
		return err
	}
	set := bson.M{
		"meta.updated_at":       doc.Meta.UpdatedAt,
		"meta.last_modified_by": doc.Meta.LastModifiedBy,
	}
	if doc.Meta.Status != "" {
		set["meta.status"] = doc.Meta.Status
	}
	for k, v := range doc.Data {
		set["data."+k] = v
	}
	_, err := coll.UpdateOne(ctx, filter, bson.M{"$set": set})
	return err
}

// ---- schema operations in the single-collection layout ----

func (m *MongoDriver) indexName(model, field string) string {
	return fmt.Sprintf("%s__%s", model, field)
}

// ensureFieldIndex creates a (unique) index on data.<field> limited to the
// model's documents. Creating the same index twice is a no-op.
func (m *MongoDriver) ensureFieldIndex(ctx context.Context, projectID, model, field string, unique bool) error {
	name := m.indexName(model, field)
	if unique {
		name += "__uniq"
	}
	opts := options.Index().SetName(name).SetPartialFilterExpression(bson.M{"type": model})
	if unique {
		opts.SetUnique(true)
	}
	_, err := m.projectColl(projectID).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: dataKey(field), Value: 1}}, Options: opts,
	})
	return err
}

// CreateIndex indexes a field of a model.
func (m *MongoDriver) CreateIndex(ctx context.Context, param *models.CommonSystemParams, fieldName string, parent_field string) error {
	if param == nil || param.Model == nil {
		return errors.New("model is required")
	}
	return m.ensureFieldIndex(ctx, param.ProjectID, param.Model.Name, fieldName, false)
}

// DropIndex removes an index by name (missing indexes are ignored).
func (m *MongoDriver) DropIndex(ctx context.Context, param *models.CommonSystemParams, indexName string) error {
	err := m.projectColl(param.ProjectID).Indexes().DropOne(ctx, indexName)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "index not found") {
		return nil
	}
	return err
}

// RenameField renames a field on every document of the model.
func (m *MongoDriver) RenameField(ctx context.Context, oldFieldName string, repeatedFieldGroup string, param *models.CommonSystemParams) error {
	if param == nil || param.Model == nil || param.FieldInfo == nil {
		return errors.New("model and field are required")
	}
	if oldFieldName == param.FieldInfo.Identifier {
		return nil
	}
	_, err := m.projectColl(param.ProjectID).UpdateMany(ctx, bson.M{"type": param.Model.Name},
		bson.M{"$rename": bson.M{dataKey(oldFieldName): dataKey(param.FieldInfo.Identifier)}})
	return err
}

// DropField removes a field from every document of the model.
func (m *MongoDriver) DropField(ctx context.Context, param *models.CommonSystemParams) error {
	if param == nil || param.Model == nil || param.FieldInfo == nil {
		return errors.New("model and field are required")
	}
	coll := m.projectColl(param.ProjectID)
	_, err := coll.UpdateMany(ctx, bson.M{"type": param.Model.Name}, bson.M{"$unset": bson.M{dataKey(param.FieldInfo.Identifier): ""}})
	if err != nil {
		return err
	}
	for _, name := range []string{m.indexName(param.Model.Name, param.FieldInfo.Identifier), m.indexName(param.Model.Name, param.FieldInfo.Identifier) + "__uniq"} {
		_ = m.DropIndex(ctx, param, name)
	}
	return nil
}

// relationCollectionsOf lists edge collections that involve model.
func (m *MongoDriver) relationCollectionsOf(ctx context.Context, model string) ([]string, error) {
	names, err := m.Database.ListCollectionNames(ctx, bson.M{"name": bson.M{"$regex": "^relation_"}})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		rest := strings.TrimPrefix(n, "relation_")
		if strings.HasPrefix(rest, model+"_") || strings.HasSuffix(rest, "_"+model) {
			out = append(out, n)
		}
	}
	return out, nil
}

// RenameModel renames a model: its documents' type, its edge collections and
// the edges' model names.
func (m *MongoDriver) RenameModel(ctx context.Context, project *models.Project, modelName, newName string) error {
	if project == nil || project.Schema == nil {
		return errors.New("project schema is required")
	}
	var target *models.ModelType
	for _, mt := range project.Schema.Models {
		if mt.Name == newName {
			return errors.New("model with this name already exists")
		}
		if mt.Name == modelName {
			target = mt
		}
	}
	if target == nil {
		return errors.New("model not found")
	}
	if _, err := m.projectColl(project.ID).UpdateMany(ctx, bson.M{"type": modelName}, bson.M{"$set": bson.M{"type": newName}}); err != nil {
		return err
	}
	colls, err := m.relationCollectionsOf(ctx, modelName)
	if err != nil {
		return err
	}
	for _, name := range colls {
		rest := strings.TrimPrefix(name, "relation_")
		var renamed string
		if strings.HasPrefix(rest, modelName+"_") {
			renamed = "relation_" + newName + "_" + strings.TrimPrefix(rest, modelName+"_")
		} else {
			renamed = "relation_" + strings.TrimSuffix(rest, "_"+modelName) + "_" + newName
		}
		dbName := m.Database.Name()
		if err := m.Database.Client().Database("admin").RunCommand(ctx, bson.D{
			{Key: "renameCollection", Value: dbName + "." + name}, {Key: "to", Value: dbName + "." + renamed},
		}).Err(); err != nil {
			return fmt.Errorf("rename %s: %w", name, err)
		}
		coll := m.Database.Collection(renamed)
		if _, err := coll.UpdateMany(ctx, bson.M{"from": modelName}, bson.M{"$set": bson.M{"from": newName}}); err != nil {
			return err
		}
		if _, err := coll.UpdateMany(ctx, bson.M{"to": modelName}, bson.M{"$set": bson.M{"to": newName}}); err != nil {
			return err
		}
	}
	target.Name = newName
	return nil
}

// DropModel deletes a model's documents and edge collections.
func (m *MongoDriver) DropModel(ctx context.Context, project *models.Project, modelName string) error {
	if project == nil || project.Schema == nil {
		return errors.New("project schema is required")
	}
	kept := project.Schema.Models[:0]
	found := false
	for _, mt := range project.Schema.Models {
		if mt.Name == modelName {
			found = true
			continue
		}
		kept = append(kept, mt)
	}
	if !found {
		return errors.New("model not found")
	}
	project.Schema.Models = kept
	if _, err := m.projectColl(project.ID).DeleteMany(ctx, bson.M{"type": modelName}); err != nil {
		return err
	}
	colls, err := m.relationCollectionsOf(ctx, modelName)
	if err != nil {
		return err
	}
	for _, name := range colls {
		if err := m.Database.Collection(name).Drop(ctx); err != nil {
			return err
		}
	}
	// Collections named after the model were created by older versions.
	_ = m.Database.Collection(modelName).Drop(ctx)
	return nil
}

// isNamespaceExists reports MongoDB's "collection already exists" (code 48).
func isNamespaceExists(err error) bool {
	var ce mongo.CommandError
	if errors.As(err, &ce) {
		return ce.Code == 48
	}
	return err != nil && strings.Contains(err.Error(), "already exists")
}

func (m *MongoDriver) createCollectionIfMissing(ctx context.Context, name string) error {
	if err := m.Database.CreateCollection(ctx, name); err != nil && !isNamespaceExists(err) {
		return err
	}
	return nil
}

// ensureFieldIndexesFor creates the indexes a field asks for: unique
// (validation.unique) and/or a plain index (enable_indexing).
func (m *MongoDriver) ensureFieldIndexesFor(ctx context.Context, projectID, model string, f *models.FieldInfo) error {
	if f == nil || strings.TrimSpace(projectID) == "" {
		return nil
	}
	if f.Validation != nil && f.Validation.Unique {
		if err := m.ensureFieldIndex(ctx, projectID, model, f.Identifier, true); err != nil {
			return err
		}
	}
	if f.EnableIndexing {
		return m.ensureFieldIndex(ctx, projectID, model, f.Identifier, false)
	}
	return nil
}

// normalizeBSON converts decoded BSON containers into the plain Go shapes the
// rest of the engine expects (the same as JSON / the SQL drivers produce):
// bson.D and bson.M → map[string]interface{}, bson.A → []interface{}.
func normalizeBSON(v interface{}) interface{} {
	switch x := v.(type) {
	case bson.D:
		out := make(map[string]interface{}, len(x))
		for _, e := range x {
			out[e.Key] = normalizeBSON(e.Value)
		}
		return out
	case bson.M:
		out := make(map[string]interface{}, len(x))
		for k, val := range x {
			out[k] = normalizeBSON(val)
		}
		return out
	case map[string]interface{}:
		for k, val := range x {
			x[k] = normalizeBSON(val)
		}
		return x
	case bson.A:
		out := make([]interface{}, len(x))
		for i, val := range x {
			out[i] = normalizeBSON(val)
		}
		return out
	case []interface{}:
		for i, val := range x {
			x[i] = normalizeBSON(val)
		}
		return x
	}
	return v
}

func normalizeDocData(d *types.DefaultDocumentStructure, model *models.ModelType) {
	if d == nil || d.Data == nil {
		return
	}
	for k, v := range d.Data {
		d.Data[k] = normalizeBSON(v)
	}
	// Multiline fields read as rich text ({html, markdown, text}), like the SQL
	// drivers; values already stored in that shape are left alone.
	if model == nil {
		return
	}
	for _, f := range model.Fields {
		if f == nil || f.FieldType != "multiline" {
			continue
		}
		if s, ok := d.Data[f.Identifier].(string); ok {
			d.Data[f.Identifier] = utility.ProcessMultilineField(map[string]interface{}{"html": s})
		}
	}
}

// storedDoc is the BSON shape of a document. It mirrors
// types.DefaultDocumentStructure field-for-field (same stored names) but keeps
// tenant_id as a plain string: types.ID implements document-level MarshalBSON
// for a single value, so a document with TenantID set cannot be encoded (or
// decoded) through types.DefaultDocumentStructure with the v2 driver. `_id`
// (the ObjectID) is not part of the identity and is left to MongoDB.
type storedDoc struct {
	Key               string                 `bson:"_key,omitempty"`
	ID                string                 `bson:"id,omitempty"`
	Type              string                 `bson:"type,omitempty"`
	Data              map[string]interface{} `bson:"data,omitempty"`
	Meta              *types.MetaField       `bson:"meta,omitempty"`
	ExpireAt          string                 `bson:"expire_at,omitempty"`
	TenantID          string                 `bson:"tenant_id,omitempty"`
	TenantModel       string                 `bson:"tenant_model,omitempty"`
	RelationDocID     string                 `bson:"relation_doc_id,omitempty"`
	LastRevisionDocID string                 `bson:"last_revision_doc_id,omitempty"`
}

func toStored(d *types.DefaultDocumentStructure) *storedDoc {
	return &storedDoc{Key: d.Key, ID: d.ID, Type: d.Type, Data: d.Data, Meta: d.Meta, ExpireAt: d.ExpireAt,
		TenantID: string(d.TenantID), TenantModel: d.TenantModel, RelationDocID: d.RelationDocID, LastRevisionDocID: d.LastRevisionDocID}
}

func (s *storedDoc) toDoc() *types.DefaultDocumentStructure {
	return &types.DefaultDocumentStructure{Key: s.Key, ID: s.ID, Type: s.Type, Data: s.Data, Meta: s.Meta, ExpireAt: s.ExpireAt,
		TenantID: types.ID(s.TenantID), TenantModel: s.TenantModel, RelationDocID: s.RelationDocID, LastRevisionDocID: s.LastRevisionDocID}
}
