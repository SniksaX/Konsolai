package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var linesMeta = regexp.MustCompile(`^\+(\d+) -(\d+)$`)

// EditLines returns the lines that one finished call of write_file or edit_file
// added and removed, from its arguments and its meta. It reads a live call and
// a stored one alike. ok is false when the exact numbers are not known.
func EditLines(tool string, args []byte, meta string) (added, removed int, ok bool) {
	if tool != "write_file" && tool != "edit_file" {
		return 0, 0, false
	}
	if m := linesMeta.FindStringSubmatch(meta); m != nil {
		added, errAdded := strconv.Atoi(m[1])
		removed, errRemoved := strconv.Atoi(m[2])
		return added, removed, errAdded == nil && errRemoved == nil
	}
	if tool != "write_file" {
		return 0, 0, false
	}
	// A new file has its size as meta. Stored content of another size was
	// masked, and its lines are not those of the file.
	var a writeFileArgs
	if json.Unmarshal(args, &a) != nil || meta != fmt.Sprintf("%d B", len(a.Content)) {
		return 0, 0, false
	}
	added = strings.Count(a.Content, "\n")
	if a.Content != "" && !strings.HasSuffix(a.Content, "\n") {
		added++
	}
	return added, 0, true
}
