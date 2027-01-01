package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/redact"
)

func notesProject(t *testing.T, s *Store) SharedProject {
	t.Helper()
	p, err := s.CreateSharedProject(context.Background(), "p", "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Rules != "" || len(p.Notes) != 0 {
		t.Fatalf("%+v", p)
	}
	return p
}

func wantNotes(t *testing.T, p SharedProject, err error, want ...string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.Notes, "|") != strings.Join(want, "|") || len(p.Notes) != len(want) || p.Rules != strings.Join(want, "\n\n") {
		t.Fatalf("notes %q, rules %q, want %q", p.Notes, p.Rules, want)
	}
}

// Migration 0026 changes no row, and the text of v1.1 is one note.
func TestMigration0026KeepsTheText(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 25)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `INSERT INTO shared_projects (profile, name, rules) VALUES
		('p', 'Shop', E'A shop for used books.\n\nAlways use Bun.'), ('p', 'Empty', '')`); err != nil {
		t.Fatal(err)
	}
	before := rowsOf(t, s, "shared_projects")
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	if after := rowsOf(t, s, "shared_projects", "notes"); !reflect.DeepEqual(before, after) {
		t.Errorf("%v\n%v", before, after)
	}
	list, err := s.SharedProjects(ctx, "p")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, p := range list {
		if p.Name == "Empty" {
			wantNotes(t, p, nil)
			continue
		}
		if len(p.Notes) != 1 || p.Notes[0] != p.Rules || !strings.HasPrefix(p.Rules, "A shop") {
			t.Errorf("%q", p.Notes)
		}
	}
	if fix := schemaFix("shared_projects", "notes"); fix != "0026_project_notes.sql" {
		t.Error(fix)
	}
}

func TestNotes(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := notesProject(t, s).ID
	for _, text := range []string{"one", "two\nwith a second line", "three"} {
		if _, err := s.AddSharedNote(ctx, "p", id, text); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.SharedProject(ctx, "p", id)
	wantNotes(t, p, err, "one", "two\nwith a second line", "three")
	p, err = s.ChangeSharedNote(ctx, "p", id, 2, "three", "3")
	wantNotes(t, p, err, "one", "two\nwith a second line", "3")
	p, err = s.RemoveSharedNote(ctx, "p", id, 1, "two\nwith a second line")
	wantNotes(t, p, err, "one", "3")

	// What the caller saw is not there any more.
	for _, at := range []int{-1, 0, 2, 99} {
		if _, err := s.ChangeSharedNote(ctx, "p", id, at, "3", "x"); !errors.Is(err, ErrSharedNoteChanged) {
			t.Errorf("change at %d: %v", at, err)
		}
		if _, err := s.RemoveSharedNote(ctx, "p", id, at, "3"); !errors.Is(err, ErrSharedNoteChanged) {
			t.Errorf("remove at %d: %v", at, err)
		}
	}
	if _, err := s.AddSharedNote(ctx, "another", id, "x"); !errors.Is(err, ErrNoSharedProject) {
		t.Error(err)
	}
	p, err = s.SharedProject(ctx, "p", id)
	wantNotes(t, p, err, "one", "3")

	// A write of the rules replaces all notes with one, any other change keeps them.
	p, err = s.UpdateSharedProject(ctx, "p", id, SharedProjectChange{Name: ptr("Books")})
	wantNotes(t, p, err, "one", "3")
	p, err = s.UpdateSharedProject(ctx, "p", id, SharedProjectChange{Rules: ptr("a\n\nb")})
	wantNotes(t, p, err, "a\n\nb")
	p, err = s.UpdateSharedProject(ctx, "p", id, SharedProjectChange{Rules: ptr("")})
	wantNotes(t, p, err)
	p, err = s.AddSharedNote(ctx, "p", id, "only")
	wantNotes(t, p, err, "only")
	p, err = s.RemoveSharedNote(ctx, "p", id, 0, "only")
	wantNotes(t, p, err)
}

// An older Konsolai knows only the rules.
func TestNotesAfterAnOlderKonsolai(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := notesProject(t, s).ID
	older := func(rules string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `UPDATE shared_projects SET rules = $2, updated_at = now() WHERE id = $1`, id, rules); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"one", "two"} {
		if _, err := s.AddSharedNote(ctx, "p", id, text); err != nil {
			t.Fatal(err)
		}
	}
	older("one\n\ntwo and more")
	p, err := s.SharedProject(ctx, "p", id)
	wantNotes(t, p, err, "one\n\ntwo and more")
	// A page that still shows the old notes changes nothing.
	if _, err := s.ChangeSharedNote(ctx, "p", id, 1, "two", "2"); !errors.Is(err, ErrSharedNoteChanged) {
		t.Fatal(err)
	}
	p, err = s.AddSharedNote(ctx, "p", id, "three")
	wantNotes(t, p, err, "one\n\ntwo and more", "three")
	older("")
	p, err = s.SharedProject(ctx, "p", id)
	wantNotes(t, p, err)
	p, err = s.AddSharedNote(ctx, "p", id, "new")
	wantNotes(t, p, err, "new")
}

func TestNotesOfTwoPages(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := notesProject(t, s).ID
	if _, err := s.AddSharedNote(ctx, "p", id, "start"); err != nil {
		t.Fatal(err)
	}
	const n = 12
	var wg sync.WaitGroup
	added, changed := make([]error, n), make([]error, n)
	for i := range n {
		wg.Go(func() { _, added[i] = s.AddSharedNote(ctx, "p", id, fmt.Sprintf("note %d", i)) })
		wg.Go(func() { _, changed[i] = s.ChangeSharedNote(ctx, "p", id, 0, "start", fmt.Sprintf("start of %d", i)) })
	}
	wg.Wait()
	won := ""
	for i := range n {
		if added[i] != nil {
			t.Error(added[i])
		}
		if changed[i] == nil && won == "" {
			won = fmt.Sprintf("start of %d", i)
		} else if !errors.Is(changed[i], ErrSharedNoteChanged) {
			t.Errorf("the change of page %d: %v", i, changed[i])
		}
	}
	p, err := s.SharedProject(ctx, "p", id)
	if err != nil || len(p.Notes) != n+1 || p.Notes[0] != won || p.Rules != strings.Join(p.Notes, "\n\n") {
		t.Fatalf("%q %v, want %q first", p.Notes, err, won)
	}
	for i := range n {
		if strings.Count("\n\n"+p.Rules+"\n\n", fmt.Sprintf("\n\nnote %d\n\n", i)) != 1 {
			t.Errorf("note %d: %q", i, p.Notes)
		}
	}
}

// What is stored must never hold more than the same text saved as one.
func TestNotesAreMasked(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := notesProject(t, s).ID
	key := "-----BEGIN RSA " + "PRIVATE KEY-----"
	end := "-----END RSA " + "PRIVATE KEY-----"
	for name, c := range map[string]struct {
		notes  []string
		secret string
		left   int
	}{
		"inside a note":   {[]string{"plain", "the password: hunter2xx", "last"}, "hunter2xx", 3},
		"over two notes":  {[]string{"password:", "hunter2xx", "last"}, "hunter2xx", 3},
		"a key in pieces": {[]string{"before", key, "MIIEpAIBAAKCAQEA7", end}, "MIIEpAIBAAKCAQEA7", -1},
	} {
		if _, err := s.UpdateSharedProject(ctx, "p", id, SharedProjectChange{Rules: ptr("")}); err != nil {
			t.Fatal(err)
		}
		var p SharedProject
		var err error
		for _, text := range c.notes {
			if p, err = s.AddSharedNote(ctx, "p", id, text); err != nil {
				t.Fatal(err)
			}
		}
		if strings.Contains(p.Rules, c.secret) || !strings.Contains(p.Rules, "[REDACTED:") || p.Rules != redact.String(p.Rules) ||
			p.Rules != strings.Join(p.Notes, "\n\n") || c.left > 0 && len(p.Notes) != c.left {
			t.Errorf("%s: %q", name, p.Notes)
		}
		var stored string
		if err := s.pool.QueryRow(ctx, `SELECT notes::text || rules FROM shared_projects WHERE id = $1`, id).Scan(&stored); err != nil || strings.Contains(stored, c.secret) {
			t.Errorf("%s: %q %v", name, stored, err)
		}
	}
	// A change, and a removal that brings two notes together, are masked too.
	if _, err := s.UpdateSharedProject(ctx, "p", id, SharedProjectChange{Rules: ptr("")}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"password:", "- between -", "swordfish99"} {
		if _, err := s.AddSharedNote(ctx, "p", id, text); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.SharedProject(ctx, "p", id)
	if err != nil {
		t.Fatal(err)
	}
	if p, err = s.RemoveSharedNote(ctx, "p", id, 1, p.Notes[1]); err != nil || strings.Contains(p.Rules, "swordfish99") {
		t.Errorf("%q %v", p.Notes, err)
	}
}

func TestLimitOfTheNotes(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := notesProject(t, s).ID
	half := strings.Repeat("é", MaxSharedRules/2-1)
	var err error
	for range 2 { // two halves and the empty line are exactly the limit
		if _, err = s.AddSharedNote(ctx, "p", id, half); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddSharedNote(ctx, "p", id, "a"); !errors.Is(err, ErrSharedNotesFull) {
		t.Error(err)
	}
	if _, err := s.ChangeSharedNote(ctx, "p", id, 0, half, half+"a"); !errors.Is(err, ErrSharedNotesFull) {
		t.Error(err)
	}
	// A text of an older version that is too long can get shorter.
	if _, err := s.pool.Exec(ctx, `UPDATE shared_projects SET rules = $2, notes = '{}' WHERE id = $1`, id, strings.Repeat("b", MaxSharedRules+9)); err != nil {
		t.Fatal(err)
	}
	p, err := s.ChangeSharedNote(ctx, "p", id, 0, strings.Repeat("b", MaxSharedRules+9), strings.Repeat("b", MaxSharedRules+5))
	if err != nil {
		t.Fatal(err)
	}
	if p, err = s.RemoveSharedNote(ctx, "p", id, 0, p.Notes[0]); err != nil || p.Rules != "" {
		t.Error(err)
	}
}
