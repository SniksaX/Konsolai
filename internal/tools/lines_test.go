package tools

import "testing"

func TestEditLines(t *testing.T) {
	for name, c := range map[string]struct {
		tool, args, meta string
		added, removed   int
		ok               bool
	}{
		"edit":               {"edit_file", `{"path":"a"}`, "+12 -7", 12, 7, true},
		"overwrite":          {"write_file", `{"path":"a","content":"x"}`, "+1 -40", 1, 40, true},
		"new file":           {"write_file", `{"path":"a","content":"one\ntwo\n"}`, "8 B", 2, 0, true},
		"no last newline":    {"write_file", `{"path":"a","content":"one\ntwo"}`, "7 B", 2, 0, true},
		"empty file":         {"write_file", `{"path":"a","content":""}`, "0 B", 0, 0, true},
		"masked content":     {"write_file", `{"path":"a","content":"[REDACTED]\n"}`, "1700 B", 0, 0, false},
		"arguments cut":      {"write_file", `{}`, "8 B", 0, 0, false},
		"unreadable":         {"write_file", `"text"`, "8 B", 0, 0, false},
		"edit without lines": {"edit_file", `{"path":"a"}`, "", 0, 0, false},
		"another tool":       {"run_shell", `{"cmd":"x"}`, "+12 -7", 0, 0, false},
		"a document":         {"export_doc", `{"path":"a.md"}`, "1.0 KiB · 0 diagrams", 0, 0, false},
	} {
		if added, removed, ok := EditLines(c.tool, []byte(c.args), c.meta); added != c.added || removed != c.removed || ok != c.ok {
			t.Errorf("%s: +%d -%d %v", name, added, removed, ok)
		}
	}
}
