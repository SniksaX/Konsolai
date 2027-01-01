package sandbox

import (
	"bytes"
	"encoding/binary"
	"path"
	"strings"
)

// reasonNotText is the reason of a change that no diff can show because one of
// its two sides is no text.
const reasonNotText = "it is not text, so no diff can show the change"

// walIndexVersion is the number at the start of the "-shm" file of SQLite.
const walIndexVersion = 3007000

// Databases finds the new SQLite databases in list, with the "-wal" and "-shm"
// files next to them. The result has the path of the database for each such
// file. The name and the content must both fit, and nothing else may be held
// against the file: one that can be executed or run code later is never here.
func Databases(list []Held) map[string]string {
	found := map[string]string{}
	data := func(h Held) bool {
		return h.Reason == reasonNotText && !h.Existed && !h.Deleted && h.Link == "" && h.Show == "" && strings.HasPrefix(h.Diff, "(not text: ")
	}
	for _, h := range list {
		switch path.Ext(h.Path) {
		case ".db", ".db3", ".sqlite", ".sqlite3":
			if data(h) && bytes.HasPrefix(h.After, []byte("SQLite format 3\x00")) {
				found[h.Path] = h.Path
			}
		}
	}
	for _, h := range list {
		if !data(h) || len(h.After) < 4 {
			continue
		}
		name, big := "", binary.BigEndian.Uint32(h.After)
		if of, ok := strings.CutSuffix(h.Path, "-wal"); ok && big&^1 == 0x377f0682 {
			name = of
		} else if of, ok := strings.CutSuffix(h.Path, "-shm"); ok && (big == walIndexVersion || binary.LittleEndian.Uint32(h.After) == walIndexVersion) {
			name = of
		}
		if name != "" && found[name] == name {
			found[h.Path] = name
		}
	}
	return found
}
