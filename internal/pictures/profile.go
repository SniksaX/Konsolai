package pictures

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
)

// A color profile says how the numbers of a picture become colors. One of a
// screen or a camera can also name the device, its owner and its serial number.

// maxProfile is far more than a usual profile has.
const maxProfile = 4 << 20

// profileParts are the parts with numbers for colors.
var profileParts = map[string]bool{
	"wtpt": true, "bkpt": true, "chad": true, "rXYZ": true, "gXYZ": true, "bXYZ": true, "rTRC": true, "gTRC": true, "bTRC": true, "kTRC": true,
	"A2B0": true, "A2B1": true, "A2B2": true, "B2A0": true, "B2A1": true, "B2A2": true, "cicp": true,
}

// profileTypes are the kinds of data that hold only numbers.
var profileTypes = map[string]bool{"XYZ ": true, "curv": true, "para": true, "sf32": true, "mft1": true, "mft2": true, "mAB ": true, "mBA ": true, "cicp": true}

// cleanProfile keeps only the numbers of a profile. It returns nil for one that it
// cannot read: the picture then has the usual colors.
func cleanProfile(b []byte) []byte {
	const head = 128
	if len(b) < head+4 || len(b) > maxProfile || string(b[36:40]) != "acsp" {
		return nil
	}
	count := int(binary.BigEndian.Uint32(b[head:]))
	if count < 1 || count > 100 || len(b) < head+4+12*count {
		return nil
	}
	type part struct {
		name     string
		from, to int
	}
	var parts []part
	for i := range count {
		e := b[head+4+12*i:]
		from, size := int64(binary.BigEndian.Uint32(e[4:])), int64(binary.BigEndian.Uint32(e[8:]))
		if from+size > int64(len(b)) || size < 8 {
			return nil
		}
		if name := string(e[:4]); profileParts[name] && profileTypes[string(b[from:from+4])] {
			parts = append(parts, part{name, int(from), int(from + size)})
		}
	}
	if len(parts) == 0 {
		return nil
	}
	out := bytes.Clone(b[:head])
	clear(out[4:8])     // the program
	clear(out[24:36])   // the date
	clear(out[40:44])   // the system
	clear(out[48:64])   // the device
	clear(out[80:head]) // the program, and a sum over all of it
	out = binary.BigEndian.AppendUint32(out, uint32(len(parts)))
	out = append(out, make([]byte, 12*len(parts))...)
	written := map[[2]int]int{} // several names can share their data
	for i, p := range parts {
		key := [2]int{p.from, p.to}
		at, ok := written[key]
		if !ok {
			at = len(out)
			written[key] = at
			out = append(out, b[p.from:p.to]...)
			out = append(out, make([]byte, -len(out)&3)...)
			if len(out) > maxProfile {
				return nil
			}
		}
		e := out[head+4+12*i:]
		copy(e, p.name)
		binary.BigEndian.PutUint32(e[4:], uint32(at))
		binary.BigEndian.PutUint32(e[8:], uint32(p.to-p.from))
	}
	binary.BigEndian.PutUint32(out, uint32(len(out)))
	return out
}

// cleanPNGProfile does the same for the part of a PNG, or returns nil.
func cleanPNGProfile(body []byte) []byte {
	name := bytes.IndexByte(body, 0)
	if name < 0 || name+2 > len(body) {
		return nil
	}
	r, err := zlib.NewReader(bytes.NewReader(body[name+2:]))
	if err != nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxProfile+1))
	if err != nil {
		return nil
	}
	profile := cleanProfile(raw)
	if profile == nil {
		return nil
	}
	var out bytes.Buffer
	out.WriteString("icc\x00\x00")
	w := zlib.NewWriter(&out)
	_, _ = w.Write(profile)
	_ = w.Close()
	return out.Bytes()
}

// joinProfile puts the numbered parts of a JPEG file together.
func joinProfile(parts [256][]byte) (out []byte) {
	for i := 1; i < len(parts) && parts[i] != nil; i++ {
		out = append(out, parts[i]...)
	}
	return out
}

// jpegProfile writes a profile in as many parts as it needs, or nothing.
func jpegProfile(profile []byte) (out []byte) {
	const most = 65519
	count := (len(profile) + most - 1) / most
	if count > 255 {
		return nil
	}
	for i := range count {
		part := profile[i*most : min(len(profile), (i+1)*most)]
		out = binary.BigEndian.AppendUint16(append(out, 0xff, 0xe2), uint16(2+len(profileMark)+2+len(part)))
		out = append(append(append(out, profileMark...), byte(i+1), byte(count)), part...)
	}
	return out
}
