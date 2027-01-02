package team

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/jpeg"
	"path"
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// saveShot keeps the picture of the widest screen as a file of the copy, and says what came
// of it. The whole page can be very long, so it is the part that one sees first.
func saveShot(ctx context.Context, box *staging.Box, name string, seen agent.PageSeen) string {
	rel := path.Clean(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	if ext := strings.ToLower(path.Ext(rel)); !goodPath(rel) || ext != ".jpg" && ext != ".jpeg" || safety.DependencyFolder(rel) != "" {
		return "The picture was not kept: save needs a path in the project that ends with .jpg."
	}
	if seen.Look == nil || seen.Look.Why != "" || len(seen.Look.Views) == 0 {
		return "The picture was not kept: nobody saw the page."
	}
	if seen.Secret {
		return "The picture was not kept: a secret is on the page."
	}
	wide := seen.Look.Views[0]
	for _, v := range seen.Look.Views {
		if v.Width > wide.Width {
			wide = v
		}
	}
	data, err := firstScreen(wide.Picture)
	if err != nil {
		return "The picture was not kept: there is none."
	}
	old, err := box.Read(ctx, rel)
	if err != nil {
		return "The picture was not kept: " + err.Error()
	}
	if err := box.Stage(ctx, rel, old, data); err != nil {
		return "The picture was not kept: " + err.Error()
	}
	return "The picture is kept as " + rel + "."
}

// firstScreen cuts a picture of a page to what stands on the screen before one scrolls.
func firstScreen(picture []byte) ([]byte, error) {
	from, err := jpeg.Decode(bytes.NewReader(picture))
	if err != nil {
		return nil, err
	}
	b := from.Bounds()
	tall := b.Dx() * 10 / 16
	if b.Dx() < 700 {
		tall = b.Dx() * 2 // a phone
	}
	if b.Dy() <= tall {
		return picture, nil
	}
	to := image.NewRGBA(image.Rect(0, 0, b.Dx(), tall))
	draw.Draw(to, to.Bounds(), from, b.Min, draw.Src)
	var out bytes.Buffer
	err = jpeg.Encode(&out, to, &jpeg.Options{Quality: 90})
	return out.Bytes(), err
}
