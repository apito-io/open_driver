package sqlcommon

import (
	"fmt"
	"strings"
	"time"
)

// Date fields (FieldType "date") are stored as text. Clients have written them in more than one
// shape over the years: UTC ("2026-12-27T04:00:00Z"), with an offset ("2026-12-27T10:00:00+06:00")
// and date-only ("2026-12-27"). A plain text comparison orders those wrongly as soon as two shapes
// meet (a row stored in UTC drops out of a +06:00 day range, sorting interleaves wrongly).
//
// DateCompare is the one place that decides how a DATE field is compared and sorted, for every SQL
// builder (sqldriver and the D1 sqlquery builder):
//
//   - SQLite-like engines compare instants: julianday() on both sides. A stored value SQLite cannot
//     parse (julianday() is NULL) falls back to the old text comparison, so a row that matched before
//     still matches.
//   - Other engines (PostgreSQL, MySQL, MariaDB) store DATE natively and compare correctly already;
//     their SQL stays a plain comparison.
//
// A date-only bound means the whole UTC day: gte/between-from start at 00:00:00.000, lte/between-to
// end at 23:59:59.999, gt/after start after the day, lt/before stop before it, eq matches any instant
// in it (or the exact stored text).
type DateCompare struct {
	// Instant compares parsed instants (SQLite-like engines). False keeps plain comparisons.
	Instant bool
}

// DateCompareFor returns the date comparison for a project driver engine.
func DateCompareFor(engine string) DateCompare {
	return DateCompare{Instant: EngineIsSQLiteLike(engine)}
}

// SQLiteDateCompare is the comparison for builders that only ever run on SQLite semantics (D1).
var SQLiteDateCompare = DateCompare{Instant: true}

// DateInstantLayout is the canonical UTC text for an instant bound passed to SQLite.
const DateInstantLayout = "2006-01-02T15:04:05.000Z"

var dateValueLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999Z0700",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999 -0700",
	"2006-01-02 15:04:05.999999999 -0700 MST",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04",
	"2006-01-02 15:04",
}

// ParseDateValue reads a date field value or filter bound. A date-only value returns its whole UTC
// day (start .. end, end = start + 1 day - 1 ms); any other value returns start == end. Values
// without a zone are read as UTC, as SQLite reads them.
func ParseDateValue(v interface{}) (start, end time.Time, dateOnly bool, ok bool) {
	switch t := v.(type) {
	case time.Time:
		return t.UTC(), t.UTC(), false, !t.IsZero()
	case *time.Time:
		if t == nil {
			return time.Time{}, time.Time{}, false, false
		}
		return ParseDateValue(*t)
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}, time.Time{}, false, false
		}
		if d, err := time.Parse("2006-01-02", s); err == nil {
			d = d.UTC()
			return d, d.Add(24*time.Hour - time.Millisecond), true, true
		}
		s = dedupeGoTimeOffset(s)
		for _, layout := range dateValueLayouts {
			if p, err := time.Parse(layout, s); err == nil {
				return p.UTC(), p.UTC(), false, true
			}
		}
	}
	return time.Time{}, time.Time{}, false, false
}

// dedupeGoTimeOffset drops the repeated zone of legacy time.Time.String() text
// ("2026-05-27 11:28:01 +0600 +0600" → "2026-05-27 11:28:01 +0600").
func dedupeGoTimeOffset(s string) string {
	parts := strings.Fields(s)
	if len(parts) >= 3 && parts[len(parts)-1] == parts[len(parts)-2] {
		return strings.Join(parts[:len(parts)-1], " ")
	}
	return s
}

func formatInstant(t time.Time) string { return t.UTC().Format(DateInstantLayout) }

// DateFilterOps lists the comparators Predicate understands (GraphQL date filters use
// eq, ne, before, after, between; the numeric names are accepted too).
func IsDateFilterOp(op string) bool {
	switch op {
	case "eq", "ne", "lt", "lte", "gt", "gte", "gtr", "before", "after":
		return true
	}
	return false
}

// Predicate builds `column <op> bound` for a DATE field. ok is false for an op it does not handle.
func (d DateCompare) Predicate(column, op string, bound interface{}) (sql string, args []interface{}, ok bool) {
	if !IsDateFilterOp(op) {
		return "", nil, false
	}
	start, end, dateOnly, parsed := ParseDateValue(bound)
	if !d.Instant || !parsed {
		return plainDatePredicate(column, op, bound), []interface{}{bound}, true
	}
	jd := "julianday(" + column + ")"
	switch op {
	case "eq", "ne":
		var eq string
		if dateOnly {
			eq = fmt.Sprintf("(%s = ? OR COALESCE(%s BETWEEN julianday(?) AND julianday(?), 0))", column, jd)
			args = []interface{}{bound, formatInstant(start), formatInstant(end)}
		} else {
			eq = fmt.Sprintf("(%s = ? OR COALESCE(%s = julianday(?), 0))", column, jd)
			args = []interface{}{bound, formatInstant(start)}
		}
		if op == "ne" {
			return fmt.Sprintf("(%s IS NULL OR NOT %s)", column, eq), args, true
		}
		return eq, args, true
	}
	sqlOp, edge := ">=", start
	switch op {
	case "lt", "before":
		sqlOp, edge = "<", start
	case "lte":
		sqlOp, edge = "<=", end
	case "gt", "after":
		sqlOp, edge = ">", end
	}
	return fmt.Sprintf("(CASE WHEN %s IS NULL THEN %s %s ? ELSE %s %s julianday(?) END)", jd, column, sqlOp, jd, sqlOp),
		[]interface{}{bound, formatInstant(edge)}, true
}

// Between builds `column BETWEEN lo AND hi` (both inclusive) for a DATE field.
func (d DateCompare) Between(column string, lo, hi interface{}) (string, []interface{}) {
	loStart, _, _, okLo := ParseDateValue(lo)
	_, hiEnd, _, okHi := ParseDateValue(hi)
	if !d.Instant || !okLo || !okHi {
		return fmt.Sprintf("(%s >= ? AND %s <= ?)", column, column), []interface{}{lo, hi}
	}
	jd := "julianday(" + column + ")"
	return fmt.Sprintf("(CASE WHEN %s IS NULL THEN (%s >= ? AND %s <= ?) ELSE %s BETWEEN julianday(?) AND julianday(?) END)",
			jd, column, column, jd),
		[]interface{}{lo, hi, formatInstant(loStart), formatInstant(hiEnd)}
}

// OrderExpr is the ORDER BY expression for a DATE column: instants on SQLite-like engines
// (unparseable text sorts after every parsed instant), the column itself elsewhere.
func (d DateCompare) OrderExpr(column string) string {
	if !d.Instant {
		return column
	}
	return "COALESCE(julianday(" + column + "), " + column + ")"
}

func plainDatePredicate(column, op string, bound interface{}) string {
	switch op {
	case "eq":
		return column + " = ?"
	case "ne":
		return "(" + column + " IS NULL OR " + column + " != ?)"
	case "lt", "before":
		return column + " < ?"
	case "lte":
		return column + " <= ?"
	case "gt", "after":
		return column + " > ?"
	default: // gte, gtr
		return column + " >= ?"
	}
}
