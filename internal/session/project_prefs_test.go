package session

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// F4 session contract, shared by the in-memory mirror and Postgres: the same
// validation, defaults, ordering and per-profile isolation on both backends.

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }

// prefsOf asserts the optional project prefs extension and returns it.
func prefsOf(t *testing.T, svc Service) ProjectPrefsService {
	t.Helper()
	prefs, ok := svc.(ProjectPrefsService)
	if !ok {
		t.Fatalf("%T does not implement ProjectPrefsService", svc)
	}
	return prefs
}

// TestProjectPrefsContract runs the same page-visible contract on both backends.
func TestProjectPrefsContract(t *testing.T) {
	for _, factory := range serviceFactories(t) {
		factory := factory
		t.Run(factory.name, func(t *testing.T) {
			svc := factory.open(t)
			prefs := prefsOf(t, svc)
			ctx := context.Background()

			rows, err := prefs.ProjectPrefs(ctx, "default")
			if err != nil || len(rows) != 0 {
				t.Fatalf("initial rows %v err=%v", rows, err)
			}

			// A new row takes the documented defaults; the label is trimmed and a
			// position after the current maximum is assigned.
			shop, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{
				Path: "/work/shop", Label: strPtr("  Shop  "),
			})
			if err != nil {
				t.Fatal(err)
			}
			if shop.Label != "Shop" || shop.Hidden || shop.Parent != "" || shop.Position != 0 {
				t.Fatalf("new row %+v", shop)
			}
			lab, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/lab"})
			if err != nil {
				t.Fatal(err)
			}
			if lab.Position != 1 || lab.Label != "" {
				t.Fatalf("second row %+v", lab)
			}

			// nil fields keep the stored values; the position never changes on edit.
			edited, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Hidden: boolPtr(true)})
			if err != nil {
				t.Fatal(err)
			}
			if edited.Label != "Shop" || !edited.Hidden || edited.Position != 0 {
				t.Fatalf("edited row %+v", edited)
			}

			// Labels: 80 runes allowed, 81 rejected, and the trim happens first.
			ok80 := strings.Repeat("é", MaxProjectLabelRunes)
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Label: &ok80}); err != nil {
				t.Fatalf("80-rune label: %v", err)
			}
			tooLong := strings.Repeat("a", MaxProjectLabelRunes+1)
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Label: &tooLong}); !errors.Is(err, ErrInvalidProjectRequest) {
				t.Fatalf("81-rune label err=%v, want invalid request", err)
			}

			// Paths: empty and relative are refused.
			for _, path := range []string{"", "  ", "relative/dir", "./work"} {
				if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: path}); !errors.Is(err, ErrInvalidProjectRequest) {
					t.Fatalf("path %q err=%v, want invalid request", path, err)
				}
			}

			// Parents: one level only, never itself and never a nested parent.
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Parent: strPtr("/work/shop")}); !errors.Is(err, ErrInvalidProjectParent) {
				t.Fatalf("self parent err=%v, want invalid parent", err)
			}
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Parent: strPtr("relative/root")}); !errors.Is(err, ErrInvalidProjectParent) {
				t.Fatalf("relative parent err=%v, want invalid parent", err)
			}
			// An unknown absolute parent is a top-level project by default.
			withParent, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Parent: strPtr("/work/root")})
			if err != nil || withParent.Parent != "/work/root" {
				t.Fatalf("absolute parent %+v err=%v", withParent, err)
			}
			// The child of a nested row must not become a parent itself.
			nested, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/root-child", Parent: strPtr("/work/root")})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Label: strPtr("nested")}); err != nil {
				t.Fatalf("editing a row with a parent: %v", err)
			}
			if _, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/root", Parent: strPtr("/work/root-child")}); !errors.Is(err, ErrInvalidProjectParent) {
				t.Fatalf("parent cycle err=%v, want invalid parent", err)
			}
			if nested.Parent != "/work/root" {
				t.Fatalf("nested parent %q", nested.Parent)
			}
			// Clearing the parent is explicit and allowed.
			cleared, err := prefs.UpsertProjectPref(ctx, "default", ProjectPrefUpdate{Path: "/work/shop", Parent: strPtr("")})
			if err != nil || cleared.Parent != "" {
				t.Fatalf("cleared parent %+v err=%v", cleared, err)
			}

			// Order: positions 0..n-1, missing rows materialized with defaults.
			ordered, err := prefs.ReorderProjectPrefs(ctx, "default", []string{"/work/lab", "/work/shop", "/work/new"})
			if err != nil {
				t.Fatal(err)
			}
			positions := map[string]int{}
			for _, row := range ordered {
				positions[row.Path] = row.Position
			}
			for path, want := range map[string]int{"/work/lab": 0, "/work/shop": 1, "/work/new": 2} {
				if positions[path] != want {
					t.Fatalf("%s position %d, want %d (%+v)", path, positions[path], want, ordered)
				}
			}
			if len(ordered) != 4 {
				t.Fatalf("ordered rows %+v", ordered)
			}
			for _, row := range ordered {
				if row.Path == "/work/new" && (row.Label != "" || row.Hidden || row.Parent != "") {
					t.Fatalf("materialized row defaults %+v", row)
				}
			}
			if _, err := prefs.ReorderProjectPrefs(ctx, "default", []string{"/work/lab", "/work/lab"}); !errors.Is(err, ErrInvalidProjectOrder) {
				t.Fatalf("duplicate order err=%v, want invalid order", err)
			}
			if _, err := prefs.ReorderProjectPrefs(ctx, "default", []string{"relative"}); !errors.Is(err, ErrInvalidProjectOrder) {
				t.Fatalf("relative order err=%v, want invalid order", err)
			}
			// An empty order changes nothing.
			before, err := prefs.ProjectPrefs(ctx, "default")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := prefs.ReorderProjectPrefs(ctx, "default", nil); err != nil {
				t.Fatalf("empty order: %v", err)
			}
			after, err := prefs.ProjectPrefs(ctx, "default")
			if err != nil || len(after) != len(before) {
				t.Fatalf("empty order changed rows: %v -> %v err=%v", before, after, err)
			}

			// Per-profile isolation: the same path is an independent row and an
			// unknown profile starts empty.
			work, err := prefs.UpsertProjectPref(ctx, "work", ProjectPrefUpdate{Path: "/work/shop", Label: strPtr("Work shop")})
			if err != nil {
				t.Fatal(err)
			}
			if work.Label != "Work shop" || work.Position != 0 {
				t.Fatalf("other profile row %+v", work)
			}
			defaultRows, err := prefs.ProjectPrefs(ctx, "default")
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range defaultRows {
				if row.Path == "/work/shop" && row.Label != "nested" {
					t.Fatalf("profile isolation leaked: %+v", row)
				}
			}
			if rows, err := prefs.ProjectPrefs(ctx, "unknown"); err != nil || len(rows) != 0 {
				t.Fatalf("unknown profile rows %v err=%v", rows, err)
			}
		})
	}
}
