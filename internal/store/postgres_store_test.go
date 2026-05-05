package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
)

func TestModelTableExprUsesSchemaQualifiedBunIdentifier(t *testing.T) {
	postgresStore := &PostgresStore{schema: "app"}
	query, args := postgresStore.modelTableExpr("content_items")
	if query != "? AS content_item" {
		t.Fatalf("modelTableExpr() query = %q, want table placeholder with content_item alias", query)
	}
	if len(args) != 1 {
		t.Fatalf("modelTableExpr() args = %#v, want one table identifier arg", args)
	}
	ident, ok := args[0].(bun.Ident)
	if !ok || string(ident) != "app.content_items" {
		t.Fatalf("modelTableExpr() arg = %#v, want schema-qualified Bun identifier", args[0])
	}
}

func TestTableIdentDefaultsSchema(t *testing.T) {
	var postgresStore *PostgresStore
	if ident := postgresStore.tableIdent("content_items"); string(ident) != "app.content_items" {
		t.Fatalf("tableIdent() = %q, want default schema", ident)
	}
}

func TestCreateTableQueryUsesQualifiedNameWithoutAlias(t *testing.T) {
	sqlDB := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN("postgres://example:example@localhost/example?sslmode=disable")))
	db := bun.NewDB(sqlDB, pgdialect.New())
	defer db.Close()

	postgresStore := &PostgresStore{db: db, schema: "app"}
	query := db.NewCreateTable().
		Model((*contentItemModel)(nil)).
		ModelTableExpr("?", postgresStore.tableIdent("content_items")).
		IfNotExists().
		String()

	if !strings.Contains(query, `CREATE TABLE IF NOT EXISTS "app"."content_items"`) {
		t.Fatalf("create table query = %q, want schema-qualified content_items table", query)
	}
	if strings.Contains(query, " AS content_item") {
		t.Fatalf("create table query = %q, table alias must not be used in DDL", query)
	}
}

func TestMarshalHomeJSON(t *testing.T) {
	t.Run("nil map", func(t *testing.T) {
		got, err := marshalHomeJSON(nil)
		if err != nil {
			t.Fatalf("marshalHomeJSON(nil) returned error: %v", err)
		}
		if string(got) != "{}" {
			t.Fatalf("marshalHomeJSON(nil) = %q, want {}", got)
		}
	})

	t.Run("valid map", func(t *testing.T) {
		got, err := marshalHomeJSON(map[string]any{"title": "Homepage"})
		if err != nil {
			t.Fatalf("marshalHomeJSON(valid) returned error: %v", err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(got, &decoded); err != nil {
			t.Fatalf("marshalHomeJSON(valid) output is invalid JSON: %v", err)
		}
		if decoded["title"] != "Homepage" {
			t.Fatalf("marshalHomeJSON(valid) decoded title = %#v, want %q", decoded["title"], "Homepage")
		}
	})

	t.Run("unsupported value", func(t *testing.T) {
		_, err := marshalHomeJSON(map[string]any{"bad": func() {}})
		if err == nil {
			t.Fatal("marshalHomeJSON(unsupported) error = nil, want error")
		}
	})
}
