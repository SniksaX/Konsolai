package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/web"
)

// ResolvePageModel is the config entry that serves a turn. The page names the
// entry itself (web.EntryPrefix). The labels "main", "fast" and "" are the
// roles, also when an entry has such a name; any other value is the name of an
// entry. Nothing falls back to another model.
func ResolvePageModel(prof config.Profile, selection string) (string, error) {
	name := strings.TrimSpace(selection)
	main := strings.TrimSpace(prof.Roles.Main)
	entry, named := strings.CutPrefix(name, web.EntryPrefix)
	switch {
	case named:
		name = entry
	case name == "", strings.EqualFold(name, "main"):
		return main, nil
	case strings.EqualFold(name, "fast"):
		if name = strings.TrimSpace(prof.Roles.Fast); name == "" {
			return "", errors.New("there is no fast model in the settings")
		}
	}
	if _, ok := prof.Models[name]; !ok && name != main {
		return "", fmt.Errorf("the model %q is not in the settings any more", name)
	}
	return name, nil
}

// WebModelRows lists the models the page may pick: the main one, the fast one,
// then the others.
func WebModelRows(profile config.Profile) []web.Model {
	main, fast := strings.TrimSpace(profile.Roles.Main), strings.TrimSpace(profile.Roles.Fast)
	row := func(label, entry string) web.Model {
		m := profile.Models[entry]
		return web.Model{Name: label, Entry: entry, Model: m.Model, Remote: m.Remote(), Status: "checking", Vision: profile.ReadsPictures(entry)}
	}
	rows := []web.Model{row("main", main)}
	if fast != "" && fast != main && profile.FastOn() {
		rows = append(rows, row("fast", fast))
	}
	for _, name := range profile.ModelNames() {
		if name == main || name == fast || strings.TrimSpace(profile.Models[name].Endpoint) == "" {
			continue
		}
		label := name
		if strings.EqualFold(name, "main") || strings.EqualFold(name, "fast") {
			label = web.EntryPrefix + name // the label is taken by the role
		}
		rows = append(rows, row(label, name))
	}
	return rows
}
