package config

import (
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SetDefaultProfile writes the document-level default_profile. It is the
// conservative profile switch: the next process that loads this file resolves
// to the named profile, while a running process keeps the snapshot it loaded.
// Comments and key order are preserved.
func SetDefaultProfile(path, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("config: a profile name is required")
	}
	if strings.ContainsAny(name, "\r\n\t ") {
		return fmt.Errorf("config: %q is not a valid profile name", name)
	}
	if path == "" {
		path = DefaultPath()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("config: read %s: %w", path, err)
		}
		body := "default_profile: " + yamlScalar(name) + "\n"
		return WriteAtomic(path, []byte(body))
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
	if v := mapValue(root, "default_profile"); v != nil {
		v.Kind = yaml.ScalarNode
		v.Tag = "!!str"
		v.Value = name
	} else {
		put(root, "default_profile", scalarNode(name))
	}
	return encodeAtomic(&doc, path)
}
