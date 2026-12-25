// Package pictures checks and cleans the pictures of user messages and keeps their files,
// one folder for each session.
package pictures

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/redact"
)

const (
	// Max is how many pictures one message can carry.
	Max = 6
	// MaxBytes is the most one picture can have.
	MaxBytes = 8 << 20
	// maxName is in characters.
	maxName = 120
)

// The texts are for the user.
var (
	ErrType  = errors.New("Only PNG, JPEG, GIF and WebP pictures can be sent.")
	ErrCount = errors.New("At most 6 pictures in one message.")
	ErrSize  = errors.New("A picture can have at most 8 MB.")
)

// Info describes a stored picture. It is all that is kept beside the file.
type Info struct {
	Hash   string `json:"hash"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// TypeOf tells the type of a picture by its first 12 bytes, or "".
func TypeOf(head []byte) string {
	s := string(head[:min(len(head), 12)])
	switch {
	case strings.HasPrefix(s, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case strings.HasPrefix(s, "\xff\xd8\xff"):
		return "image/jpeg"
	case strings.HasPrefix(s, "GIF87a"), strings.HasPrefix(s, "GIF89a"):
		return "image/gif"
	case strings.HasPrefix(s, "RIFF") && strings.HasSuffix(s, "WEBP"):
		return "image/webp"
	}
	return ""
}

// Check describes the picture in data. It never trusts the name.
func Check(name string, data []byte) (Info, error) {
	if len(data) > MaxBytes {
		return Info{}, ErrSize
	}
	info := Info{Type: TypeOf(data)}
	switch info.Type {
	case "":
		return Info{}, ErrType
	case "image/webp":
		info.Width, info.Height = webpSize(data)
	default:
		if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			info.Width, info.Height = c.Width, c.Height
		}
	}
	if info.Width < 1 || info.Height < 1 {
		return Info{}, ErrType
	}
	sum := sha256.Sum256(data)
	info.Hash, info.Name = hex.EncodeToString(sum[:]), cleanName(name)
	return info, nil
}

// webpSize reads the header of the first chunk; 0 means that it is broken.
func webpSize(b []byte) (width, height int) {
	if len(b) < 30 {
		return 0, 0
	}
	u16 := func(at int) int { return int(binary.LittleEndian.Uint16(b[at:])) }
	switch string(b[12:16]) {
	case "VP8 ":
		if string(b[23:26]) == "\x9d\x01\x2a" {
			return u16(26) & 0x3fff, u16(28) & 0x3fff
		}
	case "VP8L":
		if b[20] == 0x2f {
			bits := int(binary.LittleEndian.Uint32(b[21:]))
			return bits&0x3fff + 1, bits>>14&0x3fff + 1
		}
	case "VP8X":
		return u16(24) + int(b[26])<<16 + 1, u16(27) + int(b[29])<<16 + 1
	}
	return 0, 0
}

// cleanName keeps the last part of a file name, on one line and without the
// brackets that end a picture's line of text for the model.
func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if !unicode.IsGraphic(r) || r == '[' || r == ']' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	switch name = strings.TrimSpace(redact.String(name)); name {
	case "", ".", "..", "/":
		return "picture"
	}
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName])
	}
	return name
}

// Line is the picture as text, for a reader that gets no picture. why can be "".
func (p Info) Line(why string) string {
	if why != "" {
		why = "; " + why
	}
	return fmt.Sprintf("[picture: %s, %dx%d%s]", p.Name, p.Width, p.Height, why)
}

// Note stands for n pictures where only text goes: "[1 picture]". It is "" for
// none.
func Note(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "[1 picture]"
	}
	return fmt.Sprintf("[%d pictures]", n)
}
