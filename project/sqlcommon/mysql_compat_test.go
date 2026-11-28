//go:build !cloudflare

package sqlcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMySQLCompatDDL(t *testing.T) {
	cases := []struct{ in, out string; errs []uint16 }{
		{"CREATE INDEX IF NOT EXISTS idx ON `meta`(doc_id)", "CREATE INDEX idx ON `meta`(doc_id)", []uint16{1061}},
		{"create unique index if not exists `u` ON `t` (`c`)", "create unique index `u` ON `t` (`c`)", []uint16{1061}},
		{"DROP INDEX IF EXISTS `i` ON `t`", "DROP INDEX `i` ON `t`", []uint16{1091}},
		{"ALTER TABLE `t` ADD COLUMN IF NOT EXISTS `c` TEXT", "ALTER TABLE `t` ADD COLUMN `c` TEXT", []uint16{1060}},
		{"ALTER TABLE `t` DROP COLUMN IF EXISTS `c`", "ALTER TABLE `t` DROP COLUMN `c`", []uint16{1091}},
		{"CREATE TABLE IF NOT EXISTS meta (id int)", "CREATE TABLE IF NOT EXISTS meta (id int)", nil},
		{"SELECT 1", "SELECT 1", nil},
	}
	for _, c := range cases {
		out, errs := MySQLCompatDDL(c.in)
		require.Equal(t, c.out, out, c.in)
		require.Equal(t, c.errs, errs, c.in)
	}
}
