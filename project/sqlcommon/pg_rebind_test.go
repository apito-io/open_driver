//go:build !cloudflare

package sqlcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRebindIdentQuotesPG(t *testing.T) {
	cases := map[string]string{
		"SELECT `x`.`id` FROM `note` AS `x`":                   `SELECT "x"."id" FROM "note" AS "x"`,
		"SELECT 'it''s `not` an ident', `a` FROM t":           `SELECT 'it''s ` + "`not`" + ` an ident', "a" FROM t`,
		"SELECT \"already\", `b` FROM t":                       `SELECT "already", "b" FROM t`,
		"SELECT `we``ird`, `q\"t`":                            `SELECT "we` + "`" + `ird", "q""t"`,
		"-- `c` comment\nSELECT `d`":                          "-- `c` comment\nSELECT \"d\"",
		"/* `e` */ SELECT `f`":                                 "/* `e` */ SELECT \"f\"",
		"SELECT $$ `g` $$, `h`":                                "SELECT $$ `g` $$, \"h\"",
		"SELECT $1, `i`":                                       `SELECT $1, "i"`,
		"no backticks here":                                    "no backticks here",
	}
	for in, want := range cases {
		require.Equal(t, want, RebindIdentQuotesPG(in), in)
	}
}
