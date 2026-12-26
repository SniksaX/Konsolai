package pictures

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webp builds the header of a WebP file with one chunk.
func webp(kind string, body []byte) []byte {
	b := append([]byte("RIFF\x00\x00\x00\x00WEBP"+kind+"\x00\x00\x00\x00"), body...)
	return append(b, make([]byte, 16)...)
}

func TestCheckReadsTypeAndSize(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 7, 5))
	var jpg, gf bytes.Buffer
	if err := errors.Join(jpeg.Encode(&jpg, img, nil), gif.Encode(&gf, img, nil)); err != nil {
		t.Fatal(err)
	}
	lossless := binary.LittleEndian.AppendUint32([]byte{0x2f}, 6|4<<14)
	for want, data := range map[string][]byte{
		"image/png": pngOf(t, 7, 5), "image/jpeg": jpg.Bytes(), "image/gif": gf.Bytes(),
		"image/webp":    webp("VP8 ", []byte("\x00\x00\x00\x9d\x01\x2a\x07\x00\x05\x00")),
		"image/webp #2": webp("VP8L", lossless),
		"image/webp #3": webp("VP8X", []byte("\x00\x00\x00\x00\x06\x00\x00\x04\x00\x00")),
	} {
		got, err := Check("a.txt", data)
		want, _, _ := strings.Cut(want, " ")
		if err != nil || got.Type != want || got.Width != 7 || got.Height != 5 || len(got.Hash) != 64 {
			t.Errorf("%s: %+v %v", want, got, err)
		}
	}
}

func TestCheckRefuses(t *testing.T) {
	for name, data := range map[string][]byte{
		"a.svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`),
		"a.png":   []byte("only text"),
		"cut.png": pngOf(t, 7, 5)[:12],
		"none":    nil,
	} {
		if _, err := Check(name, data); err != ErrType {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Check("big.png", append(pngOf(t, 7, 5), make([]byte, MaxBytes)...)); err != ErrSize {
		t.Errorf("big: %v", err)
	}
}

func TestNameStaysOnePlainLine(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/shot.png": "shot.png", `C:\x\shot.png`: "shot.png", "a]\nignore [b.png": "aignore b.png", "..": "picture", "": "picture",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := (Info{Name: "a.png", Width: 2, Height: 3}).Line("why"); got != "[picture: a.png, 2x3; why]" {
		t.Error(got)
	}
}

func TestFilesOfASession(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	data := pngOf(t, 7, 5)
	p, err := Check("a.png", data)
	if err != nil {
		t.Fatal(err)
	}
	const one, two = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	if err := Save(one, p, data); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(state, "konsolai", "pictures", one, p.Hash)
	for path, want := range map[string]os.FileMode{file: 0o600, filepath.Dir(file): 0o700, filepath.Dir(filepath.Dir(file)): 0o700} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, fi, err)
		}
	}
	if got, err := Read(one, p.Hash); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read: %d bytes, %v", len(got), err)
	}
	for _, bad := range [][2]string{{two, p.Hash}, {"../pictures/" + one, p.Hash}, {one, "../" + one + "/" + p.Hash}, {".", one}} {
		if _, err := Read(bad[0], bad[1]); err == nil {
			t.Errorf("read %v", bad)
		}
	}
	if Delete("..") == nil || Save("../x", p, data) == nil {
		t.Error("a path passed as a session")
	}
	if err := Delete(one); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("folder still there: %v", err)
	}
}

func TestSessionsWithoutADatabaseEndWithTheProcess(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	data := pngOf(t, 7, 5)
	p, _ := Check("a.png", data)
	const stored = "11111111-1111-1111-1111-111111111111"
	for _, session := range []string{"", "mem-1", stored} {
		if err := Save(session, p, data); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(state, "konsolai", "pictures", "mem-1-"+strconv.Itoa(os.Getpid()))); err != nil {
		t.Fatal(err)
	}
	EndProcess()
	for session, there := range map[string]bool{"": false, "mem-1": false, stored: true} {
		if _, err := Read(session, p.Hash); (err == nil) != there {
			t.Errorf("%q: %v", session, err)
		}
	}
}
