package conformance

import (
	"context"
	"testing"
)

// Case is one behaviour every project driver must have.
type Case struct {
	Name string
	Run  func(t *testing.T, ctx context.Context, o *Opened)
}

// Cases is the ordered conformance list.
func Cases() []Case {
	return []Case{
		{"bootstrap/idempotent", caseBootstrapIdempotent},
		{"bootstrap/schema-isolation", caseSchemaIsolation},
		{"model/add-fields", caseAddModelAndFields},
		{"document/crud", caseDocumentCRUD},
		{"document/filter-ne-keeps-null", caseFilterNeKeepsNull},
		{"document/count", caseCount},
		{"document/delete-many", caseDeleteMany},
		{"relation/connect-has-one-and-has-many", caseConnectRelations},
		{"relation/fk-column-already-present", caseRelationFKAlreadyPresent},
		{"document/aggregate-sum-with-where-and-relation", caseAggregateSum},
		{"document/own-update-guard", caseOwnDocumentUpdateGuard},
		{"field/rename-and-drop", caseRenameAndDropField},
		{"field/unique-and-index-idempotent", caseUniqueAndIndex},
		{"model/rename-and-drop", caseRenameAndDropModel},
		{"field/reserved-word-names", caseReservedWordFields},
		{"files/crud", caseFiles},
		{"auth-users/crud", caseAuthUsers},
	}
}

// Run executes every case against fresh databases from f.
func Run(t *testing.T, f Factory) {
	t.Helper()
	if f.Skip != "" {
		t.Skip(f.Skip)
	}
	for _, c := range Cases() {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			if reason, ok := f.KnownGaps[c.Name]; ok {
				t.Skip("known gap: " + reason)
			}
			o := f.Open(t)
			// The engine always carries the project id on the request context.
			ctx := context.WithValue(context.Background(), "project_id", o.ProjectID) //nolint:staticcheck // engine uses the string key
			c.Run(t, ctx, o)
		})
	}
}
