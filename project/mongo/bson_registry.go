package mongo

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/apito-io/types"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// types.ID (used for document _id and tenant_id) implements the document-level
// bson.Marshaler for what is a single value, so the v2 driver cannot encode a
// document that sets it, nor decode an ObjectID into it. These codecs give
// types.ID value semantics; registered type codecs win over the type's own
// methods. Encoding writes an ObjectID when the id is ObjectID hex (the
// historical stored form) and a string otherwise; decoding accepts ObjectID,
// string and null.
var (
	registryOnce sync.Once
	registry     *bson.Registry
)

func apitoBSONRegistry() *bson.Registry {
	registryOnce.Do(func() {
		r := bson.NewRegistry()
		t := reflect.TypeOf(types.ID(""))
		r.RegisterTypeEncoder(t, bson.ValueEncoderFunc(encodeTypesID))
		r.RegisterTypeDecoder(t, bson.ValueDecoderFunc(decodeTypesID))
		registry = r
	})
	return registry
}

func encodeTypesID(_ bson.EncodeContext, vw bson.ValueWriter, v reflect.Value) error {
	s := v.String()
	if oid, err := bson.ObjectIDFromHex(s); err == nil {
		return vw.WriteObjectID(oid)
	}
	return vw.WriteString(s)
}

func decodeTypesID(_ bson.DecodeContext, vr bson.ValueReader, v reflect.Value) error {
	switch vr.Type() {
	case bson.TypeObjectID:
		oid, err := vr.ReadObjectID()
		if err != nil {
			return err
		}
		v.SetString(oid.Hex())
	case bson.TypeString:
		s, err := vr.ReadString()
		if err != nil {
			return err
		}
		v.SetString(s)
	case bson.TypeNull:
		if err := vr.ReadNull(); err != nil {
			return err
		}
		v.SetString("")
	case bson.TypeUndefined:
		if err := vr.ReadUndefined(); err != nil {
			return err
		}
		v.SetString("")
	default:
		return fmt.Errorf("cannot decode BSON %v into types.ID", vr.Type())
	}
	return nil
}

// ApitoBSONRegistry is the registry with the types.ID codecs, for other MongoDB
// clients (system driver) that store the same types.
func ApitoBSONRegistry() *bson.Registry { return apitoBSONRegistry() }
