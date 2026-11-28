package sqlite

import (
	"net/url"
	"testing"
)

// memDSN returns an in-memory SQLite DSN private to this test. A plain
// "file::memory:?cache=shared" is one database shared by every test in the
// package, so tests that create the same tables or seed the same rows collide.
// The name is per test, and cache=shared keeps it one database across the
// pool's connections within that test.
func memDSN(t *testing.T) string {
	t.Helper()
	return "file:" + url.PathEscape(t.Name()) + "?mode=memory&cache=shared"
}
