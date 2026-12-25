package pictures

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"sync"
)

const (
	// maxTurn and maxTurnPlain are the most pixels of a picture that is turned. A
	// plain JPEG needs far less memory for each than any other.
	maxTurn      = 16 << 20
	maxTurnPlain = 50 << 20
)

// turning lets one picture at a time use that much memory.
var turning sync.Mutex

// decode reads the pixels when there are not too many.
func decode(data []byte, most int64) (image.Image, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrClean
	}
	if c.ColorModel == color.CMYKModel {
		most = maxTurn
	}
	if int64(c.Width)*int64(c.Height) > most {
		return nil, ErrTurn
	}
	m, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrClean
	}
	return m, nil
}

func turnJPEG(p jpegParts) ([]byte, error) {
	turning.Lock()
	defer turning.Unlock()
	most := int64(maxTurnPlain)
	if p.progressive {
		most = maxTurn
	}
	m, err := decode(p.file(), most)
	if err != nil {
		return nil, err
	}
	space := "RGB "
	switch m.(type) {
	case *image.Gray:
		space = "GRAY"
	case *image.CMYK:
		space = "" // it is written as RGB, so the profile no longer fits
	}
	if len(p.profile) < 20 || string(p.profile[16:20]) != space {
		p.profile = nil
	}
	m = turned(m, p.side)
	for _, quality := range []int{92, 85, 75} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: quality}); err != nil {
			return nil, ErrTurn // a side has more pixels than a JPEG can have
		}
		done := jpegParts{profile: p.profile, rest: b.Bytes()[2:]}
		if out := done.file(); len(out) <= MaxBytes {
			return out, nil
		}
	}
	return nil, ErrSize
}

// turnPNG turns a clean PNG. colors are the parts that say how its numbers become
// colors.
func turnPNG(data, colors []byte, side int) ([]byte, error) {
	turning.Lock()
	defer turning.Unlock()
	m, err := decode(data, maxTurn)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, turned(m, side)); err != nil {
		return nil, ErrTurn
	}
	const head = 8 + 25 // the mark of the type, and the size
	out := append(append(bytes.Clone(b.Bytes()[:head]), colors...), b.Bytes()[head:]...)
	if len(out) > MaxBytes {
		return nil, ErrSize
	}
	return out, nil
}

// from says which pixel of a picture of w x h comes to x, y when it is turned.
func from(side, w, h, x, y int) (int, int) {
	switch side {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	}
	return x, y
}

// size of a picture of w x h when it is turned.
func size(side, w, h int) (int, int) {
	if side >= 5 {
		return h, w
	}
	return w, h
}

// turned returns the picture the way it is meant to be seen.
func turned(m image.Image, side int) image.Image {
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	tw, th := size(side, w, h)
	switch m := m.(type) {
	case *image.Gray:
		out := image.NewGray(image.Rect(0, 0, tw, th))
		turnPlane(out.Pix, out.Stride, m.Pix, m.Stride, w, h, side)
		return out
	case *image.YCbCr:
		ratio := m.SubsampleRatio
		wide, high := 1, 1
		switch ratio {
		case image.YCbCrSubsampleRatio444:
		case image.YCbCrSubsampleRatio420:
			wide, high = 2, 2
		case image.YCbCrSubsampleRatio422:
			if wide = 2; side >= 5 {
				ratio = image.YCbCrSubsampleRatio440
			}
		case image.YCbCrSubsampleRatio440:
			if high = 2; side >= 5 {
				ratio = image.YCbCrSubsampleRatio422
			}
		default:
			return turnedView{m, side}
		}
		out := image.NewYCbCr(image.Rect(0, 0, tw, th), ratio)
		cw, ch := (w+wide-1)/wide, (h+high-1)/high
		turnPlane(out.Y, out.YStride, m.Y, m.YStride, w, h, side)
		turnPlane(out.Cb, out.CStride, m.Cb, m.CStride, cw, ch, side)
		turnPlane(out.Cr, out.CStride, m.Cr, m.CStride, cw, ch, side)
		return out
	}
	return turnedView{m, side}
}

func turnPlane(dst []byte, dstStride int, src []byte, srcStride, w, h, side int) {
	tw, th := size(side, w, h)
	for y := range th {
		row := dst[y*dstStride:][:tw]
		fx, fy := from(side, w, h, 0, y)
		nx, ny := from(side, w, h, 1, y)
		at, step := fy*srcStride+fx, (ny-fy)*srcStride+nx-fx
		for x := range row {
			row[x] = src[at]
			at += step
		}
	}
}

// turnedView is a turned picture of any other kind.
type turnedView struct {
	image.Image
	side int
}

func (t turnedView) ColorModel() color.Model {
	if _, ok := t.Image.ColorModel().(color.Palette); ok {
		return color.NRGBAModel
	}
	return t.Image.ColorModel()
}

func (t turnedView) Bounds() image.Rectangle {
	w, h := size(t.side, t.Image.Bounds().Dx(), t.Image.Bounds().Dy())
	return image.Rect(0, 0, w, h)
}

func (t turnedView) At(x, y int) color.Color {
	r := t.Image.Bounds()
	x, y = from(t.side, r.Dx(), r.Dy(), x, y)
	return t.Image.At(r.Min.X+x, r.Min.Y+y)
}
