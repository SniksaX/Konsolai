package design

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// position counts lines and columns from 1.
type position struct {
	source       string
	line, column int
	// text is the whole source, when the map has it.
	text string
}

var reMap = regexp.MustCompile(`(?m)^//[#@] sourceMappingURL=(\S+)\s*$`)

// mapURL is what a script says about its source map, or "".
func mapURL(script []byte) string {
	all := reMap.FindAllSubmatch(script, -1)
	if len(all) == 0 {
		return ""
	}
	return string(all[len(all)-1][1])
}

func inlineMap(url string) ([]byte, bool) {
	head, data, ok := strings.Cut(url, ";base64,")
	if !ok || !strings.HasPrefix(head, "data:application/json") {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(data)
	return b, err == nil
}

// original finds the place in the source for a place in the script.
func original(sourceMap []byte, line, column int) (p position, err error) {
	var m struct {
		Version  int      `json:"version"`
		Root     string   `json:"sourceRoot"`
		Sources  []string `json:"sources"`
		Texts    []string `json:"sourcesContent"`
		Mappings string   `json:"mappings"`
	}
	if err := json.Unmarshal(sourceMap, &m); err != nil {
		return p, err
	}
	if m.Version != 3 {
		return p, errors.New("design: not a source map of version 3")
	}
	found := false
	source, from, fromColumn := 0, 0, 0
	for n, text := range strings.Split(m.Mappings, ";") {
		if n >= line {
			break
		}
		at := 0
		for _, segment := range strings.Split(text, ",") {
			v, ok := vlq(segment)
			if !ok {
				return p, errors.New("design: the source map cannot be read")
			}
			if len(v) == 0 {
				continue
			}
			at += v[0]
			if len(v) < 4 {
				continue
			}
			source, from, fromColumn = source+v[1], from+v[2], fromColumn+v[3]
			if n == line-1 && (at <= column-1 || !found) && source >= 0 && source < len(m.Sources) {
				p, found = position{source: m.Root + m.Sources[source], line: from + 1, column: fromColumn + 1}, true
				if source < len(m.Texts) {
					p.text = m.Texts[source]
				}
			}
		}
	}
	if !found {
		return p, errors.New("design: the source map does not know this line")
	}
	return p, nil
}

const digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func vlq(text string) (list []int, ok bool) {
	value, shift := 0, 0
	for i := range len(text) {
		d := strings.IndexByte(digits, text[i])
		if d < 0 || shift > 30 {
			return nil, false
		}
		value |= d & 31 << shift
		if shift += 5; d&32 != 0 {
			continue
		}
		if value&1 != 0 {
			list = append(list, -(value >> 1))
		} else {
			list = append(list, value>>1)
		}
		value, shift = 0, 0
	}
	return list, shift == 0
}
