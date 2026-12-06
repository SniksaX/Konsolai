package main

import (
	"runtime/debug"
	"testing"
)

// The version a user sees comes from one place: the linker flag first, then the
// module version Go stamps into the binary, then "dev".
func TestResolveVersion(t *testing.T) {
	info := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: v}}
	}
	cases := []struct {
		name string
		flag string
		info *debug.BuildInfo
		want string
	}{
		{"ldflags wins over build info", "v9.8.7", info("v1.2.3"), "v9.8.7"},
		{"ldflags without build info", "v9.8.7", nil, "v9.8.7"},
		{"build info when no ldflags", "", info("v1.2.3"), "v1.2.3"},
		{"pseudo version is kept", "", info("v1.2.4-0.20260101000000-abcdef123456"), "v1.2.4-0.20260101000000-abcdef123456"},
		{"devel build info falls to dev", "", info("(devel)"), "dev"},
		{"empty build info version falls to dev", "", info(""), "dev"},
		{"no build info falls to dev", "", nil, "dev"},
		{"blank ldflags is ignored", "  ", info("v1.2.3"), "v1.2.3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveVersion(c.flag, c.info); got != c.want {
				t.Fatalf("resolveVersion(%q) = %q, want %q", c.flag, got, c.want)
			}
		})
	}
}
