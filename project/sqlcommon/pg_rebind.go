//go:build !cloudflare

package sqlcommon

import "strings"

// RebindIdentQuotesPG converts backtick-quoted identifiers (`name`, with ``
// as an escaped backtick) to PostgreSQL double-quoted identifiers ("name",
// with "" escaping), leaving single-quoted literals, double-quoted
// identifiers, dollar-quoted bodies and comments untouched.
//
// The shared SQL driver builds SQL in the SQLite/MySQL quoting style; a
// backtick is never valid PostgreSQL syntax, so this mapping is unambiguous.
// It plays the same role for identifier quotes that bun's `?` → `$n` rebinding
// plays for placeholders.
func RebindIdentQuotesPG(sql string) string {
	if !strings.ContainsRune(sql, '`') {
		return sql
	}
	var b strings.Builder
	b.Grow(len(sql) + 8)
	n := len(sql)
	for i := 0; i < n; {
		c := sql[i]
		switch {
		case c == '\'': // string literal ('' escapes)
			j := i + 1
			for j < n {
				if sql[j] == '\'' {
					if j+1 < n && sql[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			b.WriteString(sql[i:j])
			i = j
		case c == '"': // already a PG identifier
			j := i + 1
			for j < n {
				if sql[j] == '"' {
					if j+1 < n && sql[j+1] == '"' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			b.WriteString(sql[i:j])
			i = j
		case c == '-' && i+1 < n && sql[i+1] == '-': // line comment
			j := strings.IndexByte(sql[i:], '\n')
			if j < 0 {
				b.WriteString(sql[i:])
				return b.String()
			}
			b.WriteString(sql[i : i+j+1])
			i += j + 1
		case c == '/' && i+1 < n && sql[i+1] == '*': // block comment
			j := strings.Index(sql[i+2:], "*/")
			if j < 0 {
				b.WriteString(sql[i:])
				return b.String()
			}
			b.WriteString(sql[i : i+2+j+2])
			i += 2 + j + 2
		case c == '$': // dollar quote $tag$ ... $tag$
			if tag, ok := dollarTag(sql[i:]); ok {
				end := strings.Index(sql[i+len(tag):], tag)
				if end < 0 {
					b.WriteString(sql[i:])
					return b.String()
				}
				stop := i + len(tag) + end + len(tag)
				b.WriteString(sql[i:stop])
				i = stop
				continue
			}
			b.WriteByte(c)
			i++
		case c == '`':
			j := i + 1
			var ident strings.Builder
			for j < n {
				if sql[j] == '`' {
					if j+1 < n && sql[j+1] == '`' {
						ident.WriteByte('`')
						j += 2
						continue
					}
					break
				}
				ident.WriteByte(sql[j])
				j++
			}
			if j >= n { // unterminated: leave as is
				b.WriteString(sql[i:])
				return b.String()
			}
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(ident.String(), `"`, `""`))
			b.WriteByte('"')
			i = j + 1
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// dollarTag returns "$tag$" when s starts with a dollar-quote opener.
func dollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for k := 1; k < len(s); k++ {
		ch := s[k]
		if ch == '$' {
			return s[:k+1], true
		}
		if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || (k > 1 && ch >= '0' && ch <= '9')) {
			return "", false
		}
	}
	return "", false
}
