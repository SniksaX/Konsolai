package llm

import (
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/SniksaX/Konsolai/internal/pictures"
)

// PictureTokens is what one picture counts in a prompt estimate. DeepSeek counts
// at most this many, whatever the size of the picture.
const PictureTokens = 1024

// Picture belongs to a user message. Data is read for a request and is never
// written anywhere else. Without it the model gets a line of text.
type Picture struct {
	pictures.Info
	Data []byte `json:"-"`
}

// Text is the message for a reader that gets no pictures: its text and a short
// note.
func (m Message) Text() string {
	if note := pictures.Note(len(m.Pictures)); note != "" {
		return m.Content + "\n" + note
	}
	return m.Content
}

// SetVision says whether the model can read pictures. While it cannot, a message
// with pictures is sent as text that names them.
func (c *Client) SetVision(on bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.vision = on
	c.mu.Unlock()
}

// ReadsPictures reports what SetVision said.
func (c *Client) ReadsPictures() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.vision
}

func (c *Client) pictureTokens(msgs []Message) int {
	if !c.ReadsPictures() {
		return 0
	}
	n := 0
	for _, m := range msgs {
		for _, p := range m.Pictures {
			if len(p.Data) > 0 {
				n += PictureTokens
			}
		}
	}
	return n
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type pictureMessage struct {
	Role    Role          `json:"role"`
	Content []contentPart `json:"content"`
}

// wireMessages is the message list of a request. Without a picture it is msgs
// itself, so the bytes stay the same for every server and its cache.
func wireMessages(msgs []Message, vision, reasoning bool) any {
	found := reasoning
	for _, m := range msgs {
		found = found || len(m.Pictures) > 0
	}
	if !found {
		return msgs
	}
	out := make([]any, len(msgs))
	for i, m := range msgs {
		if out[i] = wireMessage(m, vision); reasoning && m.Role == RoleAssistant {
			out[i] = reasonedMessage{m, m.ReasoningContent}
		}
	}
	return out
}

func wireMessage(m Message, vision bool) any {
	var images []contentPart
	for _, p := range m.Pictures {
		switch {
		case !vision:
			m.Content += "\n" + p.Line("this model cannot read pictures")
		case len(p.Data) == 0:
			m.Content += "\n" + p.Line("no longer attached")
		default:
			url := "data:" + p.Type + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
			images = append(images, contentPart{Type: "image_url", ImageURL: &imageURL{URL: url}})
		}
	}
	m.Pictures = nil
	if len(images) == 0 {
		return m
	}
	return pictureMessage{Role: m.Role, Content: append([]contentPart{{Type: "text", Text: m.Content}}, images...)}
}

var dataURL = regexp.MustCompile(`data:image/[a-z]+;base64,[A-Za-z0-9+/=]*`)

// withoutPictures takes the pictures out of an error text: a server may repeat
// the request in it.
func withoutPictures(s string) string {
	if !strings.Contains(s, "data:image/") {
		return s
	}
	return dataURL.ReplaceAllString(s, "[picture]")
}

// PictureInfos describes the pictures of the message, without their bytes.
func (m Message) PictureInfos() []pictures.Info {
	var out []pictures.Info
	for _, p := range m.Pictures {
		out = append(out, p.Info)
	}
	return out
}

// PicturesOf is the counterpart of PictureInfos: pictures without bytes.
func PicturesOf(infos []pictures.Info) []Picture {
	var out []Picture
	for _, info := range infos {
		out = append(out, Picture{Info: info})
	}
	return out
}
