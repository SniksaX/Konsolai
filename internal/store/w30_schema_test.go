package store

// WEB-30 T3: the startup schema check names the missing column and the fix, and
// passes on a fully migrated schema.

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestW30VerifySchemaPasses(t *testing.T) {
	s := openTest(t)
	if err := s.VerifySchema(context.Background()); err != nil {
		t.Fatalf("fully migrated schema: %v", err)
	}
}

func TestW30VerifySchemaNamesColumnAndFix(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `ALTER TABLE actions DROP COLUMN tool_call_id`); err != nil {
		t.Fatal(err)
	}
	err := s.VerifySchema(ctx)
	var schemaErr *SchemaError
	if !errors.As(err, &schemaErr) {
		t.Fatalf("VerifySchema error %v, want *SchemaError", err)
	}
	if schemaErr.Table != "actions" || schemaErr.Column != "tool_call_id" {
		t.Fatalf("SchemaError %+v, want actions.tool_call_id", schemaErr)
	}
	if schemaErr.Fix != "0016_action_started_at.sql" {
		t.Fatalf("fix %q, want the 0016 migration", schemaErr.Fix)
	}
	text := schemaErr.Error()
	if !strings.Contains(text, "actions.tool_call_id") || !strings.Contains(text, "0016_action_started_at.sql") {
		t.Fatalf("error %q does not name the column and fix", text)
	}
}
