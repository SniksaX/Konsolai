package config

import "strings"

// visionModel can read pictures without the vision key.
const visionModel = "deepseek-flash"

// ReadsPictures reports whether the named model can read pictures. While the
// vision key is not set, only deepseek-flash can, by its name or its id.
func (c Config) ReadsPictures(name string) bool {
	if name = strings.TrimSpace(name); name == "" {
		name = builtinModel
	}
	m := c.Models[name]
	if m.Vision != nil {
		return *m.Vision
	}
	return strings.EqualFold(name, visionModel) || strings.EqualFold(strings.TrimSpace(m.Model), visionModel)
}

// PictureModel names a configured model that can read pictures, or "".
func (c Config) PictureModel() string {
	for _, name := range append([]string{c.Roles.Main, c.Roles.Fast}, c.ModelNames()...) {
		if _, ok := c.Models[name]; ok && c.ReadsPictures(name) {
			return name
		}
	}
	return ""
}
