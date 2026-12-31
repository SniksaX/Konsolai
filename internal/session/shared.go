package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/pdftext"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/store"
)

const (
	// MaxSharedText is the most one shared text file can have, in bytes.
	MaxSharedText = 1 << 20
	// MaxSharedFile is the largest file that anybody can share.
	MaxSharedFile = pdftext.MaxBytes
	// MaxRules is the most the rules of a project can have, in characters.
	MaxRules       = store.MaxSharedRules
	maxProjectName = 80
	maxFileName    = 120
)

// The texts are for the user.
var (
	ErrProjectName   = errors.New("A project needs a name of 1 to 80 characters on one line.")
	ErrProjectRules  = errors.New("All notes of a project together can have at most 8,000 characters.")
	ErrProjectNote   = errors.New("A note needs some text.")
	ErrProjectFolder = errors.New("The folder of a project must be an existing folder with its full path.")
	ErrSharedName    = errors.New("This is not a file name.")
	ErrSharedType    = errors.New("Only text, Markdown, code, pictures and PDF files can be shared. Save a Word file as PDF first.")
	ErrSharedNoPDF   = errors.New("This file has the name of a PDF, but it is not a PDF.")
	ErrSharedSecret  = errors.New("Files such as .env or a private key are not shared: every session would send them to its model.")
	ErrSharedSize    = errors.New("A shared text file can have at most 1 MB.")
	ErrNoProjects    = errors.New("Projects need a database. Set one in a terminal with konsolai /set database, then start Konsolai again. docs/install.md shows how, under Keep your sessions.")
)

// ProjectsService is the optional extension for projects: sessions that share
// files and rules. Only a database keeps them, so Memory does not have it.
type ProjectsService interface {
	SharedProjects(ctx context.Context, profile string) ([]store.SharedProject, error)
	SharedProject(ctx context.Context, profile string, id int64) (store.SharedProject, error)
	CreateSharedProject(ctx context.Context, profile, name, folder string) (store.SharedProject, error)
	UpdateSharedProject(ctx context.Context, profile string, id int64, c store.SharedProjectChange) (store.SharedProject, error)
	// AddSharedNote, ChangeSharedNote and RemoveSharedNote change one note. at
	// counts from 0, and was is the text that the user saw there.
	AddSharedNote(ctx context.Context, profile string, id int64, text string) (store.SharedProject, error)
	ChangeSharedNote(ctx context.Context, profile string, id int64, at int, was, text string) (store.SharedProject, error)
	RemoveSharedNote(ctx context.Context, profile string, id int64, at int, was string) (store.SharedProject, error)
	DeleteSharedProject(ctx context.Context, profile string, id int64) error
	AllowSharedHost(ctx context.Context, id int64, host string) error
	ForbidSharedHost(ctx context.Context, profile string, id int64, host string) (store.SharedProject, error)
	SharedFiles(ctx context.Context, projectID int64) ([]store.SharedFile, error)
	SharedFile(ctx context.Context, projectID, id int64) (store.SharedFile, error)
	// SaveSharedFile checks the file first, see CheckSharedFile. Of a PDF it
	// stores the text.
	SaveSharedFile(ctx context.Context, projectID int64, name string, content []byte) (store.SharedFile, error)
	DeleteSharedFile(ctx context.Context, projectID, id int64) error
	// SessionSharedProject returns false for a chat outside any project.
	SessionSharedProject(ctx context.Context, sessionID string) (store.SharedProject, bool, error)
	SharedProjectSessions(ctx context.Context, profile string, id int64, limit int) ([]store.Session, error)
	SharedProjectsOfSessions(ctx context.Context, profile string, ids []string) (map[string]store.SessionProject, error)
	SetSessionSharedProject(ctx context.Context, profile, sessionID string, id *int64) error
}

// Projects returns the projects of a service, or ErrNoProjects.
func Projects(svc Service) (ProjectsService, error) {
	if p, ok := svc.(ProjectsService); ok && p != nil {
		return p, nil
	}
	return nil, ErrNoProjects
}

// ProjectErrorText is an error of ProjectsService in words for the user, or ""
// for one that is not the user's.
func ProjectErrorText(err error) string {
	for _, known := range []error{ErrProjectName, ErrProjectRules, ErrProjectNote, ErrProjectFolder, ErrSharedName, ErrSharedType, ErrSharedNoPDF, ErrSharedSecret, ErrSharedSize, ErrNoProjects,
		pictures.ErrType, pictures.ErrSize, pictures.ErrClean, pictures.ErrTurn} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	for _, known := range []error{pdftext.ErrNoTool, pdftext.ErrSize, pdftext.ErrTooLong, pdftext.ErrNoText, pdftext.ErrBroken, pdftext.ErrLocked, pdftext.ErrTime, pdftext.ErrNoMemory} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	var teams *store.ProjectTeamsError
	if errors.As(err, &teams) {
		return projectTeams(teams)
	}
	var noSandbox *pdftext.NoSandboxError
	if errors.As(err, &noSandbox) {
		return noSandbox.Error()
	}
	switch {
	case errors.Is(err, store.ErrNoSharedProject):
		return "There is no such project."
	case errors.Is(err, store.ErrNoSharedFile):
		return "There is no such file in the project."
	case errors.Is(err, store.ErrSharedNameTaken):
		return "Another project has this name."
	case errors.Is(err, store.ErrSharedFolderTaken):
		return "Another project has this folder."
	case errors.Is(err, store.ErrSharedNoteChanged):
		return "This note was changed somewhere else meanwhile."
	case errors.Is(err, store.ErrSharedNotesFull):
		return ErrProjectRules.Error()
	case errors.Is(err, store.ErrSharedFull):
		return fmt.Sprintf("A project can have at most %d files and %d MB.", store.MaxSharedFiles, store.MaxSharedBytes>>20)
	case errors.Is(err, store.ErrSessionNotFound):
		return "There is no such session."
	}
	return ""
}

// cleanProject checks what is not nil and brings it into its stored form.
func cleanProject(c store.SharedProjectChange) (store.SharedProjectChange, error) {
	if c.Name != nil {
		name := strings.Join(strings.Fields(*c.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxProjectName || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsGraphic(r) }) {
			return c, ErrProjectName
		}
		c.Name = &name
	}
	if c.Rules != nil {
		rules, err := cleanRules(*c.Rules)
		if err != nil {
			return c, err
		}
		c.Rules = &rules
	}
	if c.Folder != nil && *c.Folder != "" {
		if !filepath.IsAbs(*c.Folder) {
			return c, ErrProjectFolder
		}
		folder := filepath.Clean(*c.Folder)
		if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
			return c, ErrProjectFolder
		}
		// A session in a repository belongs to its root.
		folder = repo.Root(folder)
		c.Folder = &folder
	}
	return c, nil
}

func cleanRules(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > MaxRules {
		return "", ErrProjectRules
	}
	return text, nil
}

func cleanNote(text string) (string, error) {
	text, err := cleanRules(text)
	if err == nil && text == "" {
		err = ErrProjectNote
	}
	return text, err
}

// sharedPDF is a file whose text is not read yet.
const sharedPDF = "pdf"

// CheckSharedFile says what a file is and returns its stored form. The content
// decides, not the name.
func CheckSharedFile(name string, data []byte) (clean, kind string, content []byte, err error) {
	clean = path.Base(strings.ReplaceAll(name, `\`, "/"))
	clean = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsGraphic(r) || strings.ContainsRune(`<>"`, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(clean, "")))
	switch {
	case clean == "", clean == ".", clean == "..", clean == "/", len(clean) > maxFileName, redact.String(clean) != clean:
		return "", "", nil, ErrSharedName
	case redact.SensitivePath(clean):
		return "", "", nil, ErrSharedSecret
	}
	if pictures.TypeOf(data) != "" {
		_, data, err := pictures.New(clean, data)
		return clean, store.SharedPicture, data, err
	}
	pdf := strings.EqualFold(path.Ext(clean), ".pdf")
	if pdftext.Is(data) && (pdf || bytes.HasPrefix(data, []byte("%PDF-"))) {
		if !pdf {
			clean += ".pdf"
		}
		return clean, sharedPDF, data, nil
	}
	if pdf {
		return "", "", nil, ErrSharedNoPDF
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", "", nil, ErrSharedType
	}
	if len(data) > MaxSharedText {
		return "", "", nil, ErrSharedSize
	}
	return clean, store.SharedText, data, nil
}

func (p *Postgres) SharedProjects(ctx context.Context, profile string) ([]store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.SharedProjects(ctx, profile)
}

func (p *Postgres) SharedProject(ctx context.Context, profile string, id int64) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	return s.SharedProject(ctx, profile, id)
}

func (p *Postgres) CreateSharedProject(ctx context.Context, profile, name, folder string) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	c, err := cleanProject(store.SharedProjectChange{Name: &name, Folder: &folder})
	if err != nil {
		return store.SharedProject{}, err
	}
	return s.CreateSharedProject(ctx, profile, *c.Name, *c.Folder)
}

func (p *Postgres) UpdateSharedProject(ctx context.Context, profile string, id int64, c store.SharedProjectChange) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	if c, err = cleanProject(c); err != nil {
		return store.SharedProject{}, err
	}
	if c.Folder != nil && *c.Folder == "" && c.Name == nil {
		// Without a folder only the name is left.
		now, err := s.SharedProject(ctx, profile, id)
		if err != nil {
			return store.SharedProject{}, err
		}
		if now.Name == "" {
			c.Name = &now.Title
		}
	}
	return s.UpdateSharedProject(ctx, profile, id, c)
}

func (p *Postgres) AddSharedNote(ctx context.Context, profile string, id int64, text string) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	if text, err = cleanNote(text); err != nil {
		return store.SharedProject{}, err
	}
	return s.AddSharedNote(ctx, profile, id, text)
}

func (p *Postgres) ChangeSharedNote(ctx context.Context, profile string, id int64, at int, was, text string) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	if text, err = cleanNote(text); err != nil {
		return store.SharedProject{}, err
	}
	return s.ChangeSharedNote(ctx, profile, id, at, was, text)
}

func (p *Postgres) RemoveSharedNote(ctx context.Context, profile string, id int64, at int, was string) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	return s.RemoveSharedNote(ctx, profile, id, at, was)
}

func (p *Postgres) DeleteSharedProject(ctx context.Context, profile string, id int64) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.DeleteSharedProject(ctx, profile, id)
}

func (p *Postgres) AllowSharedHost(ctx context.Context, id int64, host string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.AllowSharedHost(ctx, id, host)
}

func (p *Postgres) ForbidSharedHost(ctx context.Context, profile string, id int64, host string) (store.SharedProject, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, err
	}
	return s.ForbidSharedHost(ctx, profile, id, host)
}

func (p *Postgres) SharedFiles(ctx context.Context, projectID int64) ([]store.SharedFile, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.SharedFiles(ctx, projectID)
}

func (p *Postgres) SharedFile(ctx context.Context, projectID, id int64) (store.SharedFile, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedFile{}, err
	}
	return s.SharedFile(ctx, projectID, id)
}

func (p *Postgres) SaveSharedFile(ctx context.Context, projectID int64, name string, content []byte) (store.SharedFile, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedFile{}, err
	}
	name, kind, content, err := CheckSharedFile(name, content)
	if err != nil {
		return store.SharedFile{}, err
	}
	if kind == sharedPDF {
		if content, err = pdftext.Shared().Text(ctx, content); err != nil {
			return store.SharedFile{}, err
		}
		kind = store.SharedText
	}
	return s.SaveSharedFile(ctx, projectID, name, kind, content)
}

func (p *Postgres) DeleteSharedFile(ctx context.Context, projectID, id int64) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.DeleteSharedFile(ctx, projectID, id)
}

func (p *Postgres) SessionSharedProject(ctx context.Context, sessionID string) (store.SharedProject, bool, error) {
	s, err := p.store()
	if err != nil {
		return store.SharedProject{}, false, err
	}
	return s.SessionSharedProject(ctx, sessionID)
}

func (p *Postgres) SharedProjectSessions(ctx context.Context, profile string, id int64, limit int) ([]store.Session, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.SharedProjectSessions(ctx, profile, id, limit)
}

func (p *Postgres) SharedProjectsOfSessions(ctx context.Context, profile string, ids []string) (map[string]store.SessionProject, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.SharedProjectsOfSessions(ctx, profile, ids)
}

func (p *Postgres) SetSessionSharedProject(ctx context.Context, profile, sessionID string, id *int64) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetSessionSharedProject(ctx, profile, sessionID, id)
}
