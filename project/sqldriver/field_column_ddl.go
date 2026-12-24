package sqldriver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	_const "github.com/apito-io/engine/const"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/utility"
)

// fieldSQLDataType maps Apito field metadata to a portable SQL column type for ALTER TABLE ... ADD.
func fieldSQLDataType(f *models.FieldInfo) (string, error) {
	if f == nil {
		return "", errors.New("nil FieldInfo")
	}
	switch f.FieldType {
	case _const.TextField:
		return "TEXT", nil
	case _const.MultilineField:
		return "TEXT", nil
	case _const.DateField:
		return "DATE", nil
	case _const.BooleanField:
		return "BOOLEAN", nil
	case _const.MediaField:
		if f.Validation != nil && f.Validation.IsGallery {
			return "JSON", nil
		}
		return "JSON", nil
	case _const.NumberField:
		switch f.InputType {
		case "int":
			return "INTEGER", nil
		case "double":
			return "NUMERIC", nil
		default:
			return "", fmt.Errorf("unsupported number input_type %q for SQL column", f.InputType)
		}
	case _const.ListField:
		if f.Validation != nil && len(f.Validation.FixedListElements) > 0 && !f.Validation.IsMultiChoice {
			return "TEXT", nil
		}
		return "JSON", nil
	case _const.RepeatedField, _const.ObjectField:
		return "JSON", nil
	default:
		return "", fmt.Errorf("unsupported FieldType %q for SQL column", f.FieldType)
	}
}

// fieldSQLValidations returns column constraints for ADD COLUMN. A required
// column gets NOT NULL with a default that is valid for its SQL type; types
// without a portable default (DATE, JSON) stay nullable and the API enforces
// required. Never emits a Go zero value such as "<nil>" into DDL.
func fieldSQLValidations(f *models.FieldInfo, datatype string) []string {
	if f == nil || f.Validation == nil {
		return nil
	}
	var validations []string
	if f.Validation.Required {
		if def := requiredColumnDefault(datatype); def != "" {
			validations = append(validations, "NOT NULL DEFAULT "+def)
		}
	}
	if f.Validation.Unique {
		validations = append(validations, "UNIQUE")
	}
	return validations
}

func requiredColumnDefault(datatype string) string {
	switch strings.ToUpper(strings.TrimSpace(datatype)) {
	case "TEXT":
		return "''"
	case "INTEGER", "NUMERIC":
		return "0"
	case "BOOLEAN":
		return "false"
	default:
		return ""
	}
}

// AlterTableAddFieldSQL returns DDL statements to add physical column(s) for one FieldInfo (locals expand to multiple columns).
// Engine must match DriverCredentials.Engine (e.g. postgresql, sqlite, libsql, mysql).
func AlterTableAddFieldSQL(engine, tableName string, f *models.FieldInfo) ([]string, error) {
	if f == nil {
		return nil, nil
	}
	if f.InputType == "geo" {
		return nil, errors.New("geo Field is not supported in SQL DDL here")
	}
	datatype, err := fieldSQLDataType(f)
	if err != nil {
		return nil, err
	}
	validations := fieldSQLValidations(f, datatype)
	valSuffix := strings.TrimSpace(strings.Join(validations, " "))
	if valSuffix != "" {
		valSuffix = " " + valSuffix
	}

	eng := strings.ToLower(strings.TrimSpace(engine))

	if f.Validation != nil && len(f.Validation.Locals) > 0 {
		var out []string
		for _, local := range f.Validation.Locals {
			var column string
			if local != "en" {
				column = fmt.Sprintf(`%s_%s`, f.Identifier, local)
			} else {
				column = f.Identifier
			}
			switch eng {
			case _const.PostgreSQLDriver:
				tq := QuotePGIdent(tableName)
				cq := QuotePGIdent(column)
				out = append(out, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s%s`, tq, cq, datatype, valSuffix))
			case _const.MySQLDriver, _const.MariaDBDriver:
				out = append(out, mysqlAddColumnSQL(tableName, column, datatype, valSuffix))
			default:
				out = append(out, sqliteLikeAlterTableAddColumnStmts(tableName, column, datatype, valSuffix)...)
			}
		}
		return out, nil
	}

	switch eng {
	case _const.PostgreSQLDriver:
		tq := QuotePGIdent(tableName)
		fq := QuotePGIdent(f.Identifier)
		return []string{fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s%s`, tq, fq, datatype, valSuffix)}, nil
	case _const.MySQLDriver, _const.MariaDBDriver:
		return []string{mysqlAddColumnSQL(tableName, f.Identifier, datatype, valSuffix)}, nil
	default:
		// SQLite / libsql / unknown: SQLite does NOT support UNIQUE in ALTER TABLE ADD COLUMN.
		// Strategy: add column without UNIQUE, then create a UNIQUE INDEX separately.
		return sqliteLikeAlterTableAddColumnStmts(tableName, f.Identifier, datatype, valSuffix), nil
	}
}

func sqliteLikeAlterTableAddColumnStmts(tableName, column, datatype, valSuffix string) []string {
	cleanSuffix := strings.TrimSpace(strings.ReplaceAll(valSuffix, "UNIQUE", ""))
	if cleanSuffix != "" {
		cleanSuffix = " " + cleanSuffix
	}
	// Quote the column: field names such as order/key/group are SQL keywords.
	stmts := []string{fmt.Sprintf("ALTER TABLE %s ADD %s %s%s", bq(tableName), bq(column), datatype, cleanSuffix)}
	if strings.Contains(valSuffix, "UNIQUE") {
		idxName := fmt.Sprintf("idx_%s_%s", utility.PhysicalSQLTableName(tableName), column)
		stmts = append(stmts, fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS %s ON %s(%s)", bq(idxName), bq(tableName), bq(column)))
	}
	return stmts
}

func isDuplicateSQLColumnError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "duplicate column") {
		return true
	}
	if strings.Contains(s, "already exists") {
		return true
	}
	// PostgreSQL duplicate_column
	if strings.Contains(s, "42701") {
		return true
	}
	return false
}

// EnsureModelUserFieldColumns runs ALTER TABLE ADD for each top-level model.Fields entry so physical tables
// match schema (e.g. SaaS tenant catalogue name/logo after CreateModelTable created id-only table).
// Idempotent: duplicate column errors are ignored.
func (d *Driver) EnsureModelUserFieldColumns(ctx context.Context, model *models.ModelType) error {
	if models.SkipCommonModelShadowFieldDDL(ctx, model) {
		return nil
	}
	if models.ModelIsProjectAuthUserModel(model) {
		return nil
	}
	if model == nil || len(model.Fields) == 0 {
		return nil
	}
	tableName := utility.PhysicalSQLTableName(model.Name)
	for _, f := range model.Fields {
		if f == nil || strings.TrimSpace(f.Identifier) == "" {
			continue
		}
		if skipDDLSyntheticSystemRelationField(f, model) {
			continue
		}
		if f.InputType == "geo" {
			continue
		}
		stmts, err := AlterTableAddFieldSQL(d.DriverCredential.Engine, tableName, f)
		if err != nil {
			return err
		}
		for _, q := range stmts {
			if _, err := d.ORM.NewRaw(q).Exec(ctx); err != nil {
				if isDuplicateSQLColumnError(err) {
					continue
				}
				return fmt.Errorf("%w\n%s", err, q)
			}
		}
	}
	return nil
}

// mysqlAddColumnSQL builds ADD COLUMN IF NOT EXISTS with backtick quoting
// (MySQL gets the clause translated by sqlcommon's compat connector). TEXT
// cannot carry a UNIQUE key on MySQL/MariaDB without a prefix length, so
// unique text becomes VARCHAR(255).
func mysqlAddColumnSQL(table, column, datatype, valSuffix string) string {
	if strings.Contains(valSuffix, "UNIQUE") && strings.EqualFold(strings.TrimSpace(datatype), "TEXT") {
		datatype = "VARCHAR(255)"
	}
	return fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s%s", QuoteMySQLIdent(table), QuoteMySQLIdent(column), datatype, valSuffix)
}
