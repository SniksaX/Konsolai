package pictures

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

// The texts are for the user.
var (
	ErrClean = errors.New("The place and camera data of this picture could not be removed, so it was not sent. Open it in a picture program, save it again, and send that file.")
	ErrTurn  = errors.New("This picture is stored on its side and could not be turned. Turn it in a picture program, save it, and send that file.")
)

// New takes a picture from the user: it checks it and removes what the file says
// besides the pixels. The Info is that of the returned file.
func New(name string, data []byte) (Info, []byte, error) {
	if len(data) > MaxBytes {
		return Info{}, nil, ErrSize
	}
	data, err := clean(data)
	if err != nil {
		return Info{}, nil, err
	}
	info, err := Check(name, data)
	return info, data, err
}

// clean copies only the parts that a reader needs for the pixels and their
// colors. Place, camera, texts, previews and everything behind the end of the
// picture are not among them. A picture that is clean stays the same, byte for byte.
func clean(b []byte) ([]byte, error) {
	switch TypeOf(b) {
	case "image/png":
		return cleanPNG(b)
	case "image/jpeg":
		return cleanJPEG(b)
	case "image/gif":
		return cleanGIF(b)
	case "image/webp":
		return cleanWebP(b)
	}
	return nil, ErrType
}

// cut takes n bytes from the front of b.
func cut(b []byte, n int) (front, rest []byte, ok bool) {
	if n < 0 || n > len(b) {
		return nil, nil, false
	}
	return b[:n], b[n:], true
}

func cleanPNG(b []byte) ([]byte, error) {
	const start = 8
	out := bytes.NewBuffer(make([]byte, 0, len(b)))
	out.Write(b[:start])
	var colors []byte
	side := 1
	for rest, first := b[start:], true; ; first = false {
		if len(rest) < 12 {
			return nil, ErrClean
		}
		n := binary.BigEndian.Uint32(rest)
		if n > MaxBytes {
			return nil, ErrClean
		}
		chunk, after, ok := cut(rest, int(n)+12)
		if !ok || first != (string(chunk[4:8]) == "IHDR") {
			return nil, ErrClean
		}
		rest = after
		body := chunk[8 : len(chunk)-4]
		switch kind := string(chunk[4:8]); kind {
		case "IHDR", "PLTE", "IDAT", "tRNS", "sBIT", "bKGD", "pHYs", "acTL", "fcTL", "fdAT":
			out.Write(chunk)
		case "gAMA", "cHRM", "sRGB", "cICP", "mDCV", "cLLI":
			out.Write(chunk)
			colors = append(colors, chunk...)
		case "iCCP":
			if profile := cleanPNGProfile(body); profile != nil {
				chunk = pngChunk(kind, profile)
				out.Write(chunk)
				colors = append(colors, chunk...)
			}
		case "eXIf":
			side = orientation(body)
		case "IEND":
			if n != 0 {
				return nil, ErrClean
			}
			out.Write(chunk)
			if side == 1 {
				return out.Bytes(), nil
			}
			return turnPNG(out.Bytes(), colors, side)
		default:
			if kind[0]&0x20 == 0 {
				return nil, ErrClean // no reader can do without this part
			}
		}
	}
}

func pngChunk(kind string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	out = append(append(out, kind...), body...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

// jpegParts is a JPEG file without what a reader does not need.
type jpegParts struct {
	jfif, rest  []byte
	profile     []byte
	side        int
	progressive bool
}

func (p jpegParts) file() []byte {
	out := append([]byte{0xff, 0xd8}, p.jfif...)
	return append(append(out, jpegProfile(p.profile)...), p.rest...)
}

func cleanJPEG(b []byte) ([]byte, error) {
	p, err := readJPEG(b)
	if err != nil {
		return nil, err
	}
	if p.side == 1 {
		return p.file(), nil
	}
	return turnJPEG(p)
}

const profileMark = "ICC_PROFILE\x00"

func readJPEG(b []byte) (jpegParts, error) {
	p := jpegParts{side: 1, rest: make([]byte, 0, len(b))}
	var profile [256][]byte
	exif, frame, scan := false, false, false
	for rest := b[2:]; ; {
		// A marker can have more than one 0xff before it.
		i := 0
		for i < len(rest) && rest[i] == 0xff {
			i++
		}
		if i == 0 || i == len(rest) {
			return p, ErrClean
		}
		marker := rest[i]
		rest = rest[i+1:]
		if marker == 0xd9 {
			if !frame || !scan {
				return p, ErrClean
			}
			p.rest = append(p.rest, 0xff, marker)
			p.profile = cleanProfile(joinProfile(profile))
			return p, nil
		}
		if len(rest) < 2 || marker < 0xc0 || marker >= 0xd0 && marker <= 0xd8 {
			return p, ErrClean
		}
		part, after, ok := cut(rest, int(binary.BigEndian.Uint16(rest)))
		if !ok || len(part) < 2 {
			return p, ErrClean
		}
		body := part[2:]
		rest = after
		keep := false
		switch {
		case marker == 0xe0:
			if len(body) >= 14 && string(body[:5]) == "JFIF\x00" && p.jfif == nil {
				// The two zeros say that there is no preview.
				p.jfif = append(append([]byte{0xff, marker, 0, 16}, body[:12]...), 0, 0)
			}
		case marker == 0xe1:
			if tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00")); ok && len(tiff) > 0 && !exif {
				exif, p.side = true, orientation(tiff[1:])
			}
		case marker == 0xe2:
			if part, ok := bytes.CutPrefix(body, []byte(profileMark)); ok && len(part) > 2 {
				profile[part[0]] = part[2:]
			}
		case marker == 0xee:
			if len(body) >= 12 && string(body[:5]) == "Adobe" { // how the colors are stored
				p.rest = append(append(p.rest, 0xff, marker, 0, 14), body[:12]...)
			}
		case marker == 0xda:
			keep, scan = true, true
		case marker == 0xc4, marker == 0xcc, marker == 0xdb, marker == 0xdc, marker == 0xdd:
			keep = true
		case marker <= 0xcf && marker != 0xc8:
			keep, frame = true, true
			p.progressive = p.progressive || marker != 0xc0 && marker != 0xc1
		}
		if keep {
			p.rest = append(append(p.rest, 0xff, marker), part...)
		}
		if marker == 0xda {
			n := scanEnd(rest)
			p.rest = append(p.rest, rest[:n]...)
			rest = rest[n:]
		}
	}
}

// scanEnd is where the compressed pixels end and the next marker starts.
func scanEnd(b []byte) int {
	for i := 0; i+1 < len(b); i++ {
		if b[i] == 0xff && b[i+1] != 0 && b[i+1] != 0xff && (b[i+1] < 0xd0 || b[i+1] > 0xd7) {
			return i
		}
	}
	return len(b)
}

func cleanGIF(b []byte) ([]byte, error) {
	out := bytes.NewBuffer(make([]byte, 0, len(b)))
	table := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	if len(b) < 13 {
		return nil, ErrClean
	}
	head, rest, ok := cut(b, 13+table(b[10]))
	if !ok {
		return nil, ErrClean
	}
	out.Write(head)
	var control []byte // how the next picture is shown
	for shown := false; len(rest) > 0; {
		switch rest[0] {
		case 0x3b:
			if !shown {
				return nil, ErrClean
			}
			out.WriteByte(0x3b)
			return out.Bytes(), nil
		case 0x2c:
			if len(rest) < 11 {
				return nil, ErrClean
			}
			n := 11 + table(rest[9])
			if n > len(rest) {
				return nil, ErrClean
			}
			blocks, ok := gifBlocks(rest[n:])
			if !ok {
				return nil, ErrClean
			}
			out.Write(control)
			out.Write(rest[:n+blocks])
			rest, control, shown = rest[n+blocks:], nil, true
		case 0x21:
			if len(rest) < 3 {
				return nil, ErrClean
			}
			blocks, ok := gifBlocks(rest[2:])
			if !ok {
				return nil, ErrClean
			}
			part := rest[:2+blocks]
			rest = rest[2+blocks:]
			switch {
			case part[1] == 0xf9 && len(part) == 8 && part[2] == 4:
				control = part
			case part[1] == 0x01:
				control = nil // it belonged to this text
			case part[1] == 0xff && len(part) == 19 && part[2] == 11 && part[14] == 3 && part[15] == 1 &&
				(string(part[3:14]) == "NETSCAPE2.0" || string(part[3:14]) == "ANIMEXTS1.0"):
				out.Write(part) // how often it repeats
			}
		default:
			return nil, ErrClean
		}
	}
	return nil, ErrClean
}

// gifBlocks is the length of a list of blocks with its end.
func gifBlocks(b []byte) (n int, ok bool) {
	for n < len(b) {
		size := int(b[n])
		if n += 1 + size; size == 0 {
			return n, true
		}
	}
	return 0, false
}

func cleanWebP(b []byte) ([]byte, error) {
	size := binary.LittleEndian.Uint32(b[4:])
	if size < 4 || int64(size)+8 > int64(len(b))+1 {
		return nil, ErrClean
	}
	out := append(make([]byte, 0, len(b)+1), b[:12]...)
	profile, header := false, -1
	pixels := false
	err := webpChunks(b[12:min(len(b), int(size)+8)], func(kind string, body []byte) error {
		switch kind {
		case "VP8 ", "VP8L":
			if pixels {
				return nil // no reader looks at a second one
			}
			pixels = true
		case "ALPH", "ANIM":
		case "VP8X":
			if header >= 0 || len(out) != 12 || len(body) < 10 {
				return ErrClean
			}
			header = len(out) + 8
		case "ANMF":
			var err error
			if body, err = cleanFrame(body); err != nil {
				return err
			}
			pixels = true
		case "ICCP":
			if body = cleanProfile(body); body == nil || profile || header < 0 {
				return nil
			}
			profile = true
		case "EXIF":
			// The standard library cannot write WebP, and a reader that does not
			// know this part would show the picture on its side.
			if orientation(bytes.TrimPrefix(body, []byte("Exif\x00\x00"))) != 1 {
				return ErrTurn
			}
			return nil
		default:
			return nil
		}
		out = webpChunk(out, kind, body)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !pixels {
		return nil, ErrClean
	}
	if header >= 0 {
		const hasXMP, hasEXIF, hasProfile = 0x04, 0x08, 0x20
		if out[header] &^= hasXMP | hasEXIF | hasProfile; profile {
			out[header] |= hasProfile
		}
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

// cleanFrame is one picture of an animation.
func cleanFrame(body []byte) ([]byte, error) {
	head, rest, ok := cut(body, 16)
	if !ok {
		return nil, ErrClean
	}
	out := bytes.Clone(head)
	err := webpChunks(rest, func(kind string, body []byte) error {
		if kind == "ALPH" || kind == "VP8 " || kind == "VP8L" {
			out = webpChunk(out, kind, body)
		}
		return nil
	})
	return out, err
}

func webpChunks(b []byte, each func(kind string, body []byte) error) error {
	for len(b) > 0 {
		if len(b) < 8 {
			return ErrClean
		}
		n := binary.LittleEndian.Uint32(b[4:])
		if n > MaxBytes {
			return ErrClean
		}
		body, rest, ok := cut(b[8:], int(n))
		if !ok {
			return ErrClean
		}
		if err := each(string(b[:4]), body); err != nil {
			return err
		}
		if b = rest; n%2 == 1 && len(b) > 0 {
			b = b[1:]
		}
	}
	return nil
}

func webpChunk(out []byte, kind string, body []byte) []byte {
	out = binary.LittleEndian.AppendUint32(append(out, kind...), uint32(len(body)))
	if out = append(out, body...); len(body)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

// orientation reads from EXIF data how the pixels must be turned: 1 is not at
// all, 2 to 8 are the other ways of the standard.
func orientation(tiff []byte) int {
	var order binary.ByteOrder
	switch {
	case len(tiff) < 8:
		return 1
	case string(tiff[:4]) == "II*\x00":
		order = binary.LittleEndian
	case string(tiff[:4]) == "MM\x00*":
		order = binary.BigEndian
	default:
		return 1
	}
	at := order.Uint32(tiff[4:])
	if int64(at)+2 > int64(len(tiff)) {
		return 1
	}
	list := tiff[at:]
	count := int(order.Uint16(list))
	for list = list[2:]; count > 0 && len(list) >= 12; count, list = count-1, list[12:] {
		const tag, short = 0x0112, 3
		if order.Uint16(list) != tag {
			continue
		}
		if v := order.Uint16(list[8:]); order.Uint16(list[2:]) == short && v >= 1 && v <= 8 {
			return int(v)
		}
		return 1
	}
	return 1
}
