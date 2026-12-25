package pictures

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"
)

// secret stands for everything that must not be in a clean picture.
const secret = "SECRET-PLACE"

func segment(marker byte, body string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2)), body...)
}

// tiffOf is EXIF data with an orientation and a camera name.
func tiffOf(order binary.AppendByteOrder, side uint16) string {
	mark := map[bool]string{true: "II*\x00", false: "MM\x00*"}[order.String() == "LittleEndian"]
	b := order.AppendUint32([]byte(mark), 8)
	b = order.AppendUint16(b, 2)
	b = order.AppendUint32(order.AppendUint16(order.AppendUint16(b, 0x010f), 2), uint32(len(secret))) // the maker
	b = order.AppendUint32(b, 38)
	b = order.AppendUint32(order.AppendUint16(order.AppendUint16(b, 0x0112), 3), 1)
	b = order.AppendUint16(order.AppendUint16(b, side), 0)
	return string(order.AppendUint32(b, 0)) + secret
}

// profileOf is a color profile that names its device.
func profileOf(space string) []byte {
	b := make([]byte, 128)
	copy(b[4:], "SECR")
	copy(b[12:], "mntr"+space+"XYZ ")
	copy(b[36:], "acsp")
	copy(b[48:], "SECR")
	parts := []struct{ name, data string }{{"desc", "desc\x00\x00\x00\x00" + secret}, {"rXYZ", "XYZ \x00\x00\x00\x00red-12-bytes"}, {"rTRC", "curv\x00\x00\x00\x00\x00\x00\x00\x00"}, {"mmod", "mmod\x00\x00\x00\x00" + secret}}
	b = binary.BigEndian.AppendUint32(b, uint32(len(parts)))
	at := len(b) + 12*len(parts)
	var data string
	for _, p := range parts {
		b = binary.BigEndian.AppendUint32(append(b, p.name...), uint32(at+len(data)))
		b = binary.BigEndian.AppendUint32(b, uint32(len(p.data)))
		data += p.data
	}
	b = append(b, data...)
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}

// corners is a picture with another color in each corner, so that every way to
// turn it looks different.
func corners(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{A: 255}
			if x < w/2 {
				c.R = 230
			}
			if y < h/2 {
				c.G = 230
			}
			if x >= w/2 && y >= h/2 {
				c.B = 230
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func plainJPEG(t testing.TB, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const jfif = "JFIF\x00\x01\x01\x01\x00\x48\x00\x48"

// photo is a JPEG as a camera writes it.
func photo(t testing.TB, m image.Image, side uint16, order binary.AppendByteOrder) []byte {
	plain := plainJPEG(t, m)
	b := append([]byte{}, plain[:2]...)
	b = append(b, segment(0xe0, jfif+"\x01\x01"+secret[:3])...)
	b = append(b, segment(0xe0, "JFXX\x00\x10"+secret)...)
	b = append(b, segment(0xe1, "Exif\x00\x00"+tiffOf(order, side))...)
	b = append(b, segment(0xe1, "http://ns.adobe.com/xap/1.0/\x00"+secret)...)
	b = append(b, segment(0xe2, profileMark+"\x01\x01"+string(profileOf("RGB ")))...)
	b = append(b, segment(0xe2, "MPF\x00"+secret)...)
	b = append(b, segment(0xed, "Photoshop 3.0\x00"+secret)...)
	b = append(b, segment(0xfe, secret)...)
	b = append(append(b, 0xff, 0xff), segment(0xef, secret)[1:]...) // a marker with a fill byte
	b = append(b, plain[2:]...)
	return append(append(b, plain...), secret...) // a second picture and more
}

func chunkPNG(kind, body string) []byte { return pngChunk(kind, []byte(body)) }

func photoPNG(t testing.TB, side uint16) []byte {
	var b, z bytes.Buffer
	if err := png.Encode(&b, corners(6, 4)); err != nil {
		t.Fatal(err)
	}
	w := zlib.NewWriter(&z)
	_, _ = w.Write(profileOf("RGB "))
	_ = w.Close()
	plain := b.Bytes()
	out := append([]byte{}, plain[:33]...)
	for _, c := range [][2]string{{"iCCP", secret + "\x00\x00" + z.String()}, {"tEXt", "Author\x00" + secret}, {"zTXt", "a\x00\x00" + secret}, {"iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00" + secret},
		{"eXIf", tiffOf(binary.BigEndian, side)}, {"tIME", secret[:7]}, {"prVt", secret}, {"pHYs", "\x00\x00\x0b\x13\x00\x00\x0b\x13\x01"}} {
		out = append(out, chunkPNG(c[0], c[1])...)
	}
	return append(append(out, plain[33:]...), secret...)
}

func photoGIF(t testing.TB) []byte {
	pal := color.Palette{color.Black, color.White}
	a, c := image.NewPaletted(image.Rect(0, 0, 7, 5), pal), image.NewPaletted(image.Rect(0, 0, 7, 5), pal)
	c.Pix[3] = 1
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{a, c}, Delay: []int{5, 9}, LoopCount: 3}); err != nil {
		t.Fatal(err)
	}
	plain := b.Bytes()
	at := 13 + 3<<(plain[10]&7+1)
	if plain[10]&0x80 == 0 {
		at = 13
	}
	out := append([]byte{}, plain[:at]...)
	block := func(s string) string { return string(rune(len(s))) + s + "\x00" }
	out = append(out, "\x21\xfe"+block(secret)...)
	out = append(out, "\x21\xff\x0bXMP DataXMP"+block(secret)...)
	out = append(out, "\x21\xf9\x04\x00\x01\x00\x00\x00\x21\x01\x0c123456789012"+block(secret)...)
	return append(append(out, plain[at:]...), secret...)
}

func riff(chunks ...string) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WEBP")
	for i := 0; i < len(chunks); i += 2 {
		b = webpChunk(b, chunks[i], []byte(chunks[i+1]))
	}
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return b
}

const (
	webpPixels = "\x00\x00\x00\x9d\x01\x2a\x07\x00\x05\x00pixels!"
	webpHead   = "\x3c\x00\x00\x00\x06\x00\x00\x04\x00\x00" // profile, alpha, EXIF, XMP
)

func photoWebP(side uint16) []byte {
	return append(riff("VP8X", webpHead, "ICCP", string(profileOf("RGB ")), "ALPH", "abc", "VP8 ", webpPixels, "VP8 ", secret,
		"EXIF", tiffOf(binary.LittleEndian, side), "XMP ", secret, "note", secret), secret...)
}

func loopWebP() []byte {
	frame := strings.Repeat("\x00", 16) + string(riff("ALPH", "abc", "VP8 ", webpPixels, "note", secret)[12:])
	return riff("VP8X", "\x0e"+webpHead[1:], "ANIM", "\x00\x00\x00\x00\x00\x00", "ANMF", frame, "ANMF", frame, "XMP ", secret)
}

// Nothing but pixels and colors is left, and the pixels of a photo that lies
// right are the same bytes. A second time changes nothing.
func TestCleanRemovesWhatIsNoPixel(t *testing.T) {
	for name, data := range map[string][]byte{
		"photo.jpg": photo(t, corners(48, 32), 1, binary.BigEndian), "turned.jpg": photo(t, corners(48, 32), 6, binary.LittleEndian),
		"shot.png": photoPNG(t, 1), "turned.png": photoPNG(t, 8), "loop.gif": photoGIF(t), "photo.webp": photoWebP(1), "loop.webp": loopWebP(),
	} {
		if !bytes.Contains(data, []byte(secret)) {
			t.Fatalf("%s: the test has nothing to find", name)
		}
		info, got, err := New(name, data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, bad := range []string{secret, "SECR", "Exif", "MPF", "JFXX", "Photoshop", "ns.adobe", "XMP", "eXIf", "EXIF"} {
			if bytes.Contains(got, []byte(bad)) {
				t.Errorf("%s: %q is still there", name, bad)
			}
		}
		if want, err := Check(name, got); err != nil || want != info {
			t.Errorf("%s: %+v, want %+v (%v)", name, info, want, err)
		}
		again, twice, err := New(name, got)
		if err != nil || again != info || !bytes.Equal(twice, got) {
			t.Errorf("%s: a clean picture changed (%v)", name, err)
		}
	}

	_, got, _ := New("a.jpg", photo(t, corners(48, 32), 1, binary.BigEndian))
	plain := plainJPEG(t, corners(48, 32))
	if !bytes.HasSuffix(got, plain[2:]) || !bytes.Contains(got, segment(0xe0, jfif+"\x00\x00")) || !bytes.Contains(got, []byte("red-12-bytes")) {
		t.Error("the pixels, the size of a point or the colors of the JPEG changed")
	}
	_, got, _ = New("a.png", photoPNG(t, 1))
	if !bytes.Contains(got, []byte("iCCPicc\x00\x00")) || !bytes.Contains(got, []byte("pHYs")) {
		t.Error("the colors of the PNG are gone")
	}
	_, got, err := New("a.gif", photoGIF(t))
	if g, decodeErr := gif.DecodeAll(bytes.NewReader(got)); err != nil || decodeErr != nil || len(g.Image) != 2 || g.LoopCount != 3 || g.Delay[1] != 9 || g.Image[1].Pix[3] != 1 {
		t.Errorf("the GIF changed: %v %v", err, decodeErr)
	}
	_, got, _ = New("a.webp", photoWebP(1))
	if got[20] != 0x30 || int(binary.LittleEndian.Uint32(got[4:])) != len(got)-8 || bytes.Count(got, []byte(webpPixels)) != 1 {
		t.Errorf("the WebP is broken: %q", got)
	}
	if _, got, _ = New("a.webp", loopWebP()); len(got) < 21 || got[20] != 0x02 || bytes.Count(got, []byte(webpPixels)) != 2 {
		t.Errorf("the animation is broken: %q", got)
	}
}

// Pictures as programs write them stay as they are, so their hash does too.
func TestCleanPicturesStay(t *testing.T) {
	var g bytes.Buffer
	if err := gif.Encode(&g, corners(7, 5), nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"a.png": pngOf(t, 7, 5), "a.jpg": plainJPEG(t, corners(7, 5)), "a.gif": g.Bytes(), "a.webp": riff("VP8 ", webpPixels),
	} {
		if _, got, err := New(name, data); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: %d bytes, want %d (%v)", name, len(got), len(data), err)
		}
	}
}

// The same photo from two places is one picture.
func TestTheHashIsThatOfTheCleanPicture(t *testing.T) {
	a := photo(t, corners(48, 32), 1, binary.BigEndian)
	b := bytes.ReplaceAll(a, []byte(secret), []byte("OTHER--PLACE"))
	one, _, err1 := New("a.jpg", a)
	two, _, err2 := New("a.jpg", b)
	if err := errors.Join(err1, err2); err != nil || bytes.Equal(a, b) || one.Hash != two.Hash {
		t.Errorf("%v: %s %s", err, one.Hash, two.Hash)
	}
}

// ways are the pixels of a 2 x 2 picture "ab/cd" after each way to turn it.
var ways = map[uint16]string{1: "abcd", 2: "badc", 3: "dcba", 4: "cdab", 5: "acbd", 6: "cadb", 7: "dbca", 8: "bdac"}

func cornersOf(m image.Image) string {
	var out strings.Builder
	r := m.Bounds()
	for _, p := range []image.Point{{r.Min.X + 2, r.Min.Y + 2}, {r.Max.X - 3, r.Min.Y + 2}, {r.Min.X + 2, r.Max.Y - 3}, {r.Max.X - 3, r.Max.Y - 3}} {
		red, green, blue, _ := m.At(p.X, p.Y).RGBA()
		switch {
		case red > 0x8000 && green > 0x8000:
			out.WriteByte('a')
		case green > 0x8000:
			out.WriteByte('b')
		case red > 0x8000:
			out.WriteByte('c')
		case blue > 0x8000:
			out.WriteByte('d')
		default:
			out.WriteByte('?')
		}
	}
	return out.String()
}

func TestPhotosAreTurned(t *testing.T) {
	big := func(m image.Image) image.Image { return m }
	odd := func(m image.Image) image.Image { return m.(*image.RGBA).SubImage(image.Rect(0, 0, 47, 31)) }
	for side, want := range ways {
		for name, shape := range map[string]func(image.Image) image.Image{"even": big, "odd": odd} {
			info, got, err := New("a.jpg", photo(t, shape(corners(48, 32)), side, binary.LittleEndian))
			if err != nil {
				t.Fatalf("%d: %v", side, err)
			}
			m, err := jpeg.Decode(bytes.NewReader(got))
			if err != nil {
				t.Fatalf("%d: %v", side, err)
			}
			if shown := cornersOf(m); shown != want || (info.Width < info.Height) != (side >= 5) {
				t.Errorf("%s, way %d: %s in %dx%d, want %s", name, side, shown, info.Width, info.Height, want)
			}
			if !bytes.Contains(got, []byte("red-12-bytes")) {
				t.Errorf("way %d: the color profile is gone", side)
			}
		}
	}
	info, got, err := New("a.png", photoPNG(t, 6))
	if err != nil || info.Width != 4 || info.Height != 6 || !bytes.Contains(got, []byte("iCCP")) {
		t.Errorf("PNG: %+v %v", info, err)
	}
	if _, err := png.Decode(bytes.NewReader(got)); err != nil {
		t.Error(err)
	}
	// Every kind of pixels gives the same picture as the plain way.
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio411} {
		m := image.NewYCbCr(image.Rect(0, 0, 16, 8), ratio)
		for _, plane := range [][]byte{m.Y, m.Cb, m.Cr} {
			for i := range plane {
				plane[i] = byte(i * 7)
			}
		}
		for side := 1; side <= 8; side++ {
			fast, slow := turned(m, side), turnedView{m, side}
			for y := range slow.Bounds().Dy() {
				for x := range slow.Bounds().Dx() {
					if fast.Bounds() != slow.Bounds() || fast.At(x, y) != slow.At(x, y) {
						t.Fatalf("%v, way %d: %d,%d differs", ratio, side, x, y)
					}
				}
			}
		}
	}
}

func TestPicturesThatCannotBeCleaned(t *testing.T) {
	wide := photoPNG(t, 6)
	binary.BigEndian.PutUint32(wide[16:], 1<<30)
	copy(wide[29:], pngChunk("IHDR", wide[16:29])[21:])
	huge := photo(t, corners(48, 32), 6, binary.BigEndian)
	at := bytes.Index(huge, []byte{0xff, 0xc0, 0, 17})
	copy(huge[at+5:], "\xff\xff\xff\xff")
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"webp on its side": {photoWebP(6), ErrTurn},
		"too many pixels":  {wide, ErrTurn},
		"a huge photo":     {huge, ErrTurn},
		"cut.jpg":          {plainJPEG(t, corners(48, 32))[:400], ErrClean},
		"cut.png":          {pngOf(t, 7, 5)[:50], ErrClean},
		"cut.gif":          {photoGIF(t)[:60], ErrClean},
		"cut.webp":         {photoWebP(1)[:60], ErrClean},
		"new part.png":     {append(append(pngOf(t, 7, 5)[:33:33], chunkPNG("NeWX", "x")...), pngOf(t, 7, 5)[33:]...), ErrClean},
		"text":             {[]byte("no picture"), ErrType},
		"too large":        {append(pngOf(t, 7, 5), make([]byte, MaxBytes)...), ErrSize},
	} {
		if _, got, err := New(name, tc.data); !errors.Is(err, tc.want) || got != nil && err == nil {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// A broken file gives an error or a clean picture, never a panic.
func TestBrokenPictures(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for name, data := range map[string][]byte{
		"jpg": photo(t, corners(16, 8), 6, binary.BigEndian), "png": photoPNG(t, 3), "gif": photoGIF(t), "webp": photoWebP(1), "loop": loopWebP(),
	} {
		look := func(b []byte) {
			if info, got, err := New(name, b); err == nil {
				if again, twice, err := New(name, got); err != nil || again != info || !bytes.Equal(twice, got) {
					t.Errorf("%s: not clean after the first time: %v", name, err)
				}
			}
		}
		for n := range data {
			look(data[:n:n])
		}
		for range 1000 {
			b := bytes.Clone(data)
			for range 1 + random.IntN(4) {
				b[random.IntN(len(b))] = byte(random.IntN(256))
			}
			look(b)
		}
	}
	for n := range 200 {
		profile := profileOf("RGB ")
		cleanProfile(profile[:min(n*2, len(profile))])
		profile[random.IntN(len(profile))] ^= byte(1 + random.IntN(255))
		cleanProfile(profile)
	}
}
