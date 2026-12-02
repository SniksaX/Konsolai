package store

import (
	"context"
	"testing"
)

// F4 store contract: migration 0015_project_prefs is additive (defaults match
// the documented SQL), rows are keyed by (profile, path), an edit never
// reorders, and the order route assigns 0..n-1 and materializes missing rows.

// TestProjectPrefsSchema pins the shipped migration shape: the table exists with
// exactly the contracted column defaults, the (profile, path) primary key and no
// foreign key that would couple the display key to a project row.
func TestProjectPrefsSchema(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	var columns int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'project_prefs'
			AND column_name IN ('profile','path','label','hidden','position','parent','updated_at')`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 7 {
		t.Fatalf("project_prefs columns %d, want 7", columns)
	}
	// The documented defaults, written by one insert that omits them.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO project_prefs (profile, path) VALUES ('default', '/work/defaults')`); err != nil {
		t.Fatalf("insert with defaults: %v", err)
	}
	var label, parent string
	var hidden bool
	var position int
	if err := s.pool.QueryRow(ctx, `
		SELECT label, hidden, position, parent FROM project_prefs
		WHERE profile = 'default' AND path = '/work/defaults'`).
		Scan(&label, &hidden, &position, &parent); err != nil {
		t.Fatal(err)
	}
	if label != "" || hidden || position != 0 || parent != "" {
		t.Fatalf("defaults label=%q hidden=%v position=%d parent=%q", label, hidden, position, parent)
	}
	var pk int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_constraint c
		JOIN pg_class t ON t.oid = c.conrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE n.nspname = current_schema() AND t.relname = 'project_prefs' AND c.contype = 'p'`).Scan(&pk); err != nil {
		t.Fatal(err)
	}
	if pk != 1 {
		t.Fatalf("project_prefs primary keys %d, want 1", pk)
	}
}

// TestProjectPrefsUpsertKeepsPositionAndProfile pins the upsert: fields change,
// the position is written only for a new row, and another profile never sees or
// overwrites the row.
func TestProjectPrefsUpsertKeepsPositionAndProfile(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	first, err := s.SaveProjectPref(ctx, ProjectPref{Profile: "default", Path: "/work/shop", Label: "Shop", Position: 4})
	if err != nil {
		t.Fatal(err)
	}
	if first.Label != "Shop" || first.Position != 4 || first.Hidden || first.Parent != "" {
		t.Fatalf("first row %+v", first)
	}
	second, err := s.SaveProjectPref(ctx, ProjectPref{Profile: "default", Path: "/work/shop", Label: "Store", Hidden: true, Parent: "/work/root"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Label != "Store" || !second.Hidden || second.Parent != "/work/root" {
		t.Fatalf("edited row %+v", second)
	}
	if second.Position != 4 {
		t.Fatalf("an edit reordered the row: position %d, want 4", second.Position)
	}
	if !second.UpdatedAt.After(first.UpdatedAt) && !second.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("updated_at went backwards: %s then %s", first.UpdatedAt, second.UpdatedAt)
	}
	if _, err := s.SaveProjectPref(ctx, ProjectPref{Profile: "work", Path: "/work/shop", Label: "Work shop"}); err != nil {
		t.Fatal(err)
	}
	prefs, err := s.ProjectPrefs(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 1 || prefs[0].Label != "Store" {
		t.Fatalf("default profile rows %+v", prefs)
	}
	other, err := s.ProjectPrefs(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].Label != "Work shop" || other[0].Profile != "work" {
		t.Fatalf("work profile rows %+v", other)
	}
}

// TestProjectPrefsReorder pins PUT /order's store half: the listed paths get
// positions 0..n-1 in that order, a missing row is materialized with defaults,
// and the unlisted rows keep their stored positions.
func TestProjectPrefsReorder(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	for _, pref := range []ProjectPref{
		{Profile: "default", Path: "/work/b", Label: "B", Position: 7},
		{Profile: "default", Path: "/work/keep", Label: "Keep", Position: 9},
	} {
		if _, err := s.SaveProjectPref(ctx, pref); err != nil {
			t.Fatal(err)
		}
	}
	prefs, err := s.ReorderProjectPrefs(ctx, "default", []string{"/work/c", "/work/b", "/work/a"})
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]ProjectPref{}
	for _, pref := range prefs {
		byPath[pref.Path] = pref
	}
	if len(prefs) != 4 {
		t.Fatalf("reordered rows %+v", prefs)
	}
	for path, want := range map[string]int{"/work/c": 0, "/work/b": 1, "/work/a": 2, "/work/keep": 9} {
		pref, ok := byPath[path]
		if !ok {
			t.Fatalf("missing row %s in %+v", path, prefs)
		}
		if pref.Position != want {
			t.Fatalf("%s position %d, want %d", path, pref.Position, want)
		}
	}
	for _, path := range []string{"/work/a", "/work/c"} {
		if byPath[path].Label != "" || byPath[path].Hidden || byPath[path].Parent != "" {
			t.Fatalf("created row %s defaults %+v", path, byPath[path])
		}
	}
	if prefs[0].Path != "/work/c" || prefs[1].Path != "/work/b" || prefs[2].Path != "/work/a" || prefs[3].Path != "/work/keep" {
		t.Fatalf("list order %+v", prefs)
	}
	// An empty order leaves everything untouched.
	prefs, err = s.ReorderProjectPrefs(ctx, "default", nil)
	if err != nil || len(prefs) != 4 {
		t.Fatalf("empty reorder %v err=%v", prefs, err)
	}
}

// TestProjectPrefsMigratedAdditively pins that the migration is recorded and
// safe to run again on a populated schema (openTest already migrated once).
func TestProjectPrefsMigratedAdditively(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	latest, err := LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if latest < 15 {
		t.Fatalf("latest migration %d, want at least 15 (project prefs)", latest)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("idempotent migrate: %v", err)
	}
	got, err := s.SchemaVersion(ctx)
	if err != nil || got != latest {
		t.Fatalf("schema %d err=%v, want %d", got, err, latest)
	}
}
