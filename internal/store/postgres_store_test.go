package store

import (
	"strings"
	"testing"
)

func TestNormalizeSQLArgsSkipsPostgresLiteralForms(t *testing.T) {
	query, args, err := normalizeSQLArgs(`
SELECT '$1' AS single_quoted,
       $$ $2 $$ AS dollar_quoted,
       $tag$ $3 $tag$ AS tagged_dollar_quoted,
       $1 AS actual
-- $2 in line comment
/* $3 in block comment */
`, []any{"value"})
	if err != nil {
		t.Fatalf("normalizeSQLArgs() error = %v", err)
	}
	if len(args) != 1 || args[0] != "value" {
		t.Fatalf("normalizeSQLArgs() args = %#v, want one normalized arg", args)
	}
	if query == "" || strings.Contains(query, "$1 AS actual") {
		t.Fatalf("normalizeSQLArgs() query = %q, actual placeholder was not normalized", query)
	}
	if !strings.Contains(query, "'$1'") || !strings.Contains(query, "$$ $2 $$") || !strings.Contains(query, "$tag$ $3 $tag$") {
		t.Fatalf("normalizeSQLArgs() query = %q, literal placeholders were unexpectedly changed", query)
	}
}
