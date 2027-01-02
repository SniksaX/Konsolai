package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// pictureBodyBytes limits the body of a turn that is sent as a form.
const pictureBodyBytes = pictures.Max*pictures.MaxBytes + maxBodyBytes

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions/{id}/pictures/{hash}", s.picture)
		mux.HandleFunc("/api/sessions/{id}/pictures/{hash}", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/questions/{question}/pictures/{hash}", s.questionPicture)
		mux.HandleFunc("/api/questions/{question}/pictures/{hash}", fileMethodNotAllowed)
	})
}

// isTurnForm reports a turn with pictures, the only body over maxBodyBytes.
func isTurnForm(r *http.Request) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && kind == "multipart/form-data" && r.Method == http.MethodPost && r.URL.Path == "/api/turns"
}

var errTurnForm = errors.New("invalid turn request")

// readTurnForm reads the part "request", which is the JSON body of a turn
// without pictures, and then the parts "picture".
func readTurnForm(r *http.Request) (TurnRequest, error) {
	var req TurnRequest
	form, err := r.MultipartReader()
	if err != nil {
		return req, errTurnForm
	}
	part, err := form.NextPart()
	if err != nil || part.FormName() != "request" ||
		json.NewDecoder(io.LimitReader(part, maxBodyBytes+1)).Decode(&req) != nil {
		return req, errTurnForm
	}
	var found []llm.Picture
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return req, formError(err)
		}
		if part.FormName() != "picture" {
			return req, errTurnForm
		}
		if len(found) == pictures.Max {
			return req, pictures.ErrCount
		}
		p, err := readPicturePart(part)
		if err != nil {
			return req, err
		}
		found = append(found, p)
	}
	if len(found) == 0 || strings.TrimSpace(req.Text) == "" {
		return req, errTurnForm
	}
	req.Pictures, err = turn.AddPictures(nil, found)
	return req, err
}

func readPicturePart(part *multipart.Part) (llm.Picture, error) {
	data, err := io.ReadAll(io.LimitReader(part, pictures.MaxBytes+1))
	if err != nil {
		return llm.Picture{}, formError(err)
	}
	info, data, err := pictures.New(part.FileName(), data)
	return llm.Picture{Info: info, Data: data}, err
}

func formError(err error) error {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		return pictures.ErrSize
	}
	return errTurnForm
}

func writePictureError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, pictures.ErrSize) {
		status = http.StatusRequestEntityTooLarge
	}
	writeError(w, status, "bad_request", err.Error())
}

// takePictures adds the pictures that the text names with @ and refuses all of
// them for a model that cannot read them. Nothing is stored yet. It reports
// false when it wrote the answer.
func (s *Server) takePictures(w http.ResponseWriter, r *http.Request, req *TurnRequest) bool {
	if !req.ReuseUserMessage && strings.Contains(req.Text, "@") {
		text, named, err := turn.PictureMentions(s.turnFolder(r.Context(), *req), req.Text)
		if err == nil {
			req.Pictures, err = turn.AddPictures(req.Pictures, named)
		}
		if err != nil {
			writePictureError(w, err)
			return false
		}
		req.Text = text
	}
	if len(req.Pictures) == 0 {
		return true
	}
	if name, can := s.readsPictures(req.Model); !can {
		writeError(w, http.StatusBadRequest, "no_vision", name+" cannot read pictures")
		return false
	}
	return true
}

// turnFolder is the folder that the turn will run in, see turnSessionID.
func (s *Server) turnFolder(ctx context.Context, req TurnRequest) string {
	if req.SessionID != "" && s.opts.Sessions != nil {
		if sess, err := s.opts.Sessions.SessionByID(ctx, req.SessionID); err == nil {
			return sess.CWD
		}
	}
	if req.Workspace != "" || req.Kind == store.KindChat {
		return req.Workspace
	}
	return s.opts.CWD
}

// liveVision fills in which models can read pictures, and adds the configured
// ones that can and have no role, so that the page can switch to one. The
// setting can change while the server runs; a model that the config does not
// know keeps its value.
func (s *Server) liveVision(models []Model) []Model {
	cfg := s.configService().Snapshot()
	out := slices.Clone(models)
	listed := map[string]bool{"main": true, "fast": true, "": true}
	for i, m := range out {
		name := roleModel(cfg.Roles.Main, cfg.Roles.Fast, m.Name)
		listed[name] = true
		if cfg.Models[name].Endpoint != "" {
			out[i].Vision = cfg.ReadsPictures(name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Models)) {
		if m := cfg.Models[name]; !listed[name] && m.Endpoint != "" && cfg.ReadsPictures(name) {
			out = append(out, Model{Name: name, Model: m.Model, Remote: m.Remote(), Status: "checking", Vision: true})
		}
	}
	return out
}

// roleModel is the config name behind a label of the model list.
func roleModel(main, fast, label string) string {
	switch label {
	case "main":
		return main
	case "fast":
		return fast
	}
	return label
}

// readsPictures returns the model of a turn by the name that the user knows. An
// unknown one passes: the turn itself checks again.
func (s *Server) readsPictures(selected string) (name string, can bool) {
	m, ok := s.modelRow(selected)
	if !ok {
		return "", true
	}
	cfg := s.configService().Snapshot()
	name = cmp.Or(m.Entry, roleModel(cfg.Roles.Main, cfg.Roles.Fast, m.Name))
	if _, known := cfg.Models[name]; !known {
		name = m.Model
	}
	return name, m.Vision
}

// picture serves a picture that a message of the session carries.
func (s *Server) picture(w http.ResponseWriter, r *http.Request) {
	id, hash := r.PathValue("id"), r.PathValue("hash")
	if !s.hasPicture(r.Context(), id, hash) {
		writeError(w, http.StatusNotFound, "not_found", "picture not found")
		return
	}
	data, err := pictures.Read(id, hash)
	kind := pictures.TypeOf(data)
	if err != nil || kind == "" {
		writeError(w, http.StatusNotFound, "not_found", "picture not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// questionPicture serves a picture that a look at the changes took, while the
// question that shows it is open. It is only in memory, and gone with the answer.
func (s *Server) questionPicture(w http.ResponseWriter, r *http.Request) {
	writeLookPicture(w, s.lookPicture(r.PathValue("question"), r.PathValue("hash")))
}

// writeLookPicture serves a picture of a look. Nothing keeps it.
func writeLookPicture(w http.ResponseWriter, data []byte) {
	kind := pictures.TypeOf(data)
	if kind == "" {
		writeError(w, http.StatusNotFound, "not_found", "picture not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) lookPicture(question, hash string) []byte {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	for _, lt := range s.turns {
		lt.mu.Lock()
		p := lt.pending[question]
		lt.mu.Unlock()
		if p == nil || p.q.Review == nil || p.q.Review.Look == nil {
			continue
		}
		for _, v := range p.q.Review.Look.Views {
			if v.Hash == hash && hash != "" {
				return v.Picture
			}
		}
	}
	return nil
}

func (s *Server) hasPicture(ctx context.Context, id, hash string) bool {
	if s.opts.Sessions == nil {
		return false
	}
	sess, err := s.opts.Sessions.SessionByID(ctx, id)
	if err != nil || sess.Profile != s.opts.Profile {
		return false
	}
	for before, more := 0, true; more; {
		var msgs []store.Message
		if msgs, more, err = s.opts.Sessions.LoadMessagesPage(ctx, id, MaxMessagePage, before); err != nil || len(msgs) == 0 {
			return false
		}
		for _, m := range msgs {
			if slices.ContainsFunc(m.Attachments, func(p pictures.Info) bool { return p.Hash == hash }) {
				return true
			}
		}
		before = msgs[0].Seq
	}
	return false
}

// withPictures adds a line for each picture to the text of a message, for the
// trajectory. It never has the bytes.
func withPictures(m store.Message) string {
	text := m.Content
	for _, p := range m.Attachments {
		text += "\n" + p.Line(p.Type+", "+p.Hash[:min(len(p.Hash), 12)])
	}
	return text
}
