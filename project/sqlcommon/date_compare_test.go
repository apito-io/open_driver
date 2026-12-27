package sqlcommon_test

import (
	"database/sql"
	"sort"
	"testing"

	"github.com/apito-io/open_driver/project/sqlcommon"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun/driver/sqliteshim"
)

// Rows as clients have written them: UTC, +06:00 offset, date-only, legacy Go time.String().
var dateRows = map[string]string{
	"utc_morning":   "2026-12-27T04:00:00Z",            // 10:00 Dhaka, 27 Dec
	"dhaka_morning": "2026-12-27T10:30:00+06:00",       // 04:30 UTC, 27 Dec
	"utc_late":      "2026-12-26T19:00:00Z",            // 01:00 Dhaka, 27 Dec (26 Dec in UTC)
	"dhaka_prev":    "2026-12-26T23:59:59+06:00",       // 26 Dec Dhaka
	"date_only":     "2026-12-27",                      // 00:00 UTC = 06:00 Dhaka, 27 Dec
	"next_day":      "2026-12-28T00:00:00+06:00",       // 28 Dec Dhaka
	"legacy_go":     "2026-12-27 11:28:01 +0600 +0600", // unparseable by SQLite: text fallback
}

func openDateDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqliteshim.ShimName, "file::memory:?cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`DROP TABLE IF EXISTS x; CREATE TABLE x (id TEXT PRIMARY KEY, date DATE)`)
	require.NoError(t, err)
	for id, v := range dateRows {
		_, err = db.Exec(`INSERT INTO x (id, date) VALUES (?, ?)`, id, v)
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO x (id, date) VALUES ('no_date', NULL)`)
	require.NoError(t, err)
	return db
}

func ids(t *testing.T, db *sql.DB, where string, args []interface{}) []string {
	t.Helper()
	rows, err := db.Query(`SELECT id FROM x WHERE `+where, args...)
	require.NoError(t, err, where)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func TestDateBetweenDhakaDayMatchesEveryStoredShape(t *testing.T) {
	db := openDateDB(t)
	// What the apps send today for "27 Dec" in Dhaka.
	pred, args := sqlcommon.SQLiteDateCompare.Between("x.date", "2026-12-27T00:00:00+06:00", "2026-12-27T23:59:59+06:00")
	require.Equal(t, []string{"date_only", "dhaka_morning", "utc_late", "utc_morning"}, ids(t, db, pred, args))

	// The same range sent in UTC gives the same parsed rows. The legacy text SQLite cannot parse keeps
	// the old text comparison, so it matches exactly when it matched before.
	pred, args = sqlcommon.SQLiteDateCompare.Between("x.date", "2026-12-26T18:00:00Z", "2026-12-27T17:59:59Z")
	require.Equal(t, []string{"date_only", "dhaka_morning", "legacy_go", "utc_late", "utc_morning"}, ids(t, db, pred, args))
	plain, plainArgs := sqlcommon.DateCompare{}.Between("x.date", "2026-12-26T18:00:00Z", "2026-12-27T17:59:59Z")
	require.Contains(t, ids(t, db, plain, plainArgs), "legacy_go")
}

func TestDateBetweenPlainTextWasWrong(t *testing.T) {
	db := openDateDB(t)
	// The old text comparison: misses the UTC rows and the date-only row of the same day.
	pred, args := sqlcommon.DateCompare{}.Between("x.date", "2026-12-27T00:00:00+06:00", "2026-12-27T23:59:59+06:00")
	require.Equal(t, []string{"dhaka_morning", "utc_morning"}, ids(t, db, pred, args))
}

func TestDateBetweenDateOnlyBoundsCoverWholeDays(t *testing.T) {
	db := openDateDB(t)
	pred, args := sqlcommon.SQLiteDateCompare.Between("x.date", "2026-12-27", "2026-12-27")
	// 27 Dec 00:00:00.000Z .. 23:59:59.999Z
	require.Equal(t, []string{"date_only", "dhaka_morning", "next_day", "utc_morning"}, ids(t, db, pred, args))
}

func TestDateComparisonsAfterBefore(t *testing.T) {
	db := openDateDB(t)
	cases := []struct {
		op    string
		bound string
		want  []string
	}{
		{"after", "2026-12-27T09:59:59+06:00", []string{"dhaka_morning", "next_day", "utc_morning"}},
		{"gt", "2026-12-27T09:59:59+06:00", []string{"dhaka_morning", "next_day", "utc_morning"}},
		{"gte", "2026-12-27T10:00:00+06:00", []string{"dhaka_morning", "next_day", "utc_morning"}},
		{"before", "2026-12-27T00:00:00+06:00", []string{"dhaka_prev", "legacy_go"}}, // legacy: text, as before
		{"lt", "2026-12-26T18:00:00Z", []string{"dhaka_prev"}},
		{"lte", "2026-12-26", []string{"dhaka_prev", "utc_late"}},
		{"eq", "2026-12-27T10:00:00+06:00", []string{"utc_morning"}},
		{"eq", "2026-12-27", []string{"date_only", "dhaka_morning", "next_day", "utc_morning"}},
		{"eq", "2026-12-27 11:28:01 +0600 +0600", []string{"legacy_go"}},
		{"ne", "2026-12-27T04:00:00Z", []string{"date_only", "dhaka_morning", "dhaka_prev", "legacy_go", "next_day", "no_date", "utc_late"}},
	}
	for _, tc := range cases {
		pred, args, ok := sqlcommon.SQLiteDateCompare.Predicate("x.date", tc.op, tc.bound)
		require.True(t, ok, tc.op)
		require.Equal(t, tc.want, ids(t, db, pred, args), "%s %s", tc.op, tc.bound)
	}
}

func TestDateUnknownOpAndPlainEngines(t *testing.T) {
	_, _, ok := sqlcommon.SQLiteDateCompare.Predicate("x.date", "contains", "2026")
	require.False(t, ok)

	pred, args, ok := sqlcommon.DateCompareFor("postgresql").Predicate("x.date", "after", "2026-12-27")
	require.True(t, ok)
	require.Equal(t, "x.date > ?", pred)
	require.Equal(t, []interface{}{"2026-12-27"}, args)

	require.True(t, sqlcommon.DateCompareFor("sqlite").Instant)
	require.Equal(t, "x.date", sqlcommon.DateCompareFor("mysql").OrderExpr("x.date"))
}

func TestDateOrderByInstant(t *testing.T) {
	db := openDateDB(t)
	rows, err := db.Query(`SELECT id FROM x WHERE date IS NOT NULL ORDER BY ` + sqlcommon.SQLiteDateCompare.OrderExpr("x.date") + ` ASC`)
	require.NoError(t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		got = append(got, id)
	}
	require.Equal(t, []string{"dhaka_prev", "utc_late", "date_only", "utc_morning", "dhaka_morning", "next_day", "legacy_go"}, got)
}

func TestParseDateValue(t *testing.T) {
	s, e, dateOnly, ok := sqlcommon.ParseDateValue("2026-12-27")
	require.True(t, ok)
	require.True(t, dateOnly)
	require.Equal(t, "2026-12-27T00:00:00Z", s.Format("2006-01-02T15:04:05Z07:00"))
	require.Equal(t, "2026-12-27T23:59:59.999Z", e.Format(sqlcommon.DateInstantLayout))

	s, _, _, ok = sqlcommon.ParseDateValue("2026-12-27 11:28:01 +0600 +0600")
	require.True(t, ok)
	require.Equal(t, "2026-12-27T05:28:01.000Z", s.Format(sqlcommon.DateInstantLayout))

	_, _, _, ok = sqlcommon.ParseDateValue("not a date")
	require.False(t, ok)
}
