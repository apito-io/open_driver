package sqldriver

import (
	"database/sql"
	"time"
)

// normalizeScannedRow turns driver-specific scan types into plain Go values.
// bun scans MySQL/MariaDB TEXT/nullable columns into sql.Null* and some
// drivers return []byte for text; SQLite already yields plain values. The
// document transformation expects strings, numbers, bools and nil.
func normalizeScannedRow(row map[string]interface{}) {
	for k, v := range row {
		row[k] = normalizeScannedValue(v)
	}
}

func normalizeScannedValue(v interface{}) interface{} {
	switch x := v.(type) {
	case sql.NullString:
		if !x.Valid {
			return nil
		}
		return x.String
	case sql.NullInt64:
		if !x.Valid {
			return nil
		}
		return x.Int64
	case sql.NullInt32:
		if !x.Valid {
			return nil
		}
		return int64(x.Int32)
	case sql.NullInt16:
		if !x.Valid {
			return nil
		}
		return int64(x.Int16)
	case sql.NullFloat64:
		if !x.Valid {
			return nil
		}
		return x.Float64
	case sql.NullBool:
		if !x.Valid {
			return nil
		}
		return x.Bool
	case sql.NullTime:
		if !x.Valid {
			return nil
		}
		return x.Time.UTC().Format(time.RFC3339)
	case sql.NullByte:
		if !x.Valid {
			return nil
		}
		return int64(x.Byte)
	case *sql.NullString, *sql.NullInt64, *sql.NullFloat64, *sql.NullBool, *sql.NullTime:
		if x == nil {
			return nil
		}
	}
	return v
}
