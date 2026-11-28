package mongo

import (
	"testing"

	"github.com/apito-io/types"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestTypesIDCodec(t *testing.T) {
	reg := apitoBSONRegistry()
	marshal := func(v interface{}) []byte {
		buf := &bytesBuf{}
		enc := bson.NewEncoder(bson.NewDocumentWriter(buf))
		enc.SetRegistry(reg)
		require.NoError(t, enc.Encode(v))
		return buf.b
	}
	type row struct {
		X types.ID `bson:"_id,omitempty"`
		T types.ID `bson:"tenant_id,omitempty"`
	}
	hex := bson.NewObjectID().Hex()
	raw := marshal(row{X: types.ID(hex), T: "01KTENANTULID"})
	var m bson.M
	require.NoError(t, bson.Unmarshal(raw, &m))
	_, isOID := m["_id"].(bson.ObjectID)
	require.True(t, isOID, "hex ids are stored as ObjectID")
	require.Equal(t, "01KTENANTULID", m["tenant_id"], "non-hex ids are stored as strings")

	var back row
	dec := bson.NewDecoder(bson.NewDocumentReader(bytesReader(raw)))
	dec.SetRegistry(reg)
	require.NoError(t, dec.Decode(&back))
	require.Equal(t, types.ID(hex), back.X)
	require.Equal(t, types.ID("01KTENANTULID"), back.T)
}
