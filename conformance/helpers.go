package conformance

import (
	"crypto/rand"
	"fmt"

	"github.com/tailor-platform/graphql"
)

func resolveArgs(args map[string]interface{}) *graphql.ResolveParams {
	return &graphql.ResolveParams{Args: args}
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case float32:
		return float64(n)
	case float64:
		return n
	}
	var f float64
	_, _ = fmt.Sscan(fmt.Sprint(v), &f)
	return f
}

// newUUID returns a random RFC 4122 v4 UUID (files.id is a uuid column).
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
