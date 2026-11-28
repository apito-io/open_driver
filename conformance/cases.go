package conformance

import (
	"context"
	"fmt"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/utility"
	"github.com/apito-io/types"
	"github.com/stretchr/testify/require"
)

func caseBootstrapIdempotent(t *testing.T, ctx context.Context, o *Opened) {
	p := &models.CommonSystemParams{ProjectID: o.ProjectID}
	require.NoError(t, o.Driver.InitProjectBase(ctx, p, nil), "first InitProjectBase")
	require.NoError(t, o.Driver.InitProjectBase(ctx, p, nil), "second InitProjectBase must be a no-op")
	require.NoError(t, o.Driver.EnsureFilesTable(ctx))
	require.NoError(t, o.Driver.EnsureUsersTable(ctx))
}

// Schema isolation: every project table lives in the project schema and none
// leaks into public (Postgres GENERAL_POSTGRES_ISOLATION=schema).
func caseSchemaIsolation(t *testing.T, ctx context.Context, o *Opened) {
	if o.Schema == "" {
		t.Skip("not a schema-isolated variant")
	}
	buildWorld(t, ctx, o)
	rows, err := o.Raw.QueryContext(ctx, `SELECT table_schema, table_name FROM information_schema.tables
WHERE table_name IN ('meta','files','users','note','notebook','tag') AND table_schema NOT IN ('pg_catalog','information_schema')`)
	require.NoError(t, err)
	defer rows.Close()
	seen := map[string]string{}
	for rows.Next() {
		var sch, tbl string
		require.NoError(t, rows.Scan(&sch, &tbl))
		if sch == o.Schema {
			seen[tbl] = sch
		} else if sch == "public" {
			t.Errorf("table %s leaked into public", tbl)
		}
	}
	for _, tbl := range []string{"meta", "files", "users", "note", "notebook", "tag"} {
		require.Contains(t, seen, tbl, "table %s missing from schema %s", tbl, o.Schema)
	}
}

func caseAddModelAndFields(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	exists, err := o.Driver.CheckTableOrCollectionExists(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: w.note, SystemCollectionName: "note"})
	require.NoError(t, err)
	require.True(t, exists, "note table/collection should exist")
	// A late field on a model that already has rows.
	w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "before"})
	late := field("priority", "text", "string", 9)
	w.note.Fields = append(w.note.Fields, late)
	_, err = o.Driver.AddFieldToModel(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: w.note, FieldInfo: late}, false, "")
	require.NoError(t, err)
	w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "after", "priority": "high"})
	got := w.query(t, ctx, o, w.note, map[string]interface{}{"priority": map[string]interface{}{"eq": "high"}})
	require.Len(t, got, 1)
}

func caseDocumentCRUD(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	id := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "Write tests", "done": false, "points": 3})

	p := w.param(o, w.note)
	p.DocumentID = id
	doc, err := o.Driver.GetSingleProjectDocument(ctx, p)
	require.NoError(t, err)
	require.NotNil(t, doc)
	require.Equal(t, "Write tests", doc.Data["title"])

	upd := &types.DefaultDocumentStructure{ID: id, Key: id, Type: "note",
		Data: map[string]interface{}{"title": "Write more tests", "done": true},
		Meta: &types.MetaField{UpdatedAt: utility.GetCurrentTime(), LastModifiedBy: &types.SystemUser{ID: "conformance"}, Status: "published"}}
	require.NoError(t, o.Driver.UpdateDocumentOfProject(ctx, p, upd, false))
	doc, err = o.Driver.GetSingleProjectDocument(ctx, p)
	require.NoError(t, err)
	require.Equal(t, "Write more tests", doc.Data["title"])
	require.EqualValues(t, 3, toFloat(doc.Data["points"]), "a partial update keeps other fields")

	require.NoError(t, o.Driver.DeleteDocumentFromProject(ctx, p))
	require.Empty(t, w.query(t, ctx, o, w.note, nil), "deleted document must not be listed")
}

// `ne` must keep rows where the column is NULL (the app never writes false
// for an untouched boolean).
func caseFilterNeKeepsNull(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	a := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "a"})
	b := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "b", "done": false})
	c := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "c", "done": true})
	got := ids(w.query(t, ctx, o, w.note, map[string]interface{}{"done": map[string]interface{}{"ne": true}}))
	require.True(t, got[a], "NULL row kept")
	require.True(t, got[b], "false row kept")
	require.False(t, got[c], "true row filtered out")
}

func caseCount(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	for i := 0; i < 3; i++ {
		w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": fmt.Sprintf("t%d", i)})
	}
	p := w.param(o, w.tag)
	p.ResolveParams = resolveArgs(map[string]interface{}{})
	n, err := o.Driver.CountMultiDocumentOfProject(ctx, p, false)
	require.NoError(t, err)
	require.Equal(t, 3, n)
}

func caseConnectRelations(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	nb := w.insert(t, ctx, o, w.notebook, map[string]interface{}{"name": "Work"})
	t1 := w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "urgent"})
	t2 := w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "later"})
	n := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "linked"})
	other := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "unlinked"})

	built, err := utility.ConnectDisconnectParamBuilder(w.project, n, map[string]interface{}{
		"notebook_id": nb,
		"tag_ids":     []interface{}{t1, t2},
	}, w.note)
	require.NoError(t, err)
	p := w.param(o, w.note)
	p.ConDisParam = built
	require.NoError(t, o.Driver.ConnectBuilder(ctx, p))

	// Filter notes by their notebook through the relation argument.
	q := w.param(o, w.note)
	q.ResolveParams = resolveArgs(map[string]interface{}{
		"relation": map[string]interface{}{"notebook": map[string]interface{}{"_id": map[string]interface{}{"eq": nb}}},
	})
	docs, err := o.Driver.QueryMultiDocumentOfProject(ctx, q)
	require.NoError(t, err)
	got := ids(docs)
	require.True(t, got[n], "linked note found through relation filter")
	require.False(t, got[other], "unlinked note excluded by relation filter")

	// has_many (pivot) side: notes tagged t2.
	q = w.param(o, w.note)
	q.ResolveParams = resolveArgs(map[string]interface{}{
		"relation": map[string]interface{}{"tag": map[string]interface{}{"_id": map[string]interface{}{"eq": t2}}},
	})
	docs, err = o.Driver.QueryMultiDocumentOfProject(ctx, q)
	require.NoError(t, err)
	got = ids(docs)
	require.True(t, got[n], "note found through many-to-many relation filter")
	require.False(t, got[other], "untagged note excluded by many-to-many relation filter")
}

func caseDeleteMany(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	a := w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "a"})
	b := w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "b"})
	c := w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "c"})
	p := w.param(o, w.tag)
	p.DocumentIDs = []string{a, b}
	require.NoError(t, o.Driver.DeleteDocumentsFromProject(ctx, p))
	left := ids(w.query(t, ctx, o, w.tag, nil))
	require.False(t, left[a], "a deleted")
	require.False(t, left[b], "b deleted")
	require.True(t, left[c], "c kept")
}

func caseRenameAndDropField(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "x", "body": "keep me"})

	// body → content
	renamed := field("content", "multiline", "string", 2)
	for i, f := range w.note.Fields {
		if f.Identifier == "body" {
			w.note.Fields[i] = renamed
		}
	}
	p := &models.CommonSystemParams{ProjectID: o.ProjectID, Model: w.note, FieldInfo: renamed}
	require.NoError(t, o.Driver.RenameField(ctx, "body", "", p))
	docs := w.query(t, ctx, o, w.note, nil)
	require.Len(t, docs, 1)
	content, _ := docs[0].Data["content"].(map[string]interface{}) // multiline returns rich text
	require.NotNil(t, content, "renamed multiline field returned")
	require.Equal(t, "keep me", content["markdown"], "data survives a field rename")
	require.NotContains(t, docs[0].Data, "body", "old field name is gone")

	// drop points
	var points *models.FieldInfo
	kept := w.note.Fields[:0]
	for _, f := range w.note.Fields {
		if f.Identifier == "points" {
			points = f
			continue
		}
		kept = append(kept, f)
	}
	w.note.Fields = kept
	require.NoError(t, o.Driver.DropField(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: w.note, FieldInfo: points}))
	w.insert(t, ctx, o, w.note, map[string]interface{}{"title": "after drop"})
}

func caseUniqueAndIndex(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	slug := field("slug", "text", "string", 7)
	slug.Validation = &models.Validation{Unique: true}
	slug.EnableIndexing = true
	w.tag.Fields = append(w.tag.Fields, slug)
	p := &models.CommonSystemParams{ProjectID: o.ProjectID, Model: w.tag, FieldInfo: slug}
	_, err := o.Driver.AddFieldToModel(ctx, p, false, "")
	require.NoError(t, err)
	require.NoError(t, o.Driver.CreateIndex(ctx, p, "name", ""))
	require.NoError(t, o.Driver.CreateIndex(ctx, p, "name", ""), "CreateIndex must be idempotent")

	w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "a", "slug": "same"})
	id := utility.NewID()
	_, err = o.Driver.AddDocumentToProject(ctx, w.param(o, w.tag), &types.DefaultDocumentStructure{
		ID: id, Key: id, Type: "tag", Data: map[string]interface{}{"name": "b", "slug": "same"},
		Meta: &types.MetaField{CreatedAt: utility.GetCurrentTime(), Status: "published"},
	})
	require.Error(t, err, "unique field must reject a duplicate value")
}

func caseRenameAndDropModel(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	w.insert(t, ctx, o, w.tag, map[string]interface{}{"name": "kept"})
	require.NoError(t, o.Driver.RenameModel(ctx, w.project, "tag", "label"))
	w.tag.Name = "label"
	require.Len(t, w.query(t, ctx, o, w.tag, nil), 1, "rows survive a model rename (incl. its pivot)")

	// The engine only drops models without connections (it refuses otherwise),
	// so drop a standalone model.
	lone := &models.ModelType{Name: "scratch", Fields: []*models.FieldInfo{field("v", "text", "string", 1)}}
	_, err := o.Driver.AddModel(ctx, w.project, lone)
	require.NoError(t, err)
	_, err = o.Driver.AddFieldToModel(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: lone, FieldInfo: lone.Fields[0]}, false, "")
	require.NoError(t, err)
	w.insert(t, ctx, o, lone, map[string]interface{}{"v": "x"})
	require.NoError(t, o.Driver.DropModel(ctx, w.project, "scratch"))
	exists, err := o.Driver.CheckTableOrCollectionExists(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: lone})
	require.NoError(t, err)
	require.False(t, exists, "dropped model's table is gone")
}

func caseFiles(t *testing.T, ctx context.Context, o *Opened) {
	require.NoError(t, o.Driver.InitProjectBase(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID}, nil))
	f, err := o.Driver.CreateProjectFile(ctx, &models.ProjectFile{
		ID: newUUID(), FileType: "image", FileName: "a.png", FileExtension: "png", ContentType: "image/png",
		Size: 1234, StorageKey: "k/a.png", CreatedAt: utility.GetCurrentTime(), UpdatedAt: utility.GetCurrentTime(),
	})
	require.NoError(t, err)
	got, err := o.Driver.GetProjectFile(ctx, f.ID)
	require.NoError(t, err)
	require.Equal(t, "a.png", got.FileName)
	total, err := o.Driver.SumProjectFilesSize(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1234, total)
	require.NoError(t, o.Driver.DeleteProjectFiles(ctx, []string{f.ID}))
	total, err = o.Driver.SumProjectFilesSize(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, total)
}

func caseAuthUsers(t *testing.T, ctx context.Context, o *Opened) {
	require.NoError(t, o.Driver.InitProjectBase(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID}, nil))
	u, err := o.Driver.CreateProjectAuthUser(ctx, &models.ProjectAuthUser{
		ID: utility.NewID(), Username: "ada", Email: "ada@example.com", Role: "member", Provider: "local", Status: "active",
	})
	require.NoError(t, err)
	got, err := o.Driver.GetProjectAuthUser(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, "ada@example.com", got.Email)
	byEmail, err := o.Driver.ListProjectAuthUsersByEmail(ctx, "", "ada@example.com")
	require.NoError(t, err)
	require.Len(t, byEmail, 1)
	got.Role = "admin"
	require.NoError(t, o.Driver.UpdateProjectAuthUser(ctx, got))
	roles, err := o.Driver.CountProjectAuthUsersByRole(ctx, "")
	require.NoError(t, err)
	require.Equal(t, 1, roles["admin"])
	require.NoError(t, o.Driver.DeleteProjectAuthUser(ctx, u.ID))
	gone, err := o.Driver.GetProjectAuthUser(ctx, u.ID)
	require.True(t, err != nil || gone == nil, "deleted user is gone")
}

// Field names that are reserved words on MySQL/PostgreSQL must work end to end.
func caseReservedWordFields(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	m := &models.ModelType{Name: "shelf", Fields: []*models.FieldInfo{
		field("read", "boolean", "bool", 1),
		field("order", "number", "int", 2),
		field("key", "text", "string", 3),
	}}
	_, err := o.Driver.AddModel(ctx, w.project, m)
	require.NoError(t, err)
	for _, f := range m.Fields {
		_, err := o.Driver.AddFieldToModel(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: m, FieldInfo: f}, false, "")
		require.NoError(t, err, "add field %s", f.Identifier)
	}
	w.project.Schema.Models = append(w.project.Schema.Models, m)
	id := w.insert(t, ctx, o, m, map[string]interface{}{"read": true, "order": 3, "key": "k1"})
	w.insert(t, ctx, o, m, map[string]interface{}{"read": false, "order": 1, "key": "k2"})
	got := w.query(t, ctx, o, m, map[string]interface{}{"key": map[string]interface{}{"eq": "k1"}})
	require.Len(t, got, 1)
	require.Equal(t, id, got[0].ID)
	require.EqualValues(t, 3, toFloat(got[0].Data["order"]))
}

// Relation DDL can run more than once for the same column (both sides of a
// relation, repeated publishes). It must be a no-op the second time: on
// PostgreSQL an error would abort the whole DDL transaction.
func caseRelationFKAlreadyPresent(t *testing.T, ctx context.Context, o *Opened) {
	require.NoError(t, o.Driver.InitProjectBase(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID}, nil))
	project := &models.Project{ID: o.ProjectID}
	author := &models.ModelType{Name: "author", HasConnections: true, Fields: []*models.FieldInfo{field("name", "text", "string", 1)}}
	book := &models.ModelType{Name: "book", HasConnections: true, Fields: []*models.FieldInfo{
		field("title", "text", "string", 1),
	}}
	book.Connections = []*models.ConnectionType{{Model: "author", Relation: "has_one", Type: "forward"}}
	author.Connections = []*models.ConnectionType{{Model: "book", Relation: "has_many", Type: "backward"}}
	for _, m := range []*models.ModelType{author, book} {
		_, err := o.Driver.AddModel(ctx, project, m)
		require.NoError(t, err)
		for _, f := range m.Fields {
			_, err := o.Driver.AddFieldToModel(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: m, FieldInfo: f}, false, "")
			require.NoError(t, err)
		}
	}
	if project.Schema == nil {
		project.Schema = &models.ProjectSchema{Models: []*models.ModelType{author, book}}
	}
	require.NoError(t, o.Driver.EnsureRelationArtifactsFromSchema(ctx, project.Schema.Models))
	// Same relation from each side, again, as a publish does.
	fwd := &models.ConnectionType{Model: "book", Relation: "has_one", Type: "forward"}
	bwd := &models.ConnectionType{Model: "author", Relation: "has_many", Type: "backward"}
	require.NoError(t, o.Driver.AddRelationFields(ctx, fwd, bwd), "repeat relation DDL is a no-op")
	require.NoError(t, o.Driver.EnsureRelationArtifactsFromSchema(ctx, project.Schema.Models), "second pass is a no-op")
}

// Aggregate sum with a where filter and a relation filter (the ledger
// pattern UDB apps use).
func caseAggregateSum(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	nb := w.insert(t, ctx, o, w.notebook, map[string]interface{}{"name": "Work"})
	other := w.insert(t, ctx, o, w.notebook, map[string]interface{}{"name": "Home"})
	mk := func(title string, points int, done bool, notebook string) {
		id := w.insert(t, ctx, o, w.note, map[string]interface{}{"title": title, "points": points, "done": done})
		built, err := utility.ConnectDisconnectParamBuilder(w.project, id, map[string]interface{}{"notebook_id": notebook}, w.note)
		require.NoError(t, err)
		p := w.param(o, w.note)
		p.ConDisParam = built
		require.NoError(t, o.Driver.ConnectBuilder(ctx, p))
	}
	mk("a", 5, true, nb)
	mk("b", 7, true, nb)
	mk("c", 100, false, nb)
	mk("d", 11, true, other)

	sel := ast.SelectionSet{&ast.Field{Name: "aggregate", SelectionSet: ast.SelectionSet{&ast.Field{Name: "points"}}}}
	p := w.param(o, w.note)
	p.IsAggregateQuery = true
	p.QuerySelectionSets = &sel
	p.ResolveParams = resolveArgs(map[string]interface{}{
		"where":    map[string]interface{}{"done": map[string]interface{}{"eq": true}},
		"relation": map[string]interface{}{"notebook": map[string]interface{}{"_id": map[string]interface{}{"eq": nb}}},
	})
	got, err := o.Driver.AggregateDocOfProject(ctx, p)
	require.NoError(t, err)
	m, ok := got.(map[string]interface{})
	require.True(t, ok, "aggregate result is a map, got %T", got)
	require.InDelta(t, 12, toFloat(m["points"]), 0.001, "5+7 (done, in Work)")
}

// A project user with "own" update permission cannot change someone else's
// document; the row stays untouched.
func caseOwnDocumentUpdateGuard(t *testing.T, ctx context.Context, o *Opened) {
	w := buildWorld(t, ctx, o)
	post := &models.ModelType{Name: "post", Fields: []*models.FieldInfo{
		field("title", "text", "string", 1), field("owner_id", "text", "string", 2),
	}}
	_, err := o.Driver.AddModel(ctx, w.project, post)
	require.NoError(t, err)
	for _, f := range post.Fields {
		_, err := o.Driver.AddFieldToModel(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID, Model: post, FieldInfo: f}, false, "")
		require.NoError(t, err)
	}
	w.project.Schema.Models = append(w.project.Schema.Models, post)
	id := w.insert(t, ctx, o, post, map[string]interface{}{"title": "original", "owner_id": "owner-a"})

	p := &models.CommonSystemParams{
		ProjectID: o.ProjectID, Model: post, UserID: "owner-b", DocumentID: id,
		Role: &models.Role{IsProjectUser: true, APIPermissions: map[string]*models.APIPermission{"post": {Update: "own"}}},
	}
	_ = o.Driver.UpdateDocumentOfProject(ctx, p, &types.DefaultDocumentStructure{ID: id, Key: id, Type: "post",
		Data: map[string]interface{}{"title": "attacker-write"},
		Meta: &types.MetaField{UpdatedAt: utility.GetCurrentTime(), LastModifiedBy: &types.SystemUser{ID: "owner-b"}}}, false)

	read := w.param(o, post)
	read.DocumentID = id
	doc, err := o.Driver.GetSingleProjectDocument(ctx, read)
	require.NoError(t, err)
	require.Equal(t, "original", doc.Data["title"], "own-permission guard must block the write")
}
