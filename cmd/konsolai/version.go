package main

import (
	"runtime/debug"
	"strings"
)

func init() {
	info, _ := debug.ReadBuildInfo()
	version = resolveVersion(version, info)
}

// resolveVersion is the one source of the version string shown by --version, the
// web Settings About page and the API: the linker flag (-X main.version=...)
// first, then the module version Go stamps into the binary (a tag for go
// install, a pseudo version for a build in a checkout), then "dev".
func resolveVersion(flag string, info *debug.BuildInfo) string {
	if v := strings.TrimSpace(flag); v != "" {
		return v
	}
	if info != nil {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
