package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SetFileValue writes a typed value into the defaults overlay, preserving
// comments and key order, and mirrors it into every profile overlay that
// already sets the same key. Scalars accept string, bool, int, int64, float64;
// a list accepts []string and writes a YAML sequence (the plain/flow scalar
// writer used by /set cannot represent a list). It is the write path for
// frontends that receive JSON values instead of the terminal's raw tokens.
func SetFileValue(path, keyPath string, value any) error {
	if path == "" {
		path = DefaultPath()
	}
	keyPath = strings.TrimSpace(keyPath)
	if keyPath == "" {
		return fmt.Errorf("config: empty key")
	}
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	var doc yaml.Node
	if len(strings.TrimSpace(string(b))) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapNode()}}
	} else if err := yaml.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("config: decode %s: %w", path, err)
	}
	root := mappingRoot(&doc)
	if root == nil {
		return fmt.Errorf("config: %s: expected a mapping", path)
	}
	defaults := ensureMap(root, "defaults")
	if err := putDottedValue(defaults, keyPath, value); err != nil {
		return err
	}
	if profiles := mapValue(root, "profiles"); profiles != nil && profiles.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(profiles.Content); i += 2 {
			node := profiles.Content[i+1]
			if node == nil || node.Kind != yaml.MappingNode {
				continue
			}
			if !hasDotted(node, keyPath) {
				continue
			}
			_ = putDottedValue(node, keyPath, value)
		}
	}
	return encodeAtomic(&doc, path)
}

// putDottedValue walks a dotted key and stores a typed value at the leaf.
func putDottedValue(m *yaml.Node, keyPath string, value any) error {
	parts := strings.Split(keyPath, ".")
	if len(parts) == 0 || parts[0] == "" {
		return fmt.Errorf("config: empty key")
	}
	cur := m
	for i := 0; i < len(parts)-1; i++ {
		cur = ensureMap(cur, parts[i])
	}
	leaf := parts[len(parts)-1]
	val, err := typedNode(value)
	if err != nil {
		return err
	}
	if existing := mapValue(cur, leaf); existing != nil {
		if existing.LineComment != "" && val.LineComment == "" {
			val.LineComment = existing.LineComment
		}
		*existing = *val
		return nil
	}
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: leaf}
	if kk := lookupKey(keyPath); kk != nil {
		val.LineComment = kk.Doc
	}
	cur.Content = append(cur.Content, k, val)
	return nil
}

// typedNode builds one YAML node for a JSON-decoded value.
func typedNode(value any) (*yaml.Node, error) {
	switch v := value.(type) {
	case string:
		return scalarNode(v), nil
	case bool:
		return boolNode(v), nil
	case int:
		return intNode(v), nil
	case int64:
		return intNode(int(v)), nil
	case float64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(v, 'g', -1, 64)}, nil
	case []string:
		return listNode(v), nil
	case []any:
		items := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("config: a list value must contain strings")
			}
			items = append(items, s)
		}
		return listNode(items), nil
	default:
		return nil, fmt.Errorf("config: unsupported value type %T", value)
	}
}

// ValidModelName reports whether name can key a model entry: non-empty and
// free of dots, separators and whitespace.
func ValidModelName(name string) bool { return validModelName(name) }
