package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/pdftext"
	"github.com/SniksaX/Konsolai/internal/pdftext/pdftest"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport/needpdf"
)

func TestCheckSharedFile(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, want, kind string
		data             []byte
		err              error
	}{
		{"notes.md", "notes.md", store.SharedText, []byte("# Notes\n"), nil},
		{`C:\docs\Hand Book.txt`, "Hand Book.txt", store.SharedText, []byte("é"), nil},
		{"../../main.go", "main.go", store.SharedText, nil, nil},
		{"a\n<b>\".md", "ab.md", store.SharedText, nil, nil},
		{"logo.txt", "logo.txt", store.SharedPicture, pic.Bytes(), nil},
		{"..", "", "", nil, ErrSharedName},
		{"", "", "", nil, ErrSharedName},
		{strings.Repeat("a", 200), "", "", nil, ErrSharedName},
		{".env", "", "", []byte("A=1"), ErrSharedSecret},
		{"id_ed25519", "", "", []byte("x"), ErrSharedSecret},
		{"paper.PDF", "paper.PDF", sharedPDF, []byte("%PDF-1.4\n"), nil},
		{"paper.pdf", "paper.pdf", sharedPDF, []byte("\n\n%PDF-1.4\n"), nil},
		{"download", "download.pdf", sharedPDF, []byte("%PDF-1.4\n"), nil},
		{"about.md", "about.md", store.SharedText, []byte("A file starts with %PDF-1.4"), nil},
		{"notes.pdf", "", "", []byte("no PDF"), ErrSharedNoPDF},
		{"letter.docx", "", "", []byte("PK\x03\x04\x00\x00"), ErrSharedType},
		{"old.txt", "", "", []byte{'a', 0xff, 0xfe}, ErrSharedType},
		{"big.txt", "", "", bytes.Repeat([]byte("a"), MaxSharedText+1), ErrSharedSize},
		{"broken.png", "broken.png", store.SharedPicture, pic.Bytes()[:20], pictures.ErrClean},
	} {
		name, kind, _, err := CheckSharedFile(c.name, c.data)
		if !errors.Is(err, c.err) || err == nil && (name != c.want || kind != c.kind) {
			t.Errorf("%q: %q %q %v", c.name, name, kind, err)
		}
		if err != nil && ProjectErrorText(err) == "" {
			t.Errorf("%v has no words for the user", err)
		}
	}
}

func TestMemoryHasNoProjects(t *testing.T) {
	if _, err := Projects(NewMemory(MemoryOptions{})); !errors.Is(err, ErrNoProjects) || ProjectErrorText(err) == "" {
		t.Fatal(err)
	}
	if ProjectErrorText(errors.New("driver: broken")) != "" {
		t.Error("an inner error is shown to the user")
	}
}

func TestProjectsService(t *testing.T) {
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, err := Projects(NewPostgres(st))
	if err != nil {
		t.Fatal(err)
	}
	profile := "projects-" + filepath.Base(t.TempDir()) + strings.ReplaceAll(t.TempDir(), "/", "-")
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := svc.CreateSharedProject(ctx, profile, "  Shop \n one ", filepath.Join(repo, "sub"))
	if err != nil || p.Name != "Shop one" || p.Folder != repo {
		t.Fatalf("%+v %v", p, err)
	}
	defer func() { _ = svc.DeleteSharedProject(ctx, profile, p.ID) }()
	str := func(s string) *string { return &s }
	for _, bad := range []struct {
		c    store.SharedProjectChange
		want error
	}{
		{store.SharedProjectChange{Name: str(" ")}, ErrProjectName},
		{store.SharedProjectChange{Name: str(strings.Repeat("a", 81))}, ErrProjectName},
		{store.SharedProjectChange{Rules: str(strings.Repeat("é", MaxRules+1))}, ErrProjectRules},
		{store.SharedProjectChange{Folder: str("shop")}, ErrProjectFolder},
		{store.SharedProjectChange{Folder: str(filepath.Join(repo, "none"))}, ErrProjectFolder},
	} {
		if _, err := svc.UpdateSharedProject(ctx, profile, p.ID, bad.c); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v", bad.c, err)
		}
	}
	if p, err = svc.UpdateSharedProject(ctx, profile, p.ID, store.SharedProjectChange{Rules: str(" Use Bun.\r\n"), Folder: str("")}); err != nil || p.Rules != "Use Bun." || p.Folder != "" {
		t.Fatalf("%+v %v", p, err)
	}
	// Notes are cleaned like the rules, and a note is never empty.
	if p, err = svc.AddSharedNote(ctx, profile, p.ID, "  A shop.\r\nFor books. \n"); err != nil || len(p.Notes) != 2 || p.Notes[1] != "A shop.\nFor books." || p.Rules != "Use Bun.\n\nA shop.\nFor books." {
		t.Fatalf("%+v %v", p, err)
	}
	for text, want := range map[string]error{" \r\n ": ErrProjectNote, strings.Repeat("é", MaxRules+1): ErrProjectRules, "a\x00": ErrProjectRules, strings.Repeat("a", MaxRules-1): store.ErrSharedNotesFull} {
		if _, err := svc.AddSharedNote(ctx, profile, p.ID, text); !errors.Is(err, want) || ProjectErrorText(err) == "" {
			t.Errorf("%.9q: %v", text, err)
		}
		if _, err := svc.ChangeSharedNote(ctx, profile, p.ID, 1, p.Notes[1], text); !errors.Is(err, want) {
			t.Errorf("%.9q: %v", text, err)
		}
	}
	if _, err := svc.RemoveSharedNote(ctx, profile, p.ID, 0, "Use Go."); !errors.Is(err, store.ErrSharedNoteChanged) || ProjectErrorText(err) == "" {
		t.Error(err)
	}
	if p, err = svc.RemoveSharedNote(ctx, profile, p.ID, 0, "Use Bun."); err != nil || p.Rules != "A shop.\nFor books." {
		t.Fatalf("%+v %v", p, err)
	}
	f, err := svc.SaveSharedFile(ctx, p.ID, "docs/a.md", []byte("hello"))
	if err != nil || f.Name != "a.md" || f.Kind != store.SharedText {
		t.Fatalf("%+v %v", f, err)
	}
	// Of a PDF only its text is stored.
	if _, err := svc.SaveSharedFile(ctx, p.ID, "a.pdf", []byte("%PDF-1")); ProjectErrorText(err) == "" {
		t.Fatal(err)
	}
	needpdf.Here(t)
	for name, content := range map[string][]byte{"broken.pdf": []byte("%PDF-1"), "scan.pdf": pdftest.Make("", "")} {
		if _, err := svc.SaveSharedFile(ctx, p.ID, name, content); !errors.Is(err, pdftext.ErrBroken) && !errors.Is(err, pdftext.ErrNoText) || ProjectErrorText(err) == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	f, err = svc.SaveSharedFile(ctx, p.ID, "a.pdf", pdftest.Make("The code word is heron."))
	if err != nil || f.Name != "a.pdf" || f.Kind != store.SharedText || !f.FromPDF() {
		t.Fatalf("%+v %v", f, err)
	}
	if f, err = svc.SharedFile(ctx, p.ID, f.ID); err != nil || string(f.Content) != "The code word is heron.\n" {
		t.Fatalf("%q %v", f.Content, err)
	}
	if files, err := svc.SharedFiles(ctx, p.ID); err != nil || len(files) != 2 {
		t.Fatalf("%+v %v", files, err)
	}
}
