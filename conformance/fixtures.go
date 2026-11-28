package conformance

import (
	"context"
	"testing"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/utility"
	"github.com/apito-io/types"
	"github.com/tailor-platform/graphql"
)

// world is the starter-demo shape (notebook ⇄ note ⇄ tag) built only through
// driver methods, the same calls the engine makes on project create and
// schema publish.
type world struct {
	project             *models.Project
	notebook, note, tag *models.ModelType
}

func field(id, fieldType, inputType string, serial uint32) *models.FieldInfo {
	return &models.FieldInfo{Identifier: id, Label: id, FieldType: fieldType, InputType: inputType, Serial: serial}
}

func newWorldModels() (notebook, note, tag *models.ModelType) {
	notebook = &models.ModelType{Name: "notebook", HasConnections: true, Fields: []*models.FieldInfo{
		field("name", _const.TextField, _const.StringInput, 1),
	}}
	note = &models.ModelType{Name: "note", HasConnections: true, Fields: []*models.FieldInfo{
		field("title", _const.TextField, _const.StringInput, 1),
		field("body", _const.MultilineField, _const.StringInput, 2),
		field("done", _const.BooleanField, _const.BoolInput, 3),
		field("points", _const.NumberField, _const.IntInput, 4),
	}}
	tag = &models.ModelType{Name: "tag", HasConnections: true, Fields: []*models.FieldInfo{
		field("name", _const.TextField, _const.StringInput, 1),
	}}
	notebook.Connections = []*models.ConnectionType{{Model: "note", Relation: "has_many", Type: "forward"}}
	note.Connections = []*models.ConnectionType{
		{Model: "notebook", Relation: "has_one", Type: "backward"},
		{Model: "tag", Relation: "has_many", Type: "forward"},
	}
	tag.Connections = []*models.ConnectionType{{Model: "note", Relation: "has_many", Type: "backward"}}
	return
}

// buildWorld runs InitProjectBase, AddModel, AddFieldToModel and
// EnsureRelationArtifactsFromSchema, failing the test on any error.
func buildWorld(t *testing.T, ctx context.Context, o *Opened) *world {
	t.Helper()
	d := o.Driver
	must(t, d.InitProjectBase(ctx, &models.CommonSystemParams{ProjectID: o.ProjectID}, nil), "InitProjectBase")
	w := &world{project: &models.Project{ID: o.ProjectID}}
	w.notebook, w.note, w.tag = newWorldModels()
	for _, m := range []*models.ModelType{w.notebook, w.note, w.tag} {
		if _, err := d.AddModel(ctx, w.project, m); err != nil {
			t.Fatalf("AddModel %s: %v", m.Name, err)
		}
		for _, f := range m.Fields {
			p := &models.CommonSystemParams{ProjectID: o.ProjectID, Model: m, FieldInfo: f}
			if _, err := d.AddFieldToModel(ctx, p, false, ""); err != nil {
				t.Fatalf("AddFieldToModel %s.%s: %v", m.Name, f.Identifier, err)
			}
		}
	}
	if w.project.Schema == nil {
		w.project.Schema = &models.ProjectSchema{Models: []*models.ModelType{w.notebook, w.note, w.tag}}
	}
	must(t, d.EnsureRelationArtifactsFromSchema(ctx, w.project.Schema.Models), "EnsureRelationArtifactsFromSchema")
	return w
}

func (w *world) models() []*models.ModelType { return w.project.Schema.Models }

func (w *world) param(o *Opened, m *models.ModelType) *models.CommonSystemParams {
	return &models.CommonSystemParams{ProjectID: o.ProjectID, Model: m, ProjectSchemaModels: w.models()}
}

func (w *world) insert(t *testing.T, ctx context.Context, o *Opened, m *models.ModelType, data map[string]interface{}) string {
	t.Helper()
	id := utility.NewID()
	now := utility.GetCurrentTime()
	doc := &types.DefaultDocumentStructure{
		Key: id, ID: id, Type: m.Name, Data: data,
		Meta: &types.MetaField{
			CreatedAt: now, UpdatedAt: now, Status: "published",
			CreatedBy: &types.SystemUser{ID: "conformance"}, LastModifiedBy: &types.SystemUser{ID: "conformance"},
		},
	}
	got, err := o.Driver.AddDocumentToProject(ctx, w.param(o, m), doc)
	if err != nil {
		t.Fatalf("AddDocumentToProject %s: %v", m.Name, err)
	}
	// Like the engine, take the id the driver stored (a driver may assign its own).
	if nd, ok := got.(*types.DefaultDocumentStructure); ok && nd != nil && nd.ID != "" {
		return nd.ID
	}
	if doc.ID != "" {
		return doc.ID
	}
	return id
}

func (w *world) query(t *testing.T, ctx context.Context, o *Opened, m *models.ModelType, where map[string]interface{}) []*types.DefaultDocumentStructure {
	t.Helper()
	p := w.param(o, m)
	args := map[string]interface{}{}
	if where != nil {
		args["where"] = where
	}
	p.ResolveParams = &graphql.ResolveParams{Args: args}
	docs, err := o.Driver.QueryMultiDocumentOfProject(ctx, p)
	if err != nil {
		t.Fatalf("QueryMultiDocumentOfProject %s: %v", m.Name, err)
	}
	return docs
}

func must(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func ids(docs []*types.DefaultDocumentStructure) map[string]bool {
	out := map[string]bool{}
	for _, d := range docs {
		out[d.ID] = true
	}
	return out
}
