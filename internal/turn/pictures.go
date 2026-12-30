package turn

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// PictureMentions attaches each @file that is a picture and leaves its plain
// name in the text. The paths pass the same checks as every other @file.
func PictureMentions(cwd, text string) (string, []llm.Picture, error) {
	if cwd == "" {
		return text, nil, nil // a chat has no files
	}
	g, err := safety.NewAt(repo.Root(cwd), cwd)
	if err != nil {
		return text, nil, nil
	}
	var found []llm.Picture
	var failed error
	text = replaceMentions(text, func(tok string) (string, bool) {
		abs, err := g.ResolvePath(tok)
		if err != nil || failed != nil || redact.SensitivePath(abs) {
			return "", false
		}
		p, ok, err := readPicture(abs)
		if err != nil {
			failed = fmt.Errorf("%s: %w", tok, err)
		}
		if ok {
			found = append(found, p)
		}
		return tok, ok
	})
	return text, found, failed
}

// readPicture reports false for a file that is no picture. What the file says
// besides the pixels, such as the place of a photo, is not in the result.
func readPicture(path string) (llm.Picture, bool, error) {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return llm.Picture{}, false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return llm.Picture{}, false, nil
	}
	defer f.Close()
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	if pictures.TypeOf(head[:n]) == "" {
		return llm.Picture{}, false, nil
	}
	rest, err := io.ReadAll(io.LimitReader(f, pictures.MaxBytes))
	if err != nil {
		return llm.Picture{}, false, err
	}
	data := append(head[:n], rest...)
	info, data, err := pictures.New(filepath.Base(path), data)
	return llm.Picture{Info: info, Data: data}, err == nil, err
}

// AddPictures joins the pictures of one message. The same picture counts once.
func AddPictures(have, more []llm.Picture) ([]llm.Picture, error) {
	have = slices.Clip(have)
	for _, p := range more {
		if !slices.ContainsFunc(have, func(h llm.Picture) bool { return h.Hash == p.Hash }) {
			have = append(have, p)
		}
	}
	if len(have) > pictures.Max {
		return nil, pictures.ErrCount
	}
	return have, nil
}

// takePictures gives the request its pictures, before anything is sent. The
// error is a line for the user.
func (r *Runner) takePictures(cwd string, req *Request, text string) (string, error) {
	if !req.ReuseUserMessage {
		plain, named, err := PictureMentions(cwd, text)
		if err == nil {
			req.Pictures, err = AddPictures(req.Pictures, named)
		}
		if err != nil {
			return "", err
		}
		text = plain
		var shown []Attachment
		for _, p := range named {
			shown = append(shown, Attachment{Display: p.Name, Size: len(p.Data)})
		}
		r.printAttachments(shown)
	}
	if len(req.Pictures) == 0 {
		return text, nil
	}
	main := r.Profile.Roles.Main
	if req.General != nil {
		return "", errors.New("the general lead reads only the reports of the teams, no pictures")
	}
	if req.Team != nil {
		main = req.Team.Card.Lead.Model // they go to the lead only
		if !r.Profile.ReadsPictures(main) {
			return "", fmt.Errorf("%s, the model of the lead, cannot read pictures", main)
		}
	}
	if !r.Profile.ReadsPictures(main) {
		if other := r.Profile.PictureModel(); other != "" {
			return "", fmt.Errorf("%s cannot read pictures. %s can: /set model main %s", main, other, other)
		}
		return "", fmt.Errorf("%s cannot read pictures. If it can, run /set model vision %s on", main, main)
	}
	for i, p := range req.Pictures {
		if len(p.Data) == 0 {
			req.Pictures[i].Data, _ = pictures.Read(req.SessionID, p.Hash)
		}
		trace.Info("turn", "picture", "hash", p.Hash, "type", p.Type, "bytes", len(req.Pictures[i].Data))
	}
	return text, nil
}

// savePictures keeps the files beside the message that will name them.
func (r *Runner) savePictures(session string, ps []llm.Picture) {
	for _, p := range ps {
		if err := pictures.Save(session, p.Info, p.Data); err != nil {
			trace.Error("turn", "save picture", "error", err)
			r.warnLine("a picture could not be saved; later messages will not have it")
			return
		}
	}
}

// loadPictures returns the history with the bytes of its newest pictures: at
// most a message full, and at most an eighth of the window. The model reads a
// line of text for an older one.
func loadPictures(session string, history []llm.Message, window int) []llm.Message {
	left := min(max(window/8/llm.PictureTokens, 1), pictures.Max)
	out := slices.Clone(history)
	for i := len(out) - 1; i >= 0 && left > 0; i-- {
		if len(out[i].Pictures) == 0 {
			continue
		}
		out[i].Pictures = slices.Clone(out[i].Pictures)
		for j := len(out[i].Pictures) - 1; j >= 0 && left > 0; j-- {
			if data, err := pictures.Read(session, out[i].Pictures[j].Hash); err == nil {
				out[i].Pictures[j].Data = data
				left--
			}
		}
	}
	return out
}

// sayPictures lets the question before a remote model name the pictures of this
// turn, also those of a session that the turn may go on with. The returned func
// ends it.
func (r *Runner) sayPictures(ctx context.Context, mem *memory.Guard, req Request, cwd string, cands []ResumeCandidate) func() {
	m := r.Profile.Main()
	if !m.Remote() || !r.Profile.ReadsPictures(r.Profile.Roles.Main) {
		return func() {}
	}
	host := config.URLHost(m.Endpoint)
	if asked, _, _ := config.Runtime().Remote().ChatSnapshot(r.chat(), host); asked {
		return func() {}
	}
	found := len(req.Pictures) > 0
	if id := cmp.Or(req.SessionID, req.ResumeSession); id != "" {
		cands = []ResumeCandidate{{ID: id}}
	} else if req.New {
		cands = nil
	}
	for _, c := range cands {
		if found {
			break
		}
		msgs := c.Messages
		if len(msgs) == 0 {
			msgs = LoadCompacted(ctx, mem, c.ID, r.Profile.Name, cwd)
		}
		found = slices.ContainsFunc(msgs, func(m llm.Message) bool { return len(m.Pictures) > 0 })
	}
	if !found {
		return func() {}
	}
	r.session.pictures = host
	return config.Runtime().Remote().SendsPictures(host)
}

// needsMain reports whether an answer needs the model that got the pictures.
func needsMain(req Request, history []llm.Message) bool {
	return len(req.Pictures) > 0 || agent.CarriesPictures(history)
}
